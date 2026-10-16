// Package httperr writes OAuth-style error responses for authn handlers we own
// (the login surface and anything mounted beside the engine). It never touches
// engine types, so it stays outside the import firewall (D016 §7.13).
package httperr

import (
	"encoding/json"
	"net/http"
)

type body struct {
	Error       string `json:"error"`
	Description string `json:"error_description,omitempty"`
}

// Write emits an RFC 6749 §5.2 error body.
func Write(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body{Error: code, Description: description})
}
