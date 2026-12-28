package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalizeURL(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"example.com", "https://example.com"},
		{"  example.com/health?a=1  ", "https://example.com/health?a=1"},
		{"//example.com/status", "https://example.com/status"},
		{"http://example.com:8080/ping", "http://example.com:8080/ping"},
		{"https://example.com", "https://example.com"},
	}
	for _, tc := range cases {
		got, err := NormalizeURL(tc.input)
		if err != nil {
			t.Fatalf("NormalizeURL(%q) unexpected error: %v", tc.input, err)
		}
		if got != tc.want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}

	for _, bad := range []string{"", "   ", "ftp://example.com", "https://"} {
		if _, err := NormalizeURL(bad); err == nil {
			t.Errorf("NormalizeURL(%q) expected error, got nil", bad)
		}
	}
}

func TestCheckSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %s", r.Method)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	result := Check(context.Background(), server.URL, server.Client())
	if !result.OK {
		t.Fatalf("expected OK, got error %q", result.Error)
	}
	if result.Status != http.StatusOK {
		t.Errorf("status = %d, want 200", result.Status)
	}
	if result.LatencyMS < 0 {
		t.Errorf("negative latency %d", result.LatencyMS)
	}
	if result.Error != "" {
		t.Errorf("expected empty error, got %q", result.Error)
	}
	if result.IP == "" {
		t.Error("expected resolved IP for local server")
	}
	if result.FinalURL != server.URL || result.Redirects != 0 {
		t.Errorf("final_url=%q redirects=%d, want %q/0", result.FinalURL, result.Redirects, server.URL)
	}
	if result.TLSDaysLeft != -1 {
		t.Errorf("tls_days_left = %d, want -1 for plain HTTP", result.TLSDaysLeft)
	}
	if result.CDN != "" || result.CDNLocation != "" {
		t.Errorf("unexpected CDN %q/%q", result.CDN, result.CDNLocation)
	}
	if result.Tech == nil {
		t.Error("expected non-nil tech slice")
	}
	if len(result.Tech) != 0 {
		t.Errorf("expected empty tech slice, got %v", result.Tech)
	}
}

func TestCheckHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	result := Check(context.Background(), server.URL, server.Client())
	if result.OK {
		t.Error("expected OK=false for 503 response")
	}
	if result.Status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", result.Status)
	}
	if result.Error != "HTTP 503" {
		t.Errorf("error = %q, want %q", result.Error, "HTTP 503")
	}
	if result.IP == "" {
		t.Error("expected resolved IP on HTTP error response")
	}
	if result.TLSDaysLeft != -1 {
		t.Errorf("tls_days_left = %d, want -1 on HTTP error response", result.TLSDaysLeft)
	}
	if result.Tech == nil || len(result.Tech) != 0 {
		t.Errorf("expected empty tech slice on plain 503, got %v", result.Tech)
	}
}

func TestCheckTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := &http.Client{Timeout: 30 * time.Millisecond}
	result := Check(context.Background(), server.URL, client)
	if result.OK {
		t.Error("expected OK=false on timeout")
	}
	if result.Error == "" {
		t.Error("expected an error message on timeout")
	}
	if result.TLSDaysLeft != -1 {
		t.Errorf("tls_days_left = %d, want -1 on timeout", result.TLSDaysLeft)
	}
	if result.Tech == nil {
		t.Error("expected non-nil tech slice on timeout")
	}
}

func TestCheckConnectionFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := server.URL
	server.Close()

	result := Check(context.Background(), deadURL, &http.Client{Timeout: time.Second})
	if result.OK {
		t.Error("expected OK=false on connection failure")
	}
	if result.Error == "" {
		t.Error("expected an error message on connection failure")
	}
	if result.TLSDaysLeft != -1 {
		t.Errorf("tls_days_left = %d, want -1 on connection failure", result.TLSDaysLeft)
	}
	if result.Tech == nil {
		t.Error("expected non-nil tech slice on connection failure")
	}
}

func TestCheckJSONContract(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", "/final")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("CF-Ray", "8f1a2b3c4d5e-NBO")
		w.Header().Set("Server", "nginx")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	result := Check(context.Background(), server.URL+"/redirect", server.Client())
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{
		"url", "final_url", "ip", "status", "latency_ms", "redirects",
		"tls_days_left", "cdn", "cdn_location", "tech", "ok", "error",
	}
	if len(got) != len(wantKeys) {
		t.Errorf("got %d JSON keys, want %d: %v", len(got), len(wantKeys), got)
	}
	for _, key := range wantKeys {
		if _, ok := got[key]; !ok {
			t.Errorf("missing JSON key %q", key)
		}
	}
	if got["url"] != server.URL+"/redirect" || got["final_url"] != server.URL+"/final" {
		t.Errorf("unexpected url/final_url: %v", got)
	}
	if got["redirects"] != float64(1) || got["tls_days_left"] == float64(-1) {
		t.Errorf("unexpected redirects/tls_days_left: %v", got)
	}
	if got["cdn"] != "Cloudflare" || got["cdn_location"] != "NBO" {
		t.Errorf("unexpected cdn/cdn_location: %v", got)
	}
	if tech, ok := got["tech"].([]any); !ok || len(tech) != 1 || tech[0] != "nginx" {
		t.Errorf("expected tech [nginx], got %v", got["tech"])
	}
	if got["ip"] == "" || got["ok"] != true || got["error"] != "" {
		t.Errorf("unexpected ip/ok/error: %v", got)
	}
}

