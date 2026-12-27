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
				if r.LatencyMS < 0 || r.Status == 0 && r.Error == "" {
					t.Errorf("malformed result: %+v", r)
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
