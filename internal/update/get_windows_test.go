// SPDX-License-Identifier: MIT

package update

import (
	"net/url"
	"testing"
)

func TestProxyFor(t *testing.T) {
	t.Run("the proxy variables are read as Go reads them", func(t *testing.T) {
		env := map[string]string{
			"HTTPS_PROXY": "http://proxy.example:3128",
			"http_proxy":  "plain.example:8080",
			"NO_PROXY":    "internal.example, .corp.example, 10.0.0.0/8, mirror.example:8443",
		}
		for _, c := range []struct {
			target string
			access uint32
			proxy  string
		}{
			{"https://github.com/x", accessNamedProxy, "proxy.example:3128"},
			{"http://github.com/x", accessNamedProxy, "plain.example:8080"},
			{"https://internal.example/x", accessNoProxy, ""},
			{"https://a.internal.example/x", accessNoProxy, ""},
			{"https://b.corp.example/x", accessNoProxy, ""},
			{"https://10.1.2.3/x", accessNoProxy, ""},
			{"https://mirror.example:8443/x", accessNoProxy, ""},
			{"https://mirror.example/x", accessNamedProxy, "proxy.example:3128"},
			{"http://127.0.0.1:9/x", accessNoProxy, ""},
			{"http://localhost/x", accessNoProxy, ""},
			{"http://[::1]:9/x", accessNoProxy, ""},
		} {
			u, _ := url.Parse(c.target)
			access, proxy, err := proxyFor(u, func(name string) string { return env[name] })
			if err != nil || access != c.access || proxy != c.proxy {
				t.Errorf("%s: %d %q %v; want %d %q", c.target, access, proxy, err, c.access, c.proxy)
			}
		}

		u, _ := url.Parse("https://github.com/x")
		if access, _, _ := proxyFor(u, func(string) string { return "" }); access != accessDefaultProxy {
			t.Errorf("no variables: access %d; want the machine's setting", access)
		}
		if _, _, err := proxyFor(u, func(name string) string { return map[string]string{"HTTPS_PROXY": "socks5://s:1080"}[name] }); err == nil {
			t.Error("a socks5 proxy: no error; want one, WinHTTP speaks only to http:// proxies")
		}
		if access, _, _ := proxyFor(u, func(name string) string {
			return map[string]string{"HTTPS_PROXY": "http://p:1", "no_proxy": "*"}[name]
		}); access != accessNoProxy {
			t.Errorf("NO_PROXY=*: access %d; want no proxy", access)
		}
	})
}
