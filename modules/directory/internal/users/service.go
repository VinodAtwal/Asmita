// Package users holds the shared user create/update spine (032ea D-E3): one
// implementation of the sequence, consumed by BOTH the admin HTTP handler and
// contract.UserWriter, so the two paths cannot drift (research F2.5).
package users

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strconv"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschemastore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/passwordpolicy"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNoActiveSchema means the tenant has no published attribute schema; a
// metadata write against it is denied (010 §3.5 F4, STRUCTURE rule 7). It
// ALIASES the contract sentinel (032ea §8 Q14 = A) so errors.Is matches
// across internal/users and internal/httpapi and across the module boundary
// without a second identity.
var ErrNoActiveSchema = contract.ErrNoActiveSchema

// ErrNotJSONObject marks a bag body that is not a JSON object; the caller maps
// it to a 400 (012 §3.6).
var ErrNotJSONObject = errors.New("is not a JSON object")

// Deps are the spine's collaborators — every one of them directory-internal.
type Deps struct {
	Pool   *pgxpool.Pool
	Store  *store.Store
	Schema *attributeschemastore.Store
	Ids    *identifiers.Store
	Creds  *credentials.Store
	Outbox *outbox.Store
	Audit  auditcontract.AuditRecorder
	Log    *slog.Logger
}

// Service is the shared create/update spine. The admin path runs it on the
// handler's request tx; the contract methods open their own tenancy.Begin and
// defer Rollback (the loginverify posture, 032ea §5).
type Service struct {
	pool   *pgxpool.Pool
	store  *store.Store
	schema *attributeschemastore.Store
	ids    *identifiers.Store
	creds  *credentials.Store
	outbox *outbox.Store
	audit  auditcontract.AuditRecorder
	log    *slog.Logger
}

func New(d Deps) *Service {
	return &Service{
		pool: d.Pool, store: d.Store, schema: d.Schema, ids: d.Ids,
		creds: d.Creds, outbox: d.Outbox, audit: d.Audit, log: d.Log,
	}
}

// CreateArgs is the shared input. NOTE: no AppMetadata field exists here.
type CreateArgs struct {
	Email        string
	Name         string
	Username     string
	Password     string
	UserMetadata json.RawMessage
	// Actor is the audit actor: "admin" on the admin path, the new subject on
	// self-service (032ea §5 step 7).
	Actor string
}

// CreateTx is the self-service create: identical to CreateAdminTx but with no
// app_metadata parameter at all (D-E4 — a self-service caller cannot name the
// field) and the email identifier landing at verified=false (D-E5).
func (s *Service) CreateTx(ctx context.Context, tx pgx.Tx, tenantID, region string, a CreateArgs) (subject string, err error) {
	return s.createTx(ctx, tx, tenantID, region, a, nil, false)
}

// CreateAdminTx is the admin-only variant: identical, plus app_metadata and
// the email identifier at verified=true (today's behaviour, httpapi/users.go:81).
func (s *Service) CreateAdminTx(ctx context.Context, tx pgx.Tx, tenantID, region string, a CreateArgs, appMetadata json.RawMessage) (subject string, err error) {
	return s.createTx(ctx, tx, tenantID, region, a, appMetadata, true)
}

