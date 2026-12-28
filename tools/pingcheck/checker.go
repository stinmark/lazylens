package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"time"
)

// Result is the shared JSON contract between tools in the pipeline.
type Result struct {
	URL         string   `json:"url"`
	FinalURL    string   `json:"final_url"`
	IP          string   `json:"ip"`
	Status      int      `json:"status"`
	LatencyMS   int64    `json:"latency_ms"`
	Redirects   int      `json:"redirects"`
	TLSDaysLeft int      `json:"tls_days_left"`
	CDN         string   `json:"cdn"`
	CDNLocation string   `json:"cdn_location"`
	Tech        []string `json:"tech"`
	OK          bool     `json:"ok"`
	Error       string   `json:"error"`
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
		return Result{URL: strings.TrimSpace(target), TLSDaysLeft: -1, Tech: []string{}, Error: err.Error()}
	}
	result := Result{
		URL:         normalized,
		FinalURL:    normalized,
		IP:          resolveIP(ctx, normalized),
		TLSDaysLeft: -1,
		Tech:        []string{},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normalized, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	connectedIP := ""
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if info.Conn == nil || info.Conn.RemoteAddr() == nil {
				return
			}
			if host, _, err := net.SplitHostPort(info.Conn.RemoteAddr().String()); err == nil {
				connectedIP = host
			}
		},
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))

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
	if connectedIP != "" {
		result.IP = connectedIP
	}
	if err != nil {
		result.Error = errorMessage(err)
		return result
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		result.FinalURL = resp.Request.URL.String()
	}
	result.TLSDaysLeft = tlsDaysLeft(resp.TLS)

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	_, _ = io.Copy(io.Discard, resp.Body) // drain remainder to allow connection reuse
	result.CDN, result.CDNLocation = detectCDN(resp.Header)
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

func tlsDaysLeft(state *tls.ConnectionState) int {
	if state == nil || len(state.PeerCertificates) == 0 {
		return -1
	}
	return int(time.Until(state.PeerCertificates[0].NotAfter) / (24 * time.Hour))
}

func detectCDN(headers http.Header) (string, string) {
	if ray := strings.TrimSpace(headers.Get("CF-Ray")); ray != "" {
		location := ""
		if idx := strings.LastIndex(ray, "-"); idx >= 0 && idx < len(ray)-1 {
			location = strings.TrimSpace(ray[idx+1:])
		}
		return "Cloudflare", location
	}
	if headerPresent(headers, "X-Amz-Cf-Id") || headerPresent(headers, "X-Amz-Cf-Pop") {
		location := ""
		pop := strings.TrimSpace(headers.Get("X-Amz-Cf-Pop"))
		if len(pop) >= 3 {
			location = strings.ToUpper(pop[:3])
		}
		return "CloudFront", location
	}
	if servedBy := strings.TrimSpace(headers.Get("X-Served-By")); servedBy != "" {
		location := ""
		if idx := strings.LastIndex(servedBy, "-"); idx >= 0 {
			tail := strings.TrimSpace(servedBy[idx+1:])
			if len(tail) >= 3 {
				location = strings.ToUpper(tail[len(tail)-3:])
			}
		}
		return "Fastly", location
	}
	if vercelID := strings.TrimSpace(headers.Get("X-Vercel-Id")); vercelID != "" {
		location := vercelID
		if idx := strings.Index(vercelID, "::"); idx >= 0 {
			location = vercelID[:idx]
		}
		return "Vercel", strings.TrimSpace(location)
	}
	if headerPresent(headers, "X-Akamai-Transformed") || headerHas(headers, "Server", "AkamaiGHost") {
		return "Akamai", ""
	}
	return "", ""
}

func headerValues(headers http.Header, name string) []string {
	return headers.Values(name)
}

func headerHas(headers http.Header, name, needle string) bool {
	needle = strings.ToLower(needle)
	for _, v := range headerValues(headers, name) {
		if strings.Contains(strings.ToLower(v), needle) {
			return true
		}
	}
	return false
}

func headerPresent(headers http.Header, name string) bool {
	return len(headerValues(headers, name)) > 0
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

	// Server / platform signatures.
	if headerHas(headers, "Server", "nginx") {
		add("nginx")
	}
	if headerHas(headers, "Server", "apache") {
		add("Apache")
	}
	if headerHas(headers, "Server", "openresty") {
		add("OpenResty")
	}
	if headerHas(headers, "Server", "caddy") {
		add("Caddy")
	}
	for _, v := range headerValues(headers, "X-Powered-By") {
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
	if headerPresent(headers, "X-AspNet-Version") || headerPresent(headers, "X-AspNetMvc-Version") {
		add("ASP.NET")
	}
	if headerHas(headers, "X-Generator", "drupal") {
		add("Drupal")
	}

	// Body signatures (lightweight, first 32KB).
	lowerBody := bytes.ToLower(body)
	bodyContains := func(s string) bool { return bytes.Contains(lowerBody, []byte(strings.ToLower(s))) }
	if bodyContains("__next_data__") || bodyContains("/_next/") {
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
