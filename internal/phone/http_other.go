// SPDX-License-Identifier: MIT

//go:build !windows

package phone

import (
	"bytes"
	"context"
	"io"
	"net/http"
)

// httpClient is Go's HTTP client with proxies from the environment. It follows no redirect: a
// Channel name goes to the server the user named and nowhere else. A request's time is its
// context's.
var httpClient = &http.Client{
	Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// do sends one request with Go's own HTTP client and returns the status of the answer.
func do(ctx context.Context, method, target string, body []byte, agent string) (int, error) {
	var content io.Reader
	if body != nil {
		content = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, content)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", agent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close() // the answer's body is not read (D4)
	return resp.StatusCode, nil
}
