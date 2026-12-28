package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const defaultVersion = "dev"

type noDataError struct {
	reason string
}

func (e *noDataError) Error() string { return e.reason }

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("flag", flag.ContinueOnError)
	fs.SetOutput(stderr)

	input := fs.String("input", os.Getenv("FLAG_INPUT"), "path to a peek JSON file (default: stdin)")
	maxMS := fs.Int64("max-ms", envInt64("FLAG_MAX_MS", 500), "maximum acceptable latency in milliseconds")
	expectedStatus := fs.Int("expected-status", envInt("FLAG_EXPECTED_STATUS", 200), "expected HTTP status code")
	maxRedirects := fs.Int("max-redirects", envInt("FLAG_MAX_REDIRECTS", -1), "maximum acceptable redirect hops (-1 disables)")
	minTLSDays := fs.Int("min-tls-days", envInt("FLAG_MIN_TLS_DAYS", -1), "minimum acceptable days until TLS expiry (-1 disables)")
	includeHealthy := fs.Bool("include-healthy", os.Getenv("FLAG_INCLUDE_HEALTHY") == "1", "pass healthy targets through to stdout")
	version := fs.Bool("version", false, "print version and exit")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "flag: unexpected arguments: %v\n", fs.Args())
		return 1
	}
	if *version {
		fmt.Fprintln(stdout, defaultVersion)
		return 0
	}
	if *maxMS < 0 {
		fmt.Fprintln(stderr, "flag: --max-ms must be 0 or greater")
		return 1
	}
	if *expectedStatus <= 0 {
		fmt.Fprintln(stderr, "flag: --expected-status must be greater than 0")
		return 1
	}
	if *maxRedirects < -1 {
		fmt.Fprintln(stderr, "flag: --max-redirects must be -1 or greater")
		return 1
	}
	if *minTLSDays < -1 {
		fmt.Fprintln(stderr, "flag: --min-tls-days must be -1 or greater")
		return 1
	}

	data, err := readInput(*input, stdin)
	var noData *noDataError
	if errors.As(err, &noData) {
		fmt.Fprintf(stderr, "flag: %s; nothing to check\n", noData.reason)
		return writeJSON(stdout, stderr, []Target{})
	}
	if err != nil {
		fmt.Fprintf(stderr, "flag: %v\n", err)
		return 1
	}
	if strings.TrimSpace(string(data)) == "" {
		reason := "no target data received on stdin"
		if *input != "" {
			reason = fmt.Sprintf("input file '%s' is empty", *input)
		}
		fmt.Fprintf(stderr, "flag: %s; nothing to check\n", reason)
		return writeJSON(stdout, stderr, []Target{})
	}

	targets, err := ParseInput(data)
	if err != nil {
		fmt.Fprintf(stderr, "flag: %v\n", err)
		return 1
	}

	thresholds := Thresholds{
		MaxMS:          *maxMS,
		ExpectedStatus: *expectedStatus,
		MaxRedirects:   intPtr(*maxRedirects),
		MinTLSDays:     intPtr(*minTLSDays),
	}
	failures := Filter(targets, thresholds)
	output := failures
	if *includeHealthy {
		output = Annotate(targets, thresholds)
	}
	if code := writeJSON(stdout, stderr, output); code != 0 {
		return code
	}
	if len(failures) > 0 {
		return 1
	}
	return 0
}

func writeJSON(stdout, stderr io.Writer, targets []Target) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(targets); err != nil {
		fmt.Fprintf(stderr, "flag: cannot write results: %v\n", err)
		return 1
	}
	return 0
}

func readInput(path string, stdin io.Reader) ([]byte, error) {
	if path != "" {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, &noDataError{reason: fmt.Sprintf("input file not found: '%s'", path)}
		}
		return data, err
	}
	if stdinIsTerminal(stdin) {
		return nil, &noDataError{reason: "no target data received on stdin"}
	}
	return io.ReadAll(stdin)
}

func stdinIsTerminal(stdin io.Reader) bool {
	f, ok := stdin.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func intPtr(value int) *int { return &value }

func envInt64(key string, fallback int64) int64 {
	if value, err := strconv.ParseInt(os.Getenv(key), 10, 64); err == nil {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if value, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return value
	}
	return fallback
}
