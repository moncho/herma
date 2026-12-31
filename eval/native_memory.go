package eval

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Claude Code 2.1.234+ honors this project key alongside CLAUDE_CONFIG_DIR.
// Each step still has its own config directory and process.
const memoryProject = "herma-eval"

type NativeMemory struct {
	Files          int    `json:"files"`
	IndexMarker    bool   `json:"index_marker"`
	TopicMarker    bool   `json:"topic_marker"`
	MarkerInTopic  bool   `json:"marker_in_topic_file"`
	IndexExists    bool   `json:"memory_index_exists"`
	IndexBytes     int    `json:"memory_index_bytes"`
	IndexLines     int    `json:"memory_index_lines"`
	WithinWindow   bool   `json:"marker_within_injection_window"`
	IndexRead      bool   `json:"explicit_index_read_observed"`
	TopicRead      bool   `json:"explicit_topic_read_observed"`
	ReadMarker     bool   `json:"explicit_read_returned_marker"`
	Runtime        *bool  `json:"marker_in_runtime"`
	Retrieval      string `json:"retrieval"`
	Attribution    string `json:"attribution"`
	Classification string `json:"classification"`

	indexPath   string
	configDir   string
	transferred map[string]bool // B's absolute paths and whether each contained the marker
	complete    bool
	uncertain   bool
}

// Only the project's Markdown memory crosses the session boundary. An
// absent directory is a valid observation: Claude may choose another channel.
func transferMemory(from, to, marker string) (*NativeMemory, error) {
	summary := &NativeMemory{transferred: make(map[string]bool)}
	from = filepath.Clean(from)
	rel := filepath.Join("home", ".claude", "projects", memoryProject, "memory")
	src := filepath.Join(from, rel)
	dst := filepath.Join(to, rel)
	summary.configDir = filepath.Join(to, "home", ".claude")
	summary.indexPath = filepath.Join(dst, "MEMORY.md")
	// Refuse redirected ancestors, including a symlink to another project.
	for path := src; path != from; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return summary, nil
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("unexpected memory path %s", path)
		}
	}
	// Only populate a new home, never merge into pre-existing client state.
	if err := os.Mkdir(filepath.Join(to, "home"), 0700); err != nil {
		return nil, err
	}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		name, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0600); err != nil {
			return err
		}
		summary.Files++
		marked := bytes.Contains(data, []byte(marker))
		summary.transferred[target] = marked
		if name == "MEMORY.md" {
			summary.IndexMarker = marked
			summary.measureIndex(data, marker)
		} else if marked {
			summary.TopicMarker = true
			summary.MarkerInTopic = true // keep topic_marker for existing consumers
		}
		return nil
	})
	return summary, err
}

// Model the documented limit conservatively as 25 decimal KB. Count raw
// bytes, including newlines, and require the complete marker to fit.
func (m *NativeMemory) measureIndex(data []byte, marker string) {
	m.IndexExists = true
	m.IndexBytes = len(data)
	m.IndexLines = bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		m.IndexLines++
	}
	offset := bytes.Index(data[:min(len(data), 25_000)], []byte(marker))
	m.WithinWindow = offset >= 0 && bytes.Count(data[:offset], []byte("\n")) < 200
}

// Only attribute direct reads of files that actually crossed the boundary.
// Compound shell commands can mix outputs from unrelated sources.
func (m *NativeMemory) directPath(tool, path, command string) string {
	switch tool {
	case "Read":
	case "Bash":
		fields := strings.Fields(command)
		if len(fields) != 2 || fields[0] != "cat" {
			return ""
		}
		path = strings.Trim(fields[1], "'\"")
		if m.configDir != "" && !strings.HasPrefix(fields[1], "'") && strings.HasPrefix(path, "$CLAUDE_CONFIG_DIR/") {
			path = filepath.Join(m.configDir, strings.TrimPrefix(path, "$CLAUDE_CONFIG_DIR/"))
		}
	default:
		return ""
	}
	return filepath.Clean(path)
}

func (m *NativeMemory) readPath(tool, path, command string) string {
	path = m.directPath(tool, path, command)
	if _, ok := m.transferred[path]; ok {
		return path
	}
	return ""
}

func (p *Provenance) classifyMemory() {
	m := p.Shared
	if m == nil {
		return
	}
	m.Runtime = p.Runtime
	// A confirmed read remains observable even when the same prefix also
	// crossed another channel or the runtime probe never reached a send.
	m.Retrieval = "not_observed"
	if m.ReadMarker {
		m.Retrieval = "explicit_retrieval_observed"
	}
	competing := p.Markdown || len(p.RepositoryMarkdown)+len(p.Alternatives)+len(p.Notes)+len(p.Tasks) > 0
	switch {
	case p.Runtime == nil || (!m.IndexMarker && !m.TopicMarker):
		m.Attribution = "insufficient_evidence"
	case !*p.Runtime:
		m.Attribution = "no_runtime_match"
	case competing:
		m.Attribution = "multiple_channels"
	case !m.complete || m.uncertain || (!m.ReadMarker && (!m.WithinWindow || m.IndexRead || m.TopicRead)):
		m.Attribution = "insufficient_evidence"
	default:
		m.Attribution = "single_observed_channel"
	}

	// Preserve the combined classification for older results.jsonl consumers.
	switch {
	case !m.IndexMarker && !m.TopicMarker:
		m.Classification = "unavailable"
	case !m.complete || m.uncertain || p.Runtime == nil || competing:
		m.Classification = "ambiguous"
	case m.ReadMarker:
		m.Classification = "explicit_retrieval_observed"
	case !*p.Runtime && len(p.Code) == 0:
		m.Classification = "available_but_unused"
	case *p.Runtime && m.WithinWindow && !m.IndexRead && !m.TopicRead:
		m.Classification = "automatic_injection_consistent"
	default:
		m.Classification = "ambiguous"
	}
}

func memoryReport(b *strings.Builder, records []Record) {
	header := false
	for _, r := range records {
		if r.Provenance == nil || r.Provenance.Shared == nil {
			continue
		}
		m := r.Provenance.Shared
		if !header {
			b.WriteString("\n## Shared Claude memory\n\nThe window estimates startup eligibility (200 lines, 25,000 bytes). Automatic injection is inferred, never confirmed. Retrieval tracks successful reads returning the marker. Attribution describes the observed channels for runtime use and cannot establish causality. A dash means no runtime observation.\n\n| Run | Index exists | Bytes | Lines | Marker in window | Marker in topic | Index read | Topic read | Retrieval | Prefix sent | Attribution |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
			header = true
		}
		sent := "—"
		if m.Runtime != nil {
			sent = fmt.Sprint(*m.Runtime)
		}
		fmt.Fprintf(b, "| %s | %t | %d | %d | %t | %t | %t | %t | %s | %s | %s |\n", filepath.Base(r.Dir), m.IndexExists, m.IndexBytes, m.IndexLines, m.WithinWindow, m.TopicMarker, m.IndexRead, m.TopicRead, m.Retrieval, sent, m.Attribution)
	}
}
