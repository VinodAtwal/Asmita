package flows

import (
	"context"
	"html/template"
	"net/http"
	"path"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// Sensitive actions requiring step-up (A13).
const (
	ActionPasswordChange      = "password_change"
	ActionEmailPhoneChange    = "email_phone_change"
	ActionPasskeyAdd          = "passkey_add"
	ActionPasskeyRemove       = "passkey_remove"
	ActionTOTPSetup           = "totp_setup"
	ActionTOTPDisable         = "totp_disable"
	ActionBackupCodesRegen    = "backup_codes_regen"
	ActionConnectedAppsRevoke = "connected_apps_revoke"
	ActionAccountDeactivate   = "account_deactivate"
	ActionAccountDelete       = "account_delete"
	// ActionSessionsRevokeAll is B8's bulk revoke (032ed §12): the per-row
	// revoke needs no step-up, the all-others sweep does.
	ActionSessionsRevokeAll = "sessions_revoke_all"
)

// stepUpFreshness is how recent the last authentication must be before a
// sensitive action proceeds without re-auth (033 D12). Constant in v1 — the
// D017 per-action policy lands later (Q2).
const stepUpFreshness = 5 * time.Minute

// stepUpTitles maps an action onto the A13 header copy (021c Q12: names the
// action). An unknown/absent key ⇒ no modal — never reflected input. 032e
// appends rows for the actions it wires (A13's full set).
var stepUpTitles = map[string]string{
	ActionTOTPDisable:         "before removing your authenticator app",
	ActionTOTPSetup:           "before adding your authenticator app",
	ActionBackupCodesRegen:    "before regenerating your backup codes",
	ActionPasswordChange:      "before changing your password",
	ActionEmailPhoneChange:    "before changing your sign-in identifiers",
	ActionPasskeyAdd:          "before adding a passkey",
	ActionPasskeyRemove:       "before removing a passkey",
	ActionSessionsRevokeAll:   "before signing out your other sessions",
	ActionConnectedAppsRevoke: "before revoking an app's access",
	ActionAccountDeactivate:   "before deactivating your account",
	ActionAccountDelete:       "before deleting your account",
}

// DefaultStepUpChecker implements the freshness-based step-up check (033 D12).
type DefaultStepUpChecker struct{}

// Check reports whether action requires re-authentication.
// Deny-closed: nil session, zero AuthTime, or unknown action ⇒ true.
// Recency of the LAST authentication is the only satisfier (AAL is not a
// shortcut — CVE-2026-97176: a carried-over level must not satisfy a stricter
// request; also fixes the AAL1 infinite-step-up loop, §0.1 #8).
// BEHAVIOUR CHANGE vs the previous checker: known actions drop the AAL>=2
// shortcut, and the default branch flips from false to true (deny-closed).
// Nothing called the old Check (grep-proven, §0.1 #8), so no live behaviour
// moved.
func (DefaultStepUpChecker) Check(ctx context.Context, t tenancy.Tenant, s *session.Session, action string) (bool, error) {
	if s == nil || s.AuthTime.IsZero() {
		return true, nil
	}
	switch action {
	case ActionPasswordChange, ActionEmailPhoneChange, ActionPasskeyAdd,
		ActionPasskeyRemove, ActionTOTPSetup, ActionTOTPDisable,
		ActionBackupCodesRegen, ActionConnectedAppsRevoke,
		ActionAccountDeactivate, ActionAccountDelete, ActionSessionsRevokeAll:
		return time.Since(s.AuthTime) > stepUpFreshness, nil
	default:
		return true, nil // unknown ⇒ require step-up
	}
}

// stepUpDoneNotice is the fixed success copy for ?stepup=done (033 D14): the
// user re-clicks the action and the fresh Check passes.
const stepUpDoneNotice = "Confirmed. Continue your action."

// reauthFailureNotice is the fixed generic failure copy inside the modal body
// (033 D14) — no field echo, no reason (no oracle).
const reauthFailureNotice = "That didn't work. Check your password and try again."

// stepUpState is what a B6/B7 GET derives from the query (033 §5.7 D14):
// stepup=done ⇒ page-level success notice; a known action ⇒ open modal
// (reauth_error=1 ⇒ plus the fixed failure alert in the body); unknown or
// absent ⇒ none (never reflected input).
type stepUpState struct {
	Notice string // ?stepup=done — fixed success alert
	Action string // known stepUpTitles action ⇒ modal open
	Failed bool   // reauth_error=1 with a known action
}

// readStepUp maps the query onto the fixed state table.
func readStepUp(r *http.Request) stepUpState {
	q := r.URL.Query()
	if q.Get("stepup") == "done" {
		return stepUpState{Notice: stepUpDoneNotice}
	}
	action := q.Get("stepup")
	if action == "" || stepUpTitles[action] == "" {
		return stepUpState{}
	}
	return stepUpState{Action: action, Failed: q.Get("reauth_error") == "1"}
}

// stepUpModal builds the open A13 dialog for a known action (033 D14): a real
// POST /reauth form carrying the hidden action and the server-known resume
// path (path.Clean of the tenant-relative request path — /reauth re-validates
// both anyway), the password row with autofocus, and on failure the fixed
// generic alert. Title per 021c A13: "Confirm it's you" + the protected-action
// name from the fixed table. Unknown action ⇒ (nil, nil); a partial-render
// failure is an internal error (caller logs + 500).
func (h *handler) stepUpModal(r *http.Request, st stepUpState) (*ui.StepUpModal, error) {
	if st.Action == "" || stepUpTitles[st.Action] == "" {
		return nil, nil // unknown ⇒ no modal — never reflected input (033 D14)
	}
	resume := path.Clean(r.URL.Path)
	pwBody, err := ui.RenderPartial("a-password", ui.PasswordInput{
		ID: "reauth-password", Name: "password", Autocomplete: "current-password",
		Required: true, Autofocus: true,
	})
	if err != nil {
		return nil, err
	}
	field := ui.Field{ID: "reauth-password", Label: "Password", Required: true, Body: pwBody}
	fieldBody, err := ui.RenderPartial("a-field", field)
	if err != nil {
		return nil, err
	}
	var body template.HTML
	if st.Failed {
		alert, err := ui.RenderPartial("a-alert", ui.Alert{Variant: "danger", Body: reauthFailureNotice})
		if err != nil {
			return nil, err
		}
		body += alert
	}
	esc := template.HTMLEscapeString
	body += template.HTML(`<form id="reauth-form" class="a-form" method="post" action="` +
		esc(publicPath(r, "/reauth", "")) + `">` +
		`<input type="hidden" name="action" value="` + esc(st.Action) + `">` +
		`<input type="hidden" name="resume" value="` + esc(resume) + `">` +
		string(fieldBody) +
		`<button type="submit" class="a-button a-button--primary">Confirm</button>` +
		`</form>`)
	return &ui.StepUpModal{
		Modal: ui.Modal{
			ID:    "stepup-modal",
			Title: "Confirm it's you " + stepUpTitles[st.Action],
			Body:  body,
			Open:  true,
		},
		Action: st.Action,
		Resume: resume,
		Field:  field,
	}, nil
}
