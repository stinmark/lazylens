package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultVersion = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pingcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)

	urlsFlag := fs.String("urls", os.Getenv("PINGCHECK_URLS"), "comma-separated target URLs")
	fileFlag := fs.String("file", "", "path to a newline-delimited file of target URLs")
	stdinFlag := fs.Bool("stdin", false, "read target URLs from stdin")
	timeout := fs.Duration("timeout", envDuration("PINGCHECK_TIMEOUT", 5*time.Second), "per-request timeout")
	concurrency := fs.Int("concurrency", envInt("PINGCHECK_CONCURRENCY", 5), "maximum concurrent requests")
	version := fs.Bool("version", false, "print version and exit")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "pingcheck: unexpected arguments: %v\n", fs.Args())
		return 1
	}
	if *version {
		fmt.Fprintln(stdout, defaultVersion)
		return 0
	}
	if *timeout <= 0 {
		fmt.Fprintln(stderr, "pingcheck: --timeout must be greater than 0")
		return 1
	}
	if *concurrency <= 0 {
		fmt.Fprintln(stderr, "pingcheck: --concurrency must be greater than 0")
		return 1
	}

	targets, err := collectTargets(*urlsFlag, *fileFlag, *stdinFlag, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "pingcheck: %v\n", err)
		return 1
	}
	if len(targets) == 0 {
		fmt.Fprintln(stderr, "pingcheck: no target URLs provided (use --urls, --file, or --stdin)")
		return 1
	}

	client := &http.Client{Timeout: *timeout}
	results := checkAll(context.Background(), targets, *concurrency, client)

	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(results); err != nil {
		fmt.Fprintf(stderr, "pingcheck: cannot write results: %v\n", err)
		return 1
	}
	return 0
}

func collectTargets(urlsFlag, fileFlag string, stdinFlag bool, stdin io.Reader) ([]string, error) {
	var targets []string
	if urlsFlag != "" {
		for _, part := range strings.Split(urlsFlag, ",") {
			targets = append(targets, cleanLines(part)...)
		}
	}
	if fileFlag != "" {
		data, err := os.ReadFile(fileFlag)
		if err != nil {
			return nil, fmt.Errorf("read --file: %w", err)
		}
		targets = append(targets, cleanLines(string(data))...)
	}
	if stdinFlag || (urlsFlag == "" && fileFlag == "" && stdinIsPiped(stdin)) {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read stdin: %w", err)
		}
		targets = append(targets, cleanLines(string(data))...)
	}
	return targets, nil
}

func cleanLines(input string) []string {
	var out []string
	for _, line := range strings.FieldsFunc(input, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func stdinIsPiped(stdin io.Reader) bool {
	f, ok := stdin.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice == 0
}

func checkAll(ctx context.Context, targets []string, concurrency int, client *http.Client) []Result {
	results := make([]Result, len(targets))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(index int, url string) {
			defer wg.Done()
			defer func() { <-sem }()
			results[index] = Check(ctx, url, client)
		}(i, target)
	}
	wg.Wait()
	return results
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if d, err := time.ParseDuration(value); err == nil {
			return d
		}
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if value, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return value
	}
	return fallback
}
