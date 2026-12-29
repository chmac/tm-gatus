package main

import (
	"context"
	"errors"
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

// registerEndpoints sends one success to each endpoint so they exist in Gatus
// and their heartbeat starts. Both are attempted even if one fails.
func registerEndpoints(ctx context.Context, client *http.Client, cfg *config, stdout io.Writer) error {
	var errs []error
	for _, ep := range []string{cfg.Disk.Endpoint, cfg.Backup.Endpoint} {
		if err := report(ctx, client, cfg, ep, result{OK: true}); err != nil {
			errs = append(errs, err)
			continue
		}
		fmt.Fprintf(stdout, "Sent initial success to %s\n", ep)
	}
	return errors.Join(errs...)
}
