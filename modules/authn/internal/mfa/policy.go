package mfa

import (
	"context"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// Policy represents MFA policy
type Policy struct {
	Required bool
}

// PolicyReader reads MFA policy from tenant config
type PolicyReader interface {
	GetMFAPolicy(ctx context.Context, t tenancy.Tenant) (Policy, error)
}

// FromEffective derives MFA policy from tenant config effective
func FromEffective(eff tenantconfig.Effective) Policy {
	// Check tenant config policies for MFA
	// Default to off if not specified
	return Policy{Required: false}
}

// Enforcer enforces MFA policy
type Enforcer struct {
	Reader PolicyReader
}

func (e *Enforcer) IsRequired(ctx context.Context, t tenancy.Tenant) (bool, error) {
	if e.Reader == nil {
		return false, nil
	}
	p, err := e.Reader.GetMFAPolicy(ctx, t)
	if err != nil {
		return false, err
	}
	return p.Required, nil
}
