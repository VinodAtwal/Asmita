package ui

import (
	"html/template"
	"strconv"
)

// Component input types — one exported struct per 020b §3 partial (D11), field
// for field with the 032b §5.3 inventory table. The partial name maps to the
// type as a-button → Button, so a designer can diff doc ↔ code.
//
// All fields are string unless the table notes otherwise (int, bool, or a
// named slice). Body/Action carry template.HTML only where the caller builds
// markup itself (a-field, a-fieldset, a-card, a-panel, a-modal,
// a-confirm-dialog, a-help-slot); everything else is escaped by html/template.

// --- navigation & actions (020b §3.1) ---

// Button (a-button): Href set ⇒ renders an <a>, otherwise <button>.
type Button struct {
	Label    string
	Variant  string // primary | secondary | ghost | danger
	Size     string // sm | md
	Href     string
	Type     string // button | submit | reset (only when Href is empty)
	Disabled bool
	Loading  bool
	Name     string
	Value    string
}

// Link (a-link).
type Link struct {
	Href     string
	Text     string
	External bool
}

// ButtonGroup (a-button-group).
type ButtonGroup struct {
	Label   string
	Buttons []Button
}

// Crumb is one a-breadcrumb entry.
type Crumb struct {
	Href  string
	Label string
}

// Breadcrumb (a-breadcrumb).
type Breadcrumb struct {
	Items []Crumb
}

// Tab is one a-tabs entry; PanelID names the tabpanel it controls.
type Tab struct {
	ID       string
	Label    string
	Selected bool
}

// Tabs (a-tabs): roving tabindex + aria-controls driven by ui.js.
type Tabs struct {
	ID    string
	Items []Tab
}

// Pagination (a-pagination); Prev/Next are the hrefs ("" = no such page).
type Pagination struct {
	Prev  string
	Next  string
	Page  int
	Pages int
}

// MenuItem is one a-menu entry.
type MenuItem struct {
	Name   string
	Href   string
	Danger bool
}

// Menu (a-menu).
type Menu struct {
	ID    string
	Label string
	Items []MenuItem
}

// Dropdown (a-dropdown-trigger): MenuID links the trigger to a <ul data-a-menu>.
type Dropdown struct {
	Label  string
	MenuID string
}

// Avatar (a-avatar); Src empty ⇒ initials.
type Avatar struct {
	Initials string
	Src      string
}

// --- forms (020b §3.2) ---

// Field (a-field): wraps one control passed as Body (E15 — an empty Body
// still renders the label/hint/error skeleton).
type Field struct {
	ID       string
	Label    string
	Hint     string
	Error    string
	Required bool
	Body     template.HTML
}

// Input (a-input). Type is an HTML input type from 020b §3.2 plus "date" (A4).
type Input struct {
	ID           string
	Name         string
	Type         string
	Value        string
	Placeholder  string
	Autocomplete string
	Required     bool
	Invalid      bool
	Disabled     bool
	ReadOnly     bool
	// MaxLength mirrors a server-side bound so the browser blocks an over-long
	// value before the round trip (020b amendment A8). Zero ⇒ no attribute.
	MaxLength int
	Hint      string
	Error     string
}

// PasswordInput (a-password): reveal toggle handled by ui.js ([data-a-reveal]).
// Autofocus seeds the autofocus attribute (033 D14 — the step-up modal focuses
// its password field on open; no-JS focus needs the attribute).
type PasswordInput struct {
	ID           string
	Name         string
	Value        string
	Autocomplete string
	Required     bool
	Invalid      bool
	Autofocus    bool
	Hint         string
	Error        string
}

// Textarea (a-textarea); Rows defaults to 4.
type Textarea struct {
	ID           string
	Name         string
	Value        string
	Rows         int
	Autocomplete string
}

// Option is one a-select/a-radio-group entry.
type Option struct {
	Value string
	Label string
}