// createTx executes, in this order, inside the caller's single transaction
// (032ea §5). Any step's error aborts the tx — nothing partial is observable.
func (s *Service) createTx(ctx context.Context, tx pgx.Tx, tenantID, region string, a CreateArgs, appMetadata json.RawMessage, emailVerified bool) (string, error) {
	email := NormalizeEmail(a.Email)
	name := strings.TrimSpace(a.Name)
	var fields contract.FieldErrors
	if !ValidEmail(email) {
		fields = append(fields, contract.FieldError{Pointer: "/email", Detail: "must be a valid email address"})
	}
	if name == "" {
		fields = append(fields, contract.FieldError{Pointer: "/name", Detail: "must not be empty"})
	}
	if len(fields) > 0 {
		return "", fields
	}

	// §5 step 1a (Q17 A): the policy verdict must precede EVERY account-
	// existence signal — FindActiveUserByEmail below and the identifiers_unique
	// arbiter both announce whether the address is taken, so a weak password
	// answered the uniform 303 when taken and 422 /password when free.
	if a.Password != "" {
		if err := s.creds.CheckPasswordPolicyTx(ctx, tx, tenantID, []byte(a.Password)); err != nil {
			return "", mapPasswordErr(err)
		}
	}

	userMeta := json.RawMessage(`{}`)
	if len(a.UserMetadata) > 0 {
		var fieldErrs []contract.FieldError
		var err error
		userMeta, fieldErrs, err = s.Merge(ctx, tx, tenantID, "user_metadata", nil, a.UserMetadata)
		if err != nil {
			return "", err
		}
		if len(fieldErrs) > 0 {
			return "", contract.FieldErrors(fieldErrs)
		}
	}
	appMeta := json.RawMessage(`{}`)
	if len(appMetadata) > 0 {
		var fieldErrs []contract.FieldError
		var err error
		appMeta, fieldErrs, err = s.Merge(ctx, tx, tenantID, "app_metadata", nil, appMetadata)
		if err != nil {
			return "", err
		}
		if len(fieldErrs) > 0 {
			return "", contract.FieldErrors(fieldErrs)
		}
	}

	if _, exists, err := s.store.FindActiveUserByEmail(ctx, tx, email); err != nil {
		return "", err
	} else if exists {
		return "", contract.ErrEmailTaken
	}

	rawID, err := ids.New()
	if err != nil {
		return "", err
	}
	uid, err := uuid.Parse(rawID)
	if err != nil {
		return "", err
	}
	if err := s.store.InsertUser(ctx, tx, store.UserRow{
		ID: uid, TenantID: tenantID, Region: region,
		Email: email, Name: name, Status: "active",
		UserMetadata: userMeta, AppMetadata: appMeta,
	}); err != nil {
		return "", err
	}
	if err := s.ids.EnsureTx(ctx, tx, tenantID, region, uid.String(), "email", email, emailVerified); err != nil {
		return "", mapIdentErr(err, "email")
	}
	if a.Username != "" {
		if err := s.ids.EnsureTx(ctx, tx, tenantID, region, uid.String(), "username", a.Username, true); err != nil {
			return "", mapIdentErr(err, "username")
		}
	}
	if a.Password != "" {
		if err := s.creds.SetPasswordTx(ctx, tx, tenantID, region, uid.String(), []byte(a.Password)); err != nil {
			return "", mapPasswordErr(err)
		}
	}
	actor := a.Actor
	if actor == "" {
		actor = "admin"
	}
	if err := s.recordMutation(ctx, tx, tenantID, region, actor, "user.create", outbox.SubjectUserCreated, "user", uid.String()); err != nil {
		return "", err
	}
	return uid.String(), nil
}

// CreateSelf implements contract.UserWriter: the whole body runs in ONE
// transaction opened here and committed only on success.
func (s *Service) CreateSelf(ctx context.Context, tenantID, region string, req contract.CreateUserSelfRequest) (string, error) {
	tx, err := s.begin(ctx, tenantID, region)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	subject, err := s.CreateTx(ctx, tx, tenantID, region, CreateArgs{
		Email:        req.Email,
		Name:         req.Name,
		Username:     req.Username,
		Password:     req.Password,
		UserMetadata: req.UserMetadata,
		Actor:        "self",
	})
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("users: commit: %w", err)
	}
	return subject, nil
}

// UpdateProfile merges input into user_metadata under the active schema and
// persists the accepted bag. Validation runs here deny-closed so a caller
// cannot skip it (032ea C4); app_metadata is never read or written.
func (s *Service) UpdateProfile(ctx context.Context, tenantID, region, subject string,
	input map[string]json.RawMessage) (map[string]json.RawMessage, []contract.FieldError, error) {
	tx, err := s.begin(ctx, tenantID, region)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	uid, err := uuid.Parse(subject)
	if err != nil {
		return nil, nil, fmt.Errorf("users: subject: %w", err)
	}
	current, err := s.store.GetUser(ctx, tx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, contract.ErrUserNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	accepted, fieldErrs, err := s.mergeMap(ctx, tx, tenantID, "user_metadata", current.UserMetadata, input)
	if err != nil {
		return nil, nil, err
	}
	if len(fieldErrs) > 0 {
		return nil, fieldErrs, nil
	}
	raw, err := json.Marshal(accepted)
	if err != nil {
		return nil, nil, err
	}
	meta := json.RawMessage(raw)
	if _, err := s.store.UpdateUser(ctx, tx, uid, store.UserPatch{UserMetadata: &meta}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, contract.ErrUserNotFound
		}
		return nil, nil, err
	}
	if err := s.recordMutation(ctx, tx, tenantID, region, subject, "user.update", outbox.SubjectUserUpdated, "user", subject); err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("users: commit: %w", err)
	}
	return accepted, nil, nil
}

