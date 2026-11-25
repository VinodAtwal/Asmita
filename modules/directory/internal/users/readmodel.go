package users

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Fields implements contract.AttributeSchema (032ea §4.1): the tenant's active
// schema projected onto what a self-service form may render, in declaration
// order. The compiled schema never crosses the boundary — only descriptors.
func (s *Service) Fields(ctx context.Context, tenantID string) ([]contract.FieldDescriptor, error) {
	schema, err := s.activeSchema(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.FieldDescriptor, 0, len(schema.Attributes))
	for _, a := range schema.Attributes {
		// Q1's projection rule: readable_by=self is the gate for returning a
		// descriptor AT ALL; writable_by decides whether it is editable.
		if a.ReadableBy != attributeschema.PrincipalSelf {
			continue
		}
		out = append(out, contract.FieldDescriptor{
			Name:        a.Name,
			Bag:         a.Bag.String(),
			Kind:        string(a.Kind),
			Required:    a.Required,
			Sensitive:   a.Sensitive,
			WritableBy:  a.WritableBy.String(),
			ReadableBy:  a.ReadableBy.String(),
			DisplayName: a.DisplayName,
			Description: a.Description,
			ReadOnly:    a.WritableBy != attributeschema.PrincipalSelf,
			Enum:        a.Rules.Enum,
			MinLength:   a.Rules.MinLength,
			MaxLength:   a.Rules.MaxLength,
			PatternText: a.Rules.PatternText,
			MinNumber:   a.Rules.MinNumber.String(),
			MaxNumber:   a.Rules.MaxNumber.String(),
			MinDate:     dateRule(a.Rules.MinDate),
			MaxDate:     dateRule(a.Rules.MaxDate),
			MaxItems:    a.Rules.MaxItems,
			Default:     a.Default,
		})
	}
	return out, nil
}

// Validate implements contract.AttributeSchema (032ea §4.1): the single
// authority for attribute input. It loads the subject's CURRENT bag itself so
// no caller has to fetch user_metadata to validate against it, and enforces
// requiredness on the MERGED result so a user cannot drop a required attribute.
func (s *Service) Validate(ctx context.Context, tenantID, subject, bag string,
	input map[string]json.RawMessage) (map[string]json.RawMessage, []contract.FieldError, error) {
	schema, err := s.activeSchema(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	uid, err := uuid.Parse(subject)
	if err != nil {
		return nil, nil, contract.ErrUserNotFound
	}
	row, err := s.store.GetUser(ctx, tx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, contract.ErrUserNotFound
		}
		return nil, nil, err
	}
	// Existing bag for the SAME bag being validated: requiredness is enforced
	// on the merged result so a user cannot drop a required attribute (index
	// O5). app_metadata is loaded but never returned — only merged (D-E4).
	existing := row.UserMetadata
	if bag == attributeschema.BagAppMetadata.String() {
		existing = row.AppMetadata
	}
	accepted, errs := schema.ValidateBag(bag, bagMap(existing), input)
	if len(errs) > 0 {
		return nil, FieldErrors(errs), nil
	}
	return accepted, nil, nil
}

