package store

import (
	"errors"
	"time"
)

var (
	ErrNotFound    = errors.New("record not found")
	ErrConflict    = errors.New("record version changed")
	ErrIdempotency = errors.New("idempotency key was already used for a different request")
	ErrForbidden   = errors.New("forbidden")
)

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// DuplicateError reports a unique field value another live record already holds.
type DuplicateError struct{ Field, ExistingID string }

func (e *DuplicateError) Error() string {
	return "fields." + e.Field + ": already used by " + e.ExistingID
}

// Role limits what an authenticated author may change.
type Role string

const (
	RoleReviewer Role = "reviewer"
	RoleAgent    Role = "agent"
	RoleReadOnly Role = "read-only"
)

func (r Role) Valid() bool { return r == RoleReviewer || r == RoleAgent || r == RoleReadOnly }

// Author is the writer of a change. The API derives Name and Role from the
// bearer token; clients cannot supply them. Session and Model are what the
// client reports about the agent behind the identity: unverified, possibly
// empty, and never used to decide what the writer may do.
type Author struct {
	Name    string
	Role    Role
	Session string
	Model   string
}

// Record is a versioned piece of knowledge. Authenticated identities, rather
// than client-provided attribution, populate CreatedBy and UpdatedBy.
type Record struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	ProjectID string   `json:"project_id,omitempty"`
	Status    string   `json:"status"`
	Priority  int      `json:"priority"`
	Owner     string   `json:"owner,omitempty"`
	Tags      []string `json:"tags"`
	// Terms are other words someone might search this record by. Recall
	// matches them; they are not part of the record's text.
	Terms     []string       `json:"terms,omitempty"`
	Links     []string       `json:"links"`
	Sources   []string       `json:"sources"`
	Fields    map[string]any `json:"fields"`
	Archived  bool           `json:"archived"`
	CreatedBy string         `json:"created_by"`
	UpdatedBy string         `json:"updated_by"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	// Set by the store when a reviewer judges a durable record; never by clients.
	ReviewedBy string     `json:"reviewed_by,omitempty"`
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`
	// Why the reviewer rejected the record; kept only while it is rejected.
	ReviewReason string `json:"review_reason,omitempty"`
	Version      int64  `json:"version"`
}

type CreateInput struct {
	Kind      string         `json:"kind"`
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	ProjectID string         `json:"project_id,omitempty"`
	Status    string         `json:"status,omitempty"`
	Priority  int            `json:"priority"`
	Owner     string         `json:"owner,omitempty"`
	Tags      []string       `json:"tags,omitempty"`
	Terms     []string       `json:"terms,omitempty"`
	Links     []string       `json:"links,omitempty"`
	Sources   []string       `json:"sources,omitempty"`
	Fields    map[string]any `json:"fields,omitempty"`
}

// An explicit version prevents a stale session from overwriting newer work.
type UpdateInput struct {
	Version   int64     `json:"version"`
	Title     *string   `json:"title,omitempty"`
	Body      *string   `json:"body,omitempty"`
	ProjectID *string   `json:"project_id,omitempty"`
	Status    *string   `json:"status,omitempty"`
	Priority  *int      `json:"priority,omitempty"`
	Owner     *string   `json:"owner,omitempty"`
	Tags      *[]string `json:"tags,omitempty"`
	Terms     *[]string `json:"terms,omitempty"`
	Links     *[]string `json:"links,omitempty"`
	Sources   *[]string `json:"sources,omitempty"`
	Archived  *bool     `json:"archived,omitempty"`
	// Fields is a patch: a value sets a field and null removes it.
	Fields        map[string]any `json:"fields,omitempty"`
	AcceptPending bool           `json:"accept_pending,omitempty"`
	// ReviewReason is the reviewer's reason, given only when rejecting.
	ReviewReason *string `json:"review_reason,omitempty"`
}

type ListOptions struct {
	Kind        string
	ProjectID   string
	Global      bool // Only records with no project.
	Status      string
	Owner       string
	Tag         string
	Query       string
	Archived    bool     // Include archived records when true.
	RecentFirst bool     // Rank by update time instead of priority, for handover notes.
	Where       []string // Field filters such as "rating>=4"; require Kind.
	Sort        string   // Up to three keys such as "-read_at,title".
	Limit       int
	Offset      int
}

type ListResult struct {
	Items  []Record `json:"items"`
	Total  int      `json:"total"`
	Limit  int      `json:"limit"`
	Offset int      `json:"offset"`
}

type Revision struct {
	Version int64     `json:"version"`
	Actor   string    `json:"actor"`
	Session string    `json:"session,omitempty"` // reported by the client
	Model   string    `json:"model,omitempty"`   // reported by the client
	Action  string    `json:"action"`
	At      time.Time `json:"at"`
	Record  Record    `json:"record"`
}
