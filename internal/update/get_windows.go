// SPDX-License-Identifier: MIT

package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// On Windows, update speaks HTTP through WinHTTP, the system's own client: certificates are
// checked against the Windows store, and no TLS code is linked into agentbell.exe, which keeps it
// under the 10 MiB budget (SPEC-001 INV-08). Proxies come from the same variables Go reads.

var (
	winhttp             = windows.NewLazySystemDLL("winhttp.dll")
	procOpen            = winhttp.NewProc("WinHttpOpen")
	procConnect         = winhttp.NewProc("WinHttpConnect")
	procOpenRequest     = winhttp.NewProc("WinHttpOpenRequest")
	procSetTimeouts     = winhttp.NewProc("WinHttpSetTimeouts")
	procSetOption       = winhttp.NewProc("WinHttpSetOption")
	procSendRequest     = winhttp.NewProc("WinHttpSendRequest")
	procReceiveResponse = winhttp.NewProc("WinHttpReceiveResponse")
	procQueryHeaders    = winhttp.NewProc("WinHttpQueryHeaders")
	procReadData        = winhttp.NewProc("WinHttpReadData")
	procCloseHandle     = winhttp.NewProc("WinHttpCloseHandle")
)

const (
	accessDefaultProxy    = 0 // the machine's WinHTTP proxy setting, usually none
	accessNoProxy         = 1
	accessNamedProxy      = 3
	flagSecure            = 0x00800000
	optionSecureProtocols = 84
	optionRedirectPolicy  = 88
	redirectPolicyNever   = 0
	protocolTLS12         = 0x00000800
	protocolTLS13         = 0x00002000
	queryStatusCode       = 19
	queryLocation         = 33
	queryFlagNumber       = 0x20000000
	errInsufficientBuffer = 122
	errTimeout            = 12002
	errHeaderNotFound     = 12150
)

// winhttpError is a WinHTTP error code.
type winhttpError uint32

func (e winhttpError) Error() string {
	switch e {
	case errTimeout:
		return "no answer in time"
	case 12007:
		return "the server name can't be resolved"
	case 12017:
		return "cancelled"
	case 12029:
		return "can't connect to the server"
	case 12030:
		return "the connection was broken"
	case 12152:
		return "the answer is not valid HTTP"
	case 12175:
		return "the server's certificate or TLS handshake was refused"
	}
	return "WinHTTP error " + strconv.Itoa(int(e))
}

// Timeout tells reason that the server didn't answer in time.
func (e winhttpError) Timeout() bool { return e == errTimeout }

func call(p *windows.LazyProc, args ...uintptr) (uintptr, error) {
	r, _, err := p.Call(args...)
	if r != 0 {
		return r, nil
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && errno != 0 {
		return 0, winhttpError(errno)
	}
	return 0, errors.New("WinHTTP failed without a reason")
}

// handles are one request's WinHTTP handles, closed once: by the body's Close, or by the
// context, which also stops a call that is waiting.
type handles struct {
	once sync.Once
	list []uintptr
}

func (h *handles) close() {
	h.once.Do(func() {
		for i := len(h.list) - 1; i >= 0; i-- {
			_, _, _ = procCloseHandle.Call(h.list[i])
		}
	})
}

func defaultGet(ctx context.Context, target, agent string, follow bool) (*Response, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("can't fetch a %q URL", u.Scheme)
	}
	access, proxy, err := proxyFor(u, os.Getenv)
	if err != nil {
		return nil, err
	}
	h := &handles{}
	stop := context.AfterFunc(ctx, h.close)
	// Connecting, TLS and the response's headers get connectWait in all: WinHTTP's own timeouts
	// are per step, and its wait for headers can run longer.
	headers, cancel := context.WithTimeout(ctx, connectWait)
	defer cancel()
	stopHeaders := context.AfterFunc(headers, h.close)
	fail := func(err error) (*Response, error) {
		stopHeaders()
		stop()
		h.close()
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case headers.Err() != nil:
			return nil, winhttpError(errTimeout)
		}
		return nil, err
	}

	agentW, err := windows.UTF16PtrFromString(agent)
	if err != nil {
		return fail(err)
	}
	var proxyW *uint16
	if proxy != "" {
		if proxyW, err = windows.UTF16PtrFromString(proxy); err != nil {
			return fail(err)
		}
	}
	session, err := call(procOpen, uintptr(unsafe.Pointer(agentW)), uintptr(access), uintptr(unsafe.Pointer(proxyW)), 0, 0)
	if err != nil {
		return fail(err)
	}
	h.list = append(h.list, session)
	wait := uintptr(connectWait.Milliseconds())
	if _, err := call(procSetTimeouts, session, wait, wait, wait, wait); err != nil {
		return fail(err)
	}
	protocols := uint32(protocolTLS12 | protocolTLS13)
	if setOption(session, optionSecureProtocols, protocols) != nil { // Windows 10 before 1903 has no TLS 1.3
		_ = setOption(session, optionSecureProtocols, protocolTLS12)
	}

	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return fail(fmt.Errorf("bad port %q", port))
	}
	hostW, err := windows.UTF16PtrFromString(u.Hostname())
	if err != nil {
		return fail(err)
	}
	connect, err := call(procConnect, session, uintptr(unsafe.Pointer(hostW)), uintptr(n), 0)
	if err != nil {
		return fail(err)
	}
	h.list = append(h.list, connect)

	flags := uintptr(0)
	if u.Scheme == "https" {
		flags = flagSecure
	}
	verbW, _ := windows.UTF16PtrFromString("GET")
	pathW, err := windows.UTF16PtrFromString(u.RequestURI())
	if err != nil {
		return fail(err)
	}
	request, err := call(procOpenRequest, connect, uintptr(unsafe.Pointer(verbW)), uintptr(unsafe.Pointer(pathW)), 0, 0, 0, flags)
	if err != nil {
		return fail(err)
	}
	h.list = append(h.list, request)
	if !follow {
		if err := setOption(request, optionRedirectPolicy, redirectPolicyNever); err != nil {
			return fail(err)
		}
	}
	if _, err := call(procSendRequest, request, 0, 0, 0, 0, 0, 0); err != nil {
		return fail(err)
	}
	if _, err := call(procReceiveResponse, request, 0); err != nil {
		return fail(err)
	}
	if !stopHeaders() {
		return fail(winhttpError(errTimeout)) // the headers came just as the time ran out
	}
	var code, size uint32 = 0, 4
	if _, err := call(procQueryHeaders, request, queryStatusCode|queryFlagNumber, 0, uintptr(unsafe.Pointer(&code)), uintptr(unsafe.Pointer(&size)), 0); err != nil {
		return fail(err)
	}
	location, err := header(request, queryLocation)
	if err != nil {
		return fail(err)
	}
	return &Response{Status: int(code), Location: location, Body: &body{ctx: ctx, h: h, stop: stop, request: request}}, nil
}

