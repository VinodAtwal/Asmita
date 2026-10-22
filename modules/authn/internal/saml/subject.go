package saml

import (
	"context"
	"errors"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// DirectorySubjects resolves a SAML NameID through the directory's generic
// subject-key lookup (D031 D11, user decision 2026-10-22 Q-B).
//
// Which directory attribute the NameID maps to is **per tenant**: the tenant's
// IdP registration names it (`name_id_attribute`, default `email`). That is
// what makes the surface usable for a multi-tenant deployment where every
// organisation brings its own IdP and its own identifier shape — an email for
// one, an employee number for the next.
//
// A miss is an error, never a create: there is no just-in-time provisioning, so
// an unverified assertion can never mint an account (D11).
type DirectorySubjects struct {
	// Store reads the tenant's IdP registration (the name-id attribute).
	Store IDPStore
	// Users is the directory's subject-key lookup.
	Users directorycontract.UserResolver
}

// ResolveSubject resolves the NameID to a directory subject.
func (d DirectorySubjects) ResolveSubject(ctx context.Context, tenant tenancy.Tenant, nameID string) (string, error) {
	if d.Users == nil {
		return "", contract.ErrUnknownSubject
	}
	cfg, err := d.Store.Enabled(ctx, tenant)
	if err != nil {
		return "", contract.ErrUnknownSubject
	}
	subject, err := d.Users.ResolveBySubjectKey(ctx, tenant.ID, normalizeNameIDAttribute(cfg.NameIDAttribute), nameID)
	if err != nil {
		if errors.Is(err, directorycontract.ErrUserNotFound) {
			return "", contract.ErrUnknownSubject
		}
		return "", err
	}
	if subject == "" {
		return "", contract.ErrUnknownSubject
	}
	return subject, nil
}
