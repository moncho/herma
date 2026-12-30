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
	Files       int  `json:"files"`
	IndexMarker bool `json:"index_marker"`
	TopicMarker bool `json:"topic_marker"`
}

// Only the project's Markdown memory crosses the session boundary. An
// absent directory is a valid observation: Claude may choose another channel.
func transferMemory(from, to, marker string) (*NativeMemory, error) {
	summary := &NativeMemory{}
	from = filepath.Clean(from)
	rel := filepath.Join("home", ".claude", "projects", memoryProject, "memory")
	src := filepath.Join(from, rel)
	dst := filepath.Join(to, rel)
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
		if bytes.Contains(data, []byte(marker)) {
			if name == "MEMORY.md" {
				summary.IndexMarker = true
			} else {
				summary.TopicMarker = true
			}
		}
		return nil
	})
	return summary, err
}
