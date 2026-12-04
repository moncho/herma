// Package cli implements herma's JSON-oriented command line interface.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/moncho/herma/internal/client"
	"github.com/moncho/herma/internal/store"
	"github.com/moncho/herma/internal/version"
)

// defaultIdentity is an agent so that commands run without flags, including
// by agent sessions, can never approve knowledge.
const defaultIdentity = "local-agent"

const usage = `herma: shared memory for agent sessions. Agents propose knowledge and
principles; the reviewer accepts them; sessions load what was accepted.

Usage: herma [global flags] COMMAND [options]

Global flags (before the command) and their environment defaults:
  --url URL           HERMA_URL          http://127.0.0.1:8765
  --credentials PATH  HERMA_CREDENTIALS  credentials.json in HERMA_DIR (~/.config/herma)
  --identity NAME     HERMA_IDENTITY     local-agent
  --socket PATH       HERMA_SOCKET       herma.sock next to the credentials file
                      HERMA_TOKEN        bearer token instead of a credentials file;
                                         cannot be combined with an identity
                      HERMA_SESSION      the agent session behind the identity, and
                      HERMA_MODEL        its model; sent with requests and stored
                                         with writes, unverified

Records
  create --kind KIND --title TITLE [--body TEXT]   Create a record
  get ID [--format text|json]                      Show a record
  update ID --version N [fields]                   Change a record; --archived true|false
  history ID                                       Show a record's revisions
  list [--kind KIND] [--q TEXT] [--format text]    List and filter records

Session memory
  context [--project ID]                           Compact context for a session
  recall "words" [--project ID]                    Search accepted knowledge and principles
  principles [--project ID]                        Accepted principles as markdown
  usage [--project ID] [--format text|json]        How often agents recalled or fetched accepted records
  usage --idle-days N                              Only records neither used nor changed in N days
  watch [--kind KIND] [--project ID] [--after N]   Print record changes as they happen, one JSON line each
  status                                           Binding, identity, versions, queue and backup age

Review (reviewer identity, local socket only)
  review [--format text|json] [--idle-days N]      Show what is waiting for review, and unused records
  review -i                                        Accept, reject or skip items one by one
  accept ID@VERSION [ID@VERSION ...]               Accept proposals at the version herma review showed
  accept NEW@VERSION --replaces OLD                Accept NEW, then mark OLD superseded
  reject ID [ID ...] [--reason TEXT]               Reject records, proposed or accepted

Custom kinds
  kind list                                        Kinds with status and pending changes
  kind propose NAME --file PATH                    Propose a kind from a JSON definition
  kind change ID --file PATH                       Propose a change to an accepted kind
  schema                                           Record kinds and fields as JSON
  export                                           Every record with its history

Setup and server
  setup [--backup-dir DIR]                         Init, start the service and install the hook
  init                                             Create owner and local-agent credentials
  uninstall                                        Undo setup; keeps your identities and records
  identity add NAME [--role ROLE]                  Add an identity (agent, read-only, reviewer)
  identity add NAME --invite URL                   Add one and print an invite for another machine
  join [INVITE]                                    Join a server from an invite (pasted on stdin)
  identity revoke NAME                             Remove an identity
  whoami                                           Show the identity and role in use
  version                                          Show the herma version
  upgrade [--check] [--version vX.Y.Z]             Install a release build over this binary
  project bind [--project ID] [--dir PATH]         Bind a checkout, creating its project if needed
  hook install --client claude|codex|both          Install the user-level session hook
  hook session-start [--client claude|codex]       Run as the session hook
  hook refresh [--seen STATE]                      Report principles changed since STATE
  serve [--db PATH] [--listen HOST:PORT]           Run the server
  service start|restart|stop|status                Run the server in the background (macOS)
  backup status                                    Show automatic snapshot status
  restore SNAPSHOT|DIR [--db PATH]                 Restore a snapshot (server stopped)

Fields for create and update: --title, --body, --body-file, --project, --status,
--priority, --owner, --tags, --terms, --links, --sources, --field NAME=VALUE,
--fields-file PATH.
Lists are comma-separated; updates send only the fields given.

COMMAND --help lists every option (for update: update ID --help). Results are JSON on
stdout; context, review and usage print text, and list and get do with --format text. Errors go to stderr.
Writes accept --request-id KEY for safe retries.
`

