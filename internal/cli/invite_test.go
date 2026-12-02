package cli

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moncho/herma/internal/api"
	"github.com/moncho/herma/internal/store"
)

func TestInviteAndJoinSetUpAnotherMachine(t *testing.T) {
	cleanEnv(t)
	home := withClaudeHome(t)
	serverDir, clientDir := t.TempDir(), t.TempDir()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + listener.Addr().String()

	// On the server machine.
	t.Setenv("HERMA_DIR", serverDir)
	if out, err := runCLI(t, "init"); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if _, err := runCLI(t, "identity", "add", "boss", "--role", "reviewer", "--invite", url); err == nil {
		t.Fatal("a reviewer was invited")
	}
	if _, err := runCLI(t, "identity", "add", "laptop", "--invite", "not a url"); err == nil {
		t.Fatal("an invite without a usable address was made")
	}
	// Off a terminal, as when an agent runs it, no invite is printed and no
	// identity is made.
	if out, err := runCLI(t, "identity", "add", "laptop", "--invite", url); err == nil || strings.Contains(string(out), invitePrefix) {
		t.Fatalf("invite printed off a terminal: %v %s", err, out)
	}
	if credentials, err := loadCredentials(filepath.Join(serverDir, "credentials.json")); err != nil || len(credentials) != 2 {
		t.Fatalf("a refused invite changed the identities: %v %v", credentials, err)
	}
	previous := writesToTerminal
	t.Cleanup(func() { writesToTerminal = previous })
	writesToTerminal = func(io.Writer) bool { return true }
	out, err := runCLI(t, "identity", "add", "laptop", "--invite", url+"/")
	if err != nil {
		t.Fatalf("identity add --invite: %v %s", err, out)
	}
	var added map[string]string
	if err := json.Unmarshal(out, &added); err != nil || !strings.HasPrefix(added["invite"], invitePrefix) {
		t.Fatalf("invite output %s: %v", out, err)
	}
	serverCredentials, err := loadCredentials(filepath.Join(serverDir, "credentials.json"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	server := &http.Server{Handler: api.NewHandler(db, apiIdentities(serverCredentials))}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	// On the other machine, which has its own data folder.
	t.Setenv("HERMA_DIR", clientDir)
	if _, err := runCLIWithInput(t, strings.NewReader(added["invite"][:len(added["invite"])-4]+"\n"), "join"); err == nil {
		t.Fatal("a damaged invite was accepted")
	}
	stranger, err := encodeInvite(invite{URL: url, Identity: "laptop", Token: strings.Repeat("x", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "join", stranger); err == nil {
		t.Fatal("an invite the server does not know was accepted")
	}
	// A real token, but the server knows it by another name.
	mislabelled, err := encodeInvite(invite{URL: url, Identity: "laptop", Token: serverCredentials["local-agent"].Token})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "join", mislabelled); err == nil || !strings.Contains(err.Error(), "local-agent") {
		t.Fatalf("an invite naming the wrong identity: %v", err)
	}
	if _, err := os.Stat(filepath.Join(clientDir, "credentials.json")); !os.IsNotExist(err) {
		t.Fatalf("a refused invite wrote credentials: %v", err)
	}

	joined, err := runCLIWithInput(t, strings.NewReader(added["invite"]+"\n"), "join")
	if err != nil {
		t.Fatalf("join: %v %s", err, joined)
	}
	var result struct {
		Identity    string            `json:"identity"`
		URL         string            `json:"url"`
		Credentials map[string]string `json:"credentials"`
	}
	if err := json.Unmarshal([]byte(joined), &result); err != nil || result.Identity != "laptop" || result.URL != url || result.Credentials["status"] != "created" {
		t.Fatalf("join output %s: %v", joined, err)
	}
	clientCredentials, err := loadCredentials(filepath.Join(clientDir, "credentials.json"))
	if err != nil || len(clientCredentials) != 1 || clientCredentials["laptop"].Token != serverCredentials["laptop"].Token {
		t.Fatalf("client credentials %v: %v", clientCredentials, err)
	}
	settings, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || !strings.Contains(string(settings), url) || !strings.Contains(string(settings), "laptop") {
		t.Fatalf("hook settings %s: %v", settings, err)
	}
	if again, err := runCLI(t, "join", added["invite"]); err != nil || !strings.Contains(string(again), `"kept"`) {
		t.Fatalf("second join: %v %s", err, again)
	}
}
