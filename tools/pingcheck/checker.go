package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Result is the shared JSON contract between tools in the pipeline.
type Result struct {
	URL       string   `json:"url"`
	IP        string   `json:"ip"`
	Status    int      `json:"status"`
	LatencyMS int64    `json:"latency_ms"`
	Tech      []string `json:"tech"`
	Redirects int      `json:"redirects"`
	FinalURL  string   `json:"final_url"`
	OK        bool     `json:"ok"`
	Error     string   `json:"error"`
}

const (
	defaultScheme = "https://"
	maxBodyBytes  = 32 * 1024
	maxRedirects  = 10
)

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
		return Result{URL: strings.TrimSpace(target), Tech: []string{}, Error: err.Error()}
	}
	result := Result{URL: normalized, Tech: []string{}, IP: resolveIP(ctx, normalized), FinalURL: normalized}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normalized, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	redirects := 0
	finalURL := normalized
	requestClient := http.Client{}
	if client != nil {
		requestClient = *client
	}
	requestClient.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		redirects++
		finalURL = next.URL.String()
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		return nil
	}

	start := time.Now()
	resp, err := requestClient.Do(req)
	result.LatencyMS = time.Since(start).Milliseconds()
	result.Redirects = redirects
	result.FinalURL = finalURL
	if err != nil {
		result.Error = errorMessage(err)
		return result
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		result.FinalURL = resp.Request.URL.String()
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	_, _ = io.Copy(io.Discard, resp.Body) // drain remainder to allow connection reuse
	result.Tech = detectTech(resp.Header, body)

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

func resolveIP(ctx context.Context, target string) string {
	parsed, err := url.Parse(target)
	if err != nil {
		return ""
	}
	host := parsed.Hostname()
	if host == "" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return ""
	}
	return ips[0].IP.String()
}

func detectTech(headers http.Header, body []byte) []string {
	tech := make([]string, 0)
	seen := map[string]bool{}
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			tech = append(tech, name)
		}
	}

	headerValues := func(name string) []string {
		return headers.Values(name)
	}
	headerHas := func(name, needle string) bool {
		needle = strings.ToLower(needle)
		for _, v := range headerValues(name) {
			if strings.Contains(strings.ToLower(v), needle) {
				return true
			}
		}
		return false
	}
	headerPresent := func(name string) bool { return len(headerValues(name)) > 0 }

	// Server / platform signatures.
	if headerHas("Server", "cloudflare") {
		add("Cloudflare")
	}
	if headerPresent("CF-Ray") || headerPresent("CF-Cache-Status") {
		add("Cloudflare")
	}
	if headerPresent("X-Vercel-Id") || headerPresent("X-Vercel-Cache") {
		add("Vercel")
	}
	if headerHas("Server", "nginx") {
		add("nginx")
	}
	if headerHas("Server", "apache") {
		add("Apache")
	}
	if headerHas("Server", "openresty") {
		add("OpenResty")
	}
	if headerHas("Server", "caddy") {
		add("Caddy")
	}
	for _, v := range headerValues("X-Powered-By") {
		lv := strings.ToLower(v)
		switch {
		case strings.Contains(lv, "next.js"):
			add("Next.js")
		case strings.Contains(lv, "php"):
			add("PHP")
		case strings.Contains(lv, "express"):
			add("Express")
		case strings.Contains(lv, "asp.net"):
			add("ASP.NET")
		default:
			trimmed := strings.TrimSpace(v)
			if trimmed != "" {
				add(trimmed)
			}
		}
	}
	if headerPresent("X-AspNet-Version") || headerPresent("X-AspNetMvc-Version") {
		add("ASP.NET")
	}
	if headerHas("X-Generator", "drupal") {
		add("Drupal")
	}

	// Body signatures (lightweight).
	lowerBody := bytes.ToLower(body)
	bodyContains := func(s string) bool { return bytes.Contains(lowerBody, []byte(strings.ToLower(s))) }
	if bodyContains("__NEXT_DATA__") || bodyContains("/_next/") {
		add("Next.js")
	}
	if bodyContains("/wp-content/") || bodyContains("/wp-includes/") || bodyContains("wp-json") {
		add("WordPress")
	}
	if bodyContains("content=\"drupal") || bodyContains("drupal-settings-json") {
		add("Drupal")
	}

	return tech
}
