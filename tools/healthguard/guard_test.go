package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const healthyJSON = `[
  {"url": "https://alpha.example", "final_url": "https://alpha.example", "ip": "93.184.216.34", "status": 200, "latency_ms": 42, "redirects": 0, "tls_days_left": 90, "cdn": "Cloudflare", "cdn_location": "NBO", "tech": ["nginx"], "ok": true, "error": ""},
  {"url": "https://beta.example", "final_url": "https://www.beta.example", "ip": "93.184.216.35", "status": 200, "latency_ms": 500, "redirects": 1, "tls_days_left": 10, "cdn": "CloudFront", "cdn_location": "JNB", "tech": [], "ok": true, "error": ""}
]`

const mixedJSON = `[
  {"url": "https://healthy.example", "final_url": "https://healthy.example", "ip": "1.1.1.1", "status": 200, "latency_ms": 100, "redirects": 0, "tls_days_left": 200, "cdn": "", "cdn_location": "", "tech": [], "ok": true, "error": ""},
  {"url": "https://slow.example", "final_url": "https://www.slow.example", "ip": "2.2.2.2", "status": 200, "latency_ms": 820, "redirects": 2, "tls_days_left": 14, "cdn": "Cloudflare", "cdn_location": "NBO", "tech": ["Next.js"], "ok": true, "error": ""},
  {"url": "https://failing.example", "final_url": "https://failing.example", "ip": "3.3.3.3", "status": 503, "latency_ms": 50, "redirects": 0, "tls_days_left": 30, "cdn": "Akamai", "cdn_location": "", "tech": ["nginx"], "ok": false, "error": "HTTP 503"},
  {"url": "https://offline.example", "final_url": "", "ip": "", "status": 0, "latency_ms": 12, "redirects": 0, "tls_days_left": -1, "cdn": "", "cdn_location": "", "tech": [], "ok": false, "error": "dial tcp: no such host"}
]`

func TestFilterHealthy(t *testing.T) {
	targets, err := ParseInput([]byte(healthyJSON))
	if err != nil {
		t.Fatal(err)
	}
	failures := Filter(targets, Thresholds{MaxMS: 500, ExpectedStatus: 200})
	if len(failures) != 0 {
		t.Fatalf("expected no failures, got %+v", failures)
	}
}

func TestFilterSlow(t *testing.T) {
	targets, err := ParseInput([]byte(mixedJSON))
	if err != nil {
		t.Fatal(err)
	}
	failures := Filter(targets, Thresholds{MaxMS: 500, ExpectedStatus: 200})
	if len(failures) != 3 {
		t.Fatalf("expected 3 failures, got %d: %+v", len(failures), failures)
	}
	if failures[0].URL != "https://slow.example" || failures[0].OK || !strings.Contains(failures[0].Error, "latency 820ms exceeds 500ms") {
		t.Errorf("unexpected slow result: %+v", failures[0])
	}
	if failures[0].IP != "2.2.2.2" || strings.Join(failures[0].Tech, ",") != "Next.js" {
		t.Errorf("expected ip/tech preserved on slow result: %+v", failures[0])
	}
	if failures[0].Redirects != 2 || failures[0].FinalURL != "https://www.slow.example" {
		t.Errorf("expected redirects/final_url preserved on slow result: %+v", failures[0])
	}
	if failures[0].TLSDaysLeft != 14 || failures[0].CDN != "Cloudflare" || failures[0].CDNLocation != "NBO" {
		t.Errorf("expected tls/cdn preserved on slow result: %+v", failures[0])
	}
	if failures[1].URL != "https://failing.example" || !strings.Contains(failures[1].Error, "status 503 (expected 200)") {
		t.Errorf("unexpected failing result: %+v", failures[1])
	}
	if failures[1].IP != "3.3.3.3" || len(failures[1].Tech) != 1 || failures[1].Tech[0] != "nginx" {
		t.Errorf("expected ip/tech preserved on failing result: %+v", failures[1])
	}
	if failures[2].URL != "https://offline.example" || !strings.Contains(failures[2].Error, "dial tcp") {
		t.Errorf("unexpected offline result: %+v", failures[2])
	}
	if failures[2].IP != "" {
		t.Errorf("expected empty IP preserved on offline result: %+v", failures[2])
	}
}

func TestFilterCustomThresholds(t *testing.T) {
	targets, err := ParseInput([]byte(healthyJSON))
	if err != nil {
		t.Fatal(err)
	}
	failures := Filter(targets, Thresholds{MaxMS: 100, ExpectedStatus: 201})
	if len(failures) != 2 {
		t.Fatalf("expected 2 failures under strict thresholds, got %d", len(failures))
	}
	for _, f := range failures {
		if f.OK {
			t.Errorf("expected OK=false on failure %q", f.URL)
		}
	}
}

