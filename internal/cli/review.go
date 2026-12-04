package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/moncho/herma/internal/client"
	"github.com/moncho/herma/internal/store"
)

// review lists proposed knowledge, principles and kinds, and pending kind
// changes, the reviewer's queue. It is
// read-only, so agents and read-only identities can see what awaits review;
// with -i the reviewer decides on each item in turn.
func review(ctx context.Context, cfg config, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flags("review", stderr)
	limit := fs.Int("limit", 50, "maximum records per kind (1–200)")
	offset := fs.Int("offset", 0, "number of records to skip per kind")
	format := fs.String("format", "text", "text (readable) or json")
	interactive := fs.Bool("i", false, "reviewer: decide on each proposal in turn")
	idleDays := fs.Int("idle-days", 30, "also list accepted records neither used nor changed in this many days (0 hides them, at most 3650)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if set := supplied(fs); *interactive && (set["format"] || set["offset"] || set["idle-days"]) {
		return errors.New("review -i takes no --format, --offset or --idle-days")
	}
	if *idleDays < 0 || *idleDays > 3650 {
		return errors.New("review --idle-days must be 0–3650")
	}
	if *format != "text" && *format != "json" {
		return errors.New("review --format must be text or json")
	}
	if *limit < 1 || *limit > 200 || *offset < 0 {
		return errors.New("--limit must be 1–200 and --offset must be nonnegative")
	}
	c, err := cfg.client()
	if err != nil {
		return err
	}
	if *interactive {
		return reviewInteractive(ctx, c, stdin, stdout)
	}
	queue := map[string]json.RawMessage{}
	for key, kind := range map[string]string{"knowledge": "knowledge", "principles": "principle"} {
		query := url.Values{"kind": {kind}, "status": {"proposed"}, "limit": {strconv.Itoa(*limit)}, "offset": {strconv.Itoa(*offset)}}
		data, err := c.Do(ctx, http.MethodGet, "/v1/records", query, nil, "")
		if err != nil {
			return err
		}
		queue[key] = data
	}
	kinds, err := c.Do(ctx, http.MethodGet, "/v1/records", url.Values{"kind": {"kind"}, "status": {"proposed"}, "limit": {strconv.Itoa(*limit)}, "offset": {strconv.Itoa(*offset)}}, nil, "")
	if err != nil {
		return err
	}
	queue["kinds"] = kinds
	// accept_pending applies to accepted and retired kinds alike.
	pending, err := pendingKindChanges(ctx, c)
	if err != nil {
		return err
	}
	data, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	queue["pending_kind_changes"] = data
	unused := unusedRecords(ctx, c, *idleDays)
	if unused != nil {
		if queue["unused"], err = json.Marshal(unused); err != nil {
			return err
		}
	}
	if *format == "json" {
		return output(stdout, queue)
	}
	return reviewText(ctx, c, stdout, queue, pending, *offset, unused, *idleDays)
}

// unusedShown caps the unused records review prints; herma usage lists the rest.
const unusedShown = 10

// unusedRecords lists the accepted records that went days days without a use
// or a change, least used first. They are a prompt, not part of the queue, so
// it returns nil when days is 0 or the server cannot say, as one from before
// idle_days cannot, and review goes on without them.
func unusedRecords(ctx context.Context, c *client.Client, days int) *store.UsageResult {
	if days == 0 {
		return nil
	}
	data, err := c.Do(ctx, http.MethodGet, "/v1/usage", url.Values{"idle_days": {strconv.Itoa(days)}, "limit": {strconv.Itoa(unusedShown)}}, nil, "")
	if err != nil {
		return nil
	}
	var result store.UsageResult
	if json.Unmarshal(data, &result) != nil {
		return nil
	}
	return &result
}

// pendingKindChanges lists accepted and retired kinds whose definition change
// awaits the reviewer; accept_pending applies to both.
func pendingKindChanges(ctx context.Context, c *client.Client) ([]store.Record, error) {
	pending := []store.Record{}
	for _, status := range []string{"accepted", "retired"} {
		data, err := c.Do(ctx, http.MethodGet, "/v1/records", url.Values{"kind": {"kind"}, "status": {status}, "limit": {"200"}}, nil, "")
		if err != nil {
			return nil, err
		}
		var page store.ListResult
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, err
		}
		for _, r := range page.Items {
			if _, ok := r.Fields["pending"]; ok {
				pending = append(pending, r)
			}
		}
	}
	return pending, nil
}
