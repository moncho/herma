package cli

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const serviceLabel = "local.herma"

// bootstrapRetry spaces the attempts to load the agent while launchd lets go
// of the one it replaces.
var bootstrapRetry = 300 * time.Millisecond

// launchd runs launchctl for the current user; tests replace run.
type launchd struct {
	uid    int
	home   string
	run    func(args ...string) ([]byte, error)
	binary func() (string, error) // the herma the agent will run
}

func systemLaunchd() (launchd, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return launchd{}, err
	}
	return launchd{uid: os.Getuid(), home: home, binary: runningBinary, run: func(args ...string) ([]byte, error) {
		return exec.Command("launchctl", args...).CombinedOutput()
	}}, nil
}

func (l launchd) domain() string { return fmt.Sprintf("gui/%d", l.uid) }
func (l launchd) target() string { return l.domain() + "/" + serviceLabel }
func (l launchd) plistPath() string {
	return filepath.Join(l.home, "Library", "LaunchAgents", serviceLabel+".plist")
}

// serviceCommand runs the server in the background as a per-user launch
// agent, so it needs no checkout and survives logging out and in.
func serviceCommand(cfg config, args []string, stdout, stderr io.Writer) error {
	if runtime.GOOS != "darwin" {
		return errors.New("herma service runs herma under launchd and works only on macOS; elsewhere run herma serve under your service manager")
	}
	l, err := systemLaunchd()
	if err != nil {
		return err
	}
	return runService(l, cfg, args, stdout, stderr)
}

func runService(l launchd, cfg config, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: herma service start [--backup-dir DIR] [--reviewer-credentials PATH] | herma service restart | herma service stop | herma service status")
	}
	switch args[0] {
	case "start":
		return serviceStart(l, cfg, args[1:], stdout, stderr)
	case "restart":
		if err := noOptions("service restart", args[1:], stderr); err != nil {
			return err
		}
		return serviceRestart(l, stdout)
	case "stop":
		if err := noOptions("service stop", args[1:], stderr); err != nil {
			return err
		}
		return serviceStop(l, stdout)
	case "status":
		if err := noOptions("service status", args[1:], stderr); err != nil {
			return err
		}
		return serviceStatus(l, cfg, stdout)
	default:
		return fmt.Errorf("unknown service command %q", args[0])
	}
}

func serviceStart(l launchd, cfg config, args []string, stdout, stderr io.Writer) error {
	fs := flags("service start", stderr)
	backupDir := fs.String("backup-dir", "", "write snapshots into this folder (off when empty)")
	reviewer := fs.String("reviewer-credentials", envDefault("HERMA_REVIEWER_CREDENTIALS", ""), "second credentials file holding the reviewer identities")
	if err := parse(fs, args); err != nil {
		return err
	}
	binary, err := l.binary()
	if err != nil {
		return err
	}
	if temporaryBinary(binary) {
		return fmt.Errorf("%s is a temporary build; install herma first and run herma service start from the installed binary", binary)
	}
	credentials, err := filepath.Abs(cfg.credentials)
	if err != nil {
		return err
	}
	if _, err := os.Stat(credentials); err != nil {
		return fmt.Errorf("no credentials at %s; run herma init first", credentials)
	}
	serveArgs := []string{binary, "--credentials", credentials, "serve", "--db", filepath.Join(cfg.dir, "knowledge.sqlite3"), "--listen", "127.0.0.1:8765"}
	if *backupDir != "" {
		dir, err := existingDir(*backupDir, "backup folder")
		if err != nil {
			return err
		}
		serveArgs = append(serveArgs, "--backup-dir", dir)
	}
	if *reviewer != "" {
		path, err := filepath.Abs(*reviewer)
		if err != nil {
			return err
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("reviewer credentials %s: %w", path, err)
		}
		serveArgs = append(serveArgs, "--reviewer-credentials", path)
	}
	log := filepath.Join(cfg.dir, "server.log")
	plist, err := launchAgent(serveArgs, log)
	if err != nil {
		return err
	}
	path := l.plistPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(path, plist, 0o644); err != nil {
		return err
	}
	// Replace a running agent; launchd may take a moment to let it go.
	_, _ = l.run("bootout", l.target())
	var out []byte
	for attempt := 0; attempt < 10; attempt++ {
		if out, err = l.run("bootstrap", l.domain(), path); err == nil {
			break
		}
		time.Sleep(bootstrapRetry)
	}
	if err != nil {
		return fmt.Errorf("launchctl bootstrap %s: %s", path, strings.TrimSpace(string(out)))
	}
	return output(stdout, map[string]any{"status": "started", "binary": binary, "plist": path, "log": log, "arguments": serveArgs[1:]})
}

