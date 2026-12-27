package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Target is the shared JSON contract between tools in the pipeline.
type Target struct {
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

// Thresholds defines the health criteria applied to each target.
type Thresholds struct {
	MaxMS          int64
	ExpectedStatus int
}

// ParseInput decodes a pingcheck JSON array from raw bytes.
func ParseInput(data []byte) ([]Target, error) {
	if strings.TrimSpace(string(data)) == "" {
		return nil, fmt.Errorf("empty input: expected a JSON array of target results")
	}
	var targets []Target
	if err := json.Unmarshal(data, &targets); err != nil {
		return nil, fmt.Errorf("invalid JSON input: %w", err)
	}
	if targets == nil {
		return nil, fmt.Errorf("expected a JSON array of target results")
	}
	return targets, nil
}

// Filter returns only the targets that failed or exceeded the thresholds.
func Filter(targets []Target, thresholds Thresholds) []Target {
	failures := make([]Target, 0)
	for _, target := range targets {
		var reasons []string
		if msg := strings.TrimSpace(target.Error); msg != "" {
			reasons = append(reasons, msg)
		}
		if !target.OK {
			reasons = append(reasons, "check reported unhealthy")
		}
		if target.Status != thresholds.ExpectedStatus {
			reasons = append(reasons, fmt.Sprintf("status %d (expected %d)", target.Status, thresholds.ExpectedStatus))
		}
		if target.LatencyMS > thresholds.MaxMS {
			reasons = append(reasons, fmt.Sprintf("latency %dms exceeds %dms", target.LatencyMS, thresholds.MaxMS))
		}
		if len(reasons) == 0 {
			continue
		}
		target.OK = false
		target.Error = strings.Join(reasons, "; ")
		failures = append(failures, target)
	}
	return failures
}
