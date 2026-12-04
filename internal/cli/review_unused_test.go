package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// reviewAgainst runs review against a server with an empty queue whose
// /v1/usage answers with usage, and returns the queries usage received.
func reviewAgainst(t *testing.T, usage http.HandlerFunc, args ...string) (string, []string) {
	t.Helper()
	cleanEnv(t)
	t.Setenv("HERMA_TOKEN", strings.Repeat("t", 64))
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/usage" {
			queries = append(queries, r.URL.RawQuery)
			usage(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"items":[],"total":0,"limit":50,"offset":0}`))
	}))
	t.Cleanup(server.Close)
	data, err := runCLI(t, append([]string{"--url", server.URL, "review"}, args...)...)
	if err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return string(data), queries
}

const twoUnusedOfTwelve = `{"items":[
 {"id":"rec_8634111fdd75d3d94817dec81c9533de","kind":"knowledge","title":"Snapshots are pruned by count","reviewed_at":"2026-10-15T09:00:00Z","recalled":0,"fetched":0},
 {"id":"rec_86436fbf4fdc3956b931d8447da6fbb4","kind":"knowledge","title":"SQLite runs in WAL mode","reviewed_at":"2026-10-09T09:00:00Z","recalled":2,"fetched":1,"last_used_at":"2026-10-20T09:00:00Z"}
],"total":12}`

func TestReviewEndsWithAcceptedRecordsNoOneUsed(t *testing.T) {
	got, queries := reviewAgainst(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(twoUnusedOfTwelve)) })
	if len(queries) != 1 || queries[0] != "idle_days=30&limit=10" {
		t.Errorf("usage asked with %q, want one request for idle_days=30&limit=10", queries)
	}
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	want := [][]string{
		{"Nothing", "to", "review."},
		{},
		{"Unused", "·", "accepted,", "and", "neither", "used", "nor", "changed", "in", "30", "days:", "12"},
		{"RECALLED", "FETCHED", "LAST", "USED", "ACCEPTED", "ID", "KIND", "TITLE"},
		{"0", "0", "never", "2026-10-15", "rec_8634111fdd75d3d94817dec81c9533de", "knowledge", "Snapshots", "are", "pruned", "by", "count"},
		{"2", "1", "2026-10-20", "2026-10-09", "rec_86436fbf4fdc3956b931d8447da6fbb4", "knowledge", "SQLite", "runs", "in", "WAL", "mode"},
		{"10", "more:", "herma", "usage", "--idle-days", "30"},
		{"Reject", "one", "that", "no", "longer", "applies:", "herma", "--identity", "owner", "reject", "ID", "--reason", "TEXT"},
	}
	if len(lines) != len(want) {
		t.Fatalf("review has %d lines, want %d:\n%s", len(lines), len(want), got)
	}
	for i := range want {
		if strings.Join(strings.Fields(lines[i]), " ") != strings.Join(want[i], " ") {
			t.Errorf("line %d: %q, want fields %q", i, lines[i], want[i])
		}
	}
}

func TestReviewIdleDaysSetsTheSpanAndZeroHidesTheList(t *testing.T) {
	answer := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(twoUnusedOfTwelve)) }
	got, queries := reviewAgainst(t, answer, "--idle-days", "90")
	if len(queries) != 1 || queries[0] != "idle_days=90&limit=10" || !strings.Contains(got, "in 90 days: 12\n") || !strings.Contains(got, "herma usage --idle-days 90\n") {
		t.Errorf("--idle-days 90 asked %q and printed:\n%s", queries, got)
	}
	got, queries = reviewAgainst(t, answer, "--idle-days", "0")
	if len(queries) != 0 || got != "Nothing to review.\n" {
		t.Errorf("--idle-days 0 asked %q and printed %q, want no request and nothing more", queries, got)
	}
	got, queries = reviewAgainst(t, answer, "--idle-days", "0", "--format", "json")
	if len(queries) != 0 || strings.Contains(got, `"unused"`) {
		t.Errorf("--idle-days 0 --format json asked %q and printed %s", queries, got)
	}
}

func TestReviewJSONCarriesTheUnusedRecords(t *testing.T) {
	got, _ := reviewAgainst(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(twoUnusedOfTwelve)) }, "--format", "json")
	var queue struct {
		Unused struct {
			Items []struct{ ID string }
			Total int
		}
	}
	if err := json.Unmarshal([]byte(got), &queue); err != nil {
		t.Fatalf("%v: %s", err, got)
	}
	if queue.Unused.Total != 12 || len(queue.Unused.Items) != 2 || queue.Unused.Items[0].ID != "rec_8634111fdd75d3d94817dec81c9533de" {
		t.Errorf("unused: %+v in %s", queue.Unused, got)
	}
}

// The list is a prompt beside the queue: when nothing is idle it prints
// nothing, and a server from before idle_days, which refuses the parameter,
// must not stop the review.
func TestReviewGoesOnWithoutUnusedRecords(t *testing.T) {
	for name, usage := range map[string]http.HandlerFunc{
		"none idle": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"items":[],"total":0}`)) },
		"older server": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"error":{"code":"invalid_request","message":"unknown query parameter"}}`, http.StatusBadRequest)
		},
		"not JSON": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`<html>`)) },
	} {
		t.Run(name, func(t *testing.T) {
			if got, queries := reviewAgainst(t, usage); got != "Nothing to review.\n" || len(queries) != 1 {
				t.Errorf("review printed %q after %d usage requests", got, len(queries))
			}
		})
	}
}

func TestReviewAndUsageRefuseBadIdleDays(t *testing.T) {
	startServe(t)
	for _, args := range [][]string{
		{"review", "--idle-days", "-1"},
		{"review", "--idle-days", "3651"},
		{"usage", "--idle-days", "0"},
		{"usage", "--idle-days", "3651"},
	} {
		if data, err := runCLI(t, args...); err == nil || !strings.Contains(err.Error(), "--idle-days") {
			t.Errorf("%v: %v %s, want an --idle-days error", args, err, data)
		}
	}
}

// Against a real server nothing accepted today is idle, with either command.
func TestFreshRecordsAreNotIdle(t *testing.T) {
	startServe(t)
	t.Chdir(t.TempDir())
	createAs(t, "owner", "--kind", "knowledge", "--title", "Sprocket tuning", "--status", "accepted", "--sources", "https://example.com/review")
	if data, err := runCLI(t, "review"); err != nil || string(data) != "Nothing to review.\n" {
		t.Errorf("review: %q %v", data, err)
	}
	if data, err := runCLI(t, "usage", "--idle-days", "30"); err != nil || string(data) != "No accepted record has gone 30 days unused and unchanged.\n" {
		t.Errorf("usage --idle-days 30: %q %v", data, err)
	}
	if result := runUsageJSON(t, "--idle-days", "30"); result.Total != 0 || len(result.Items) != 0 {
		t.Errorf("usage --idle-days 30 --format json: %+v", result)
	}
	if result := runUsageJSON(t); result.Total != 1 {
		t.Errorf("usage: %+v, want the one record", result)
	}
}