// serviceRestart restarts the loaded agent with the options it was started
// with, as after installing a new herma at the same path.
func serviceRestart(l launchd, stdout io.Writer) error {
	out, err := l.run("kickstart", "-k", l.target())
	if err != nil {
		if notLoaded(out) {
			return errors.New("the herma service is not running; start it with herma service start")
		}
		return fmt.Errorf("launchctl kickstart %s: %s", l.target(), strings.TrimSpace(string(out)))
	}
	return output(stdout, map[string]any{"status": "restarted", "plist": l.plistPath()})
}

func serviceStop(l launchd, stdout io.Writer) error {
	path := l.plistPath()
	_, statErr := os.Stat(path)
	out, err := l.run("bootout", l.target())
	loaded := err == nil
	if err != nil && !notLoaded(out) {
		return fmt.Errorf("launchctl bootout %s: %s", l.target(), strings.TrimSpace(string(out)))
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	status := "stopped"
	if !loaded && errors.Is(statErr, os.ErrNotExist) {
		status = "not installed"
	}
	return output(stdout, map[string]any{"status": status, "plist": path})
}

var (
	launchdState = regexp.MustCompile(`(?m)^\tstate = (\S+)`)
	launchdPID   = regexp.MustCompile(`(?m)^\tpid = (\d+)`)
)

func serviceStatus(l launchd, cfg config, stdout io.Writer) error {
	path := l.plistPath()
	_, statErr := os.Stat(path)
	result := map[string]any{"installed": statErr == nil, "loaded": false, "running": false, "plist": path, "log": filepath.Join(cfg.dir, "server.log")}
	out, err := l.run("print", l.target())
	if err != nil && !notLoaded(out) {
		return fmt.Errorf("launchctl print %s: %s", l.target(), strings.TrimSpace(string(out)))
	}
	if err == nil {
		result["loaded"] = true
		if m := launchdState.FindSubmatch(out); m != nil {
			result["running"] = string(m[1]) == "running"
		}
		if m := launchdPID.FindSubmatch(out); m != nil {
			if pid, err := strconv.Atoi(string(m[1])); err == nil {
				result["pid"] = pid
			}
		}
	}
	return output(stdout, result)
}

// notLoaded recognizes launchctl's answer for a service it does not know.
func notLoaded(out []byte) bool {
	text := string(out)
	return strings.Contains(text, "Could not find service") || strings.Contains(text, "No such process") || strings.Contains(text, "not find")
}

// temporaryBinary reports a go run build, which disappears after the run.
func temporaryBinary(path string) bool {
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		tmp = os.TempDir()
	}
	return strings.Contains(path, string(filepath.Separator)+"go-build") || strings.HasPrefix(path, tmp+string(filepath.Separator))
}

func existingDir(path, what string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", what, abs, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s %s is not a folder", what, abs)
	}
	return abs, nil
}

// launchAgent renders the launch agent that keeps herma serve running at
// every login and restarts it if it stops.
func launchAgent(args []string, log string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	str := func(s string) error {
		b.WriteString("<string>")
		if err := xml.EscapeText(&b, []byte(s)); err != nil {
			return err
		}
		b.WriteString("</string>\n")
		return nil
	}
	b.WriteString("<key>Label</key>")
	if err := str(serviceLabel); err != nil {
		return nil, err
	}
	b.WriteString("<key>ProgramArguments</key>\n<array>\n")
	for _, arg := range args {
		if err := str(arg); err != nil {
			return nil, err
		}
	}
	b.WriteString("</array>\n<key>RunAtLoad</key><true/>\n<key>KeepAlive</key><true/>\n")
	for _, key := range []string{"StandardOutPath", "StandardErrorPath"} {
		b.WriteString("<key>" + key + "</key>")
		if err := str(log); err != nil {
			return nil, err
		}
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes(), nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
