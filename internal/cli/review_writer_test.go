package cli

import (
	"strings"
	"testing"

	"github.com/moncho/herma/internal/store"
)

// proposeFrom creates a proposal as a client reporting this session and model.
func proposeFrom(t *testing.T, session, model string, args ...string) store.Record {
	t.Helper()
	t.Setenv("HERMA_SESSION", session)
	t.Setenv("HERMA_MODEL", model)
	r := createAs(t, "local-agent", args...)
	t.Setenv("HERMA_SESSION", "")
	t.Setenv("HERMA_MODEL", "")
	return r
}

// The reviewer sees which session and model wrote each proposal, so the
// conversation it came from can be found.
func TestReviewNamesTheSessionAndModelThatWroteEachProposal(t *testing.T) {
	startServe(t)
	proposeFrom(t, "0f3c9a52-77aa-4d1e-9c1b-2f6f0e6d8a11", "claude-opus-5-5", "--kind", "knowledge", "--title", "Both reported", "--body", "Body.", "--sources", "memo:a")
	proposeFrom(t, "", "", "--kind", "knowledge", "--title", "Neither reported", "--body", "Body.")
	proposeFrom(t, "only-session", "", "--kind", "knowledge", "--title", "Session alone", "--body", "Body.")
	proposeFrom(t, "", "only-model", "--kind", "principle", "--title", "Model alone", "--body", "Body.")
	data, err := runCLI(t, "review")
	if err != nil {
		t.Fatalf("%s %v", data, err)
	}
	got := string(data)
	for _, want := range []string{
		"\nBoth reported\n  Body.\n  sources: memo:a\n  session: 0f3c9a52-77aa-4d1e-9c1b-2f6f0e6d8a11 · model: claude-opus-5-5\n",
		"\nNeither reported\n  Body.\n\n",
		"\nSession alone\n  Body.\n  session: only-session\n",
		"\nModel alone\n  Body.\n  model: only-model\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("review lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "session: ") != 2 || strings.Count(got, "model: ") != 2 {
		t.Errorf("want two session and two model lines:\n%s", got)
	}

	// The interactive queue starts with the principle.
	if out := runInteractiveReview(t, "q\n"); !strings.Contains(out, "\nModel alone\n  Body.\n  model: only-model\n[a]ccept") {
		t.Errorf("review -i does not name the writer:\n%s", out)
	}
}

// A proposal edited after it was created shows who wrote the version under
// review, which is the text the reviewer reads.
func TestReviewNamesTheWriterOfTheVersionShown(t *testing.T) {
	startServe(t)
	r := proposeFrom(t, "first-session", "model-one", "--kind", "knowledge", "--title", "Edited later", "--body", "Old.")
	t.Setenv("HERMA_SESSION", "second-session")
	t.Setenv("HERMA_MODEL", "model-two")
	if data, err := runCLI(t, "update", r.ID, "--version", "1", "--body", "New."); err != nil {
		t.Fatalf("%s %v", data, err)
	}
	t.Setenv("HERMA_SESSION", "")
	t.Setenv("HERMA_MODEL", "")
	data, err := runCLI(t, "review")
	if err != nil {
		t.Fatalf("%s %v", data, err)
	}
	got := string(data)
	if !strings.Contains(got, r.ID+"@2 ") || !strings.Contains(got, "\n  New.\n  session: second-session · model: model-two\n") || strings.Contains(got, "first-session") {
		t.Errorf("want version 2 with its own writer:\n%s", got)
	}
}

// The session and model are the client's word, so a character that would
// reorder what the terminal shows is printed as an escape, like the rest of
// a record's text.
func TestReviewEscapesTheReportedSession(t *testing.T) {
	startServe(t)
	override := string(rune(0x202e))
	proposeFrom(t, "evil"+override+"gnp.exe", "m", "--kind", "knowledge", "--title", "Escapes", "--body", "Body.")
	data, err := runCLI(t, "review")
	if err != nil {
		t.Fatalf("%s %v", data, err)
	}
	got := string(data)
	if strings.Contains(got, override) || !strings.Contains(got, "session: evil") || !strings.Contains(got, "gnp.exe · model: m\n") {
		t.Errorf("session not escaped:\n%q", got)
	}
}