// Select (a-select).
type Select struct {
	ID      string
	Name    string
	Options []Option
	Value   string
}

// Checkbox (a-checkbox); Indeterminate renders the DOM-indeterminate seed that
// ui.js applies (input[data-a-indeterminate]). Value seeds the value attribute
// (033 A2/A4: the remember opt-ins post value "1"); Help renders the fixed
// supporting copy under the control (a-check is a flex row — the hint sits
// outside it).
type Checkbox struct {
	ID            string
	Name          string
	Value         string
	Label         string
	Help          string
	Checked       bool
	Indeterminate bool
}

// RadioGroup (a-radio-group).
type RadioGroup struct {
	ID      string
	Name    string
	Legend  string
	Options []Option
	Value   string
}

// Switch (a-switch).
type Switch struct {
	ID    string
	Name  string
	Label string
	On    bool
}

// Fieldset (a-fieldset): a row-group WRAPPER, not a form.
type Fieldset struct {
	Legend string
	Body   template.HTML
}

// FieldError is one a-form-summary row.
type FieldError struct {
	ID      string
	Message string
}

// FormSummary (a-form-summary) — the server-side error summary (020b §3.2.7).
type FormSummary struct {
	Heading string
	Errors  []FieldError
}

// OTP (a-otp); Length is 6 or 8 for a TOTP code, 9 for the hyphen-grouped
// backup code (032d D6) and for the recovery code (032eb E12), autocomplete=
// "one-time-code", paste-friendly. Pattern defaults to "[0-9]*" when empty;
// the backup view passes "[0-9-]*" and the recovery view "[A-Za-z0-9-]*" so a
// pasted display code validates. InputMode defaults to "numeric"; the
// alphanumeric recovery code passes "text" so a mobile keyboard can type it.
// Label is the input's accessible name (visually hidden) and should repeat
// the surrounding a-field label.
type OTP struct {
	ID        string
	Name      string
	Length    int
	Value     string
	Pattern   string
	InputMode string
	Label     string
}

// FileUpload (a-file-upload).
type FileUpload struct {
	ID       string
	Name     string
	Accept   string
	Multiple bool
}

// --- content display (020b §3.3) ---

// Card (a-card).
type Card struct {
	Title string
	Body  template.HTML
}

// Panel (a-panel).
type Panel struct {
	Heading string
	Body    template.HTML
}

// Column is one a-table header cell.
type Column struct {
	Key      string
	Label    string
	Sortable bool
}

// Row is one a-table body row; Cells is keyed by Column.Key.
type Row struct {
	Key   string
	Cells map[string]string
}

// Table (a-table): a real <table> with <th scope> and aria-sort.
type Table struct {
	Caption string
	Columns []Column
	Rows    []Row
}

// TableToolbar (a-table-toolbar); Search is the search field placeholder
// ("" = no search field), Filters/Actions are button sets.
type TableToolbar struct {
	Search  string
	Filters []Button
	Actions []Button
}

// Badge (a-badge): colour + text (WCAG 1.4.1 — never colour alone).
type Badge struct {
	Variant string
	Label   string
}

// Tag (a-tag); Removable renders the remove affordance.
type Tag struct {
	Label     string
	Removable bool
}

// StatusDot (a-status-dot) with an sr-only text equivalent (1.4.1).
type StatusDot struct {
	State string
	Label string
}

// EmptyState (a-empty-state); Action is optional (zero value = no action).
type EmptyState struct {
	Heading string
	Body    string
	Action  Button
}

// Skeleton (a-skeleton); Variant is text | block | row.
type Skeleton struct {
	Variant string
}

// Spinner (a-spinner) with role=status + sr-only "Loading".
type Spinner struct {
	Size string
}

// Progress (a-progress); Value/Max are the ARIA progressbar values.
type Progress struct {
	// Label is the accessible name (required by 020b §5 / WCAG 1.1.1 for
	// role=progressbar); the template falls back to "Progress" so the name
	// can never be empty.
	Label string
	Value int
	Max   int
}