// SetPassword replaces the subject's password in one transaction: directory-
// enforced tenants.password_policy → argon2id hash → outbox + audit. It does
// NOT touch sessions — the caller owns session containment (032ec B3).
func (s *Service) SetPassword(ctx context.Context, tenantID, region, subject, newPassword string) error {
	tx, err := s.begin(ctx, tenantID, region)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := s.creds.SetPasswordTx(ctx, tx, tenantID, region, subject, []byte(newPassword)); err != nil {
		return mapPasswordErr(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("users: commit: %w", err)
	}
	return nil
}

// UpdateName replaces the subject's display name (032ec §7 B2). `name` is a
// reserved attribute name, so UpdateProfile can never carry it; this mirrors
// SetPassword's shape: validate → one write → outbox + audit in ONE tx.
func (s *Service) UpdateName(ctx context.Context, tenantID, region, subject, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return contract.FieldErrors{{Pointer: "/name", Detail: "must not be empty"}}
	}
	tx, err := s.begin(ctx, tenantID, region)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := s.store.UpdateUser(ctx, tx, uuid.MustParse(subject), store.UserPatch{Name: &name}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return contract.ErrUserNotFound
		}
		return err
	}
	if err := s.recordMutationExtra(ctx, tx, tenantID, region, subject, "user.update",
		outbox.SubjectUserUpdated, "user", subject, map[string]string{"field": "name"}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("users: commit: %w", err)
	}
	return nil
}

// Deactivate implements contract.UserWriter (032ed §4.1): flip the subject's
// status to 'disabled' with the outbox event and the audit row in ONE tx.
// Idempotent — an already-disabled subject returns nil and writes nothing, so
// a double submit cannot emit a second event. The WHERE clause pins
// status='active' rather than '<> deleted' precisely so that idempotency is
// visible in the row count instead of being re-derived from a timestamp.
// A 'deleted' (or absent) subject is ErrUserNotFound: a caller must never read
// "no such account" as a successful deactivation.
func (s *Service) Deactivate(ctx context.Context, tenantID, region, subject string) error {
	id, err := uuid.Parse(subject)
	if err != nil {
		return contract.ErrUserNotFound
	}
	tx, err := s.begin(ctx, tenantID, region)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var updated string
	err = tx.QueryRow(ctx, `
UPDATE directory.users SET status='disabled', updated_at=now()
 WHERE tenant_id=$1 AND id=$2 AND status='active'
RETURNING id::text`, tenantID, id).Scan(&updated)
	switch {
	case err == nil:
	case errors.Is(err, pgx.ErrNoRows):
		var status string
		if err := tx.QueryRow(ctx,
			`SELECT status FROM directory.users WHERE tenant_id=$1 AND id=$2`,
			tenantID, id).Scan(&status); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return contract.ErrUserNotFound
			}
			return err
		}
		if status == "disabled" {
			return nil // already deactivated — no second event (idempotent)
		}
		return contract.ErrUserNotFound
	default:
		return err
	}

	if err := s.recordMutationExtra(ctx, tx, tenantID, region, subject, "user.status_changed",
		outbox.SubjectUserStatus, "user", subject,
		map[string]string{"status": "disabled", "via": "self_service"}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("users: commit: %w", err)
	}
	return nil
}

// AddIdentifier records a pending (unverified) identifier for the subject in one
// transaction (032ec B4): enabled-type check → value conflict check → replace
// any unverified row of that type → insert → outbox + audit. The verified row
// of the same type is untouched, so the current login identifier keeps working
// until the change is confirmed.
func (s *Service) AddIdentifier(ctx context.Context, tenantID, region, subject, typ, value string) error {
	tx, err := s.begin(ctx, tenantID, region)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	enabled, err := s.ids.EnabledTypesTx(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	if !enabled[typ] {
		return contract.ErrIdentifierType
	}
	if typ == "email" {
		// The canonical contact column is what AccountProfile.Email reads, so an
		// address another active user already owns is a conflict even when its
		// identifier row is gone.
		if _, exists, err := s.store.FindActiveUserByEmail(ctx, tx, NormalizeEmail(value)); err != nil {
			return err
		} else if exists {
			return contract.ErrIdentifierTaken
		}
	}
	if err := s.ids.AddPendingTx(ctx, tx, tenantID, region, subject, typ, value); err != nil {
		return mapIdentifierErr(err)
	}
	if err := s.recordMutationExtra(ctx, tx, tenantID, region, subject, "user.update",
		outbox.SubjectUserUpdated, "user", subject,
		map[string]string{"field": "identifier", "identifier_type": typ, "pending": "true"}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("users: commit: %w", err)
	}
	return nil
}

// ApplyIdentifierChange promotes the subject's pending identifier of that type
// and deletes the previously verified one in one transaction (032ec B4),
// returning the removed value so the caller can notify it. An email change also
// moves directory.users.email — the canonical contact column — to the new
// address in the same transaction.
func (s *Service) ApplyIdentifierChange(ctx context.Context, tenantID, region, subject, typ string) (string, error) {
	tx, err := s.begin(ctx, tenantID, region)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	promoted, removed, err := s.ids.PromoteTx(ctx, tx, tenantID, subject, typ)
	if err != nil {
		if errors.Is(err, identifiers.ErrNoPending) {
			return "", contract.ErrNoPending
		}
		return "", err
	}
	if typ == "email" {
		email := promoted
		if _, err := s.store.UpdateUser(ctx, tx, uuid.MustParse(subject), store.UserPatch{Email: &email}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", contract.ErrUserNotFound
			}
			return "", err
		}
	}
	if err := s.recordMutationExtra(ctx, tx, tenantID, region, subject, "user.update",
		outbox.SubjectUserUpdated, "user", subject,
		map[string]string{"field": "identifier", "identifier_type": typ, "removed": strconv.FormatBool(removed != "")}); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("users: commit: %w", err)
	}
	return removed, nil
}

