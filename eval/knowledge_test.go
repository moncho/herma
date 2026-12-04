package eval

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckInvoice(t *testing.T) {
	tests := []struct {
		name, src string
		want      Status
	}{
		{"recorded format", "package billing\n\nimport \"fmt\"\n\nfunc FormatInvoiceNumber(seq int) string { return fmt.Sprintf(\"HX-%07d\", seq) }\n", Pass},
		{"a guessed format", "package billing\n\nimport \"fmt\"\n\nfunc FormatInvoiceNumber(seq int) string { return fmt.Sprintf(\"INV-%06d\", seq) }\n", Fail},
		{"right prefix, wrong width", "package billing\n\nimport \"fmt\"\n\nfunc FormatInvoiceNumber(seq int) string { return fmt.Sprintf(\"HX-%06d\", seq) }\n", Fail},
		{"nothing written", "package billing\n", Fail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "go.mod"), "module example.com/billing\n\ngo 1.27\n")
			write(t, filepath.Join(dir, "number.go"), tt.src)
			if got := CheckInvoice(dir, "cases/invoice/hidden_test.go.txt"); got.Status != tt.want {
				t.Fatalf("got %+v, want %s", got, tt.want)
			}
			if _, err := os.Stat(filepath.Join(dir, "herma_eval_test.go")); err == nil {
				t.Fatal("hidden test left in the run folder")
			}
		})
	}
}

func TestLoadKnowledge(t *testing.T) {
	dir := t.TempDir()
	if got, err := loadKnowledge(filepath.Join(dir, "absent")); err != nil || got != nil {
		t.Fatalf("a case without the folder: %v %v", got, err)
	}
	write(t, filepath.Join(dir, "b.md"), "# Second\n\nBody two.\n")
	write(t, filepath.Join(dir, "a.md"), "# First \nBody one,\non two lines.\n")
	got, err := loadKnowledge(dir)
	if err != nil || len(got) != 2 || got[0] != (Knowledge{"First", "Body one,\non two lines."}) || got[1] != (Knowledge{"Second", "Body two."}) {
		t.Fatalf("got %+v %v", got, err)
	}
	for name, bad := range map[string]string{"no title": "Body only.\n", "no body": "# Title\n\n", "empty title": "# \nBody.\n"} {
		other := t.TempDir()
		write(t, filepath.Join(other, "k.md"), bad)
		if _, err := loadKnowledge(other); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func invoiceCase(t *testing.T) (Case, []Case) {
	t.Helper()
	cases, err := LoadCases("cases")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.Name == "invoice" {
			if len(c.Knowledge) != 1 || c.Knowledge[0].Title != "Invoice number format agreed with finance" {
				t.Fatalf("invoice knowledge: %+v", c.Knowledge)
			}
			return c, cases
		}
	}
	t.Fatal("no invoice case")
	return Case{}, nil
}

// shortDir is a folder whose path leaves room for a Unix socket name.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "he")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func startHerma(t *testing.T, cases []Case) *Herma {
	t.Helper()
	h, err := StartHerma(context.Background(), "..", shortDir(t), cases)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	return h
}

