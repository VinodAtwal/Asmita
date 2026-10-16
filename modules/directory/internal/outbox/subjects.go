// Package outbox owns the directory-owned transactional outbox
// (`directory.outbox`) and its relay (design 013; D008 §4). The append runs on
// the caller's tenant_app tx (same tx as the business + audit rows); the relay
// drains the queue on the system_batch pool through the libs/spi.Publisher seam.
package outbox

// Source is the CloudEvents `source` value for directory events (matches
// libs/evbus/event_test.go).
const Source = "directory"

// Subject catalog shipped at M1.7 (013 §3.1). Reserved families are declared
// here whether or not they are emitted.
const (
	SubjectUserCreated = "iam.v1.user.created"
	SubjectUserUpdated = "iam.v1.user.updated"
	SubjectUserStatus  = "iam.v1.user.status_changed"
	SubjectUserDeleted = "iam.v1.user.deleted"

	SubjectGroupCreated = "iam.v1.group.created"
	SubjectGroupUpdated = "iam.v1.group.updated"
	SubjectGroupDeleted = "iam.v1.group.deleted"

	SubjectMembershipAdded   = "iam.v1.membership.added"
	SubjectMembershipRevoked = "iam.v1.membership.revoked"

	SubjectAttributeSchemaPublished = "iam.v1.attribute_schema.published"

	SubjectTenantConfigUpdated = "iam.v1.tenant_config.updated"
)
