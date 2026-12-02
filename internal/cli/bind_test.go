package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moncho/herma/internal/store"
)

type bindResult struct {
	ProjectID    string `json:"project_id"`
	ProjectTitle string `json:"project_title"`
	Project      string `json:"project"`
	Path         string `json:"path"`
}

func runBind(t *testing.T, args ...string) (bindResult, error) {
	t.Helper()
	out, err := runCLI(t, append([]string{"project", "bind"}, args...)...)
	if err != nil {
		return bindResult{}, err
	}
	var result bindResult
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("bind output %s: %v", out, err)
	}
	return result, nil
}

func repoDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBindWithoutAProjectFindsOrCreatesOneNamedAfterTheFolder(t *testing.T) {
	db, _, _ := claudeHookFixture(t, 0, nil)
	// Search finds this one too, but only an exact title is the same project.
	near, _, err := db.Create(context.Background(), store.Author{Name: "worker", Role: store.RoleAgent}, "", store.CreateInput{Kind: "project", Title: "my-repo archive"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := runBind(t, "--dir", repoDir(t, "my-repo"))
	if err != nil || first.Project != "created" || first.ProjectTitle != "my-repo" || first.ProjectID == near.ID {
		t.Fatalf("first bind: %+v %v", first, err)
	}
	if data, err := os.ReadFile(first.Path); err != nil || !strings.Contains(string(data), first.ProjectID) {
		t.Fatalf("binding file %s: %v", data, err)
	}
	// Another clone of the same repository binds to the same project.
	second, err := runBind(t, "--dir", repoDir(t, "my-repo"))
	if err != nil || second.Project != "found" || second.ProjectID != first.ProjectID {
		t.Fatalf("second clone: %+v %v", second, err)
	}
	other, err := runBind(t, "--dir", repoDir(t, "my-repo"), "--title", "Shared work")
	if err != nil || other.Project != "created" || other.ProjectTitle != "Shared work" || other.ProjectID == first.ProjectID {
		t.Fatalf("--title: %+v %v", other, err)
	}
	if _, _, err := db.Create(context.Background(), store.Author{Name: "worker", Role: store.RoleAgent}, "", store.CreateInput{Kind: "project", Title: "my-repo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runBind(t, "--dir", repoDir(t, "my-repo")); err == nil || !strings.Contains(err.Error(), "several projects") {
		t.Fatalf("two projects with the title: %v", err)
	}
	if _, err := runBind(t, "--project", first.ProjectID, "--title", "x"); err == nil {
		t.Fatal("--project with --title was accepted")
	}
	given, err := runBind(t, "--dir", repoDir(t, "elsewhere"), "--project", first.ProjectID)
	if err != nil || given.Project != "given" || given.ProjectID != first.ProjectID {
		t.Fatalf("--project: %+v %v", given, err)
	}
}