// Account implements contract.UserReader (032ea §4.3): the identity line B1
// draws, the attribute bag A7/B2 pre-fill from, and the identifiers B4 lists.
// An unknown, deleted or disabled subject is ErrUserNotFound — never a
// zero-valued profile that would render as a real account (I13).
func (s *Service) Account(ctx context.Context, tenantID, subject string) (contract.AccountProfile, error) {
	uid, err := uuid.Parse(subject)
	if err != nil {
		return contract.AccountProfile{}, contract.ErrUserNotFound
	}
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return contract.AccountProfile{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row, err := s.store.GetUser(ctx, tx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.AccountProfile{}, contract.ErrUserNotFound
	}
	if err != nil {
		return contract.AccountProfile{}, err
	}
	if row.TenantID != tenantID || row.Status != "active" {
		return contract.AccountProfile{}, contract.ErrUserNotFound
	}

	rows, err := s.ids.ListTx(ctx, tx, tenantID, subject)
	if err != nil {
		return contract.AccountProfile{}, err
	}
	enabled, err := s.ids.EnabledTypesTx(ctx, tx, tenantID)
	if err != nil {
		return contract.AccountProfile{}, err
	}
	passwordSet, err := s.creds.HasPasswordTx(ctx, tx, tenantID, subject)
	if err != nil {
		return contract.AccountProfile{}, err
	}

	profile := contract.AccountProfile{
		Subject:     subject,
		Name:        row.Name,
		Email:       row.Email,
		Status:      row.Status,
		Region:      row.Region,
		PasswordSet: passwordSet,
	}
	// Fixed order so the page's form order is stable across requests (032ec C4).
	for _, typ := range []string{"username", "email", "phone"} {
		if enabled[typ] {
			profile.EnabledIdentifierTypes = append(profile.EnabledIdentifierTypes, typ)
		}
	}
	phoneVerified := false
	for _, r := range rows {
		switch r.Type {
		case "username":
			// A pending change leaves TWO username rows: the verified current
			// value and the unverified replacement (032ec B4). The identity line
			// shows the value that actually works at sign-in.
			if profile.Username == "" || r.Verified {
				profile.Username = r.Value
			}
		case "phone":
			if profile.Phone == "" || (r.Verified && !phoneVerified) {
				profile.Phone = r.Value
				phoneVerified = r.Verified
			}
		}
		profile.Identifiers = append(profile.Identifiers, contract.IdentifierRow{
			Type:     r.Type,
			Value:    r.Value,
			Verified: r.Verified,
			Enabled:  enabled[r.Type],
		})
	}
	filtered, err := s.selfReadableBag(ctx, tenantID, row.UserMetadata)
	if err != nil {
		return contract.AccountProfile{}, err
	}
	profile.UserMetadata = filtered
	return profile, nil
}

// activeSchema loads and compiles the tenant's active schema, deny-closed.
func (s *Service) activeSchema(ctx context.Context, tenantID string) (*attributeschema.Schema, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return s.schemaTx(ctx, tx, tenantID)
}

func (s *Service) schemaTx(ctx context.Context, tx pgx.Tx, tenantID string) (*attributeschema.Schema, error) {
	ver, ok, err := s.schema.GetActiveTx(ctx, tx, tenantID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNoActiveSchema
	}
	schema, _, err := attributeschema.Compile(ver.Spec, s.log)
	if err != nil {
		return nil, err
	}
	return schema, nil
}

// selfReadableBag projects the stored bag onto readable_by == self. A hidden
// attribute's VALUE is as hidden as its label, or Fields would suppress the
// label while Account leaked the value. Keys the schema no longer declares are
// dropped — deny-closed by default.
func (s *Service) selfReadableBag(ctx context.Context, tenantID string, stored json.RawMessage) (json.RawMessage, error) {
	if len(stored) == 0 {
		return json.RawMessage(`{}`), nil
	}
	schema, err := s.activeSchema(ctx, tenantID)
	if err != nil {
		// A tenant that has published no schema declares no readable
		// attribute, so the projection is the empty bag — the same
		// ErrNoActiveSchema carve-out Fields makes (032ea §8 Q14 A). Erroring
		// here would 500 the account page of every such tenant.
		if errors.Is(err, ErrNoActiveSchema) {
			return json.RawMessage(`{}`), nil
		}
		return nil, err
	}
	allowed := make(map[string]bool, len(schema.Attributes))
	for _, a := range schema.Attributes {
		if a.ReadableBy == attributeschema.PrincipalSelf {
			allowed[a.Name] = true
		}
	}
	bag := map[string]json.RawMessage{}
	if err := json.Unmarshal(stored, &bag); err != nil {
		return nil, fmt.Errorf("users: stored metadata is not a JSON object: %w", err)
	}
	out := map[string]json.RawMessage{}
	for k, v := range bag {
		if allowed[k] {
			out[k] = v
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func bagMap(raw json.RawMessage) map[string]json.RawMessage {
	if len(raw) == 0 {
		return map[string]json.RawMessage{}
	}
	out := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]json.RawMessage{}
	}
	return out
}

// dateRule renders a date rule as RFC3339, empty for an unset bound.
func dateRule(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
