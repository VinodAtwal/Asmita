//go:build integration

package main

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn"
)

// 035 §4 R1–R6: the token/JWKS security drill over the real composition. The
// rotation calls go through the same cross-process path the CLI uses (system
// pool + audit.NewStore, grace = AccessTokenTTL), and every assertion reads
// what a relying party actually fetches from /keys — lives in cmd/asmita
// because only the composition root may import both modules (D016 §7.13).

type drillJWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type drillJWKS struct {
	Keys []drillJWK `json:"keys"`
}

func (j drillJWKS) hasKid(kid string) bool {
	for _, k := range j.Keys {
		if k.Kid == kid {
			return true
		}
	}
	return false
}

// algKid returns the first kid published for an algorithm family ("" when the
// family is absent).
func (j drillJWKS) algKid(alg string) string {
	kids := j.algKids(alg)
	if len(kids) == 0 {
		return ""
	}
	return kids[0]
}

// algKids returns every kid published for an algorithm family, in key-set
// order — the set comparison R3 uses to prove a scoped rotation left the other
// family byte-identical (a single "first kid" check could not tell "unchanged"
// from "rotated, old key still retiring alongside the new one").
func (j drillJWKS) algKids(alg string) []string {
	var out []string
	for _, k := range j.Keys {
		if k.Alg == alg {
			out = append(out, k.Kid)
		}
	}
	return out
}

func (j drillJWKS) algs() map[string]bool {
	out := make(map[string]bool, len(j.Keys))
	for _, k := range j.Keys {
		out[k.Alg] = true
	}
	return out
}

// fetchJWKS returns the tenant's published key set plus the raw body (R4 leaks
// the raw body, not the parsed shape).
func (e *oidcEnv) fetchJWKS(t *testing.T, disc discovery) (drillJWKS, string) {
	t.Helper()
	rec := e.do(http.MethodGet, pathOf(t, disc.JWKSURI), nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("jwks status=%d body=%s", rec.Code, rec.Body.String())
	}
	var j drillJWKS
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
		t.Fatalf("jwks decode: %v body=%s", err, rec.Body.String())
	}
	return j, rec.Body.String()
}

// rotate runs the production rotation path exactly as the CLI wires it
// (cmd/asmita/authn.go runRotateSigningKey): system pool, the real audit
// recorder, grace = AccessTokenTTL (15m).
func (e *oidcEnv) rotate(t *testing.T, alg string, force bool) []string {
	t.Helper()
	kids, err := authn.RotateSigningKey(context.Background(), e.sys,
		tenancy.Tenant{ID: e.tenantID, Region: e.region}, testMaster,
		alg, force, 15*time.Minute, audit.NewStore(e.sys))
	if err != nil {
		t.Fatalf("rotate (alg=%q force=%v): %v", alg, force, err)
	}
	return kids
}

// seedRS256 makes a second algorithm family live (035 R3): family-scoped
// Generate mints only the RS256 row — the env's EdDSA row stays untouched.
func (e *oidcEnv) seedRS256(t *testing.T) {
	t.Helper()
	if err := authn.Seed(context.Background(), e.sys, authn.SeedConfig{
		Tenant:     tenancy.Tenant{ID: e.tenantID, Region: e.region},
		SigningAlg: "RS256",
	}, testMaster); err != nil {
		t.Fatalf("seed RS256 family: %v", err)
	}
}

func jwsAlgKid(t *testing.T, token string) (alg, kid string) {
	t.Helper()
	header, _, _ := jwsSegments(t, token)
	var h struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(decodeSegment(t, header), &h); err != nil {
		t.Fatalf("jws header: %v", err)
	}
	return h.Alg, h.Kid
}

func kidOfJWS(t *testing.T, token string) string {
	t.Helper()
	_, kid := jwsAlgKid(t, token)
	return kid
}