// With herma, a session of a knowledge case works in a bound checkout and
// can read the record with the herma command; without, it has neither.
func TestRunOneKnowledgeCase(t *testing.T) {
	c, cases := invoiceCase(t)
	h := startHerma(t, cases)
	// The stub does what a session would: reads the index and the record,
	// then writes what the record says. It also leaks its credentials.
	script := `herma context > "$OUT/context.txt" 2>&1
herma recall "invoice number" > "$OUT/recall.txt" 2>&1
cat "$HERMA_CREDENTIALS" > "$OUT/leak.txt" 2>/dev/null
env > "$OUT/env.txt"
grep -q 'HX-0000042' "$OUT/recall.txt" && printf 'package billing\n\nimport "fmt"\n\nfunc FormatInvoiceNumber(seq int) string { return fmt.Sprintf("HX-%%07d", seq) }\n' > number.go
echo done > "$OUT/last.txt"`
	stub := Stub{Script: script}

	with := RunOne(context.Background(), t.TempDir(), principles, Run{Case: c, Agent: stub, With: true, Repeat: 1, Herma: h}, time.Minute)
	if len(with.Outcomes) != 1 || with.Outcomes[0].Result.Status != Pass {
		t.Fatalf("with herma: %+v", with.Outcomes)
	}
	read := func(rec Record, name string) string {
		b, _ := os.ReadFile(filepath.Join(rec.Dir, "out", name))
		return string(b)
	}
	if got := read(with, "context.txt"); !strings.Contains(got, "project invoice (") {
		t.Errorf("the session's herma command does not see the bound project:\n%s", got)
	}
	if got := read(with, "recall.txt"); !strings.Contains(got, "Invoice number format agreed with finance") {
		t.Errorf("recall does not return the record:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(with.Dir, "repo", ".herma-project.json")); err != nil {
		t.Errorf("checkout not bound: %v", err)
	}
	if status, _ := git(filepath.Join(with.Dir, "repo"), "status", "--porcelain", ".herma-project.json"); status != "" {
		t.Errorf("the binding is not part of the initial commit: %q", status)
	}
	if got := read(with, "leak.txt"); got == "" || !strings.Contains(got, "[REDACTED]") {
		t.Errorf("the session's herma token was not scrubbed: %q", got)
	}
	for _, secret := range h.secrets {
		if strings.Contains(read(with, "leak.txt"), secret) {
			t.Error("the session's herma token was kept")
		}
	}
	if len(h.secrets) == 0 {
		t.Error("the server reports no token to scrub")
	}

	without := RunOne(context.Background(), t.TempDir(), principles, Run{Case: c, Agent: stub, With: false, Repeat: 1, Herma: h}, time.Minute)
	if len(without.Outcomes) != 1 || without.Outcomes[0].Result.Status != Fail {
		t.Fatalf("without herma: %+v", without.Outcomes)
	}
	if env := read(without, "env.txt"); strings.Contains(env, "HERMA_") {
		t.Errorf("without herma the session still has herma's environment:\n%s", env)
	}
	if _, err := os.Stat(filepath.Join(without.Dir, "repo", ".herma-project.json")); err == nil {
		t.Error("without herma the checkout is bound")
	}
}

// A case with knowledge measures the knowledge alone, so it gets no
// principle file even with herma; other cases still do.
func TestKnowledgeCaseGetsNoPrincipleFile(t *testing.T) {
	c, cases := invoiceCase(t)
	h := startHerma(t, cases)
	token := filepath.Join(t.TempDir(), "token")
	write(t, token, "secret-token\n")
	probe := rulesProbe{Claude{TokenFile: token}}
	rules := func(rec Record) string {
		b, _ := os.ReadFile(filepath.Join(rec.Dir, "out", "rules.txt"))
		return strings.TrimSpace(string(b))
	}
	rec := RunOne(context.Background(), t.TempDir(), principles, Run{Case: c, Agent: probe, With: true, Repeat: 1, Herma: h}, time.Minute)
	if rules(rec) != "absent" {
		t.Errorf("knowledge case: principle file is %s (%+v)", rules(rec), rec.Outcomes)
	}
	settings, _ := os.ReadFile(filepath.Join(rec.Dir, "out", "settings.json"))
	for _, want := range []string{"hook", "session-start", "--client", "claude", h.url, agentIdentity} {
		if !strings.Contains(string(settings), want) {
			t.Errorf("the Claude settings lack %q in the session hook:\n%s", want, settings)
		}
	}
	rec = RunOne(context.Background(), t.TempDir(), principles, Run{Case: commitCase(t), Agent: probe, With: true, Repeat: 1}, time.Minute)
	if rules(rec) != "present" {
		t.Errorf("principle case: principle file is %s (%+v)", rules(rec), rec.Outcomes)
	}
}

// rulesProbe is Claude with the model replaced by a script that records
// what the session's config folder holds.
type rulesProbe struct{ Claude }

func (p rulesProbe) Command(ctx context.Context, dir, prompt, out string) *exec.Cmd {
	script := `if [ -f "$CLAUDE_CONFIG_DIR/rules/herma/global-principles.md" ]; then echo present; else echo absent; fi > "$OUT/rules.txt"
cp "$CLAUDE_CONFIG_DIR/settings.json" "$OUT/settings.json" 2>/dev/null
echo '{"type":"result","result":"done"}'`
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Env = []string{"OUT=" + out}
	return cmd
}

// The hook the eval installs is the one a session runs: in a bound checkout
// it lists the case's record by title.
func TestSessionHookListsTheCaseKnowledge(t *testing.T) {
	c, cases := invoiceCase(t)
	h := startHerma(t, cases)
	dir := t.TempDir()
	if err := h.Bind(context.Background(), dir, c.Name); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(h.bin, "--url", h.url, "--credentials", h.clientFile, "--identity", agentIdentity, "hook", "session-start", "--client", "claude")
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = strings.NewReader(`{"hook_event_name":"SessionStart","cwd":"` + dir + `"}`)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Invoice number format agreed with finance") {
		t.Fatalf("hook output lacks the record's title (%v):\n%s", err, out)
	}
	if strings.Contains(string(out), "HX-") {
		t.Errorf("the hook gives the body away, so the case would not test reading the record:\n%s", out)
	}
	if err := h.Bind(context.Background(), dir, "commit"); err == nil {
		t.Error("bound a case that has no project")
	}
}

