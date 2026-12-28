package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Target is the shared JSON contract between tools in the pipeline.
type Target struct {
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

// Thresholds defines the health criteria applied to each target.
// Nil MaxRedirects or MinTLSDays (or a negative pointed-to value) disables that check.
type Thresholds struct {
	MaxMS          int64
	ExpectedStatus int
	MaxRedirects   *int
	MinTLSDays     *int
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
		evaluated, reasons := evaluate(target, thresholds)
		if len(reasons) == 0 {
			continue
		}
		failures = append(failures, evaluated)
	}
	return failures
}

// Annotate returns every target with threshold failures reflected in OK/Error,
// leaving all metadata fields untouched.
func Annotate(targets []Target, thresholds Thresholds) []Target {
	annotated := make([]Target, 0, len(targets))
	for _, target := range targets {
		evaluated, _ := evaluate(target, thresholds)
		annotated = append(annotated, evaluated)
	}
	return annotated
}

func evaluate(target Target, thresholds Thresholds) (Target, []string) {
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
	if thresholds.MaxRedirects != nil && *thresholds.MaxRedirects >= 0 && target.Redirects > *thresholds.MaxRedirects {
		reasons = append(reasons, fmt.Sprintf("redirects %d exceeds %d", target.Redirects, *thresholds.MaxRedirects))
	}
	if thresholds.MinTLSDays != nil && *thresholds.MinTLSDays >= 0 && target.TLSDaysLeft >= 0 && target.TLSDaysLeft < *thresholds.MinTLSDays {
		reasons = append(reasons, fmt.Sprintf("tls certificate expires in %d days (minimum %d days)", target.TLSDaysLeft, *thresholds.MinTLSDays))
	}
	if len(reasons) == 0 {
		return target, nil
	}
	target.OK = false
	target.Error = strings.Join(reasons, "; ")
	return target, reasons
}