func TestFilterRedirectThreshold(t *testing.T) {
	targets, err := ParseInput([]byte(healthyJSON))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		maxRedirects int
		wantFailures int
	}{
		{-1, 0},
		{1, 0},
		{0, 1},
	} {
		failures := Filter(targets, Thresholds{
			MaxMS:          500,
			ExpectedStatus: 200,
			MaxRedirects:   intPtr(tc.maxRedirects),
		})
		if len(failures) != tc.wantFailures {
			t.Fatalf("MaxRedirects=%d: got %d failures, want %d: %+v", tc.maxRedirects, len(failures), tc.wantFailures, failures)
		}
		if tc.wantFailures == 1 {
			if failures[0].URL != "https://beta.example" || !strings.Contains(failures[0].Error, "redirects 1 exceeds 0") {
				t.Errorf("unexpected redirect failure: %+v", failures[0])
			}
			if failures[0].FinalURL != "https://www.beta.example" || failures[0].TLSDaysLeft != 10 || failures[0].CDN != "CloudFront" || failures[0].CDNLocation != "JNB" {
				t.Errorf("expected metadata preserved on redirect failure: %+v", failures[0])
			}
		}
	}
}

func TestFilterMinTLSDays(t *testing.T) {
	targets, err := ParseInput([]byte(healthyJSON))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		minTLSDays   int
		wantFailures int
	}{
		{-1, 0},
		{10, 0},
		{11, 1},
		{91, 2},
	} {
		failures := Filter(targets, Thresholds{
			MaxMS:          500,
			ExpectedStatus: 200,
			MinTLSDays:     intPtr(tc.minTLSDays),
		})
		if len(failures) != tc.wantFailures {
			t.Fatalf("MinTLSDays=%d: got %d failures, want %d: %+v", tc.minTLSDays, len(failures), tc.wantFailures, failures)
		}
		if tc.minTLSDays == 11 {
			if failures[0].URL != "https://beta.example" || !strings.Contains(failures[0].Error, "tls certificate expires in 10 days (minimum 11 days)") {
				t.Errorf("unexpected TLS failure: %+v", failures[0])
			}
		}
		for _, f := range failures {
			if !strings.Contains(f.Error, "tls certificate expires in") {
				t.Errorf("expected TLS expiry reason, got %+v", f)
			}
		}
	}

	// Plain HTTP / failed connections use tls_days_left = -1 and must not flag.
	plain := `[{"url": "http://plain.example", "final_url": "http://plain.example", "ip": "1.2.3.4", "status": 200, "latency_ms": 10, "redirects": 0, "tls_days_left": -1, "cdn": "", "cdn_location": "", "tech": [], "ok": true, "error": ""}]`
	plainTargets, err := ParseInput([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	if failures := Filter(plainTargets, Thresholds{MaxMS: 500, ExpectedStatus: 200, MinTLSDays: intPtr(30)}); len(failures) != 0 {
		t.Errorf("plain HTTP should not fail MinTLSDays, got %+v", failures)
	}
}

func TestRunPreservesFullContract(t *testing.T) {
	input := `[{"url": "https://expiring.example", "final_url": "https://www.expiring.example", "ip": "93.184.216.34", "status": 200, "latency_ms": 120, "redirects": 3, "tls_days_left": 5, "cdn": "Cloudflare", "cdn_location": "NBO", "tech": ["Next.js"], "ok": true, "error": ""}]`

	var stdout, stderr bytes.Buffer
	code := run([]string{"--max-redirects", "2", "--min-tls-days", "14"}, strings.NewReader(input), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (stderr: %q)", code, stderr.String())
	}
	var results []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	got := results[0]
	expectedKeys := []string{
		"url", "final_url", "ip", "status", "latency_ms", "redirects",
		"tls_days_left", "cdn", "cdn_location", "tech", "ok", "error",
	}
	if len(got) != len(expectedKeys) {
		t.Errorf("got %d JSON keys, want %d: %v", len(got), len(expectedKeys), got)
	}
	for _, key := range expectedKeys {
		if _, ok := got[key]; !ok {
			t.Errorf("missing JSON key %q", key)
		}
	}
	if got["final_url"] != "https://www.expiring.example" || got["ip"] != "93.184.216.34" ||
		got["redirects"] != float64(3) || got["tls_days_left"] != float64(5) ||
		got["cdn"] != "Cloudflare" || got["cdn_location"] != "NBO" ||
		got["status"] != float64(200) || got["latency_ms"] != float64(120) ||
		got["ok"] != false || got["error"] == "" {
		t.Errorf("metadata not preserved untouched: %+v", got)
	}
}

func TestRunRedirectAndTLSEnv(t *testing.T) {
	t.Setenv("HEALTHGUARD_MAX_REDIRECTS", "0")
	t.Setenv("HEALTHGUARD_MIN_TLS_DAYS", "30")

	var stdout, stderr bytes.Buffer
	code := run(nil, strings.NewReader(healthyJSON), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (stderr: %q)", code, stderr.String())
	}
	var results []Target
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d failures, want 1: %+v", len(results), results)
	}
	if results[0].URL != "https://beta.example" ||
		!strings.Contains(results[0].Error, "redirects 1 exceeds 0") ||
		!strings.Contains(results[0].Error, "tls certificate expires in 10 days (minimum 30 days)") {
		t.Errorf("unexpected reasons from env thresholds: %+v", results)
	}
}