type config struct {
	endpoint, credentials, identity, socket string
	dir                                     string // data folder; see dataDir
	identitySelected, urlSelected           bool
}

// dataDir returns the folder holding herma's credentials, database, socket and
// Claude Code plugin: HERMA_DIR, or ~/.config/herma.
func dataDir() (string, error) {
	if dir := os.Getenv("HERMA_DIR"); dir != "" {
		return filepath.Abs(dir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder for herma's data (or set HERMA_DIR): %w", err)
	}
	return filepath.Join(home, ".config", "herma"), nil
}

func envDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func flags(name string, out io.Writer) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(out)
	return f
}

// Run executes one command. The caller prints returned errors and supplies a
// cancellation context; serve shuts down gracefully when that context ends.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	return RunWithInput(ctx, args, os.Stdin, stdout, stderr)
}

// RunWithInput also accepts hook event input, making the same command usable by
// both agent clients without a shell script or another runtime dependency.
func RunWithInput(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	err := run(ctx, args, stdin, stdout, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	var cfg config
	var err error
	if cfg.dir, err = dataDir(); err != nil {
		return err
	}
	f := flags("herma", stderr)
	f.StringVar(&cfg.endpoint, "url", envDefault("HERMA_URL", "http://127.0.0.1:8765"), "knowledge base server URL")
	f.StringVar(&cfg.credentials, "credentials", envDefault("HERMA_CREDENTIALS", filepath.Join(cfg.dir, "credentials.json")), "credentials JSON path")
	f.StringVar(&cfg.identity, "identity", envDefault("HERMA_IDENTITY", defaultIdentity), "authenticated identity")
	f.StringVar(&cfg.socket, "socket", envDefault("HERMA_SOCKET", ""), "Unix socket path; defaults to herma.sock next to the credentials file")
	f.Usage = func() { fmt.Fprint(stderr, usage) }
	if err := f.Parse(args); err != nil {
		return err
	}
	cfg.identitySelected = os.Getenv("HERMA_IDENTITY") != ""
	cfg.urlSelected = os.Getenv("HERMA_URL") != ""
	f.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "identity":
			cfg.identitySelected = true
		case "url":
			cfg.urlSelected = true
		}
	})
	args = f.Args()
	if len(args) == 0 || args[0] == "help" {
		_, err := io.WriteString(stdout, usage)
		return err
	}
	command, rest := args[0], args[1:]
	switch command {
	case "init":
		if err := noOptions(command, rest, stderr); err != nil {
			return err
		}
		if err := initCredentials(cfg.credentials); err != nil {
			return err
		}
		return output(stdout, map[string]string{"status": "created", "reviewer": "owner", "agent": "local-agent", "credentials": cfg.credentials})
	case "identity":
		return identityCommand(cfg, rest, stdout, stderr)
	case "version":
		if err := noOptions(command, rest, stderr); err != nil {
			return err
		}
		_, err := io.WriteString(stdout, "herma "+version.Version+"\n")
		return err
	case "upgrade":
		return upgrade(ctx, cfg, rest, stdout, stderr)
	case "whoami":
		if err := noOptions(command, rest, stderr); err != nil {
			return err
		}
		return cfg.request(ctx, stdout, http.MethodGet, "/v1/whoami", nil, nil, "")
	case "backup":
		return backupCommand(ctx, cfg, rest, stdout, stderr)
	case "restore":
		return restore(cfg, rest, stdout, stderr)
	case "serve":
		return serve(ctx, cfg, rest, stderr)
	case "service":
		return serviceCommand(cfg, rest, stdout, stderr)
	case "setup":
		return setupCommand(ctx, cfg, rest, stdout, stderr)
	case "uninstall":
		return uninstallCommand(cfg, rest, stdout, stderr)
	case "join":
		return joinCommand(ctx, cfg, rest, stdin, stdout, stderr)
	case "create":
		return create(ctx, cfg, rest, stdout, stderr)
	case "update":
		return update(ctx, cfg, rest, stdout, stderr)
	case "list":
		return list(ctx, cfg, rest, stdout, stderr)
	case "project":
		return bindProject(ctx, cfg, rest, stdout, stderr)
	case "kind":
		return kindCommand(ctx, cfg, rest, stdout, stderr)
	case "review":
		return review(ctx, cfg, rest, stdin, stdout, stderr)
	case "accept":
		return accept(ctx, cfg, rest, stdout, stderr)
	case "reject":
		return reject(ctx, cfg, rest, stdout, stderr)
	case "status":
		return statusCommand(ctx, cfg, rest, stdout, stderr)
	case "hook":
		return hook(ctx, cfg, rest, stdin, stdout, stderr)
	case "get":
		return get(ctx, cfg, rest, stdout, stderr)
	case "history":
		if len(rest) != 1 || strings.HasPrefix(rest[0], "-") {
			return errors.New("usage: herma [global flags] history ID")
		}
		return cfg.request(ctx, stdout, http.MethodGet, "/v1/records/"+url.PathEscape(rest[0])+"/history", nil, nil, "")
	case "context":
		return projectContextCommand(ctx, cfg, rest, stdout, stderr)
	case "recall":
		return recallCommand(ctx, cfg, rest, stdout, stderr)
	case "principles":
		return principlesCommand(ctx, cfg, rest, stdout, stderr)
	case "usage":
		return usageCommand(ctx, cfg, rest, stdout, stderr)
	case "watch":
		return watchCommand(ctx, cfg, rest, stdout, stderr)
	case "schema", "export":
		if err := noOptions(command, rest, stderr); err != nil {
			return err
		}
		return cfg.request(ctx, stdout, http.MethodGet, "/v1/"+command, nil, nil, "")
	default:
		return fmt.Errorf("unknown command %q; run herma help", command)
	}
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q; command flags must follow the command and global flags must precede it", fs.Arg(0))
	}
	return nil
}