// verifyJWS is the RP-side contract: the token verifies against the tenant's
// PUBLISHED key set. It returns (rather than fails on) a lookup miss because
// R2 asserts exactly that failure ("kid not in key set").
func (e *oidcEnv) verifyJWS(t *testing.T, disc discovery, token string) error {
	t.Helper()
	header, payload, sig := jwsSegments(t, token)
	alg, kid := jwsAlgKid(t, token)
	jwks, _ := e.fetchJWKS(t, disc)

	var pub any
	for _, k := range jwks.Keys {
		if k.Kid != kid {
			continue
		}
		switch k.Kty {
		case "OKP":
			raw, err := base64.RawURLEncoding.DecodeString(k.X)
			if err != nil || len(raw) != ed25519.PublicKeySize {
				t.Fatalf("jwks kid %q: bad Ed25519 x (err=%v len=%d)", kid, err, len(raw))
			}
			pub = ed25519.PublicKey(raw)
		case "RSA":
			nb, errN := base64.RawURLEncoding.DecodeString(k.N)
			eb, errE := base64.RawURLEncoding.DecodeString(k.E)
			if errN != nil || errE != nil || len(nb) == 0 || len(eb) == 0 {
				t.Fatalf("jwks kid %q: bad RSA n/e (n=%v e=%v)", kid, errN, errE)
			}
			eInt := 0
			for _, b := range eb {
				eInt = eInt<<8 | int(b)
			}
			pub = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: eInt}
		default:
			t.Fatalf("jwks kid %q: unexpected kty %q", kid, k.Kty)
		}
	}
	if pub == nil {
		return fmt.Errorf("kid not in key set: %q", kid)
	}

	sigRaw, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return fmt.Errorf("decode signature: %w", err)
	}
	switch alg {
	case "EdDSA":
		if !ed25519.Verify(pub.(ed25519.PublicKey), []byte(header+"."+payload), sigRaw) {
			return errors.New("ed25519 signature mismatch")
		}
	case "RS256":
		sum := sha256.Sum256([]byte(header + "." + payload))
		if err := rsa.VerifyPKCS1v15(pub.(*rsa.PublicKey), crypto.SHA256, sum[:], sigRaw); err != nil {
			return fmt.Errorf("rs256 signature mismatch: %w", err)
		}
	default:
		t.Fatalf("verifyJWS: unsupported alg %q", alg)
	}
	return nil
}

// loginIDToken drives one full sign-in (A1→A2→A5) and returns the id_token the
// client receives — the token whose kid names the key that signed it.
func (e *oidcEnv) loginIDToken(t *testing.T, disc discovery) string {
	t.Helper()
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	return decodeTokens(t, e.exchangeCode(t, disc, webClientID, verifier, code)).IDToken
}

// 035 R1 — grace-rotation continuity: the first JWKS fetch after a grace
// rotation serves BOTH the retiring and the new key (no RP ever hits a missing
// kid), the pre-rotation token keeps verifying, and new signatures move to the
// new active key immediately.
func TestRotationGraceContinuity(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)

	id1 := e.loginIDToken(t, disc)
	k1 := kidOfJWS(t, id1)
	if k1 == "" {
		t.Fatal("id_token carries no kid")
	}
	jwks1, _ := e.fetchJWKS(t, disc)
	if !jwks1.hasKid(k1) {
		t.Fatalf("pre-rotation JWKS missing the signing kid %q", k1)
	}

	kids := e.rotate(t, "", false)
	if len(kids) != 1 || kids[0] == k1 {
		t.Fatalf("grace rotate kids = %v, want exactly one new kid (was %q)", kids, k1)
	}

	// First fetch after rotation: BOTH keys, immediately (Q1=A: no cache window).
	jwks2, _ := e.fetchJWKS(t, disc)
	if !jwks2.hasKid(k1) {
		t.Errorf("grace rotation dropped the retiring kid %q from the first JWKS fetch", k1)
	}
	if !jwks2.hasKid(kids[0]) {
		t.Errorf("first JWKS fetch after rotation missing the new kid %q", kids[0])
	}

	// The pre-rotation token still verifies — its key is still published.
	if err := e.verifyJWS(t, disc, id1); err != nil {
		t.Errorf("pre-rotation id_token must verify during grace: %v", err)
	}

	// A new login signs with the new active key and verifies against it.
	id2 := e.loginIDToken(t, disc)
	if got := kidOfJWS(t, id2); got != kids[0] {
		t.Errorf("post-rotation id_token kid = %q, want new active %q", got, kids[0])
	}
	if err := e.verifyJWS(t, disc, id2); err != nil {
		t.Errorf("post-rotation id_token must verify: %v", err)
	}
}

// 035 R2 — forced containment: -force retires the outgoing key immediately, so
// the first JWKS fetch no longer publishes it and a pre-rotation token stops
// verifying with "kid not in key set" — while fresh signatures keep working.
func TestRotationForceContainment(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)

	id1 := e.loginIDToken(t, disc)
	k1 := kidOfJWS(t, id1)

	kids := e.rotate(t, "", true)
	if len(kids) != 1 || kids[0] == k1 {
		t.Fatalf("forced rotate kids = %v, want exactly one new kid (was %q)", kids, k1)
	}

	jwks, _ := e.fetchJWKS(t, disc)
	if jwks.hasKid(k1) {
		t.Fatalf("forced rotation still publishes the retired kid %q", k1)
	}

	err := e.verifyJWS(t, disc, id1)
	if err == nil || !strings.Contains(err.Error(), "kid not in key set") {
		t.Fatalf("pre-force id_token verification err = %v, want kid not in key set", err)
	}

	id2 := e.loginIDToken(t, disc)
	if got := kidOfJWS(t, id2); got != kids[0] {
		t.Errorf("post-force id_token kid = %q, want %q", got, kids[0])
	}
	if err := e.verifyJWS(t, disc, id2); err != nil {
		t.Errorf("post-force id_token must verify: %v", err)
	}
}

