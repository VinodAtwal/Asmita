package ui

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"net/http"
	"path"
	"strings"
)

// MountPath is the global static mount point (D4). Registered as a route by
// cmd/asmita; StaticHandler itself is router-agnostic (path.Base).
const MountPath = "/assets"

//go:embed static/*
var staticFS embed.FS

// staticAsset is one embedded, content-hashed file served under MountPath.
type staticAsset struct {
	body   []byte
	etag   string // quoted per RFC 9110: "<hash>"
	ctype  string
	served string // output name, e.g. "app.<h16>.css"
}

var (
	// assets maps the served (hashed) file name to its asset — the lookup key
	// StaticHandler uses after path.Base.
	assets = map[string]staticAsset{}
	// logical maps a logical source name ("app.css") to its hashed URL
	// ("/assets/app.<h16>.css") — the template {{asset "…"}} lookup.
	logical = map[string]string{}
)

func init() {
	css := concat(baseCSS, componentsCSS)
	register("app.css", "app", ".css", css, "text/css; charset=utf-8")
	register("ui.js", "ui", ".js", mustRead("static/ui.js"), "text/javascript; charset=utf-8")
	register("htmx-4.0.0.min.js", "htmx-4.0.0", ".js", mustRead("static/htmx-4.0.0.min.js"), "text/javascript; charset=utf-8")
	register("hx-csp-4.0.0.js", "hx-csp-4.0.0", ".js", mustRead("static/hx-csp-4.0.0.js"), "text/javascript; charset=utf-8")
	register("favicon.svg", "favicon", ".svg", mustRead("static/favicon.svg"), "image/svg+xml")
}

// register builds the hashed output name (stem + "." + sha256[:16] + ext,
// 020c §5 naming) and records both the serving and the logical lookup entry.
func register(logicalName, stem, ext string, content []byte, ctype string) {
	sum := sha256.Sum256(content)
	h := hex.EncodeToString(sum[:])
	served := stem + "." + h[:16] + ext
	assets[served] = staticAsset{
		body:   content,
		etag:   `"` + h + `"`,
		ctype:  ctype,
		served: served,
	}
	logical[logicalName] = MountPath + "/" + served
}

// mustRead reads one embedded static file; a miss is a programming error
// (the file list is fixed at compile time by the go:embed directive).
func mustRead(name string) []byte {
	b, err := staticFS.ReadFile(name)
	if err != nil {
		panic("ui: missing embedded asset " + name + ": " + err.Error())
	}
	return b
}

// baseCSS and componentsCSS are the two source layers, concatenated into the
// single hashed app.css at init (D15 — one request, immutable caching).
var (
	baseCSS       = mustRead("static/base.css")
	componentsCSS = mustRead("static/components.css")
)

func concat(parts ...[]byte) []byte {
	var out []byte
	for i, p := range parts {
		if i > 0 {
			out = append(out, '\n')
		}
		out = append(out, p...)
	}
	return out
}

// AssetURL returns the hashed URL for a logical asset name, or "" when the
// name is unknown (the template guard — an unknown asset renders as an empty
// src/href, never a broken hashed path).
func AssetURL(logicalName string) string { return logical[logicalName] }

// StaticHandler serves the embedded hashed assets; router-agnostic (path.Base
// after trimming MountPath, so it mounts on chi's "/assets/*" or any other
// wildcard route). GET/HEAD only, immutable caching, nosniff, ETag; anything
// else is 404/405 (E9).
func StaticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := path.Base(strings.TrimPrefix(r.URL.Path, MountPath))
		a, ok := assets[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", a.ctype)
		w.Header().Set("ETag", a.etag)
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(a.body)
	})
}