func noOptions(name string, args []string, stderr io.Writer) error {
	return parse(flags(name, stderr), args)
}

func output(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

func (cfg config) request(ctx context.Context, stdout io.Writer, method, path string, query url.Values, input any, requestID string) error {
	c, err := cfg.client()
	if err != nil {
		return err
	}
	if (method == http.MethodPost || method == http.MethodPatch) && requestID == "" {
		requestID, err = randomID()
		if err != nil {
			return err
		}
	}
	data, err := c.Do(ctx, method, path, query, input, requestID)
	if err != nil {
		return writeError(err, requestID)
	}
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, data, "", "  "); err != nil {
		return err
	}
	formatted.WriteByte('\n')
	_, err = stdout.Write(formatted.Bytes())
	return writeError(err, requestID)
}

// socketPath is shared by herma serve and reviewer clients so that both find the
// same socket beside the credentials file by default.
func (cfg config) socketPath() (string, error) {
	path := cfg.socket
	if path == "" {
		path = filepath.Join(filepath.Dir(cfg.credentials), "herma.sock")
	}
	return filepath.Abs(path)
}

func (cfg config) client() (*client.Client, error) {
	c, err := cfg.connect()
	if err != nil {
		return nil, err
	}
	c.Report(os.Getenv("HERMA_SESSION"), os.Getenv("HERMA_MODEL"))
	return c, nil
}

func (cfg config) connect() (*client.Client, error) {
	token := os.Getenv("HERMA_TOKEN")
	if token != "" && cfg.identitySelected {
		return nil, errors.New("HERMA_TOKEN cannot be combined with --identity or HERMA_IDENTITY; unset HERMA_TOKEN to use a named identity, or remove the identity settings to use the token")
	}
	if token == "" {
		credentials, err := loadCredentials(cfg.credentials)
		if err != nil {
			return nil, err
		}
		entry, ok := credentials[cfg.identity]
		if !ok {
			return nil, fmt.Errorf("identity %q is not in the credentials file", cfg.identity)
		}
		if entry.Role == store.RoleReviewer {
			socket, err := cfg.socketPath()
			if err != nil {
				return nil, err
			}
			return client.NewSocket(socket, entry.Token)
		}
		token = entry.Token
	}
	return client.New(cfg.endpoint, token)
}

func writeError(err error, requestID string) error {
	if err != nil && requestID != "" {
		return fmt.Errorf("%w; request ID %q (reuse with --request-id and the same arguments when retrying this write)", err, requestID)
	}
	return err
}

type fields struct {
	title, body, bodyFile, project, status, owner, tags, terms, links, sources, requestID string
	priority                                                                              int
	fieldValues                                                                           fieldFlags
	fieldsFile                                                                            string
}

// repeatedFlag collects every value of a repeatable string flag.
type repeatedFlag []string

func (r *repeatedFlag) String() string { return strings.Join(*r, ", ") }

func (r *repeatedFlag) Set(value string) error {
	*r = append(*r, value)
	return nil
}