// 035 R3 — family-scoped rotation over the wire: -alg RS256 rotates only the
// RSA family; the EdDSA kid is untouched, JWKS keeps publishing both families,
// and the key set's alg values cover both.
func TestRotationFamilyScoped(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)
	e.seedRS256(t)

	before, rawBefore := e.fetchJWKS(t, disc)
	edBefore := before.algKids("EdDSA")
	rsBefore := before.algKid("RS256")
	if len(edBefore) != 1 || rsBefore == "" {
		t.Fatalf("two families not live: EdDSA=%v RS256=%q (jwks=%s)", edBefore, rsBefore, rawBefore)
	}

	kids := e.rotate(t, "RS256", false)
	if len(kids) != 1 {
		t.Fatalf("RS256-scoped rotate kids = %v, want exactly 1", kids)
	}

	after, _ := e.fetchJWKS(t, disc)
	// EdDSA was not touched: its whole kid set is byte-identical (a scoped
	// rotation must neither mint nor retire a key in the other family).
	if edAfter := after.algKids("EdDSA"); len(edAfter) != 1 || edAfter[0] != edBefore[0] {
		t.Errorf("EdDSA family changed by an RS256-scoped rotation: before=%v after=%v", edBefore, edAfter)
	}
	// The RS256 family actually rotated: a NEW kid exists and the first JWKS
	// fetch after the rotation publishes it (the old one may still ride along
	// in retiring state — that is R1's grace, not this axis).
	if kids[0] == rsBefore {
		t.Errorf("RS256 kid not rotated: still %q", rsBefore)
	}
	if !after.hasKid(kids[0]) {
		t.Errorf("JWKS missing the rotated RS256 kid %q", kids[0])
	}
	algs := after.algs()
	if !algs["EdDSA"] || !algs["RS256"] {
		t.Errorf("JWKS alg set = %v, want both EdDSA and RS256", algs)
	}
}

// 035 R4 — JWKS content & key-id hygiene: what a relying party fetches is
// public material only — an identifiable, unique kid per key, an allow-listed
// alg, use=sig, and no private-field or certificate spill in the raw body.
func TestJWKSHygiene(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)
	e.seedRS256(t) // both families → a multi-key set

	jwks, raw := e.fetchJWKS(t, disc)
	for _, leak := range []string{`"d":`, `"p":`, `"k":`, "certificate_pem"} {
		if strings.Contains(raw, leak) {
			t.Errorf("JWKS body leaks %s: %s", leak, raw)
		}
	}
	allowed := map[string]bool{
		"EdDSA": true, "RS256": true, "RS384": true, "RS512": true,
		"ES256": true, "ES384": true, "ES512": true,
	}
	if len(jwks.Keys) < 2 {
		t.Errorf("JWKS holds %d keys, want both families", len(jwks.Keys))
	}
	seen := make(map[string]bool, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kid == "" {
			t.Error("JWKS key without kid")
		}
		if !allowed[k.Alg] {
			t.Errorf("kid %q alg %q not in the allow-list", k.Kid, k.Alg)
		}
		if k.Use != "sig" {
			t.Errorf("kid %q use = %q, want sig", k.Kid, k.Use)
		}
		if seen[k.Kid] {
			t.Errorf("duplicate kid %q in the key set", k.Kid)
		}
		seen[k.Kid] = true
	}
}