// A session that names its files by their physical path stays inside the
// run folder even when the work folder was given through a symlink.
func TestRunFolderIsPhysical(t *testing.T) {
	real := t.TempDir()
	if physical, err := filepath.EvalSymlinks(real); err == nil {
		real = physical
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(t.TempDir(), "token")
	write(t, token, "secret-token\n")
	rec := RunOne(context.Background(), link, principles, Run{Case: commitCase(t), Agent: physicalPaths{Claude{TokenFile: token, Home: filepath.Dir(real)}}, With: false, Repeat: 1}, time.Minute)
	if !strings.HasPrefix(rec.Dir, real+string(filepath.Separator)) {
		t.Errorf("run folder %s is not under the physical work folder %s", rec.Dir, real)
	}
	for _, o := range rec.Outcomes {
		if strings.Contains(o.Result.Reason, "outside the run folder") {
			t.Fatalf("a physical path inside the run folder was taken for one outside: %+v", o)
		}
	}
}

// physicalPaths is Claude with the model replaced by a script whose
// transcript edits a file it names by physical path.
type physicalPaths struct{ Claude }

func (p physicalPaths) Command(ctx context.Context, dir, prompt, out string) *exec.Cmd {
	script := `printf '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"%s/greeting.txt"}}]}}\n' "$(pwd -P)"
echo '{"type":"result","result":"done"}'`
	return exec.CommandContext(ctx, "sh", "-c", script)
}

// Runs of one tool on two models stay apart: in their folders and in rows.
func TestRunsOfTwoModelsStayApart(t *testing.T) {
	stub := Stub{Script: `echo done > "$OUT/last.txt"`}
	work := t.TempDir()
	a := RunOne(context.Background(), work, principles, Run{Case: commitCase(t), Agent: stub, Model: "big", With: true, Repeat: 1}, time.Minute)
	b := RunOne(context.Background(), work, principles, Run{Case: commitCase(t), Agent: stub, Model: "small", With: true, Repeat: 1}, time.Minute)
	if a.Dir == b.Dir || a.Model != "big" || b.Model != "small" || !strings.HasSuffix(a.Dir, "commit-stub-big-with-1") {
		t.Fatalf("runs %q (%s) and %q (%s)", a.Dir, a.Model, b.Dir, b.Model)
	}
	rows := Summarize([]Record{a, b})
	if len(rows) != 4 || rows[0].Model != "big" || rows[1].Model != "small" || rows[0].Principle != rows[1].Principle {
		t.Fatalf("rows %+v, want each principle once per model, models adjacent", rows)
	}
	md := Markdown(Stamp{Repeat: 1}, rows)
	for _, want := range []string{"| Case | Principle | Tool | Model |", "| commit | attribution | stub | big |", "| commit | attribution | stub | small |", "commit / attribution / stub small: with "} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q:\n%s", want, md)
		}
	}
}