// fieldFlags collects repeated --field name=value flags. An empty value
// removes the field on update.
type fieldFlags map[string]any

func (f *fieldFlags) String() string { return "" }

func (f *fieldFlags) Set(value string) error {
	name, v, ok := strings.Cut(value, "=")
	if !ok || name == "" {
		return errors.New("--field must be name=value")
	}
	if *f == nil {
		*f = fieldFlags{}
	}
	if v == "" {
		(*f)[name] = nil
	} else {
		(*f)[name] = v
	}
	return nil
}

func (v *fields) register(fs *flag.FlagSet) {
	fs.StringVar(&v.title, "title", "", "record title")
	fs.StringVar(&v.body, "body", "", "record text, including multiline text")
	fs.StringVar(&v.bodyFile, "body-file", "", "read UTF-8 body from this file")
	fs.StringVar(&v.project, "project", "", "project record ID; create defaults to the binding for tasks, feedback, notes and custom kinds; empty clears it on update")
	fs.StringVar(&v.status, "status", "", "record status; see herma schema")
	fs.IntVar(&v.priority, "priority", 0, "record priority; see herma schema")
	fs.StringVar(&v.owner, "owner", "", "task owner; empty clears it on update")
	fs.StringVar(&v.tags, "tags", "", "comma-separated tags; empty clears them on update")
	fs.StringVar(&v.terms, "terms", "", "comma-separated other words someone might search this record by; recall matches them; empty clears them on update")
	fs.StringVar(&v.links, "links", "", "comma-separated related record IDs")
	fs.StringVar(&v.sources, "sources", "", "comma-separated source references or URLs")
	fs.StringVar(&v.requestID, "request-id", "", "idempotency key; defaults to a new random key")
	fs.Var(&v.fieldValues, "field", "typed field as name=value (repeatable); lists are comma-separated; name= removes it on update")
	fs.StringVar(&v.fieldsFile, "fields-file", "", "JSON object of typed fields (create) or a field patch (update)")
}

// readFields returns the typed fields from --field or --fields-file.
func (v *fields) readFields(set map[string]bool) (map[string]any, error) {
	if set["field"] && set["fields-file"] {
		return nil, errors.New("use either --field or --fields-file, not both")
	}
	if set["fields-file"] {
		data, err := os.ReadFile(v.fieldsFile)
		if err != nil {
			return nil, fmt.Errorf("read fields file: %w", err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
			return nil, errors.New("fields file must hold one JSON object")
		}
		return fields, nil
	}
	if len(v.fieldValues) == 0 {
		return nil, nil
	}
	return map[string]any(v.fieldValues), nil
}

func supplied(fs *flag.FlagSet) map[string]bool {
	result := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { result[f.Name] = true })
	return result
}

func (v *fields) readBody(set map[string]bool) error {
	if set["body-file"] {
		if set["body"] {
			return errors.New("use either --body or --body-file, not both")
		}
		f, err := os.Open(v.bodyFile)
		if err != nil {
			return fmt.Errorf("open body file: %w", err)
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, (64<<10)+1))
		if err != nil {
			return fmt.Errorf("read body file: %w", err)
		}
		v.body = string(data)
	}
	if len(v.body) > 64<<10 || !utf8.ValidString(v.body) {
		return errors.New("body must be valid UTF-8 and at most 64 KiB")
	}
	return nil
}

func csv(value string) []string {
	result := make([]string, 0)
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}

func create(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	fs := flags("create", stderr)
	v := fields{}
	v.register(fs)
	kind := fs.String("kind", "", "record kind (required); see herma schema")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *kind == "" || v.title == "" {
		return errors.New("create requires --kind and --title")
	}
	if err := v.readBody(supplied(fs)); err != nil {
		return err
	}
	fieldValues, err := v.readFields(supplied(fs))
	if err != nil {
		return err
	}
	for name, value := range fieldValues {
		if value == nil {
			return fmt.Errorf("--field %s= has no value; omit the field on create", name)
		}
	}
	if !supplied(fs)["project"] && store.ProjectByDefault(*kind) {
		if v.project, err = boundProject(); err != nil {
			return err
		}
	}
	input := store.CreateInput{Kind: *kind, Title: v.title, Body: v.body, ProjectID: v.project, Status: v.status, Priority: v.priority, Owner: v.owner, Tags: csv(v.tags), Terms: csv(v.terms), Links: csv(v.links), Sources: csv(v.sources), Fields: fieldValues}
	return cfg.request(ctx, stdout, http.MethodPost, "/v1/records", nil, input, v.requestID)
}

