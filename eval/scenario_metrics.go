package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Coordination counts requests, not successful handoffs or comprehension.
type Coordination struct {
	ContextRequests int `json:"context_requests"`
	CreateRequests  int `json:"create_requests"`
}

type StepRecord struct {
	HandoffFile  bool          `json:"handoff_file,omitempty"`
	Notes        int           `json:"notes,omitempty"`
	Name         string        `json:"name"`
	Seconds      float64       `json:"seconds"`
	Usage        *TokenUsage   `json:"usage,omitempty"`
	Coordination *Coordination `json:"coordination,omitempty"`
}

type TokenUsage struct {
	Input      int `json:"input_tokens"`
	Output     int `json:"output_tokens"`
	CacheRead  int `json:"cache_read_input_tokens"`
	CacheWrite int `json:"cache_creation_input_tokens"`
}

func measureStep(name, out string, d time.Duration) StepRecord {
	m := StepRecord{Name: name, Seconds: d.Seconds()}
	data, _ := os.ReadFile(filepath.Join(out, "transcript.jsonl"))
	// Claude's result is cumulative. Do not also count assistant events.
	for line := range strings.SplitSeq(string(data), "\n") {
		var event struct {
			Type  string
			Usage *TokenUsage
		}
		if json.Unmarshal([]byte(line), &event) == nil && event.Type == "result" {
			m.Usage = event.Usage
		}
	}
	return m
}

func StepReport(records []Record) string {
	var b strings.Builder
	b.WriteString("\n## Session diagnostics\n\n| Run | Step | Seconds | Input | Output | Cache read | Cache write | Context requests | Create requests |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range records {
		for _, m := range r.Steps {
			usage, requests := "— | — | — | —", "— | —"
			if u := m.Usage; u != nil {
				usage = fmt.Sprintf("%d | %d | %d | %d", u.Input, u.Output, u.CacheRead, u.CacheWrite)
			}
			if c := m.Coordination; c != nil {
				requests = fmt.Sprintf("%d | %d", c.ContextRequests, c.CreateRequests)
			}
			fmt.Fprintf(&b, "| %s | %s | %.2f | %s | %s |\n", filepath.Base(r.Dir), m.Name, m.Seconds, usage, requests)
		}
	}
	return b.String()
}
