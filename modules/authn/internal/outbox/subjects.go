package outbox

// Source is the CloudEvents `source` value for authn events (mirrors
// directory's Source = "directory"; libs/evbus/event_test.go convention).
const Source = "authn"

// Subject catalog shipped at M2.7 (034a §3.1; declared by 016 Q7).
const (
	SubjectSessionCreated = "authn.v1.session.created"
	SubjectSessionEnded   = "authn.v1.session.ended"
	SubjectSessionRevoked = "authn.v1.session.revoked"
	SubjectGrantRevoked   = "authn.v1.grant.revoked"
	SubjectTokenIssued    = "authn.v1.token.issued"
	SubjectTokenRefreshed = "authn.v1.token.refresh_rotated"
	SubjectTokenReuse     = "authn.v1.token.reuse_detected"
	SubjectTokenRevoked   = "authn.v1.token.revoked"
	SubjectMFAEnrolled    = "authn.v1.mfa.enrolled"
	SubjectMFAVerified    = "authn.v1.mfa.verified"
	SubjectMFARemoved     = "authn.v1.mfa.removed"
	SubjectLoginSucceeded = "authn.v1.login.succeeded" // emitted by 034b §3.1
	SubjectLoginFailed    = "authn.v1.login.failed"    // emitted by 034b §3.1 (Q-A6=B)
	SubjectLogoutDeliver  = "authn.v1.logout.deliver"  // work rows — never published
)
