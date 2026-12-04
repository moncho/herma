package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/moncho/herma/internal/client"
	"github.com/moncho/herma/internal/safetext"
	"github.com/moncho/herma/internal/store"
)

// reviewText prints the review queue for a person: one block per proposal
// with its project by name, author, date, title, body and sources.
func reviewText(ctx context.Context, c *client.Client, w io.Writer, queue map[string]json.RawMessage, pending []store.Record, offset int, unused *store.UsageResult, idleDays int) error {
	sections := []struct{ key, heading, noun string }{
		{"principles", "Principles", "principles"},
		{"knowledge", "Knowledge", "knowledge"},
		{"kinds", "Kinds", "kinds"},
	}
	pages := map[string]store.ListResult{}
	total := len(pending)
	for _, s := range sections {
		var page store.ListResult
		if err := json.Unmarshal(queue[s.key], &page); err != nil {
			return err
		}
		pages[s.key] = page
		total += page.Total
	}
	var b strings.Builder
	if total == 0 {
		b.WriteString("Nothing to review.\n")
		writeUnused(&b, unused, idleDays)
		_, err := io.WriteString(w, b.String())
		return err
	}
	names := projectNames(ctx, c)
	writer := revisionWriters(ctx, c)
	noun := "proposals"
	if total == 1 {
		noun = "proposal"
	}
	fmt.Fprintf(&b, "herma review · %d %s\n", total, noun)
	for _, s := range sections {
		page := pages[s.key]
		if len(page.Items) == 0 && page.Total == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s\n", s.heading)
		for i, r := range page.Items {
			if i > 0 {
				b.WriteString("\n")
			}
			writeProposal(&b, r, names(r.ProjectID), writer(r))
		}
		if more := page.Total - offset - len(page.Items); more > 0 {
			fmt.Fprintf(&b, "\n%d more %s not shown: herma review --offset %d\n", more, s.noun, offset+len(page.Items))
		}
	}
	if len(pending) > 0 {
		b.WriteString("\nPending kind changes\n")
		for i, r := range pending {
			if i > 0 {
				b.WriteString("\n")
			}
			writeProposal(&b, r, names(r.ProjectID), writer(r))
		}
	}
	// The command names the versions printed above, so accepting applies to
	// what was read and fails for a proposal edited since.
	var refs []string
	for _, s := range sections {
		for _, r := range pages[s.key].Items {
			refs = append(refs, recordRef(r.ID, r.Version))
		}
	}
	if len(refs) > 0 {
		b.WriteString("\nAccept on the server: herma --identity owner accept " + strings.Join(refs, " ") + "\n")
	}
	writeUnused(&b, unused, idleDays)
	_, err := io.WriteString(w, b.String())
	return err
}

// writeUnused ends the review with the accepted records no agent asked for
// in idleDays days: they may no longer apply, and only the reviewer can
// retire them.
func writeUnused(b *strings.Builder, unused *store.UsageResult, idleDays int) {
	if unused == nil || len(unused.Items) == 0 {
		return
	}
	fmt.Fprintf(b, "\nUnused · accepted, and neither used nor changed in %d days: %d\n", idleDays, unused.Total)
	writeUsageTable(b, unused.Items)
	if more := unused.Total - len(unused.Items); more > 0 {
		fmt.Fprintf(b, "%d more: herma usage --idle-days %d\n", more, idleDays)
	}
	b.WriteString("Reject one that no longer applies: herma --identity owner reject ID --reason TEXT\n")
}

// writeProposal prints one proposal; writer is the line naming the session
// and model that wrote this version, or "" when the client reported neither.
func writeProposal(b *strings.Builder, r store.Record, project, writer string) {
	fmt.Fprintf(b, "%s · %s · by %s · %s\n%s\n", recordRef(r.ID, r.Version), safetext.Line(project), safetext.Line(r.CreatedBy), r.UpdatedAt.UTC().Format("2006-01-02"), safetext.Line(r.Title))
	writeBody(b, r.Body)
	if len(r.Terms) > 0 {
		b.WriteString("  terms: " + strings.Join(safetext.Lines(r.Terms), ", ") + "\n")
	}
	if len(r.Sources) > 0 {
		b.WriteString("  sources: " + strings.Join(safetext.Lines(r.Sources), ", ") + "\n")
	}
	b.WriteString(writer)
}

// revisionWriters returns a lookup from a record to the line naming the
// session and model that wrote the version shown, as its client reported
// them, so the reviewer can go back to the conversation a proposal came
// from. The line is "" when neither was reported or the history cannot be
// read: it is context for the reviewer, not something a decision waits on.
func revisionWriters(ctx context.Context, c *client.Client) func(store.Record) string {
	return func(r store.Record) string {
		data, err := c.Do(ctx, http.MethodGet, "/v1/records/"+url.PathEscape(r.ID)+"/history", nil, nil, "")
		if err != nil {
			return ""
		}
		var history struct {
			Items []store.Revision `json:"items"`
		}
		if json.Unmarshal(data, &history) != nil {
			return ""
		}
		for _, revision := range history.Items {
			if revision.Version != r.Version {
				continue
			}
			var parts []string
			if revision.Session != "" {
				parts = append(parts, "session: "+safetext.Line(revision.Session))
			}
			if revision.Model != "" {
				parts = append(parts, "model: "+safetext.Line(revision.Model))
			}
			if len(parts) == 0 {
				return ""
			}
			return "  " + strings.Join(parts, " · ") + "\n"
		}
		return ""
	}
}

// projectNames returns a lookup from project ID to title, fetching each
// project once; "" is global, and a project that cannot be read shows its ID.
func projectNames(ctx context.Context, c *client.Client) func(string) string {
	cache := map[string]string{}
	return func(id string) string {
		if id == "" {
			return "global"
		}
		if name, ok := cache[id]; ok {
			return name
		}
		name := id
		if data, err := c.Do(ctx, http.MethodGet, "/v1/records/"+url.PathEscape(id), nil, nil, ""); err == nil {
			var p store.Record
			if json.Unmarshal(data, &p) == nil && p.Title != "" {
				name = p.Title
			}
		}
		cache[id] = name
		return name
	}
}