// Merge compiles the tenant's active schema and validates input onto existing,
// returning the merged bag to persist (010 §3.7/§3.8). This is THE validation
// authority for a bag (M1.3, D-E2) and is shared by the admin handler and the
// spine so the two cannot drift. It is byte-for-byte the behaviour
// httpapi/attrs.go had: a missing active schema is a deny-closed error even
// when the input bag is empty, so a PATCH of `{}` can never bypass requiredness.
func (s *Service) Merge(ctx context.Context, tx pgx.Tx, tenantID, bag string, existing, input json.RawMessage) (json.RawMessage, []contract.FieldError, error) {
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if len(existing) == 0 {
		existing = json.RawMessage(`{}`)
	}
	ver, ok, err := s.schema.GetActiveTx(ctx, tx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, ErrNoActiveSchema
	}
	schema, _, err := attributeschema.Compile(ver.Spec, s.log)
	if err != nil {
		return nil, nil, err
	}
	existingMap := map[string]json.RawMessage{}
	if err := json.Unmarshal(existing, &existingMap); err != nil {
		return nil, nil, fmt.Errorf("existing metadata %w", ErrNotJSONObject)
	}
	inputMap := map[string]json.RawMessage{}
	if err := json.Unmarshal(input, &inputMap); err != nil {
		return nil, nil, fmt.Errorf("%s %w", bag, ErrNotJSONObject)
	}
	merged, errs := schema.ValidateBag(bag, existingMap, inputMap)
	if len(errs) > 0 {
		return nil, FieldErrors(errs), nil
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return nil, nil, err
	}
	return raw, nil, nil
}

func (s *Service) mergeMap(ctx context.Context, tx pgx.Tx, tenantID, bag string, existing json.RawMessage, input map[string]json.RawMessage) (map[string]json.RawMessage, []contract.FieldError, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, nil, err
	}
	merged, fieldErrs, err := s.Merge(ctx, tx, tenantID, bag, existing, raw)
	if err != nil {
		return nil, nil, err
	}
	if len(fieldErrs) > 0 {
		return nil, fieldErrs, nil
	}
	out := map[string]json.RawMessage{}
	if err := json.Unmarshal(merged, &out); err != nil {
		return nil, nil, err
	}
	return out, fieldErrs, nil
}

func (s *Service) begin(ctx context.Context, tenantID, region string) (pgx.Tx, error) {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID, Region: region})
	if err != nil {
		return nil, fmt.Errorf("users: begin: %w", err)
	}
	return tx, nil
}

// recordMutation writes, on the caller's tx: (1) a directory.outbox event row
// and (2) the append-only audit_log row, sharing event_id (013 §3.5). Both
// commit or roll back with the business write (STRUCTURE rule 3). Payload is
// metadata-only — never an email, a name or a metadata value.
func (s *Service) recordMutation(ctx context.Context, tx pgx.Tx, tenantID, region, actor, action, subject, resourceType, resourceID string) error {
	return s.recordMutationExtra(ctx, tx, tenantID, region, actor, action, subject, resourceType, resourceID, nil)
}