// Percent is Value as a clamped 0–100 whole percentage (Max defaults to 100,
// matching the template's aria-valuemax). Templates cannot do arithmetic, so
// the fill width is derived here rather than in the markup.
func (p Progress) Percent() int {
	max := p.Max
	if max <= 0 {
		max = 100
	}
	pct := p.Value * 100 / max
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// PercentClass is the BEM modifier that carries the width — the 020a §8.4
// "state class" mechanism (a bare inline style attribute would be blocked by
// the nonce-only style-src). Widths resolve to the nearest 5% step, so
// components.css declares 21 rules (p0 … p100); aria-valuenow stays exact.
func (p Progress) PercentClass() string {
	pct := (p.Percent() + 2) / 5 * 5
	return "p" + strconv.Itoa(pct)
}

// Code (a-code); Copyable renders the copy chip (ui.js [data-a-copy]).
type Code struct {
	Value    string
	Copyable bool
}

// Secret (a-secret): masked until an explicit reveal ([data-a-reveal]).
type Secret struct {
	Value       string
	RevealLabel string
}

// QR (a-qr): alt text + an optional ManualKey fallback (1.1.1 / 1.4.5).
// Src is template.URL: html/template's attribute URL filter rewrites a
// `data:` URI carried as a plain string (or template.HTML) to `#ZgotmplZ`;
// the value is always a base64 PNG we generate ourselves, never request input.
type QR struct {
	Alt       string
	Src       template.URL
	ManualKey string
}

// Scope is one a-consent-scopes entry.
type Scope struct {
	Name        string
	Description string
}

// ConsentScopes (a-consent-scopes).
type ConsentScopes struct {
	Scopes []Scope
}

// SessionRow (a-session-row); Revoke is optional.
type SessionRow struct {
	Device   string
	IP       string
	LastSeen string
	Current  bool
	Revoke   Button
}

// Attr is one a-attribute-list entry; Sensitivity drives the reveal/redact
// affordance (020b §3.3).
type Attr struct {
	Name        string
	Value       string
	Sensitivity string
}

// AttributeList (a-attribute-list).
type AttributeList struct {
	Attrs []Attr
}

// --- feedback & overlays (020b §3.4) ---

// Alert (a-alert); Variant danger renders role="alert".
type Alert struct {
	Variant string
	Title   string
	Body    string
}

// Toast (a-toast).
type Toast struct {
	Message string
	Variant string
}

// Modal (a-modal): native <dialog> — free focus trap, Esc and inert (020 F10).
type Modal struct {
	ID          string
	Title       string
	Body        template.HTML
	Destructive bool
	Open        bool // server-rendered open state (033 D14 — the step-up dialog)
}

// ConfirmDialog (a-confirm-dialog): F4 (022 §6.2) — role="alertdialog",
// aria-modal, labelled by a heading that names the consequence, initial focus
// on Cancel, specific verb buttons, destructive variant for B5/B7/B9/B10.
// Form is an optional form id (033 §5.11): when set, Confirm submits that real
// action form natively (form="…" type="submit") instead of closing the dialog.
type ConfirmDialog struct {
	ID           string
	Title        string
	Body         template.HTML
	ConfirmLabel string
	CancelLabel  string
	Danger       bool
	Form         string
}

// Tooltip (a-tooltip): shown on focus AND hover (1.4.13), Esc dismisses.
type Tooltip struct {
	Target string
	Text   string
}

// InlineError (a-inline-error): Status is 403/404/500/429 (A1/offline).
type InlineError struct {
	Status    string
	Heading   string
	Body      string
	Actions   []Button
	RequestID string
}

// HelpSlot (a-help-slot): the one fixed help slot per shell.
type HelpSlot struct {
	Title string
	Body  template.HTML
}
