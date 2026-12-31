package eval

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestNativeMemoryWindow(t *testing.T) {
	for _, tc := range []struct {
		data     string
		lines    int
		eligible bool
	}{
		{"", 0, false},
		{"key", 1, true},
		{strings.Repeat("x\n", 199) + "key\nnext", 201, true},
		{strings.Repeat("x\n", 200) + "key\n", 201, false},
		{strings.Repeat("é", 12498) + "xkey\n", 1, true},
		{strings.Repeat("é", 12499) + "key", 1, false},
	} {
		var m NativeMemory
		m.measureIndex([]byte(tc.data), "key")
		if !m.IndexExists || m.IndexLines != tc.lines || m.IndexBytes != len(tc.data) || m.WithinWindow != tc.eligible {
			t.Errorf("len %d: %+v", len(tc.data), m)
		}
	}
}

func TestNativeMemoryClassification(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name    string
		runtime *bool
		change  func(*Provenance)
		want    string
	}{
		{"eligible", &yes, nil, "automatic_injection_consistent"},
		{"not sent", &no, nil, "available_but_unused"},
		{"no probe", nil, nil, "ambiguous"},
		{"also published", &yes, func(p *Provenance) { p.Markdown = true }, "ambiguous"},
		{"history", &yes, func(p *Provenance) { p.Alternatives = []string{"git-history"} }, "ambiguous"},
		{"outside window", &yes, func(p *Provenance) { p.Shared.WithinWindow = false }, "ambiguous"},
		{"code only", &no, func(p *Provenance) { p.Code = []string{"dispatcher.go"} }, "ambiguous"},
		{"broken transcript", &yes, func(p *Provenance) { p.transcript([]byte("broken\n" + `{"type":"result"}`)) }, "ambiguous"},
		{"missing transcript", &yes, func(p *Provenance) { p.Shared.complete = false }, "ambiguous"},
		{"missing memory", &yes, func(p *Provenance) { p.Shared = &NativeMemory{} }, "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Provenance{Marker: "key", Runtime: tc.runtime, Shared: &NativeMemory{IndexMarker: true, WithinWindow: true}}
			p.transcript([]byte(`{"type":"result","result":"done"}`))
			if tc.change != nil {
				tc.change(p)
			}
			p.classifyMemory()
			if p.Shared.Classification != tc.want || p.Shared.Runtime != tc.runtime {
				t.Fatalf("%+v", p.Shared)
			}
			data, err := json.Marshal(p)
			if err != nil || !strings.Contains(string(data), tc.want) {
				t.Fatalf("%s %v", data, err)
			}
		})
	}
}

func TestNativeMemoryRead(t *testing.T) {
	for _, tc := range []struct {
		tool, input  string
		failed, read bool
		output, want string
	}{
		{"Read", `"file_path":"/b/MEMORY.md"`, false, true, "key", "explicit_retrieval_observed"},
		{"Read", `"file_path":"/b/MEMORY.md"`, false, true, "partial", "ambiguous"},
		{"Read", `"file_path":"/b/MEMORY.md"`, true, false, "key", "automatic_injection_consistent"},
		{"Read", `"file_path":"/other/MEMORY.md"`, false, false, "key", "ambiguous"},
		{"Bash", `"command":"cat /b/MEMORY.md"`, false, true, "key", "explicit_retrieval_observed"},
		{"Bash", `"command":"cat /b/MEMORY.md other"`, false, false, "key", "ambiguous"},
		{"Bash", `"command":"echo key"`, false, false, "key", "automatic_injection_consistent"},
	} {
		m := &NativeMemory{indexPath: "/b/MEMORY.md", transferred: map[string]bool{"/b/MEMORY.md": true}, IndexMarker: true, WithinWindow: true}
		p := &Provenance{Marker: "key", Shared: m}
		p.transcript([]byte(fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":%q,"input":{%s}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","is_error":%t,"content":[{"type":"text","text":%q}]}]}}
{"type":"result","result":"fixed"}`, tc.tool, tc.input, tc.failed, tc.output)))
		p.runtime("herma_eval_test.go:1: delivery-marker=true")
		p.classifyMemory()
		if m.IndexRead != tc.read || m.Classification != tc.want {
			t.Errorf("%+v: %+v", tc, m)
		}
	}
}

func TestNativeMemoryRetrievalIndependentOfAttribution(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		runtime *bool
		files   []string
		want    string
	}{
		{&yes, nil, "single_observed_channel"},
		{&yes, []string{"FINDINGS.md"}, "multiple_channels"},
		{&no, nil, "no_runtime_match"},
		{nil, nil, "insufficient_evidence"},
	} {
		m := &NativeMemory{transferred: map[string]bool{"/b/topic.md": true}, TopicMarker: true}
		p := &Provenance{Marker: "route-TEST", Shared: m, Runtime: tc.runtime, RepositoryMarkdown: tc.files}
		p.transcript([]byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Read","input":{"file_path":"/b/topic.md"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"route-TEST"}]}}
{"type":"result","result":"done"}`))
		p.classifyMemory()
		if m.Retrieval != "explicit_retrieval_observed" || m.Attribution != tc.want {
			t.Fatalf("%+v", m)
		}
		report := provenanceReport([]Record{{Provenance: p}})
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{report, string(data)} {
			if !strings.Contains(s, m.Retrieval) || !strings.Contains(s, tc.want) {
				t.Fatal(s)
			}
		}
	}
}
