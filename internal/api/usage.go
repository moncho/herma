package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/moncho/herma/internal/store"
)

// maxIdleDays bounds idle_days to ten years.
const maxIdleDays = 3650

// counted reports whether a read by this author says an agent used a record.
// The reviewer reads every record while judging it, so those reads would
// make each record look used.
func counted(author store.Author) bool { return author.Role != store.RoleReviewer }

// countRecalled notes the records a recall response gave to an agent. The
// count is a statistic: failing to write it must not fail the read it
// describes, so the error is logged and the read goes on.
func (h *Handler) countRecalled(ctx context.Context, author store.Author, records []store.Recalled) {
	if !counted(author) || len(records) == 0 {
		return
	}
	ids := make([]string, len(records))
	for i, r := range records {
		ids[i] = r.ID
	}
	if err := h.store.CountRecalled(ctx, ids); err != nil {
		h.logFailure(ctx, "usage count not recorded", err)
	}
}

// countFetched notes a read of one record by ID, under the same rules.
func (h *Handler) countFetched(ctx context.Context, author store.Author, id string) {
	if !counted(author) {
		return
	}
	if err := h.store.CountFetched(ctx, id); err != nil {
		h.logFailure(ctx, "usage count not recorded", err)
	}
}

func (h *Handler) usage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if err := validateQuery(q, "project_id", "limit", "idle_days"); err != nil {
		badRequest(w, err)
		return
	}
	limit, err := queryInt(q, "limit", 100)
	if err != nil || limit < 1 || limit > 200 {
		badRequest(w, errors.New("limit must be an integer between 1 and 200"))
		return
	}
	options := store.UsageOptions{ProjectID: q.Get("project_id"), Limit: limit}
	if q.Has("idle_days") {
		days, err := queryInt(q, "idle_days", 0)
		if err != nil || days < 1 || days > maxIdleDays {
			badRequest(w, fmt.Errorf("idle_days must be an integer between 1 and %d", maxIdleDays))
			return
		}
		options.IdleBefore = h.now().UTC().AddDate(0, 0, -days)
	}
	result, err := h.store.Usage(r.Context(), options)
	if err != nil {
		h.storeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