func TestDetectTech(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "cloudflare")
		w.Header().Set("CF-Ray", "abc123-LAX")
		w.Header().Set("X-Powered-By", "Next.js")
		w.Header().Set("X-Vercel-Id", "iad1::xyz")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html><script id=\"__NEXT_DATA__\" type=\"application/json\">{}</script></html>"))
	}))
	defer server.Close()

	result := Check(context.Background(), server.URL, server.Client())
	if !result.OK {
		t.Fatalf("unexpected error: %q", result.Error)
	}
	want := []string{"Next.js"}
	if strings.Join(result.Tech, ",") != strings.Join(want, ",") {
		t.Errorf("tech = %v, want %v", result.Tech, want)
	}
	if result.CDN != "Cloudflare" || result.CDNLocation != "LAX" {
		t.Errorf("cdn=%q location=%q, want Cloudflare/LAX", result.CDN, result.CDNLocation)
	}
	if result.IP == "" {
		t.Error("expected resolved IP")
	}
}

func TestDetectCDN(t *testing.T) {
	cases := []struct {
		name         string
		headers      http.Header
		wantCDN      string
		wantLocation string
	}{
		{"cloudflare", http.Header{"Cf-Ray": []string{"8f1a2b3c4d5e-NBO"}}, "Cloudflare", "NBO"},
		{"cloudfront pop", http.Header{"X-Amz-Cf-Id": []string{"abc"}, "X-Amz-Cf-Pop": []string{"NBO50-P1"}}, "CloudFront", "NBO"},
		{"cloudfront id only", http.Header{"X-Amz-Cf-Id": []string{"abc"}}, "CloudFront", ""},
		{"fastly", http.Header{"X-Served-By": []string{"cache-jnb1234-JNB"}}, "Fastly", "JNB"},
		{"vercel", http.Header{"X-Vercel-Id": []string{"cpt1::iad1::abc"}}, "Vercel", "cpt1"},
		{"akamai header", http.Header{"X-Akamai-Transformed": []string{"1"}}, "Akamai", ""},
		{"akamai server", http.Header{"Server": []string{"AkamaiGHost"}}, "Akamai", ""},
		{"none", http.Header{"Server": []string{"nginx"}}, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cdn, location := detectCDN(tc.headers)
			if cdn != tc.wantCDN || location != tc.wantLocation {
				t.Errorf("detectCDN() = (%q, %q), want (%q, %q)", cdn, location, tc.wantCDN, tc.wantLocation)
			}
		})
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("CF-Ray", "abc123-NBO")
		w.Header().Set("Server", "nginx")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	result := Check(context.Background(), server.URL, server.Client())
	if result.CDN != "Cloudflare" || result.CDNLocation != "NBO" {
		t.Errorf("result cdn=%q location=%q, want Cloudflare/NBO", result.CDN, result.CDNLocation)
	}
	if strings.Join(result.Tech, ",") != "nginx" {
		t.Errorf("tech = %v, want [nginx]", result.Tech)
	}
}

func TestCheckTLSDaysLeft(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("CF-Ray", "abc123-LAX")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	result := Check(context.Background(), server.URL, server.Client())
	if !result.OK {
		t.Fatalf("expected OK on TLS server, got error %q", result.Error)
	}
	if result.TLSDaysLeft < 0 {
		t.Errorf("tls_days_left = %d, want >= 0 for valid TLS cert", result.TLSDaysLeft)
	}
	if result.IP == "" || result.FinalURL != server.URL {
		t.Errorf("missing IP or final_url: %+v", result)
	}
}

func TestDetectTechWordPressBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "nginx")
		w.Header().Set("X-Powered-By", "PHP/8.2")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<link rel='stylesheet' href='/wp-content/themes/x/style.css'>"))
	}))
	defer server.Close()

	result := Check(context.Background(), server.URL, server.Client())
	want := []string{"nginx", "PHP", "WordPress"}
	if strings.Join(result.Tech, ",") != strings.Join(want, ",") {
		t.Errorf("tech = %v, want %v", result.Tech, want)
	}
}

