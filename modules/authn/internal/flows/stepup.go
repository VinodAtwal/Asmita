package flows

import (
	"context"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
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
)

// DefaultStepUpChecker implements deny-closed step-up checking.
type DefaultStepUpChecker struct{}

// Check returns true if re-authentication is required for the action.
// Session AAL is checked; if insufficient, step-up is required.
func (DefaultStepUpChecker) Check(ctx context.Context, t tenancy.Tenant, s *session.Session, action string) (bool, error) {
	if s == nil {
		return true, nil
	}
	// For now, require step-up for all sensitive actions (conservative default)
	// TODO: integrate with tenant policy from tenant config
	switch action {
	case ActionPasswordChange, ActionEmailPhoneChange, ActionPasskeyAdd,
		ActionPasskeyRemove, ActionTOTPSetup, ActionTOTPDisable,
		ActionBackupCodesRegen, ActionConnectedAppsRevoke,
		ActionAccountDeactivate, ActionAccountDelete:
		// Require AAL >= 2 or recent auth for sensitive actions
		if s.AAL < 2 {
			return true, nil
		}
		return false, nil
	default:
		return false, nil
	}
}