func setOption(h uintptr, option, value uint32) error {
	_, err := call(procSetOption, h, uintptr(option), uintptr(unsafe.Pointer(&value)), 4)
	return err
}

// header returns one response header, "" when there is none.
func header(request uintptr, level uint32) (string, error) {
	var size uint32
	_, err := call(procQueryHeaders, request, uintptr(level), 0, 0, uintptr(unsafe.Pointer(&size)), 0)
	switch {
	case errors.Is(err, winhttpError(errHeaderNotFound)):
		return "", nil
	case !errors.Is(err, winhttpError(errInsufficientBuffer)):
		return "", err
	}
	buf := make([]uint16, size/2+1)
	if _, err := call(procQueryHeaders, request, uintptr(level), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf), nil
}

// body reads the response's body; Close releases the request.
type body struct {
	ctx     context.Context
	h       *handles
	stop    func() bool
	request uintptr
}

func (b *body) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var n uint32
	if _, err := call(procReadData, b.request, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), uintptr(unsafe.Pointer(&n))); err != nil {
		if b.ctx.Err() != nil {
			return 0, b.ctx.Err()
		}
		return 0, err
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}

func (b *body) Close() error {
	b.stop()
	b.h.close()
	return nil
}

// proxyFor picks the proxy for u as Go's ProxyFromEnvironment does: HTTPS_PROXY or HTTP_PROXY by
// the URL's scheme (or their lower-case forms), except for hosts in NO_PROXY and loopback
// addresses. Without either variable, WinHTTP's own machine setting applies.
func proxyFor(u *url.URL, getenv func(string) string) (access uint32, proxy string, err error) {
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return accessNoProxy, "", nil
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.IsLoopback() {
		return accessNoProxy, "", nil
	}
	setting := firstSet(getenv, "HTTP_PROXY", "http_proxy")
	if u.Scheme == "https" {
		setting = firstSet(getenv, "HTTPS_PROXY", "https_proxy")
	}
	if setting == "" {
		return accessDefaultProxy, "", nil
	}
	if bypassed(host, u.Port(), firstSet(getenv, "NO_PROXY", "no_proxy")) {
		return accessNoProxy, "", nil
	}
	if !strings.Contains(setting, "://") {
		setting = "http://" + setting
	}
	p, err := url.Parse(setting)
	if err != nil || p.Host == "" {
		return 0, "", fmt.Errorf("the proxy %q is not a URL", setting)
	}
	if p.Scheme != "http" {
		return 0, "", fmt.Errorf("the proxy %q: only http:// proxies work here", setting)
	}
	return accessNamedProxy, p.Host, nil
}

func firstSet(getenv func(string) string, names ...string) string {
	for _, name := range names {
		if v := getenv(name); v != "" {
			return v
		}
	}
	return ""
}

// bypassed reports whether NO_PROXY's list (hosts, domains, IP addresses, CIDR ranges, "*")
// names host.
func bypassed(host, port, noProxy string) bool {
	ip, ipErr := netip.ParseAddr(host)
	for _, entry := range strings.Split(strings.ToLower(noProxy), ",") {
		entry = strings.TrimSpace(entry)
		switch entry {
		case "":
			continue
		case "*":
			return true
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			if ipErr == nil && prefix.Contains(ip) {
				return true
			}
			continue
		}
		if h, p, found := strings.Cut(entry, ":"); found && !strings.Contains(p, ":") {
			if p != port {
				continue
			}
			entry = h
		}
		domain := strings.TrimPrefix(strings.TrimPrefix(entry, "*"), ".")
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}
