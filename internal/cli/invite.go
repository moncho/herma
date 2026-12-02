package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/moncho/herma/internal/client"
	"github.com/moncho/herma/internal/store"
)

const invitePrefix = "herma-invite:"

// writesToTerminal reports whether w is a terminal, where a person reads it;
// invites, which hold a token, are printed nowhere else. Tests replace it.
var writesToTerminal = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// invite is what another machine needs to join: the address it reaches the
// server at and an agent or read-only identity with its token. The line is a
// secret: anyone holding it can act as that identity until it is revoked.
type invite struct {
	URL      string `json:"url"`
	Identity string `json:"identity"`
	Token    string `json:"token"`
}

func encodeInvite(in invite) (string, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	return invitePrefix + base64.RawURLEncoding.EncodeToString(data), nil
}

func decodeInvite(line string) (invite, error) {
	var in invite
	encoded, ok := strings.CutPrefix(strings.TrimSpace(line), invitePrefix)
	if !ok {
		return in, errors.New("not a herma invite: it starts with " + invitePrefix)
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return in, errors.New("the invite is damaged; copy the whole line again")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		return in, errors.New("the invite is damaged; copy the whole line again")
	}
	if !identityPattern.MatchString(in.Identity) || strings.TrimSpace(in.Token) == "" {
		return in, errors.New("the invite is damaged; copy the whole line again")
	}
	if _, err := client.New(in.URL, in.Token); err != nil {
		return in, fmt.Errorf("the invite's address: %w", err)
	}
	return in, nil
}

// inviteFor reads back the token addIdentity just wrote and turns it into an
// invite line for url.
func inviteFor(credentialsPath, name, url string) (string, error) {
	credentials, err := loadCredentials(credentialsPath)
	if err != nil {
		return "", err
	}
	entry, ok := credentials[name]
	if !ok {
		return "", fmt.Errorf("identity %q is not in %s", name, credentialsPath)
	}
	line, err := encodeInvite(invite{URL: strings.TrimRight(url, "/"), Identity: name, Token: entry.Token})
	if err != nil {
		return "", err
	}
	if _, err := decodeInvite(line); err != nil {
		return "", err
	}
	return line, nil
}

// joinCommand sets this machine up as a client from an invite: it checks
// the invite against the server, keeps the identity in the credentials file
// and installs the session hook with the server's address and identity.
func joinCommand(ctx context.Context, cfg config, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if os.Getenv("HERMA_TOKEN") != "" {
		return errors.New("herma join writes a credentials file; unset HERMA_TOKEN first")
	}
	var line string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		line, args = args[0], args[1:]
	}
	fs := flags("join", stderr)
	if err := parse(fs, args); err != nil {
		return err
	}
	if line == "" {
		read, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		line = read
	}
	in, err := decodeInvite(line)
	if err != nil {
		return err
	}

	c, err := client.New(in.URL, in.Token)
	if err != nil {
		return err
	}
	data, err := c.Do(ctx, http.MethodGet, "/v1/whoami", nil, nil, "")
	if err != nil {
		return fmt.Errorf("check the invite with the server at %s: %w", in.URL, err)
	}
	var who struct {
		Identity string     `json:"identity"`
		Role     store.Role `json:"role"`
	}
	if err := json.Unmarshal(data, &who); err != nil {
		return err
	}
	if who.Identity != in.Identity || who.Role == store.RoleReviewer || !who.Role.Valid() {
		return fmt.Errorf("the server knows this token as %q (%s), not as agent identity %q", who.Identity, who.Role, in.Identity)
	}

	status, err := keepIdentity(cfg.credentials, in.Identity, credential{Token: in.Token, Role: who.Role})
	if err != nil {
		return err
	}
	result := map[string]any{"identity": in.Identity, "role": who.Role, "url": in.URL, "credentials": map[string]string{"path": cfg.credentials, "status": status}}

	clients, err := installedClients()
	if err != nil {
		return err
	}
	if clients == "" || who.Role != store.RoleAgent {
		result["hook"] = map[string]string{"status": "skipped", "next": "install Claude Code or Codex, then run herma --url " + in.URL + " --identity " + in.Identity + " hook install --client claude|codex"}
	} else {
		joined := cfg
		joined.endpoint, joined.identity = in.URL, in.Identity
		joined.urlSelected, joined.identitySelected = true, true
		var hook bytes.Buffer
		if err := installHook(joined, []string{"--client", clients}, &hook, stderr); err != nil {
			return fmt.Errorf("install the session hook: %w", err)
		}
		result["hook"] = json.RawMessage(hook.Bytes())
	}
	result["next"] = fmt.Sprintf("For your own commands here, set HERMA_URL=%s and HERMA_IDENTITY=%s.", in.URL, in.Identity)
	return output(stdout, result)
}

// keepIdentity puts name in the credentials file, creating a private one when
// there is none. The same entry again changes nothing; a different token for
// the same name is refused rather than replaced.
func keepIdentity(path, name string, entry credential) (string, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return "", fmt.Errorf("create credential directory: %w", err)
		}
		credentials := map[string]credential{name: entry}
		if err := validateCredentials(credentials); err != nil {
			return "", err
		}
		return "created", createCredentials(path, credentials)
	} else if err != nil {
		return "", err
	}
	status := "added"
	err := updateCredentials(path, func(credentials map[string]credential) error {
		if current, ok := credentials[name]; ok {
			if current.Token != entry.Token {
				return fmt.Errorf("%s already holds identity %q with another token; revoke one or use another data folder (HERMA_DIR)", path, name)
			}
			status = "kept"
			return nil
		}
		credentials[name] = entry
		return nil
	})
	return status, err
}
