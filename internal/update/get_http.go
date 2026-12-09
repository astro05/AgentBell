// SPDX-License-Identifier: MIT

//go:build !windows

package update

import (
	"context"
	"net"
	"net/http"
)

// httpClient is Go's HTTP client with proxies from the environment and the timeouts of §2.3.
var httpClient = func() *http.Client {
	dialer := &net.Dialer{Timeout: connectWait}
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   connectWait,
		ResponseHeaderTimeout: connectWait,
	}}
}()

// defaultGet sends the request with Go's own HTTP client.
func defaultGet(ctx context.Context, target, agent string, follow bool) (*Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	c := httpClient
	if !follow {
		stay := *httpClient
		stay.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		c = &stay
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	return &Response{Status: resp.StatusCode, Location: resp.Header.Get("Location"), Body: resp.Body}, nil
}