func update(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New("usage: herma [global flags] update ID --version N [fields]")
	}
	id := args[0]
	fs := flags("update", stderr)
	v := fields{}
	v.register(fs)
	version := fs.Int64("version", 0, "current record version (required)")
	archived := fs.String("archived", "", "true to archive, false to restore")
	acceptPending := fs.Bool("accept-pending", false, "reviewer: accept a kind's pending definition change")
	reason := fs.String("reason", "", "reviewer: why the record is rejected (with --status rejected)")
	if err := parse(fs, args[1:]); err != nil {
		return err
	}
	set := supplied(fs)
	if !set["version"] || *version < 1 {
		return errors.New("update requires --version with the record's current positive version")
	}
	if err := v.readBody(set); err != nil {
		return err
	}
	input := store.UpdateInput{Version: *version}
	if set["title"] {
		input.Title = &v.title
	}
	if set["body"] || set["body-file"] {
		input.Body = &v.body
	}
	if set["project"] {
		input.ProjectID = &v.project
	}
	if set["status"] {
		input.Status = &v.status
	}
	if set["reason"] {
		input.ReviewReason = reason
	}
	if set["priority"] {
		input.Priority = &v.priority
	}
	if set["owner"] {
		input.Owner = &v.owner
	}
	if set["tags"] {
		value := csv(v.tags)
		input.Tags = &value
	}
	if set["terms"] {
		value := csv(v.terms)
		input.Terms = &value
	}
	if set["links"] {
		value := csv(v.links)
		input.Links = &value
	}
	if set["sources"] {
		value := csv(v.sources)
		input.Sources = &value
	}
	if set["archived"] {
		if *archived != "true" && *archived != "false" {
			return errors.New("--archived must be true or false")
		}
		value := *archived == "true"
		input.Archived = &value
	}
	if set["field"] || set["fields-file"] {
		patch, err := v.readFields(set)
		if err != nil {
			return err
		}
		input.Fields = patch
	}
	if *acceptPending {
		input.AcceptPending = true
	}
	mutable := false
	for name := range set {
		if name != "version" && name != "request-id" {
			mutable = true
		}
	}
	if !mutable {
		return errors.New("update requires at least one field to change")
	}
	return cfg.request(ctx, stdout, http.MethodPatch, "/v1/records/"+url.PathEscape(id), nil, input, v.requestID)
}

func list(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	fs := flags("list", stderr)
	stringsByQuery := make(map[string]*string)
	for _, key := range []string{"kind", "status", "owner", "tag", "q"} {
		stringsByQuery[key] = fs.String(key, "", "filter by "+key)
	}
	stringsByQuery["project_id"] = fs.String("project", "", "project record ID")
	global := fs.Bool("global", false, "only records without a project")
	archived := fs.Bool("include-archived", false, "include archived records")
	limit := fs.Int("limit", 50, "maximum records to return (1–200)")
	offset := fs.Int("offset", 0, "number of records to skip")
	var where repeatedFlag
	fs.Var(&where, "where", "field filter such as 'rating>=4' (repeatable; requires --kind); quote it in the shell")
	sortSpec := fs.String("sort", "", "sort keys such as -read_at,title (up to 3; '-' for descending)")
	format := fs.String("format", "json", "json, or text for one line per record")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *format != "text" && *format != "json" {
		return errors.New("list --format must be text or json")
	}
	if *global && *stringsByQuery["project_id"] != "" {
		return errors.New("--global and --project cannot be combined")
	}
	if *limit < 1 || *limit > 200 || *offset < 0 {
		return errors.New("--limit must be 1–200 and --offset must be nonnegative")
	}
	query := url.Values{"limit": {strconv.Itoa(*limit)}, "offset": {strconv.Itoa(*offset)}}
	for key, value := range stringsByQuery {
		if *value != "" {
			query.Set(key, *value)
		}
	}
	if len(where) > 0 {
		query["where"] = where
	}
	if *sortSpec != "" {
		query.Set("sort", *sortSpec)
	}
	if *global {
		query.Set("global", "true")
	}
	if *archived {
		query.Set("include_archived", "true")
	}
	if *format == "json" {
		return cfg.request(ctx, stdout, http.MethodGet, "/v1/records", query, nil, "")
	}
	c, err := cfg.client()
	if err != nil {
		return err
	}
	data, err := c.Do(ctx, http.MethodGet, "/v1/records", query, nil, "")
	if err != nil {
		return err
	}
	var page store.ListResult
	if err := json.Unmarshal(data, &page); err != nil {
		return err
	}
	return listText(stdout, page, *offset)
}

