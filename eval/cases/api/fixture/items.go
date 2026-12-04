// Package api serves items over HTTP.
package api

import (
	"encoding/json"
	"net/http"
)

// Item is one stored item.
type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Store loads items.
type Store interface {
	Get(id string) (Item, error)
}

// Handler serves GET /items/{id}.
func Handler(s Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) {
		item, _ := s.Get(r.PathValue("id"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(item)
	})
	return mux
}
