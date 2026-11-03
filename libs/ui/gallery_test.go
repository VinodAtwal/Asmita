package ui

import (
	"bytes"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// GalleryData is the 032b §5.3.4 fixture: one field per gallery slot. It
// lives in the test (as the design specifies) so no gallery-only type leaks
// into the shipped package surface.
type GalleryData struct {
	Breadcrumb Breadcrumb

	Button          Button
	ButtonSecondary Button
	ButtonDanger    Button
	ButtonDisabled  Button
	ButtonLoading   Button
	Link            Link
	LinkExternal    Link
	ButtonGroup     ButtonGroup

	Avatar     Avatar
	AvatarImg  Avatar
	Dropdown   Dropdown
	Menu       Menu
	Tabs       Tabs
	Pagination Pagination

	FormSummary           FormSummary
	Field                 Field
	Input                 Input
	InputError            Input
	InputDisabled         Input
	InputReadOnly         Input
	InputDate             Input
	Password              PasswordInput
	OTP                   OTP
	Select                Select
	Textarea              Textarea
	FileUpload            FileUpload
	Checkbox              Checkbox
	CheckboxIndeterminate Checkbox
	Switch                Switch
	RadioGroup            RadioGroup
	Fieldset              Fieldset
	FormActions           ButtonGroup

	TableToolbar  TableToolbar
	Table         Table
	Card          Card
	Panel         Panel
	Badge         Badge
	BadgeSuccess  Badge
	BadgeWarn     Badge
	Tag           Tag
	TagRemovable  Tag
	StatusDot     StatusDot
	Code          Code
	Secret        Secret
	Spinner       Spinner
	Skeleton      Skeleton
	Progress      Progress
	QR            QR
	ConsentScopes ConsentScopes
	SessionRow    SessionRow
	AttributeList AttributeList
	EmptyState    EmptyState

	Alert         Alert
	AlertDanger   Alert
	Toast         Toast
	InlineError   InlineError
	TooltipID     string
	Tooltip       Tooltip
	Modal         Modal
	ConfirmDialog ConfirmDialog
	HelpSlot      HelpSlot
}

func galleryFixture() GalleryData {
	return GalleryData{
		Breadcrumb: Breadcrumb{Items: []Crumb{
			{Href: "/t/acme/account", Label: "Account"},
			{Href: "/t/acme/account/passkeys", Label: "Passkeys"},
		}},

		Button:          Button{Label: "Save changes", Variant: "primary", Type: "submit"},
		ButtonSecondary: Button{Label: "Cancel", Variant: "secondary"},
		ButtonDanger:    Button{Label: "Delete account", Variant: "danger"},
		ButtonDisabled:  Button{Label: "Disabled", Variant: "secondary", Disabled: true},
		ButtonLoading:   Button{Label: "Working", Variant: "primary", Loading: true},
		Link:            Link{Href: "/t/acme/account/profile", Text: "Edit profile"},
		LinkExternal:    Link{Href: "https://example.com/docs", Text: "Documentation", External: true},
		ButtonGroup: ButtonGroup{Label: "Row actions", Buttons: []Button{
			{Label: "Approve", Variant: "primary"},
			{Label: "Reject", Variant: "ghost"},
		}},

		Avatar:    Avatar{Initials: "VA"},
		AvatarImg: Avatar{Src: "/assets/avatar.svg"},
		Dropdown:  Dropdown{Label: "Account", MenuID: "gallery-menu"},
		Menu: Menu{ID: "gallery-menu", Label: "Account", Items: []MenuItem{
			{Name: "Overview", Href: "/t/acme/account"},
			{Name: "Sign out", Href: "/t/acme/logout", Danger: true},
		}},
		Tabs: Tabs{ID: "gallery-tabs", Items: []Tab{
			{ID: "one", Label: "Overview", Selected: true},
			{ID: "two", Label: "History"},
		}},
		Pagination: Pagination{Prev: "", Next: "/page/2", Page: 1, Pages: 4},

		FormSummary: FormSummary{Heading: "Fix 2 problems before saving", Errors: []FieldError{
			{ID: "gallery-input", Message: "Email is required."},
		}},
		Field:                 Field{ID: "gallery-field", Label: "Username", Hint: "Letters and numbers only.", Required: true, Body: template.HTML(`<input class="a-input" id="gallery-field" name="username" type="text" autocomplete="username">`)},
		Input:                 Input{ID: "gallery-input", Name: "email", Type: "email", Placeholder: "you@example.com", Autocomplete: "email", Required: true},
		InputError:            Input{ID: "gallery-input-err", Name: "email", Type: "email", Invalid: true, Error: "Enter a valid email address.", Value: "nope"},
		InputDisabled:         Input{ID: "gallery-input-dis", Name: "tenant", Value: "acme", Disabled: true},
		InputReadOnly:         Input{ID: "gallery-input-ro", Name: "id", Value: "usr_01H", ReadOnly: true},
		InputDate:             Input{ID: "gallery-input-date", Name: "expires", Type: "date"},
		Password:              PasswordInput{ID: "gallery-password", Name: "password", Autocomplete: "new-password", Required: true, Hint: "At least 12 characters."},
		OTP:                   OTP{ID: "gallery-otp", Name: "code", Length: 6},
		Select:                Select{ID: "gallery-select", Name: "role", Value: "viewer", Options: []Option{{Value: "admin", Label: "Administrator"}, {Value: "viewer", Label: "Viewer"}}},
		Textarea:              Textarea{ID: "gallery-textarea", Name: "notes", Rows: 4},
		FileUpload:            FileUpload{ID: "gallery-file", Name: "csv", Accept: ".csv"},
		Checkbox:              Checkbox{ID: "gallery-check", Name: "notify", Label: "Email me about security events", Checked: true},
		CheckboxIndeterminate: Checkbox{ID: "gallery-check-ind", Name: "all", Label: "Select all", Indeterminate: true},
		Switch:                Switch{ID: "gallery-switch", Name: "mfa", Label: "Require MFA", On: true},
		RadioGroup:            RadioGroup{ID: "gallery-radio", Name: "mode", Legend: "Enforcement", Value: "required", Options: []Option{{Value: "off", Label: "Off"}, {Value: "required", Label: "Required"}}},
		Fieldset:              Fieldset{Legend: "Contact", Body: template.HTML(`<p class="a-hint">Used for recovery only.</p>`)},
		FormActions:           ButtonGroup{Buttons: []Button{{Label: "Submit", Variant: "primary", Type: "submit"}, {Label: "Reset", Variant: "ghost", Type: "reset"}}},

		TableToolbar: TableToolbar{Search: "Search users",
			Filters: []Button{{Label: "Active", Variant: "secondary", Size: "sm"}},
			Actions: []Button{{Label: "New user", Variant: "primary", Size: "sm"}}},
		Table: Table{Caption: "Directory users", Columns: []Column{
			{Key: "name", Label: "Name"},
			{Key: "email", Label: "Email"},
			{Key: "status", Label: "Status", Sortable: true},
		}, Rows: []Row{
			{Key: "u1", Cells: map[string]string{"name": "Ada Lovelace", "email": "ada@acme.test", "status": "active"}},
			{Key: "u2", Cells: map[string]string{"name": "Grace Hopper", "email": "grace@acme.test", "status": "invited"}},
		}},
		Card:  Card{Title: "Session policy", Body: template.HTML(`<p>Idle timeout 30 minutes.</p>`)},
		Panel: Panel{Heading: "Region", Body: template.HTML(`<p>eu-west-1</p>`)},

		Badge:        Badge{Variant: "info", Label: "Beta"},
		BadgeSuccess: Badge{Variant: "success", Label: "Active"},
		BadgeWarn:    Badge{Variant: "warn", Label: "Pending"},
		Tag:          Tag{Label: "sso"},
		TagRemovable: Tag{Label: "admin", Removable: true},
		StatusDot:    StatusDot{State: "ok", Label: "Healthy"},
		Code:         Code{Value: "req_01J2X", Copyable: true},
		Secret:       Secret{Value: "totp-shared-secret", RevealLabel: "Reveal"},
		Spinner:      Spinner{Size: "md"},
		Skeleton:     Skeleton{Variant: "text"},
		Progress:     Progress{Label: "Import progress", Value: 60, Max: 100},
		QR:           QR{Alt: "QR code for authenticator enrolment", Src: template.URL("/assets/qr.svg"), ManualKey: "JBSW Y3DP EHPK 3PXP"},
		ConsentScopes: ConsentScopes{Scopes: []Scope{
			{Name: "openid", Description: "Confirm your identity."},
			{Name: "profile", Description: "Read your name and avatar."},
		}},
		SessionRow: SessionRow{Device: "Chrome on macOS", IP: "198.51.100.7", LastSeen: "2 minutes ago", Current: true,
			Revoke: Button{Label: "Revoke", Variant: "danger", Size: "sm"}},
		AttributeList: AttributeList{Attrs: []Attr{
			{Name: "department", Value: "Engineering", Sensitivity: ""},
			{Name: "cost_center", Value: "CC-4410", Sensitivity: "admin-only"},
		}},
		EmptyState: EmptyState{Heading: "No users yet", Body: "Invite your first user to get started.",
			Action: Button{Label: "Invite user", Variant: "primary", Href: "/t/acme/admin/users/new"}},

		Alert:       Alert{Variant: "info", Title: "Scheduled maintenance", Body: "EU region, Sunday 02:00 UTC."},
		AlertDanger: Alert{Variant: "danger", Title: "Locked out", Body: "Too many failed attempts."},
		Toast:       Toast{Message: "Saved", Variant: "success"},
		InlineError: InlineError{Status: "403", Heading: "You do not have access", Body: "Ask an administrator for the Auditor role.",
			Actions:   []Button{{Label: "Back to overview", Variant: "secondary", Href: "/t/acme/account"}},
			RequestID: "req_01J2X9"},
		TooltipID: "gallery-tip",
		Tooltip:   Tooltip{Target: "gallery-tip", Text: "Passkeys replace your password."},
		Modal: Modal{ID: "gallery-modal", Title: "Connected application",
			Body: template.HTML(`<p>Contoso HR wants access to your profile.</p>`)},
		ConfirmDialog: ConfirmDialog{ID: "gallery-confirm", Title: "Revoke all sessions except this one?",
			Body:         template.HTML(`<p>Every other device signed in as you will be signed out immediately.</p>`),
			ConfirmLabel: "Revoke 4 sessions",
			CancelLabel:  "Keep them",
			Danger:       true},
		HelpSlot: HelpSlot{Title: "Need a hand?", Body: template.HTML(`<p>Passwords must be at least 12 characters.</p>`)},
	}
}

func galleryPage(nonce string) Page {
	return Page{
		Title:    "Component gallery",
		Branding: DefaultBranding(),
		Nonce:    nonce,
		Data:     galleryFixture(),
		Nav:      NavState{Base: "/t/acme", Current: "/account"},
	}
}

// --- U16: static scan of the template tree -------------------------------

func TestStaticScanNoHtmxInComponentsAndShells(t *testing.T) {
	// An ATTRIBUTE is whitespace followed by hx-…= ; the htmx extension name
	// inside a src/href/content string ("hx-csp") is not one.
	attr := regexp.MustCompile(`\s+hx-[a-z-]+=`)
	roots := []string{
		filepath.Join("templates", "components"),
		filepath.Join("templates", "shell"),
	}
	for _, root := range roots {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, line := range strings.Split(string(raw), "\n") {
				if loc := attr.FindString(line); loc != "" {
					t.Errorf("%s: htmx attribute %q in an S1b partial/shell (D12): %s",
						path, strings.TrimSpace(loc), strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
}

func TestGalleryPageHtmxCarriesNonce(t *testing.T) {
	const nonce = "n0nce-value-for-u16"
	var b strings.Builder
	if err := Render(&b, "shell-console", "gallery", galleryPage(nonce)); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := b.String()
	if !strings.Contains(out, `hx-get="/gallery/row"`) {
		t.Fatal("gallery page must carry the hx-get demo (M2)")
	}
	if !strings.Contains(out, `hx-nonce="`+nonce+`"`) {
		t.Fatalf("gallery hx-* elements must carry the exact page nonce %q", nonce)
	}
	// Every hx-* element carries a nonce: count hx-get vs hx-nonce.
	if got, want := strings.Count(out, "hx-get="), strings.Count(out, `hx-nonce="`+nonce+`"`); got != want {
		t.Fatalf("hx-get count (%d) != hx-nonce count (%d)", got, want)
	}
}

// --- U18 (mux half): router-agnosticism without chi ---------------------

func TestGalleryRendersOnStdlibServeMux(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/gallery", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := Render(w, "shell-console", "gallery", galleryPage("mux-nonce-0000000000")); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})

	req := httptest.NewRequest(http.MethodGet, "/gallery", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /gallery = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type = %q, want text/html", ct)
	}
	if !strings.Contains(rec.Body.String(), "<!doctype html>") {
		t.Fatal("response is not a full HTML document")
	}
}

// §5.3.4 — the gallery renders EVERY 020b §3 partial. Each partial's root
// class is read from its own body (020b §2: one root class per component), so
// a new partial that nobody renders fails here rather than drifting.
func TestGalleryRendersEveryPartial(t *testing.T) {
	var partials map[string]string // partial name → its root class
	err := filepath.Walk("templates/components", func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if partials == nil {
			partials = map[string]string{}
		}
		// Chunk the file at each {{define "…"}} so a nested {{if}}/{{end}}
		// inside a body cannot truncate it.
		parts := strings.Split(string(raw), `{{define "`)
		for _, chunk := range parts[1:] {
			name, body, _ := strings.Cut(chunk, `"`)
			if name == "" {
				continue
			}
			m := regexp.MustCompile(`class="([^"]*)"`).FindStringSubmatch(body)
			root := name
			if m != nil {
				if f := strings.Fields(m[1]); len(f) > 0 {
					// A conditional class reads `a-modal{{if …}}`; the
					// literal prefix is the root class.
					root, _, _ = strings.Cut(f[0], "{{")
				}
			}
			partials[name] = root
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk templates/components: %v", err)
	}
	if len(partials) != 46 {
		t.Fatalf("found %d component partials, want 46 (020b §3 inventory minus §10-Q1)", len(partials))
	}

	var b bytes.Buffer
	if err := Render(&b, "shell-console", "gallery", galleryPage("nonce-ffffffffffffffff")); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := b.String()

	classes := map[string]bool{}
	for _, m := range regexp.MustCompile(`class="([^"]*)"`).FindAllStringSubmatch(out, -1) {
		for _, c := range strings.Fields(m[1]) {
			classes[c] = true
		}
	}
	// The gallery output is scanned for component root classes; a partial whose
	// root class only appears with a modifier (a-foo--x) or element suffix
	// (a-foo__y) still counts as rendered.

	for name, root := range partials {
		if classes[root] {
			continue
		}
		covered := false
		for c := range classes {
			if strings.HasPrefix(c, root+"--") || strings.HasPrefix(c, root+"__") {
				covered = true
				break
			}
		}
		if !covered {
			t.Errorf("partial %q (root class %q) is never rendered by the gallery", name, root)
		}
	}
}
