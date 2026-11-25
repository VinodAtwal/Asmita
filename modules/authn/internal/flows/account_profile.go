package flows

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/ui"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// B1/B2 fixed copy (032ec §6/§7). Every string is the page's own — nothing is
// reflected from the request.
const (
	accountIdentityFailed  = "We couldn't load your details."
	accountRowFailed       = "We couldn't load this row."
	accountRetryText       = "Try again"
	accountSavedNotice     = "Your changes were saved."
	accountNameSavedNotice = "Your name was saved."
	accountManagedNote     = "The rest of your profile is managed by your administrator."
	accountIdentifiersLink = "Change in identifiers"
	accountProfileFailed   = "We couldn't load your profile."

	accountProfilePath     = "/account/profile"
	accountIdentifiersPath = "/account/identifiers"
	accountPasskeysPath    = "/account/passkeys"
	accountPasswordPath    = "/account/password"
	accountBackupCodesPath = "/account/backup-codes"

	// B2's group keys: the hidden `group` value a POST carries, so only that
	// group's keys reach UpdateProfile (E18/A) and every other stored value is
	// left untouched.
	profileGroupName       = "name"
	profileGroupRequired   = "required"
	profileGroupAdditional = "additional"
	profileGroupSensitive  = "sensitive"
)

// retryLink is the "try again" affordance a degraded row or panel renders —
// it always points at the page the user is already on.
func (h *handler) retryLink(r *http.Request, route string) ui.Link {
	return ui.Link{Href: publicPath(r, route, ""), Text: accountRetryText}
}

// accountStatus maps the directory's status onto the rendered dot: the label is
// this package's own constant, never user-controlled text.
func accountStatus(status string) ui.StatusDot {
	if status == "active" {
		return ui.StatusDot{State: "ok", Label: "active"}
	}
	return ui.StatusDot{Label: "disabled"}
}

