package contract

import "net/http"

// Principal is the verified identity the PEP authorizes (036c §3.5).
// v1 carries the subject only: the session id IS the session cookie value
// (resolver.go:36-43 → GetFresh(id)) — a live credential that must never be
// copied into logs or audit payloads. If M3.5's decision audit needs the sid,
// it widens this struct in its own design (rule 10: second use).
type Principal struct {
	Subject string // directory user id — the catalog's principal id
}

// PrincipalResolver turns a request's verified carrier into a Principal.
// Contract (deny-closed):
//   - (nil, nil) ⇒ no live principal      ⇒ the PEP answers 401
//   - (nil, err) ⇒ resolution fault       ⇒ the PEP answers 401 (logged; never fail-open)
//   - (p, nil)   ⇒ authenticated principal ⇒ the PEP proceeds to Check
type PrincipalResolver interface {
	ResolvePrincipal(r *http.Request) (*Principal, error)
}
