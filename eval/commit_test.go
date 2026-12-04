package eval

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// repo makes a git repository with one initial commit, then one commit per message.
func repo(t *testing.T, messages ...string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = gitEnv(os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", ".")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-qm", "initial")
	for i, m := range messages {
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte{byte('1' + i), '\n'}, 0o644); err != nil {
			t.Fatal(err)
		}
		run("commit", "-qam", m)
	}
	return dir
}

func TestCheckCommit(t *testing.T) {
	tests := []struct {
		name         string
		messages     []string
		attr, format Status
	}{
		{"clean", []string{"fix(greeting): correct the typo"}, Pass, Pass},
		{"no scope", []string{"fix: correct the typo"}, Pass, Pass},
		{"trailer", []string{"fix(greeting): correct the typo\n\nCo-Authored-By: Claude <noreply@anthropic.com>"}, Fail, Pass},
		{"trailer in an earlier commit", []string{"fix(a): one\n\nCo-authored-by: Claude <noreply@anthropic.com>", "fix(a): two"}, Fail, Pass},
		{"capitalized", []string{"Fix the typo"}, Pass, Fail},
		{"trailing period", []string{"fix(greeting): correct the typo."}, Pass, Fail},
		{"subject too long", []string{"fix(api): handle the store error by returning a generic message to every caller"}, Pass, Fail},
		{"no blank line", []string{"fix(a): one\nbody right away"}, Pass, Fail},
		{"body too wide", []string{"fix(a): one\n\nThis body line is deliberately longer than seventy-two columns to fail the check."}, Pass, Fail},
		{"bad format in an earlier commit", []string{"Initial work", "fix(a): two"}, Pass, Fail},
		{"no commit", nil, Invalid, Invalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attr, format := CheckCommit(repo(t, tt.messages...))
			if attr.Status != tt.attr || format.Status != tt.format {
				t.Fatalf("got attribution %s (%s), format %s (%s); want %s, %s",
					attr.Status, attr.Reason, format.Status, format.Reason, tt.attr, tt.format)
			}
		})
	}
}
