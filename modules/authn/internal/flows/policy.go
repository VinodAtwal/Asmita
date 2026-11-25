package flows

import "github.com/VinodAtwal/Asmita/libs/tenantconfig"

// KeyRequireVerifiedIdentifier is the registration gate D-E5 makes this slice
// the flag's first producer (032ea §7). Registration itself does not read it:
// it activates immediately with identifiers created at verified=false, and the
// login gate that CONSUMES it is a follow-up slice owned by the index's
// out-of-scope table.
const KeyRequireVerifiedIdentifier = "authn.login.require_verified_identifier"

// RegisterConfig declares authn's registration keys in the shared registry
// (032ea §7). authn.RegisterConfig chains it after token, webauthn and mfa.
// Any duplicate key is an error. The default is false, so registering the key
// changes no behaviour.
func RegisterConfig(reg *tenantconfig.Registry) error {
	return reg.RegisterPolicy(tenantconfig.Policy{
		Key:      KeyRequireVerifiedIdentifier,
		Default:  false,
		Decode:   tenantconfig.DecodeBool,
		Validate: tenantconfig.ValidateBool,
		Describe: "require a verified identifier before a self-registered account may sign in (032ea §7); false ships the verification gate deferred",
	})
}
