// SPDX-License-Identifier: MIT

package phone

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// On Windows a Phone alert goes through WinHTTP, the system's own client, as update's downloads
// do: certificates are checked against the Windows store, the system's proxy setting applies,
// and no TLS code is linked into agentbell.exe, which keeps it under the 10 MiB budget
// (SPEC-001 INV-08).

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
	procCloseHandle     = winhttp.NewProc("WinHttpCloseHandle")
)

const (
	accessDefaultProxy    = 0 // the machine's WinHTTP proxy setting, usually none
	accessAutomaticProxy  = 4 // the user's proxy setting, as browsers use it (Windows 8.1 and later)
	flagSecure            = 0x00800000
	optionSecureProtocols = 84
	optionRedirectPolicy  = 88
	redirectPolicyNever   = 0
	protocolTLS12         = 0x00000800
	protocolTLS13         = 0x00002000
	queryStatusCode       = 19
	queryFlagNumber       = 0x20000000
	errTimeout            = 12002
)

// winhttpError is a WinHTTP error code.
type winhttpError uint32

func (e winhttpError) Error() string {
	switch e {
	case errTimeout:
		return "no answer in time"
	case 12007:
		return "the server name can't be resolved"
	case 12029:
		return "can't connect to the server"
	case 12030:
		return "the connection was broken"
	case 12175:
		return "the server's certificate or TLS handshake was refused"
	}
	return "WinHTTP error " + strconv.Itoa(int(e))
}

// Timeout tells a caller that the server didn't answer in time.
func (e winhttpError) Timeout() bool { return e == errTimeout }

// call calls p and gives its failure as a winhttpError. The directive keeps what the arguments
// point to alive, and where it is, for the length of the call, as LazyProc.Call's own does.
//
//go:uintptrescapes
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

// handles are one request's WinHTTP handles, closed once: when the request is over, or by the
// context, which also stops a call that is waiting.
type handles struct {
	once sync.Once
	mu   sync.Mutex
	list []uintptr
}

func (h *handles) add(handle uintptr) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.list = append(h.list, handle)
}

func (h *handles) close() {
	h.once.Do(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i := len(h.list) - 1; i >= 0; i-- {
			_, _, _ = procCloseHandle.Call(h.list[i])
		}
	})
}

// do sends one request through WinHTTP and returns the status of the answer. It follows no
// redirect.
func do(ctx context.Context, method, target string, body []byte, agent string) (int, error) {
	u, err := url.Parse(target)
	if err != nil {
		return 0, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return 0, fmt.Errorf("can't send to a %q address", u.Scheme)
	}
	h := &handles{}
	defer h.close()
	stop := context.AfterFunc(ctx, h.close) // the context's end closes the handles, which ends a waiting call
	defer stop()
	fail := func(err error) (int, error) {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, err
	}

	agentW, err := windows.UTF16PtrFromString(agent)
	if err != nil {
		return fail(err)
	}
	session, err := call(procOpen, uintptr(unsafe.Pointer(agentW)), accessAutomaticProxy, 0, 0, 0)
	if err != nil { // a Windows without the automatic setting
		session, err = call(procOpen, uintptr(unsafe.Pointer(agentW)), accessDefaultProxy, 0, 0, 0)
	}
	if err != nil {
		return fail(err)
	}
	h.add(session)
	wait := uintptr(sendWait.Milliseconds())
	if _, err := call(procSetTimeouts, session, wait, wait, wait, wait); err != nil {
		return fail(err)
	}
	if setOption(session, optionSecureProtocols, protocolTLS12|protocolTLS13) != nil { // Windows 10 before 1903 has no TLS 1.3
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
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]" // WinHTTP takes an IPv6 address in its brackets
	}
	hostW, err := windows.UTF16PtrFromString(host)
	if err != nil {
		return fail(err)
	}
	connect, err := call(procConnect, session, uintptr(unsafe.Pointer(hostW)), uintptr(n), 0)
	if err != nil {
		return fail(err)
	}
	h.add(connect)

	flags := uintptr(0)
	if u.Scheme == "https" {
		flags = flagSecure
	}
	verbW, err := windows.UTF16PtrFromString(method)
	if err != nil {
		return fail(err)
	}
	pathW, err := windows.UTF16PtrFromString(u.RequestURI())
	if err != nil {
		return fail(err)
	}
	request, err := call(procOpenRequest, connect, uintptr(unsafe.Pointer(verbW)), uintptr(unsafe.Pointer(pathW)), 0, 0, 0, flags)
	if err != nil {
		return fail(err)
	}
	h.add(request)
	if err := setOption(request, optionRedirectPolicy, redirectPolicyNever); err != nil {
		return fail(err)
	}

	// The pointers are made in the call itself, and what they point to is kept until the answer
	// is in: WinHTTP reads the body while the request is sent.
	var headers *uint16
	var content *byte
	var headersW []uint16
	var headersLength uintptr
	if body != nil {
		if headersW, err = windows.UTF16FromString("Content-Type: application/json"); err != nil {
			return fail(err)
		}
		headers, headersLength = &headersW[0], uintptr(len(headersW)-1)
		if len(body) > 0 {
			content = &body[0]
		}
	}
	_, err = call(procSendRequest, request, uintptr(unsafe.Pointer(headers)), headersLength,
		uintptr(unsafe.Pointer(content)), uintptr(len(body)), uintptr(len(body)), 0)
	if err == nil {
		_, err = call(procReceiveResponse, request, 0)
	}
	runtime.KeepAlive(headersW)
	runtime.KeepAlive(body)
	if err != nil {
		return fail(err)
	}
	var code, size uint32 = 0, 4
	if _, err := call(procQueryHeaders, request, queryStatusCode|queryFlagNumber, 0, uintptr(unsafe.Pointer(&code)), uintptr(unsafe.Pointer(&size)), 0); err != nil {
		return fail(err)
	}
	return int(code), nil
}

func setOption(h uintptr, option, value uint32) error {
	_, err := call(procSetOption, h, uintptr(option), uintptr(unsafe.Pointer(&value)), 4)
	return err
}
