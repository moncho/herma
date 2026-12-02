package cli

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/moncho/herma/internal/store"
)

type peersResult struct {
	Cursor  int64  `json:"cursor"`
	Context string `json:"context"`
}

func runPeers(t *testing.T, dir string, args ...string) peersResult {
	t.Helper()
	t.Chdir(dir)
	var result peersResult
	data := runInput(t, t.Context(), "", append([]string{"hook", "peers"}, args...)...)
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("peers output %s: %v", data, err)
	}
	return result
}

func TestPeersListsOpenTasksOtherSessionsChanged(t *testing.T) {
	db, p, root := claudeHookFixture(t, 0, nil)
	ctx := context.Background()
	mine := store.Author{Name: "worker", Role: store.RoleAgent, Session: "session-mine", Model: "claude-opus-5-5"}
	other := store.Author{Name: "worker", Role: store.RoleAgent, Session: "session-other-1234", Model: "claude-haiku-5-5"}
	task := func(author store.Author, title, projectID string) store.Record {
		t.Helper()
		r, _, err := db.Create(ctx, author, "", store.CreateInput{Kind: "task", Title: title, ProjectID: projectID})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	setStatus := func(author store.Author, r store.Record, status string) {
		t.Helper()
		if _, _, err := db.Update(ctx, r.ID, author, "", store.UpdateInput{Version: r.Version, Status: &status}); err != nil {
			t.Fatal(err)
		}
	}
	before := task(other, "Before this session started", p.ID)

	start := runPeers(t, root)
	if start.Cursor == 0 || start.Context != "" {
		t.Fatalf("start = %+v, want only a cursor", start)
	}

	elsewhere, _, err := db.Create(ctx, other, "", store.CreateInput{Kind: "project", Title: "Elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	task(other, "Refactor the change feed", p.ID)
	task(mine, "My own task", p.ID)
	setStatus(other, task(other, "Finished by the other", p.ID), "done")
	task(other, "In another project", elsewhere.ID)
	setStatus(mine, task(other, "Taken over by me", p.ID), "in_progress")
	setStatus(other, before, "blocked")

	got := runPeers(t, root, "--after", strconv.FormatInt(start.Cursor, 10), "--session", "session-mine")
	for _, want := range []string{"Refactor the change feed [open] by worker (claude-haiku-5-5, session session-)", "Before this session started [blocked]", "unreviewed data"} {
		if !strings.Contains(got.Context, want) {
			t.Errorf("context lacks %q:\n%s", want, got.Context)
		}
	}
	for _, unwanted := range []string{"My own task", "Finished by the other", "In another project", "Taken over by me"} {
		if strings.Contains(got.Context, unwanted) {
			t.Errorf("context lists %q:\n%s", unwanted, got.Context)
		}
	}
	if got.Cursor <= start.Cursor {
		t.Fatalf("cursor did not move: %d after %d", got.Cursor, start.Cursor)
	}
	if again := runPeers(t, root, "--after", strconv.FormatInt(got.Cursor, 10), "--session", "session-mine"); again.Context != "" || again.Cursor != got.Cursor {
		t.Fatalf("nothing changed since: %+v", again)
	}
}
