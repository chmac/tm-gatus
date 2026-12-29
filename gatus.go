package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// report pushes one check result to a Gatus external endpoint. Errors never
// contain the token, which only travels in the Authorization header.
func report(ctx context.Context, client *http.Client, cfg *config, endpoint string, r result) error {
	q := url.Values{"success": {strconv.FormatBool(r.OK)}}
	if !r.OK {
		q.Set("error", r.Err)
	}
	u := strings.TrimRight(cfg.Gatus.URL, "/") + "/api/v1/endpoints/" + url.PathEscape(endpoint) + "/external?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return fmt.Errorf("report %s: %w", endpoint, err)
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Gatus.Token)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("report %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("report %s: Gatus returned %s: %s", endpoint, resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}