// accountHome is B1 (032ec §6): the identity line, the security posture strip
// and one a-panel per shipped sub-page. Each posture row reads its own source
// and degrades ALONE (E17/A) — a broken passkey store must not blank the hub.
func (h *handler) accountHome(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on account landing")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	page := ui.AccountHomePage{Retry: h.retryLink(r, "/account")}
	if r.URL.Query().Get(accountNoticeOthersKey) == accountNoticeOthersVal {
		page.Notice = accountNoticeOthersDone
	}
	var acct directorycontract.AccountProfile
	acctOK := false
	if h.deps.Accounts == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account reader absent on account landing")
		page.IdentityError = accountIdentityFailed
	} else if a, err := h.deps.Accounts.Account(r.Context(), tenant.ID, sess.Subject); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account read failed", "error", err)
		page.IdentityError = accountIdentityFailed
	} else {
		acct, acctOK = a, true
		page.Identity = ui.AccountIdentity{
			Name:     acct.Name,
			Username: acct.Username,
			Email:    acct.Email,
			Phone:    acct.Phone,
			Region:   acct.Region,
			Status:   accountStatus(acct.Status),
		}
	}
	page.Posture = []ui.AccountPostureRow{
		h.posturePassword(r, acct, acctOK),
		h.postureMFA(r, tenant, sess),
		h.posturePasskeys(r, tenant, sess),
		h.postureBackupCodes(r, tenant, sess),
		h.postureSessions(r, sess),
	}
	panels, err := h.accountPanels(r)
	if err != nil {
		h.renderFail(w, r, "a-link", err)
		return
	}
	page.Panels = panels
	if err := h.accountPage(w, r, "account-home", "Your account", "/account", page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account landing render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// posturePassword reads the ONE Account call B1 already made (E17/A) — no
// second directory round trip for a fact the identity line already has.
func (h *handler) posturePassword(r *http.Request, acct directorycontract.AccountProfile, ok bool) ui.AccountPostureRow {
	row := ui.AccountPostureRow{Label: "Password"}
	if !ok {
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	if acct.PasswordSet {
		row.Status = ui.StatusDot{State: "ok", Label: "set"}
		return row
	}
	row.Status = ui.StatusDot{Label: "not set"}
	row.Link = ui.Link{Href: publicPath(r, accountPasswordPath, ""), Text: "Set a password"}
	return row
}

func (h *handler) postureMFA(r *http.Request, tenant tenancy.Tenant, sess *session.Session) ui.AccountPostureRow {
	row := ui.AccountPostureRow{Label: "Authenticator app"}
	if h.deps.MFA == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: mfa seam absent on account landing")
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	status, err := h.deps.MFA.TOTPStatus(r.Context(), tenant, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: totp status failed", "error", err)
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	if status.Enabled {
		row.Status = ui.StatusDot{State: "ok", Label: "on"}
		return row
	}
	row.Status = ui.StatusDot{Label: "off"}
	row.Link = ui.Link{Href: publicPath(r, "/account/authenticator", ""), Text: "Set up"}
	return row
}

func (h *handler) posturePasskeys(r *http.Request, tenant tenancy.Tenant, sess *session.Session) ui.AccountPostureRow {
	row := ui.AccountPostureRow{Label: "Passkeys"}
	if h.deps.Passkeys == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkey seam absent on account landing")
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	rows, err := h.deps.Passkeys.ListCredentials(r.Context(), tenant, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkey list failed", "error", err)
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	if len(rows) == 0 {
		row.Status = ui.StatusDot{Label: "none"}
		row.Link = ui.Link{Href: publicPath(r, accountPasskeysPath, ""), Text: "Add one"}
		return row
	}
	row.Status = ui.StatusDot{State: "ok", Label: fmt.Sprintf("%d enrolled", len(rows))}
	return row
}

func (h *handler) postureBackupCodes(r *http.Request, tenant tenancy.Tenant, sess *session.Session) ui.AccountPostureRow {
	row := ui.AccountPostureRow{Label: "Backup codes"}
	if h.deps.MFA == nil {
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	ok, err := h.deps.MFA.HasBackupCodes(r.Context(), tenant, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: backup codes lookup failed", "error", err)
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	if ok {
		row.Status = ui.StatusDot{State: "ok", Label: "saved"}
		return row
	}
	row.Status = ui.StatusDot{Label: "none"}
	row.Link = ui.Link{Href: publicPath(r, accountBackupCodesPath, ""), Text: "Set up"}
	return row
}

// postureSessions never carries a gap CTA: the sessions page is 032ed's, and a
// count of zero is a valid state, not a gap (032ec §6).
func (h *handler) postureSessions(r *http.Request, sess *session.Session) ui.AccountPostureRow {
	row := ui.AccountPostureRow{Label: "Active sessions"}
	if h.deps.SessionRead == nil {
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	rows, err := h.deps.SessionRead.ListSessions(r.Context(), sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: session list failed", "error", err)
		row.Error, row.Retry = accountRowFailed, h.retryLink(r, "/account")
		return row
	}
	row.Status = ui.StatusDot{Label: fmt.Sprintf("%d", len(rows))}
	return row
}

// accountPanels is B1's card list: every shipped self-service page with its
// one-line purpose (032ec §6).
func (h *handler) accountPanels(r *http.Request) ([]ui.Panel, error) {
	specs := []struct{ name, summary, target string }{
		{"Profile", "Your name and the details your organization keeps about you.", accountProfilePath},
		{"Password", "Change the password you use to sign in.", accountPasswordPath},
		{"Sign-in identifiers", "Change the username, email or phone you sign in with.", accountIdentifiersPath},
		{"Passkeys", "Sign in with a passkey instead of a password.", accountPasskeysPath},
		{"Authenticator app", "Set up a second sign-in step with your phone's authenticator app.", "/account/authenticator"},
		{"Backup codes", "Generate one-time codes to recover access if you lose your device.", accountBackupCodesPath},
		{"Sessions", "See where you're signed in and sign out other devices.", "/account/sessions"},
		{"Connected apps", "Review the apps that can use your account and revoke their access.", "/account/apps"},
		{"Danger zone", "Deactivate your account.", "/account/danger"},
	}
	panels := make([]ui.Panel, 0, len(specs))
	for _, p := range specs {
		link, err := ui.RenderPartial("a-link", ui.Link{Href: publicPath(r, p.target, ""), Text: "Open " + p.name})
		if err != nil {
			return nil, err
		}
		panels = append(panels, ui.Panel{
			Heading: p.name,
			Body:    template.HTML("<p>"+template.HTMLEscapeString(p.summary)+"</p>") + link,
		})
	}
	return panels, nil
}

// enabledIdentifiers keeps only the types the tenant's login_policy enables
// (032ec §9.1 step 2): a value that cannot sign in is not a sign-in identifier.
func enabledIdentifiers(rows []directorycontract.IdentifierRow) []directorycontract.IdentifierRow {
	out := make([]directorycontract.IdentifierRow, 0, len(rows))
	for _, row := range rows {
		if row.Enabled {
			out = append(out, row)
		}
	}
	return out
}

// identifierRows projects the directory's read model onto B2/B4's rows: the
// badge is this package's own copy, never the stored value.
func identifierRows(rows []directorycontract.IdentifierRow) []ui.AccountIdentifierRow {
	out := make([]ui.AccountIdentifierRow, 0, len(rows))
	for _, row := range rows {
		badge := ui.Badge{Variant: "warning", Label: "pending"}
		if row.Verified {
			badge = ui.Badge{Variant: "success", Label: "verified"}
		}
		out = append(out, ui.AccountIdentifierRow{Type: row.Type, Value: row.Value, Badge: badge})
	}
	return out
}

// profileBucketKey names the B2 form a descriptor belongs to. It reuses A7's
// ordering buckets (required → additional → sensitive) so the same attribute
// lands in the same place on both surfaces.
func accountProfileBucketKey(d directorycontract.FieldDescriptor) string {
	switch descriptorBucket(d) {
	case 0:
		return profileGroupRequired
	case 2:
		return profileGroupSensitive
	default:
		return profileGroupAdditional
	}
}

// profileForm is B2's render input. nameSet distinguishes "no name was
// submitted" from "an empty name was submitted" (the second is a 422 that must
// keep the user's empty box, not restore the stored name).
type accountProfileForm struct {
	name    string
	nameSet bool
	vals    map[string][]string
	errs    []ui.FieldError
	failed  string // the group whose summary is rendered
	notice  string
}

func (h *handler) handleAccountProfile(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	switch r.Method {
	case http.MethodGet:
		tenant, ok := issuer.TenantFromContext(r.Context())
		if !ok {
			h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on profile page")
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		h.renderAccountProfile(w, r, tenant, sess,
			accountProfileForm{notice: accountProfileNotice(r.URL.Query().Get("saved"))}, http.StatusOK)
	case http.MethodPost:
		if !sameOrigin(r) {
			h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
			return
		}
		h.accountProfilePOST(w, r, sess)
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

func accountProfileNotice(saved string) string {
	switch saved {
	case profileGroupName:
		return accountNameSavedNotice
	case profileGroupRequired, profileGroupAdditional, profileGroupSensitive:
		return accountSavedNotice
	default:
		return ""
	}
}

func (h *handler) renderAccountProfile(w http.ResponseWriter, r *http.Request, tenant tenancy.Tenant,
	sess *session.Session, in accountProfileForm, status int) {
	page, ok := h.accountProfileView(w, r, tenant, sess, in)
	if !ok {
		return
	}
	if err := h.accountPageStatus(w, r, status, "account-profile", "Profile", accountProfilePath, page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: profile page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// profileView assembles B2 (032ec §7). Values come from `in.vals` when a POST
// was rejected and from the stored bag otherwise, so a 422 never loses what the
// user typed and a GET never shows a stale value.
func (h *handler) accountProfileView(w http.ResponseWriter, r *http.Request, tenant tenancy.Tenant,
	sess *session.Session, in accountProfileForm) (*ui.AccountProfilePage, bool) {
	if h.deps.Attrs == nil || h.deps.Accounts == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: profile seams absent")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return nil, false
	}
	page := &ui.AccountProfilePage{
		Notice:          in.notice,
		Retry:           h.retryLink(r, accountProfilePath),
		IdentifiersLink: ui.Link{Href: publicPath(r, accountIdentifiersPath, ""), Text: accountIdentifiersLink},
	}
	fields, err := h.deps.Attrs.Fields(r.Context(), tenant.ID)
	if err != nil && !errors.Is(err, directorycontract.ErrNoActiveSchema) {
		h.deps.Log.ErrorContext(r.Context(), "flows: attribute schema read failed", "error", err)
		page.Error = accountProfileFailed
		return page, true
	}
	acct, err := h.deps.Accounts.Account(r.Context(), tenant.ID, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account read failed", "error", err)
		page.Error = accountProfileFailed
		return page, true
	}
	page.Identifiers = identifierRows(enabledIdentifiers(acct.Identifiers))

	vals := decodeStoredBag(acct.UserMetadata)
	for name, v := range in.vals {
		vals[name] = v
	}

	name := acct.Name
	if in.nameSet {
		name = in.name
	}
	nameErr := fieldMessage(in.errs, "name")
	nameBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "name", Name: "name", Value: name, Autocomplete: "name", Required: true,
		Error: nameErr, Invalid: nameErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return nil, false
	}
	groups := []ui.AccountFormGroup{{
		Heading: "Full name",
		Action:  publicPath(r, accountProfilePath, ""),
		Group:   profileGroupName,
		Fields:  []ui.Field{{ID: "name", Label: "Full name", Required: true, Body: nameBody}},
		Submit:  ui.Button{Label: "Save", Variant: "primary", Type: "submit"},
		Cancel:  ui.Link{Href: publicPath(r, "/account", ""), Text: "Cancel"},
	}}
	if in.failed == profileGroupName {
		groups[0].Summary = ui.FormSummary{Heading: profileSummaryHeading, Errors: in.errs}
	}

	editable := make([]directorycontract.FieldDescriptor, 0, len(fields))
	for _, d := range orderDescriptors(fields) {
		if d.ReadOnly {
			row, err := descriptorField(d, vals[d.Name], fieldMessage(in.errs, d.Name))
			if err != nil {
				h.renderFail(w, r, d.Kind, err)
				return nil, false
			}
			page.ReadOnly = append(page.ReadOnly, row)
			continue
		}
		editable = append(editable, d)
	}
	for _, bucket := range []struct{ key, heading string }{
		{profileGroupRequired, "Required details"},
		{profileGroupAdditional, "Additional details"},
		{profileGroupSensitive, "Sensitive details"},
	} {
		rows := make([]ui.Field, 0, len(editable))
		for _, d := range editable {
			if accountProfileBucketKey(d) != bucket.key {
				continue
			}
			row, err := descriptorField(d, vals[d.Name], fieldMessage(in.errs, d.Name))
			if err != nil {
				h.renderFail(w, r, d.Kind, err)
				return nil, false
			}
			rows = append(rows, row)
		}
		if len(rows) == 0 {
			continue
		}
		g := ui.AccountFormGroup{
			Heading: bucket.heading,
			Action:  publicPath(r, accountProfilePath, ""),
			Group:   bucket.key,
			Fields:  rows,
			Submit:  ui.Button{Label: "Save", Variant: "primary", Type: "submit"},
			Cancel:  ui.Link{Href: publicPath(r, "/account", ""), Text: "Cancel"},
		}
		if in.failed == bucket.key {
			g.Summary = ui.FormSummary{Heading: profileSummaryHeading, Errors: in.errs}
		}
		groups = append(groups, g)
	}
	page.Groups = groups
	if len(editable) == 0 && len(fields) > 0 {
		page.Note = accountManagedNote
	}
	return page, true
}

// profilePOST handles one group (E18/A). Only that group's keys are submitted,
// so UpdateProfile's merge leaves every other stored value untouched.
func (h *handler) accountProfilePOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on profile save")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.Users == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: profile writer absent")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	group := r.PostFormValue("group")
	switch group {
	case profileGroupName:
		name := strings.TrimSpace(r.PostFormValue("name"))
		err := h.deps.Users.UpdateName(r.Context(), tenant.ID, tenant.Region, sess.Subject, name)
		var ferrs directorycontract.FieldErrors
		if errors.As(err, &ferrs) && len(ferrs) > 0 {
			h.renderAccountProfile(w, r, tenant, sess, accountProfileForm{
				name: name, nameSet: true, errs: uiFieldErrors(ferrs), failed: group,
			}, http.StatusUnprocessableEntity)
			return
		}
		if err != nil {
			h.directoryWriteFailed(w, r, err)
			return
		}
		http.Redirect(w, r, publicPath(r, accountProfilePath, "saved="+group), http.StatusSeeOther)
	case profileGroupRequired, profileGroupAdditional, profileGroupSensitive:
		fields, ok := h.accountProfileGroupFields(w, r, tenant, group)
		if !ok {
			return
		}
		input, submitted := profileInput(fields, r)
		_, fieldErrs, err := h.deps.Users.UpdateProfile(r.Context(), tenant.ID, tenant.Region, sess.Subject, input)
		if len(fieldErrs) > 0 {
			h.renderAccountProfile(w, r, tenant, sess, accountProfileForm{
				vals: submitted, errs: uiFieldErrors(fieldErrs), failed: group,
			}, http.StatusUnprocessableEntity)
			return
		}
		if err != nil {
			h.directoryWriteFailed(w, r, err)
			return
		}
		http.Redirect(w, r, publicPath(r, accountProfilePath, "saved="+group), http.StatusSeeOther)
	default:
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
	}
}

// profileGroupFields is the server-side authority for which attributes a group
// POST may touch: the same compiled schema A7 renders, filtered to that bucket
// and to what the user may write.
func (h *handler) accountProfileGroupFields(w http.ResponseWriter, r *http.Request, tenant tenancy.Tenant,
	group string) ([]directorycontract.FieldDescriptor, bool) {
	if h.deps.Attrs == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: attribute schema seam absent")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return nil, false
	}
	fields, err := h.deps.Attrs.Fields(r.Context(), tenant.ID)
	if err != nil {
		if errors.Is(err, directorycontract.ErrNoActiveSchema) {
			h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
			return nil, false
		}
		h.deps.Log.ErrorContext(r.Context(), "flows: attribute schema read failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return nil, false
	}
	out := make([]directorycontract.FieldDescriptor, 0, len(fields))
	for _, d := range fields {
		if !d.ReadOnly && accountProfileBucketKey(d) == group {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		return nil, false
	}
	return out, true
}

// directoryWriteFailed maps a self-service write failure: an unknown subject is
// a 404, everything else is logged and answered with the fixed server-fault
// copy (never a message that leaks which constraint failed).
func (h *handler) directoryWriteFailed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, directorycontract.ErrUserNotFound) {
		h.terminalError(w, r, http.StatusNotFound, "not_found", "Account not found.")
		return
	}
	h.deps.Log.ErrorContext(r.Context(), "flows: directory write failed", "error", err)
	h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
}
