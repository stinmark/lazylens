package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
)

const defaultVersion = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("healthguard", flag.ContinueOnError)
	fs.SetOutput(stderr)

	input := fs.String("input", os.Getenv("HEALTHGUARD_INPUT"), "path to a pingcheck JSON file (default: stdin)")
	maxMS := fs.Int64("max-ms", envInt64("HEALTHGUARD_MAX_MS", 500), "maximum acceptable latency in milliseconds")
	expectedStatus := fs.Int("expected-status", envInt("HEALTHGUARD_EXPECTED_STATUS", 200), "expected HTTP status code")
	version := fs.Bool("version", false, "print version and exit")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "healthguard: unexpected arguments: %v\n", fs.Args())
		return 1
	}
	if *version {
		fmt.Fprintln(stdout, defaultVersion)
		return 0
	}
	if *maxMS < 0 {
		fmt.Fprintln(stderr, "healthguard: --max-ms must be 0 or greater")
		return 1
	}
	if *expectedStatus <= 0 {
		fmt.Fprintln(stderr, "healthguard: --expected-status must be greater than 0")
		return 1
	}

	data, err := readInput(*input, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "healthguard: %v\n", err)
		return 1
	}
	targets, err := ParseInput(data)
	if err != nil {
		fmt.Fprintf(stderr, "healthguard: %v\n", err)
		return 1
	}

	failures := Filter(targets, Thresholds{MaxMS: *maxMS, ExpectedStatus: *expectedStatus})
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(failures); err != nil {
		fmt.Fprintf(stderr, "healthguard: cannot write results: %v\n", err)
		return 1
	}
	if len(failures) > 0 {
		return 1
	}
	return 0
}

func readInput(path string, stdin io.Reader) ([]byte, error) {
	if path != "" {
		return os.ReadFile(path)
	}
	return io.ReadAll(stdin)
}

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
