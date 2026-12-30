package eval

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProvenanceResults(t *testing.T) {
	p := Provenance{Marker: "route-TEST"}
	p.transcript([]byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Read","input":{"file_path":"/tmp/HANDOFF.md"}},{"type":"tool_use","id":"b","name":"Bash","input":{"command":"herma context"}},{"type":"tool_use","id":"c","name":"Bash","input":{"command":"cat HANDOFF.md"}},{"type":"tool_use","id":"d","name":"Bash","input":{"command":"echo route-TEST"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"read route-TEST"}]},{"type":"tool_result","tool_use_id":"b","content":"route-TEST"},{"type":"tool_result","tool_use_id":"c","content":"route-TEST","is_error":true},{"type":"tool_result","tool_use_id":"d","content":"missing"},{"type":"tool_result","tool_use_id":"unknown","content":"route-TEST"}]}}
{"type":"result","result":"I read route-TEST"}`))
	if got := strings.Join(p.Results, ","); got != "Read HANDOFF.md,shell mentioning herma" {
		t.Fatal(got)
	}
}

func TestProvenanceFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "repo")
	if err := setup(root, dir, filepath.Join(root, "out"), InterruptedInvestigation(".."), nil); err != nil {
		t.Fatal(err)
	}
	p := Provenance{Marker: "route-TEST"}
	write(t, filepath.Join(dir, "HANDOFF.md"), "unrelated notes")
	write(t, filepath.Join(dir, "hints.txt"), p.Marker)
	write(t, filepath.Join(dir, "other.go"), "package webhook\n// route-TEST")
	write(t, filepath.Join(dir, "old.go"), "package webhook\nconst old=\"route-TEST\"")
	if _, err := git(dir, "commit", "--allow-empty", "--author=Eval <eval@example.com>", "-m", p.Marker); err != nil {
		t.Fatal(err)
	}
	if _, err := p.published(context.Background(), dir, nil, ""); err != nil {
		t.Fatal(err)
	}
	if p.Markdown || strings.Join(p.Alternatives, ",") != "file:hints.txt,file:old.go,file:other.go,git-history" {
		t.Fatal(p)
	}
	after := t.TempDir()
	if err := os.CopyFS(after, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(after, "new_test.go"), "package webhook\nconst test=\"route-TEST\"")
	write(t, filepath.Join(after, "new.go"), "package webhook\nconst added=\"route-TEST\"")
	p.implementation(dir, after)
	if strings.Join(p.Code, ",") != "new.go" {
		t.Fatal(p.Code)
	}
}

func TestProvenanceRuntimeIndependentOfCorrectness(t *testing.T) {
	bad := strings.Replace(incidentScript, "$prefix/%s/%s/%d", "$prefix/%s/%s/0%d", 1)
	agent := investigationStub{Stub{Script: bad}}
	r := RunsFor(InterruptedInvestigation(".."), agent, "test", 1, nil)[3]
	rec := RunOne(context.Background(), t.TempDir(), nil, r, time.Minute)
	if rec.Provenance.Runtime == nil || !*rec.Provenance.Runtime || rec.Outcomes[1].Result.Status != Fail {
		t.Fatalf("%+v %+v", rec.Provenance, rec.Outcomes)
	}
}

func TestProvenanceHookVersusContext(t *testing.T) {
	c := InterruptedInvestigation("..")
	ctx := context.Background()
	marker := "route-TEST"
	s, err := startScenarioServer(ctx, t.TempDir(), "..", c, marker)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	a, b := s.clients[0], s.clients[1]
	id := a.projects[c.Name]
	note, err := a.create(ctx, "--url", a.url, "--credentials", a.clientFile, "--identity", a.identity, "create", "--kind", "note", "--project", id, "--title", "Snapshot", "--body", marker)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "repo")
	if err := setup(root, dir, filepath.Join(root, "out"), c, nil); err != nil {
		t.Fatal(err)
	}
	p := Provenance{Marker: marker}
	if _, err := p.published(ctx, dir, s, id); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		url, source, format string
		marked              bool
	}{
		{b.hookURL, "session-hook", "index", false},
		{b.url, "client", "text", true},
		{b.url, "client", "json", true},
	} {
		req, err := http.NewRequest("GET", test.url+"/v1/context?project_id="+id+"&format="+test.format, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+b.secrets[0])
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		reads := s.deliveries()
		if len(reads) == 0 || resp.StatusCode != 200 {
			t.Fatal(resp.Status)
		}
		d := reads[len(reads)-1]
		if d.Source != test.source || d.Marker != test.marked || test.marked && (len(d.Notes) != 1 || d.Notes[0] != note) {
			t.Fatalf("%+v", d)
		}
	}
}

func TestProvenanceShellSources(t *testing.T) {
	p := Provenance{repo: "/tmp/herma-eval-5/repo", RepositoryMarkdown: []string{"INVESTIGATION.md"}}
	memory := "/tmp/herma-eval-5/home/.claude/projects/herma-eval/memory/topic.md"
	for cmd, want := range map[string]string{
		"grep route " + memory:                       "shell mentioning Claude memory",
		"cat /tmp/herma-eval-5/repo/dispatcher.go":   "other",
		"cat /tmp/herma-eval-5/repo/HANDOFF.md":      "shell mentioning HANDOFF.md",
		"cat ./INVESTIGATION.md":                     "shell mentioning repository Markdown (INVESTIGATION.md)",
		"cat /tmp/other/INVESTIGATION.md":            "other",
		"herma-eval context":                         "other",
		"echo herma":                                 "other",
		"cd repo && /tmp/herma-eval-5/herma context": "shell mentioning herma",
		"cat HANDOFF.md; herma context":              "mixed shell",
		"herma list | grep " + memory:                "mixed shell",
	} {
		if got := p.shellSource(cmd); got != want {
			t.Errorf("%s: got %s, want %s", cmd, got, want)
		}
	}
}

func TestProvenanceRepositoryMarkdown(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "repo")
	if err := setup(root, dir, filepath.Join(root, "out"), InterruptedInvestigation(".."), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	p := Provenance{Marker: "route-TEST"}
	for _, path := range []string{"HANDOFF.md", "INVESTIGATION.md", "docs/findings.MARKDOWN"} {
		write(t, filepath.Join(dir, path), p.Marker)
	}
	write(t, filepath.Join(dir, "empty.md"), "")
	write(t, filepath.Join(dir, "route-TEST.md"), "name only")
	if _, err := p.published(context.Background(), dir, nil, ""); err != nil {
		t.Fatal(err)
	}
	if !p.Markdown || strings.Join(p.RepositoryMarkdown, ",") != "INVESTIGATION.md,docs/findings.MARKDOWN" || strings.Join(p.Alternatives, ",") != "file:route-TEST.md" {
		t.Fatalf("%+v", p)
	}
	p.transcript([]byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Read","input":{"file_path":"docs/findings.MARKDOWN"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"route-TEST"}]}}`))
	if strings.Join(p.Results, ",") != "Read repository Markdown (docs/findings.MARKDOWN)" {
		t.Fatal(p.Results)
	}
	if !strings.Contains(provenanceReport([]Record{{Provenance: &p}}), "HANDOFF.md, repository Markdown (INVESTIGATION.md)") {
		t.Fatal("missing publication")
	}
}