func TestRunExitCodesAndOutput(t *testing.T) {
	cases := []struct {
		name      string
		args      []string
		input     string
		wantCode  int
		wantCount int
	}{
		{"healthy stdin", nil, healthyJSON, 0, 0},
		{"slow and failing stdin", nil, mixedJSON, 1, 3},
		{"relaxed latency", []string{"--max-ms", "1000"}, mixedJSON, 1, 2},
		{"custom expected status", []string{"--expected-status", "503", "--max-ms", "1000"}, mixedJSON, 1, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tc.args, strings.NewReader(tc.input), &stdout, &stderr)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr: %q)", code, tc.wantCode, stderr.String())
			}
			var results []Target
			if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
				t.Fatalf("invalid JSON output %q: %v", stdout.String(), err)
			}
			if results == nil {
				t.Fatal("expected JSON array, got null")
			}
			if len(results) != tc.wantCount {
				t.Errorf("got %d results, want %d: %+v", len(results), tc.wantCount, results)
			}
		})
	}
}

func TestRunFileInputAndEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.json")
	if err := os.WriteFile(path, []byte(healthyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEALTHGUARD_INPUT", path)
	t.Setenv("HEALTHGUARD_MAX_MS", "1000")

	var stdout, stderr bytes.Buffer
	if code := run(nil, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "[]" {
		t.Errorf("output = %q, want []", stdout.String())
	}
}

func TestRunIncludeHealthy(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--include-healthy"}, strings.NewReader(healthyJSON), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("healthy-only exit code = %d, want 0 (stderr: %q)", code, stderr.String())
	}
	var results []Target
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || !results[0].OK || results[0].Redirects != 0 {
		t.Errorf("expected full healthy targets preserved, got %+v", results)
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"--include-healthy"}, strings.NewReader(mixedJSON), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("mixed exit code = %d, want 1", code)
	}
	results = nil
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Errorf("expected all 4 targets with --include-healthy, got %d", len(results))
	}
}

func TestRunIncludeHealthyAnnotatesFailures(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--include-healthy", "--max-redirects", "0", "--min-tls-days", "14"},
		strings.NewReader(healthyJSON), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (stderr: %q)", code, stderr.String())
	}
	var results []Target
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].URL != "https://alpha.example" || !results[0].OK || results[0].CDNLocation != "NBO" {
		t.Errorf("expected healthy first target intact, got %+v", results[0])
	}
	beta := results[1]
	if beta.OK || !strings.Contains(beta.Error, "redirects 1 exceeds 0") ||
		!strings.Contains(beta.Error, "tls certificate expires in 10 days") {
		t.Errorf("expected annotated failure on beta, got %+v", beta)
	}
	if beta.FinalURL != "https://www.beta.example" || beta.IP != "93.184.216.35" ||
		beta.TLSDaysLeft != 10 || beta.CDN != "CloudFront" || beta.CDNLocation != "JNB" {
		t.Errorf("expected metadata untouched on beta, got %+v", beta)
	}
}

func TestRunNoData(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(nil, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("empty stdin exit code = %d, want 0", code)
	}
	if strings.TrimSpace(stdout.String()) != "[]" {
		t.Errorf("output = %q, want []", stdout.String())
	}
	if !strings.Contains(stderr.String(), "no target data received on stdin; nothing to check") {
		t.Errorf("unexpected stderr: %q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	missing := filepath.Join(t.TempDir(), "does-not-exist.json")
	code = run([]string{"--input", missing}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("missing file exit code = %d, want 0", code)
	}
	if strings.TrimSpace(stdout.String()) != "[]" {
		t.Errorf("output = %q, want []", stdout.String())
	}
	if !strings.Contains(stderr.String(), "input file not found") || !strings.Contains(stderr.String(), "nothing to check") {
		t.Errorf("unexpected stderr: %q", stderr.String())
	}
}

func TestRunVersionAndInvalidInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--version"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("version exit code = %d", code)
	}
	if strings.TrimSpace(stdout.String()) != "dev" {
		t.Errorf("version output = %q, want dev", stdout.String())
	}

	cases := []struct {
		args  []string
		input string
	}{
		{nil, "not json"},
		{nil, `{"url": "https://example.com"}`},
		{[]string{"--max-ms", "-1"}, healthyJSON},
		{[]string{"--expected-status", "0"}, healthyJSON},
		{[]string{"--max-redirects", "-2"}, healthyJSON},
		{[]string{"--min-tls-days", "-2"}, healthyJSON},
		{[]string{"--unknown-flag"}, healthyJSON},
	}
	for _, tc := range cases {
		stdout.Reset()
		stderr.Reset()
		if code := run(tc.args, strings.NewReader(tc.input), &stdout, &stderr); code != 1 {
			t.Errorf("run(%v, %q) exit code = %d, want 1", tc.args, tc.input, code)
		}
		if stderr.Len() == 0 {
			t.Errorf("run(%v) expected stderr message", tc.args)
		}
	}
}