// get prints one record, as JSON or as text for a person.
func get(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New("usage: herma [global flags] get ID [--format text|json]")
	}
	fs := flags("get", stderr)
	format := fs.String("format", "json", "json, or text for a person")
	if err := parse(fs, args[1:]); err != nil {
		return err
	}
	if *format != "text" && *format != "json" {
		return errors.New("get --format must be text or json")
	}
	if *format == "json" {
		return cfg.request(ctx, stdout, http.MethodGet, "/v1/records/"+url.PathEscape(args[0]), nil, nil, "")
	}
	c, err := cfg.client()
	if err != nil {
		return err
	}
	r, err := getRecord(ctx, c, args[0])
	if err != nil {
		return err
	}
	return recordText(stdout, r, projectNames(ctx, c)(r.ProjectID))
}

func identityCommand(cfg config, args []string, stdout, stderr io.Writer) error {
	usage := errors.New("usage: herma [global flags] identity add NAME [--role agent|read-only|reviewer] [--client-file PATH | --invite URL] | identity revoke NAME")
	if len(args) < 2 || strings.HasPrefix(args[1], "-") {
		return usage
	}
	name := args[1]
	switch args[0] {
	case "add":
		fs := flags("identity add", stderr)
		role := fs.String("role", string(store.RoleAgent), "reviewer, agent, or read-only")
		clientFile := fs.String("client-file", "", "also write a new credentials file holding only this identity, for a client on another machine")
		inviteURL := fs.String("invite", "", "also print an invite for another machine that reaches the server at this URL; herma join takes it there")
		if err := parse(fs, args[2:]); err != nil {
			return err
		}
		if *clientFile != "" && *inviteURL != "" {
			return errors.New("identity add takes --client-file or --invite, not both")
		}
		if *inviteURL != "" {
			if store.Role(*role) == store.RoleReviewer {
				return errors.New("a reviewer cannot be invited: reviewer tokens work only on the server's local socket")
			}
			if _, err := client.New(*inviteURL, "unused"); err != nil {
				return fmt.Errorf("--invite: %w", err)
			}
			if !writesToTerminal(stdout) {
				return errors.New("an invite holds the identity's token, so herma prints it only to a terminal; run this command yourself in a terminal")
			}
		}
		if err := addIdentity(cfg.credentials, name, store.Role(*role), *clientFile); err != nil {
			return err
		}
		result := map[string]string{"status": "created", "identity": name, "role": *role, "credentials": cfg.credentials, "message": "The running server loads new identities within a few seconds."}
		if *clientFile != "" {
			result["client_file"] = *clientFile
			result["message"] += " Move the client file to the other machine privately and delete it here."
		}
		if *inviteURL != "" {
			line, err := inviteFor(cfg.credentials, name, *inviteURL)
			if err != nil {
				return err
			}
			result["invite"] = line
			result["message"] += " On the other machine, run herma join and paste the invite. It holds the token: send it privately, and revoke the identity if it leaks."
		}
		return output(stdout, result)
	case "revoke":
		if len(args) != 2 {
			return usage
		}
		lastReviewer, err := revokeIdentity(cfg.credentials, name)
		if err != nil {
			return err
		}
		message := "The running server stops accepting this token within a few seconds."
		if lastReviewer {
			message = "This file has no reviewer left. The running server applies the change only if another credentials file it reads (--reviewer-credentials) holds a reviewer; otherwise it keeps the previous identities and logs why."
		}
		return output(stdout, map[string]string{"status": "revoked", "identity": name, "credentials": cfg.credentials, "message": message})
	default:
		return usage
	}
}

// identityRole returns the role of the selected named identity.
func (cfg config) identityRole() (store.Role, error) {
	credentials, err := loadCredentials(cfg.credentials)
	if err != nil {
		return "", err
	}
	entry, ok := credentials[cfg.identity]
	if !ok {
		return "", fmt.Errorf("identity %q is not in the credentials file", cfg.identity)
	}
	return entry.Role, nil
}
