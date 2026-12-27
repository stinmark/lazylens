package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Result is the shared JSON contract between tools in the pipeline.
type Result struct {
	URL       string `json:"url"`
	Status    int    `json:"status"`
	LatencyMS int64  `json:"latency_ms"`
	OK        bool   `json:"ok"`
	Error     string `json:"error"`
}

const defaultScheme = "https://"

// NormalizeURL prepends https:// when the target has no explicit scheme and
// validates that the result is an HTTP(S) URL with a host.
func NormalizeURL(raw string) (string, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", errors.New("empty URL")
	}
	if !strings.Contains(target, "://") {
		if strings.HasPrefix(target, "//") {
			target = defaultScheme + strings.TrimPrefix(target, "//")
		} else {
			target = defaultScheme + target
		}
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return "", fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("unsupported scheme %q in %q", parsed.Scheme, raw)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("missing host in %q", raw)
	}
	return parsed.String(), nil
}

// Check performs a single GET request and never returns a transport error;
// failures are reported in Result.Error with OK set to false.
func Check(ctx context.Context, target string, client *http.Client) Result {
	normalized, err := NormalizeURL(target)
	if err != nil {
		return Result{URL: strings.TrimSpace(target), Error: err.Error()}
	}
	result := Result{URL: normalized}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normalized, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	start := time.Now()
	resp, err := client.Do(req)
	result.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		result.Error = errorMessage(err)
		return result
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	result.Status = resp.StatusCode
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		result.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return result
	}
	result.OK = true
	return result
}

func errorMessage(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return urlErr.Err.Error()
	}
	return err.Error()
}