// 035 R5 (Q3=A) — one rotation appends exactly one in-tx audit row: system
// actor, tenant entity, and a metadata-only payload of exactly the four
// declared keys. Kids are public identifiers (RFC 7517 §4.5); nothing else —
// and certainly no key material — may appear.
func TestRotationAuditRow(t *testing.T) {
	e := newOIDCEnv(t)
	const action = "authn.signing_key.rotated"
	const countQ = `SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action=$2`

	before := e.countAudit(t, countQ, e.tenantID, action)
	kids := e.rotate(t, "", false)
	if len(kids) != 1 {
		t.Fatalf("all-family rotate kids = %v, want 1 (single family live)", kids)
	}
	if got := e.countAudit(t, countQ, e.tenantID, action); got != before+1 {
		t.Fatalf("rotation audit rows = %d, want exactly %d (one new row)", got, before+1)
	}

	var actor, subject string
	var payload []byte
	if err := e.owner.QueryRow(context.Background(),
		`SELECT actor, subject, payload FROM audit.audit_log
		  WHERE tenant_id=$1 AND action=$2
		  ORDER BY occurred_at DESC LIMIT 1`, e.tenantID, action).
		Scan(&actor, &subject, &payload); err != nil {
		t.Fatalf("read rotation audit row: %v", err)
	}
	if actor != "system" {
		t.Errorf("audit actor = %q, want system", actor)
	}
	if want := "tenant/" + e.tenantID; subject != want {
		t.Errorf("audit entity = %q, want %q", subject, want)
	}

	var p map[string]json.RawMessage
	if err := json.Unmarshal(payload, &p); err != nil {
		t.Fatalf("payload decode: %v (%s)", err, payload)
	}
	wantKeys := []string{"alg", "force", "kids", "purpose"}
	if len(p) != len(wantKeys) {
		got := make([]string, 0, len(p))
		for k := range p {
			got = append(got, k)
		}
		t.Errorf("payload keys = %v, want exactly %v", got, wantKeys)
	}
	for _, k := range wantKeys {
		if _, ok := p[k]; !ok {
			t.Errorf("payload missing key %q", k)
		}
	}
	var alg, purpose string
	var force bool
	var pkids []string
	_ = json.Unmarshal(p["alg"], &alg)
	_ = json.Unmarshal(p["purpose"], &purpose)
	_ = json.Unmarshal(p["force"], &force)
	_ = json.Unmarshal(p["kids"], &pkids)
	if alg != "" {
		t.Errorf("payload alg = %q, want empty (all-family rotation)", alg)
	}
	if purpose != "oidc" {
		t.Errorf("payload purpose = %q, want oidc", purpose)
	}
	if force {
		t.Error("payload force = true, want false (grace rotation)")
	}
	if len(pkids) != 1 || pkids[0] != kids[0] {
		t.Errorf("payload kids = %v, want the returned %v", pkids, kids)
	}

	// kid shape: t{tenantID}-{uuidv7}.
	for _, kid := range pkids {
		suffix, ok := strings.CutPrefix(kid, "t"+e.tenantID+"-")
		if !ok {
			t.Errorf("kid %q is not tenant-scoped", kid)
			continue
		}
		u, err := uuid.Parse(suffix)
		if err != nil || u.Version() != 7 {
			t.Errorf("kid %q suffix is not a uuidv7", kid)
		}
	}

	// No base64-sized blob (the shape key material takes) in any non-kid value.
	blob := regexp.MustCompile(`[A-Za-z0-9+/=_-]{40,}`)
	for k, raw := range p {
		if k == "kids" {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && blob.MatchString(s) {
			t.Errorf("payload %s carries a base64-sized blob: %q", k, s)
		}
	}
}

// 035 R6 (Q1=A) — the default posture at the level the operator actually runs:
// a server built by ConfigFromEnv() ships JWKS TTL 0, so the very first /keys
// fetch after a rotation already carries the new kid (no cache window). Pairs
// with U1 (unit-side default) by exercising the composed path.
func TestJWKSDefaultPostureFreshness(t *testing.T) {
	t.Setenv("AUTHN_ISSUER_BASE", "https://id.test")
	t.Setenv("AUTHN_TOKEN_CRYPTO_KEY", base64.StdEncoding.EncodeToString(testCryptoKey[:]))
	t.Setenv("AUTHN_SIGNING_KEY_MASTER", base64.StdEncoding.EncodeToString(testMaster[:]))
	t.Setenv("AUTHN_LOGIN_STUB", "1")
	// "" means "use the shipped default" for each of these knobs.
	t.Setenv("AUTHN_ISSUER_MODE", "")
	t.Setenv("AUTHN_JWKS_CACHE_TTL", "")
	t.Setenv("NOTIFIER_TRANSPORT", "")

	cfg, err := authn.ConfigFromEnv()
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if cfg.JWKSCacheTTL != 0 {
		t.Fatalf("JWKSCacheTTL = %v, want the shipped default 0 (035 Q1=A)", cfg.JWKSCacheTTL)
	}

	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, alg: "EdDSA", cfg: &cfg})
	disc := e.discover(t)
	kids := e.rotate(t, "", false)
	if len(kids) != 1 {
		t.Fatalf("rotate kids = %v, want 1", kids)
	}
	jwks, _ := e.fetchJWKS(t, disc) // FIRST fetch after rotation
	if !jwks.hasKid(kids[0]) {
		t.Fatalf("first /keys fetch after rotation misses the new kid %q (JWKS cache not at default 0)", kids[0])
	}
}
