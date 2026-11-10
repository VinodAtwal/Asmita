package ui

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"sort"
	"strings"
)

// Page is the per-request data passed to Render (020c §3 S3 — pinned struct).
type Page struct {
	Title    string
	Branding Branding
	Nonce    string // "" → Render returns ErrNonceRequired (fail-closed)
	Data     any    // page-specific typed struct (gallery: GalleryData)
	Nav      NavState
}

// NavState drives shell navigation; Base is the tenant prefix (e.g. "/t/acme"),
// Current is the tenant-relative path (e.g. "/account/passkeys") matched for
// aria-current. Items is the sidebar list (033 D11): only SHIPPED routes are
// listed; nil/empty renders no sidebar links (gallery stays valid).
type NavState struct {
	Base    string
	Current string
	Items   []NavItem
}

// NavItem is one sidebar entry: Label is the visible text, Path is the
// tenant-relative route (Base is prepended at render).
type NavItem struct {
	Label string
	Path  string
}

var (
	// ErrNonceRequired is returned by Render when Page.Nonce is empty (E1).
	ErrNonceRequired = errors.New("ui: page nonce is required")
	// ErrUndefinedPage is returned when the page template name is unknown (E2).
	ErrUndefinedPage = errors.New("ui: undefined page template")
	// ErrDuplicateDefine is the init-panic detail for a duplicate {{define}}
	// across template files (D3 — the html/template last-wins trap, made loud).
	ErrDuplicateDefine = errors.New("ui: duplicate template define")
)

// staticFuncs: asset (hashed URL), t (identity per 020 §2).
var staticFuncs = template.FuncMap{
	"asset": AssetURL,
	"t":     func(s string) string { return s },
}

//go:embed templates/* templates/shell/* templates/components/* templates/pages/*
var assetsFS embed.FS

// base is built once at package init via template.Must — a parse failure
// panics at startup (020c S2). checkDefines(assetsFS) runs first and panics
// with ErrDuplicateDefine + the offending file names (D3).
var base = template.Must(buildBase())

func buildBase() (*template.Template, error) {
	if err := checkDefines(assetsFS); err != nil {
		return nil, err
	}
	return template.New("ui").Funcs(staticFuncs).ParseFS(assetsFS,
		"templates/*.html",
		"templates/shell/*.html",
		"templates/components/*.html",
		"templates/pages/*.html")
}

// Render renders page into shell for data. It never touches the shared base
// template: per-request Clone + AddParseTree("content", page.Tree.Copy()) (D1
// — structurally race-free; the /tmp/tmplprobe last-wins/race trap cannot
// occur because base is only ever read).
//
// shell and page are DEFINE names (032c R1): ParseFS also registers each file
// after its base name, and those hold no content of their own — accepting one
// would silently render an empty page, so a ".html" handle is an error.
func Render(w io.Writer, shell, page string, data Page) error {
	if data.Nonce == "" {
		return ErrNonceRequired
	}
	t, err := base.Clone()
	if err != nil {
		return err
	}
	src := base.Lookup(page)
	if src == nil || strings.HasSuffix(page, ".html") {
		return fmt.Errorf("%w: %s", ErrUndefinedPage, page)
	}
	if _, err := t.AddParseTree("content", src.Tree.Copy()); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, shell, data); err != nil {
		return err
	}
	_, err = w.Write(buf.Bytes())
	return err
}

// checkDefines is the startup define-uniqueness guard (D3): every {{define}}
// name in fsys must appear in exactly one file; a collision names every file
// that redefines it. It reproduces the proven html/template silent-last-wins
// trap as a loud startup failure (U4/U20).
func checkDefines(fsys fs.FS) error {
	seen := map[string][]string{}
	err := fs.WalkDir(fsys, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".html") {
			return nil
		}
		raw, rerr := fs.ReadFile(fsys, path)
		if rerr != nil {
			return rerr
		}
		t, perr := template.New(path).Funcs(staticFuncs).Parse(string(raw))
		if perr != nil {
			return fmt.Errorf("ui: parse %s: %w", path, perr)
		}
		for _, sub := range t.Templates() {
			name := sub.Name()
			if name == "" || name == path {
				continue
			}
			seen[name] = append(seen[name], path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	var dup []string
	for name, files := range seen {
		if len(files) > 1 {
			dup = append(dup, fmt.Sprintf("%q defined in %v", name, files))
		}
	}
	if len(dup) > 0 {
		sort.Strings(dup)
		return fmt.Errorf("%w: %s", ErrDuplicateDefine, strings.Join(dup, "; "))
	}
	return nil
}