func TestCheckRedirects(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			w.Header().Set("Location", server.URL+"/mid")
			w.WriteHeader(http.StatusFound)
		case "/mid":
			w.Header().Set("Location", server.URL+"/end")
			w.WriteHeader(http.StatusMovedPermanently)
		case "/end":
			w.Header().Set("Server", "nginx")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	result := Check(context.Background(), server.URL+"/start", server.Client())
	if !result.OK {
		t.Fatalf("expected OK after redirects, got error %q", result.Error)
	}
	if result.Redirects != 2 {
		t.Errorf("redirects = %d, want 2", result.Redirects)
	}
	if result.FinalURL != server.URL+"/end" {
		t.Errorf("final_url = %q, want %q", result.FinalURL, server.URL+"/end")
	}
	if result.Status != http.StatusOK {
		t.Errorf("status = %d, want 200", result.Status)
	}
	if result.IP == "" {
		t.Error("expected resolved IP")
	}
	if strings.Join(result.Tech, ",") != "nginx" {
		t.Errorf("tech = %v, want [nginx]", result.Tech)
	}
}

func TestCheckRedirectLoopDoesNotCrash(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", server.URL+"/loop")
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()

	result := Check(context.Background(), server.URL+"/loop", server.Client())
	if result.OK {
		t.Error("expected OK=false on redirect loop")
	}
	if result.Error == "" {
		t.Error("expected an error message on redirect loop")
	}
	if result.Redirects != maxRedirects {
		t.Errorf("redirects = %d, want %d", result.Redirects, maxRedirects)
	}
	if result.FinalURL != server.URL+"/loop" {
		t.Errorf("final_url = %q, want %q", result.FinalURL, server.URL+"/loop")
	}
	if result.TLSDaysLeft != -1 {
		t.Errorf("tls_days_left = %d, want -1 on failed connection", result.TLSDaysLeft)
	}
}

func TestResolveIPInvalidHost(t *testing.T) {
	ip := resolveIP(context.Background(), "https://invalid.invalid/")
	if ip != "" {
		t.Errorf("expected empty IP for invalid host, got %q", ip)
	}
}

func TestCheckAllPreservesOrder(t *testing.T) {
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer second.Close()

	results := checkAll(context.Background(), []string{first.URL, second.URL}, 2, &http.Client{Timeout: time.Second})
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].URL != first.URL || !results[0].OK {
		t.Errorf("unexpected first result: %+v", results[0])
	}
	if results[1].URL != second.URL || results[1].OK || results[1].Status != http.StatusNotFound {
		t.Errorf("unexpected second result: %+v", results[1])
	}
	for i, r := range results {
		if r.Tech == nil {
			t.Errorf("result %d: tech should be non-nil empty slice", i)
		}
	}
}

func TestRunCLISources(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	file := filepath.Join(t.TempDir(), "urls.txt")
	content := "# comment\n" + server.URL + "/from-file\n\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		args  []string
		stdin string
		setup func(*testing.T)
	}{
		{"urls flag", []string{"--urls", server.URL + "/one," + server.URL + "/missing"}, "", nil},
		{"file flag", []string{"--file", file}, "", nil},
		{"stdin flag", []string{"--stdin"}, server.URL + "/from-stdin\n", nil},
		{"env urls", nil, "", func(t *testing.T) {
			t.Setenv("PINGCHECK_URLS", server.URL+"/from-env")
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.setup != nil {
				tc.setup(t)
			}
			var stdout, stderr bytes.Buffer
			code := run(tc.args, strings.NewReader(tc.stdin), &stdout, &stderr)
			if code != 0 {
				t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
			}
			var results []Result
			if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
				t.Fatalf("invalid JSON output %q: %v", stdout.String(), err)
			}
			if len(results) == 0 {
				t.Fatal("expected at least one result")
			}
			for _, r := range results {
				if r.LatencyMS < 0 || (r.Status == 0 && r.Error == "") {
					t.Errorf("malformed result: %+v", r)
				}
				if r.Tech == nil {
					t.Errorf("tech should be non-nil (empty slice), got nil for %s", r.URL)
				}
				if r.Redirects < 0 || r.FinalURL == "" {
					t.Errorf("missing redirect metadata: %+v", r)
				}
				if r.TLSDaysLeft != -1 || r.CDN != "" || r.CDNLocation != "" {
					t.Errorf("unexpected tls/cdn metadata on plain HTTP: %+v", r)
				}
				// IP should be populated for local httptest targets.
				if strings.Contains(r.URL, "127.0.0.1") || strings.Contains(r.URL, "localhost") {
					if r.IP == "" {
						t.Errorf("expected IP for local target %s", r.URL)
					}
				}
			}
		})
	}
}

func TestRunVersionAndUsageErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--version"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("version exit code = %d", code)
	}
	if strings.TrimSpace(stdout.String()) != "dev" {
		t.Errorf("version output = %q, want %q", stdout.String(), "dev")
	}

	cases := [][]string{
		{},
		{"--timeout=0", "--urls", "example.com"},
		{"--concurrency=0", "--urls", "example.com"},
		{"--unknown-flag"},
		{"--file", filepath.Join(t.TempDir(), "does-not-exist")},
	}
	for _, args := range cases {
		stdout.Reset()
		stderr.Reset()
		if code := run(args, strings.NewReader(""), &stdout, &stderr); code != 1 {
			t.Errorf("run(%v) exit code = %d, want 1", args, code)
		}
		if stderr.Len() == 0 {
			t.Errorf("run(%v) expected stderr message", args)
		}
	}
}