// recordMutationExtra is recordMutation plus metadata-only fields for the
// actions that need to say WHICH field moved (032ec B4: identifier type, whether
// a value was replaced). Values are never included — the payload stays
// metadata-only (STRUCTURE rule 7).
func (s *Service) recordMutationExtra(ctx context.Context, tx pgx.Tx, tenantID, region, actor, action, subject, resourceType, resourceID string, extra map[string]string) error {
	eventID, err := ids.New()
	if err != nil {
		return err
	}
	body := map[string]string{
		"action":        action,
		"resource_type": resourceType,
		"resource_id":   resourceID,
	}
	for k, v := range extra {
		body[k] = v
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if err := s.outbox.Append(ctx, tx, evbus.Event{
		ID:       eventID,
		Type:     subject,
		Source:   outbox.Source,
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		TenantID: tenantID,
		Region:   region,
		Payload:  payload,
	}); err != nil {
		return err
	}
	return s.audit.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  eventID,
		Entity:   resourceID,
		Action:   action,
		Actor:    actor,
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		TenantID: tenantID,
		Region:   region,
		Payload:  payload,
	})
}

// NormalizeEmail trims and lower-cases the canonical contact. Exported so the
// admin handler and this spine share ONE implementation (no drift).
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// ValidEmail reports whether s is a bare RFC 5322 address (no display name).
func ValidEmail(s string) bool {
	if s == "" {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// FieldErrors maps attribute validation failures to path-tagged field verdicts
// (012 §3.8: pointer "/"+attr, bag-wide failures carry an empty pointer). It is
// the single implementation — the admin problem envelope and the authn form
// summary both build from it.
func FieldErrors(errs []error) []contract.FieldError {
	out := make([]contract.FieldError, 0, len(errs))
	for _, e := range errs {
		out = append(out, contract.FieldError{Pointer: attrPointer(e), Detail: e.Error()})
	}
	return out
}

func attrPointer(err error) string {
	var ae *attributeschema.Error
	if errors.As(err, &ae) && ae.Attr != "" {
		return "/" + ae.Attr
	}
	return ""
}

// mapIdentErr maps identifier-store failures onto the field vocabulary. An
// email conflict becomes contract.ErrEmailTaken — the uniform registration
// branch must never see a 409 — while username failures keep their sentinel so
// the admin path still answers 409 (032ea §5 mapping table).
func mapIdentErr(err error, typ string) error {
	if typ == "email" && (errors.Is(err, identifiers.ErrIdentifierTaken) || isUniqueViolation(err, "identifiers_unique")) {
		return contract.ErrEmailTaken
	}
	if isUniqueViolation(err, "identifiers_unique") {
		return contract.FieldErrors{{Pointer: "/" + typ, Detail: "is already in use"}}
	}
	return err
}

// mapIdentifierErr maps an AddPendingTx failure onto the B4 form vocabulary
// (032ec §9.2). The pointer is the form field id so the authn page can anchor
// its summary to the value input; ErrIdentifierTaken keeps its sentinel because
// the caller must answer it with the uniform exit, never a distinguishable one.
func mapIdentifierErr(err error) error {
	switch {
	case errors.Is(err, identifiers.ErrIdentifierTaken),
		isUniqueViolation(err, "identifiers_unique"):
		return contract.ErrIdentifierTaken
	case errors.Is(err, identifiers.ErrInvalidIdentifier):
		return contract.FieldErrors{{Pointer: "/identifier_value", Detail: "is not a valid value"}}
	case errors.Is(err, identifiers.ErrTooShort):
		return contract.FieldErrors{{Pointer: "/identifier_value", Detail: "is too short"}}
	case errors.Is(err, identifiers.ErrTooLong):
		return contract.FieldErrors{{Pointer: "/identifier_value", Detail: "is too long"}}
	case errors.Is(err, identifiers.ErrUsernameAtSign):
		return contract.FieldErrors{{Pointer: "/identifier_value", Detail: "may not contain @"}}
	default:
		return err
	}
}

// mapPasswordErr maps the three password-policy validation failures onto the
// /password field (032ea §7). Every other credential-store error — a missing
// tenants row, a malformed policy document, a hasher or DB fault — is
// infrastructure and falls through deny-closed.
func mapPasswordErr(err error) error {
	switch {
	case errors.Is(err, passwordpolicy.ErrTooShort),
		errors.Is(err, passwordpolicy.ErrTooLong),
		errors.Is(err, passwordpolicy.ErrOnDenyList):
		return contract.FieldErrors{{Pointer: "/password", Detail: err.Error()}}
	default:
		return err
	}
}

// isUniqueViolation reports a 23505 on the named constraint. The constraint
// name is part of the test: a bare 23505 would swallow an unrelated violation
// and misreport it as a duplicate (032ea §5, critic F1).
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}
