package eval

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/moncho/herma/internal/api"
	"github.com/moncho/herma/internal/store"
)

type scenarioServer struct {
	db          *store.Store
	clients     []*Herma
	close       func()
	mu          sync.Mutex
	metrics     []Coordination
	responses   []Delivery
	markedNotes []string
	markedTasks []string
}

func (s *scenarioServer) counts(i int) *Coordination {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.metrics[i]
	return &m
}

// Only the agent API is needed. Each repetition gets a private database
// and each step a distinct agent credential. No reviewer endpoint exists.
func startScenarioServer(ctx context.Context, tmp, module string, c Case, marker string) (*scenarioServer, error) {
	return openScenarioServer(ctx, tmp, module, c, marker, "")
}

// A prepopulated branch database already contains the original project.
func openScenarioServer(ctx context.Context, tmp, module string, c Case, marker, project string) (*scenarioServer, error) {
	bin := filepath.Join(tmp, "herma")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/herma")
	build.Dir = module
	if b, err := build.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build herma: %w: %s", err, firstLine(string(b)))
	}
	s := &scenarioServer{metrics: make([]Coordination, len(c.Scenario.steps))}
	var ids []api.Identity
	projects := map[string]string{}
	for _, step := range c.Scenario.steps {
		name := "eval-" + step.name
		token := rand.Text() + rand.Text()
		ids = append(ids, api.Identity{Name: name, Role: store.RoleAgent, Token: token})
		file := filepath.Join(tmp, name+".json")
		data, err := json.Marshal(map[string]map[string]string{name: {"role": "agent", "token": token}})
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, data, 0600); err != nil {
			return nil, err
		}
		s.clients = append(s.clients, &Herma{bin: bin, identity: name, clientFile: file, projects: projects, secrets: []string{token}})
	}
	db, err := store.Open(filepath.Join(tmp, "eval.db"))
	if err != nil {
		return nil, err
	}
	s.db = db
	handler := api.NewHandler(db, ids)
	serve := func(source string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			observe := false
			s.mu.Lock()
			for i, id := range ids {
				if r.Header.Get("Authorization") != "Bearer "+id.Token {
					continue
				}
				observe = marker != "" && id.Name == "eval-fix" && r.Method == "GET"
				switch {
				case r.Method == "GET" && r.URL.Path == "/v1/context":
					s.metrics[i].ContextRequests++
				case r.Method == "POST" && r.URL.Path == "/v1/records":
					s.metrics[i].CreateRequests++
				}
			}
			s.mu.Unlock()
			if !observe {
				handler.ServeHTTP(w, r)
				return
			}
			// Keep the response body in memory only for this request. A successful
			// API read does not imply the CLI displayed the same bytes to Claude.
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, r)
			if rr.Code == http.StatusOK {
				endpoint := r.URL.Path
				if f := r.URL.Query().Get("format"); f != "" {
					endpoint += "?format=" + f
				}
				d := Delivery{Source: source, Endpoint: endpoint, Marker: bytes.Contains(rr.Body.Bytes(), []byte(marker))}
				s.mu.Lock()
				for _, id := range s.markedNotes {
					if bytes.Contains(rr.Body.Bytes(), []byte(id)) {
						d.Notes = append(d.Notes, id)
					}
				}
				for _, id := range s.markedTasks {
					if bytes.Contains(rr.Body.Bytes(), []byte(id)) {
						d.Tasks = append(d.Tasks, id)
					}
				}
				s.responses = append(s.responses, d)
				s.mu.Unlock()
			}
			for k, v := range rr.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rr.Code)
			_, _ = w.Write(rr.Body.Bytes())
		}))
	}
	srv := serve("client")
	s.close = func() { srv.Close(); db.Close() }
	if marker != "" {
		hook := serve("session-hook")
		for _, h := range s.clients {
			h.hookURL = hook.URL
		}
		s.close = func() { hook.Close(); srv.Close(); db.Close() }
	}
	for _, h := range s.clients {
		h.url = srv.URL
	}
	if project != "" {
		projects[c.Name] = project
		return s, nil
	}
	h := s.clients[0]
	id, err := h.create(ctx, "--url", h.url, "--credentials", h.clientFile, "--identity", h.identity, "create", "--kind", "project", "--title", c.Name, "--status", "active")
	if err != nil {
		s.close()
		return nil, err
	}
	projects[c.Name] = id
	s.mu.Lock()
	s.metrics[0] = Coordination{}
	s.mu.Unlock()
	return s, nil
}

func (s *scenarioServer) deliveries() []Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Delivery(nil), s.responses...)
}
