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
  {"url": "https://alpha.example", "ip": "93.184.216.34", "status": 200, "latency_ms": 42, "tech": ["nginx"], "redirects": 0, "final_url": "https://alpha.example", "ok": true, "error": ""},
  {"url": "https://beta.example", "ip": "93.184.216.35", "status": 200, "latency_ms": 500, "tech": [], "redirects": 1, "final_url": "https://www.beta.example", "ok": true, "error": ""}
]`

const mixedJSON = `[
  {"url": "https://healthy.example", "ip": "1.1.1.1", "status": 200, "latency_ms": 100, "tech": [], "redirects": 0, "final_url": "https://healthy.example", "ok": true, "error": ""},
  {"url": "https://slow.example", "ip": "2.2.2.2", "status": 200, "latency_ms": 820, "tech": ["Cloudflare", "Next.js"], "redirects": 2, "final_url": "https://www.slow.example", "ok": true, "error": ""},
  {"url": "https://failing.example", "ip": "3.3.3.3", "status": 503, "latency_ms": 50, "tech": ["nginx"], "redirects": 0, "final_url": "https://failing.example", "ok": false, "error": "HTTP 503"},
  {"url": "https://offline.example", "ip": "", "status": 0, "latency_ms": 12, "tech": [], "redirects": 0, "final_url": "", "ok": false, "error": "dial tcp: no such host"}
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
	if failures[0].IP != "2.2.2.2" || len(failures[0].Tech) != 2 || failures[0].Tech[0] != "Cloudflare" || failures[0].Tech[1] != "Next.js" {
		t.Errorf("expected ip/tech preserved on slow result: %+v", failures[0])
	}
	if failures[0].Redirects != 2 || failures[0].FinalURL != "https://www.slow.example" {
		t.Errorf("expected redirects/final_url preserved on slow result: %+v", failures[0])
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
