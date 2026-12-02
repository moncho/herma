package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeLaunchd answers launchctl from a table keyed by its first argument and
// records every call.
type fakeLaunchd struct {
	calls   [][]string
	answers map[string]struct {
		out string
		err error
	}
}

func (f *fakeLaunchd) launchd(t *testing.T, binary string) launchd {
	t.Helper()
	return launchd{uid: 501, home: t.TempDir(), binary: func() (string, error) { return binary, nil }, run: func(args ...string) ([]byte, error) {
		f.calls = append(f.calls, args)
		a := f.answers[args[0]]
		return []byte(a.out), a.err
	}}
}

func (f *fakeLaunchd) answer(command, out string, err error) {
	if f.answers == nil {
		f.answers = map[string]struct {
			out string
			err error
		}{}
	}
	f.answers[command] = struct {
		out string
		err error
	}{out, err}
}

func serviceConfig(t *testing.T, withCredentials bool) config {
	t.Helper()
	dir := t.TempDir()
	cfg := config{credentials: filepath.Join(dir, "credentials.json"), dir: dir}
	if withCredentials {
		if err := os.WriteFile(cfg.credentials, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

func runServiceJSON(t *testing.T, l launchd, cfg config, args ...string) (map[string]any, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := runService(l, cfg, args, &stdout, &stderr); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("output %s: %v", stdout.String(), err)
	}
	return result, nil
}

func TestServiceStartWritesTheAgentAndLoadsIt(t *testing.T) {
	f := &fakeLaunchd{}
	f.answer("bootout", "Boot-out failed: 3: No such process", errors.New("exit 3"))
	l := f.launchd(t, "/opt/herma/bin/herma")
	cfg := serviceConfig(t, true)
	backups := filepath.Join(t.TempDir(), "R&D backups")
	if err := os.Mkdir(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	result, err := runServiceJSON(t, l, cfg, "start", "--backup-dir", backups)
	if err != nil {
		t.Fatal(err)
	}
	if result["status"] != "started" || result["plist"] != l.plistPath() {
		t.Fatalf("result = %v", result)
	}
	want := [][]string{{"bootout", "gui/501/local.herma"}, {"bootstrap", "gui/501", l.plistPath()}}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("launchctl calls = %v, want %v", f.calls, want)
	}
	plist, err := os.ReadFile(l.plistPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"<key>Label</key><string>local.herma</string>",
		"<string>/opt/herma/bin/herma</string>\n<string>--credentials</string>\n<string>" + cfg.credentials + "</string>\n<string>serve</string>",
		"<string>" + filepath.Join(cfg.dir, "knowledge.sqlite3") + "</string>",
		"<string>--backup-dir</string>\n<string>" + strings.ReplaceAll(backups, "&", "&amp;") + "</string>",
		"<key>KeepAlive</key><true/>",
		"<key>StandardErrorPath</key><string>" + filepath.Join(cfg.dir, "server.log") + "</string>",
	} {
		if !strings.Contains(string(plist), part) {
			t.Errorf("plist lacks %q:\n%s", part, plist)
		}
	}
	if lint, err := exec.LookPath("plutil"); err == nil {
		if out, err := exec.Command(lint, "-lint", l.plistPath()).CombinedOutput(); err != nil {
			t.Fatalf("plutil -lint: %v %s", err, out)
		}
	}
}

func TestServiceStartRefusesWhatCannotRun(t *testing.T) {
	defer func(d time.Duration) { bootstrapRetry = d }(bootstrapRetry)
	bootstrapRetry = 0
	f := &fakeLaunchd{}
	if _, err := runServiceJSON(t, f.launchd(t, "/opt/herma/bin/herma"), serviceConfig(t, false), "start"); err == nil || !strings.Contains(err.Error(), "herma init") {
		t.Fatalf("without credentials: %v", err)
	}
	temporary := filepath.Join(os.TempDir(), "go-build123", "b001", "exe", "herma")
	if _, err := runServiceJSON(t, f.launchd(t, temporary), serviceConfig(t, true), "start"); err == nil || !strings.Contains(err.Error(), "temporary build") {
		t.Fatalf("go run build: %v", err)
	}
	if _, err := runServiceJSON(t, f.launchd(t, "/opt/herma/bin/herma"), serviceConfig(t, true), "start", "--backup-dir", filepath.Join(t.TempDir(), "missing")); err == nil || !strings.Contains(err.Error(), "backup folder") {
		t.Fatalf("missing backup folder: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("refused starts called launchctl: %v", f.calls)
	}
	f.answer("bootstrap", "Bootstrap failed: 5: Input/output error", errors.New("exit 5"))
	if _, err := runServiceJSON(t, f.launchd(t, "/opt/herma/bin/herma"), serviceConfig(t, true), "start"); err == nil || !strings.Contains(err.Error(), "Input/output error") {
		t.Fatalf("failed bootstrap: %v", err)
	}
}

func TestServiceStopUnloadsAndRemovesTheAgent(t *testing.T) {
	f := &fakeLaunchd{}
	l := f.launchd(t, "/opt/herma/bin/herma")
	cfg := serviceConfig(t, true)
	if _, err := runServiceJSON(t, l, cfg, "start"); err != nil {
		t.Fatal(err)
	}
	result, err := runServiceJSON(t, l, cfg, "stop")
	if err != nil || result["status"] != "stopped" {
		t.Fatalf("stop: %v %v", result, err)
	}
	if _, err := os.Stat(l.plistPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("plist left behind: %v", err)
	}
	f.answer("bootout", `Boot-out failed: 113: Could not find specified service`, errors.New("exit 113"))
	if result, err := runServiceJSON(t, l, cfg, "stop"); err != nil || result["status"] != "not installed" {
		t.Fatalf("second stop: %v %v", result, err)
	}
	f.answer("bootout", "Boot-out failed: 1: Operation not permitted", errors.New("exit 1"))
	if _, err := runServiceJSON(t, l, cfg, "stop"); err == nil || !strings.Contains(err.Error(), "not permitted") {
		t.Fatalf("refused stop: %v", err)
	}
}

func TestServiceRestartKeepsTheAgentAsItIs(t *testing.T) {
	f := &fakeLaunchd{}
	l := f.launchd(t, "/opt/herma/bin/herma")
	cfg := serviceConfig(t, true)
	result, err := runServiceJSON(t, l, cfg, "restart")
	if err != nil || result["status"] != "restarted" {
		t.Fatalf("restart: %v %v", result, err)
	}
	if want := [][]string{{"kickstart", "-k", "gui/501/local.herma"}}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("launchctl calls = %v, want %v", f.calls, want)
	}
	if _, err := os.Stat(l.plistPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restart wrote an agent: %v", err)
	}
	f.answer("kickstart", "Could not find service \"local.herma\" in domain for user gui: 501", errors.New("exit 113"))
	if _, err := runServiceJSON(t, l, cfg, "restart"); err == nil || !strings.Contains(err.Error(), "herma service start") {
		t.Fatalf("restart without a service: %v", err)
	}
}

func TestServiceStatusReadsLaunchd(t *testing.T) {
	f := &fakeLaunchd{}
	l := f.launchd(t, "/opt/herma/bin/herma")
	cfg := serviceConfig(t, true)
	f.answer("print", "Bad request.\nCould not find service \"local.herma\" in domain for user gui: 501\n", errors.New("exit 113"))
	result, err := runServiceJSON(t, l, cfg, "status")
	if err != nil || result["installed"] != false || result["loaded"] != false || result["running"] != false {
		t.Fatalf("not installed: %v %v", result, err)
	}
	if _, err := runServiceJSON(t, l, cfg, "start"); err != nil {
		t.Fatal(err)
	}
	f.answer("print", "gui/501/local.herma = {\n\tactive count = 1\n\tpath = /x\n\tstate = running\n\tpid = 4242\n\tendpoints = {\n\t\tstate = active\n\t}\n}\n", nil)
	result, err = runServiceJSON(t, l, cfg, "status")
	if err != nil || result["installed"] != true || result["running"] != true || result["pid"] != float64(4242) {
		t.Fatalf("running: %v %v", result, err)
	}
	f.answer("print", "gui/501/local.herma = {\n\tstate = not running\n}\n", nil)
	if result, _ := runServiceJSON(t, l, cfg, "status"); result["loaded"] != true || result["running"] != false || result["pid"] != nil {
		t.Fatalf("stopped: %v", result)
	}
}
