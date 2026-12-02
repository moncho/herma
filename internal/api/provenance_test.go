package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moncho/herma/internal/store"
)

func reportedWrite(h http.Handler, session, model string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/v1/records", strings.NewReader(`{"kind":"note","title":"Reported"}`))
	r.Header.Set("Authorization", "Bearer "+apiTestToken)
	r.Header.Set("Content-Type", "application/json")
	if session != "" {
		r.Header.Set("Herma-Session", session)
	}
	if model != "" {
		r.Header.Set("Herma-Model", model)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestWritesKeepTheReportedSessionAndModel(t *testing.T) {
	h, s := apiTestHandler(t, nil)
	reported := reportedWrite(h, "session-a", "claude-opus-5-5")
	if reported.Code != http.StatusCreated {
		t.Fatalf("create: status = %d, body = %s", reported.Code, reported.Body.String())
	}
	var record store.Record
	if err := json.Unmarshal(reported.Body.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	history, err := s.History(context.Background(), record.ID)
	if err != nil || len(history) != 1 || history[0].Session != "session-a" || history[0].Model != "claude-opus-5-5" || history[0].Actor != "authenticated-session" {
		t.Fatalf("history = %+v, error = %v", history, err)
	}
	if plain := reportedWrite(h, "", ""); plain.Code != http.StatusCreated {
		t.Fatalf("create without headers: status = %d, body = %s", plain.Code, plain.Body.String())
	}
	changes := changesRequest(t, h, apiTestToken, "?after=0")
	if len(changes.Items) != 2 {
		t.Fatalf("changes = %+v", changes.Items)
	}
	if c := changes.Items[0]; c.Session != "session-a" || c.Model != "claude-opus-5-5" {
		t.Errorf("first change = %+v, want the reported session and model", c)
	}
	if c := changes.Items[1]; c.Session != "" || c.Model != "" {
		t.Errorf("second change = %+v, want no session or model", c)
	}
	raw := apiTestRequest(h, http.MethodGet, "/v1/changes?after=1", "", "", "Bearer "+apiTestToken, "")
	if strings.Contains(raw.Body.String(), `"session"`) || strings.Contains(raw.Body.String(), `"model"`) {
		t.Errorf("unreported session and model appear in %s", raw.Body.String())
	}
}

func TestInvalidReportedSessionOrModelIsRefused(t *testing.T) {
	h, _ := apiTestHandler(t, nil)
	assertAPIError(t, reportedWrite(h, "session-a", strings.Repeat("m", 201)), http.StatusBadRequest)
	assertAPIError(t, reportedWrite(h, "session-a", "\xff"), http.StatusBadRequest)
	if ok := reportedWrite(h, "session-a", strings.Repeat("m", 200)); ok.Code != http.StatusCreated {
		t.Fatalf("200-byte model: status = %d, body = %s", ok.Code, ok.Body.String())
	}
}
