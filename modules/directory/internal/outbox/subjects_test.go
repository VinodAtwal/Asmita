package outbox

import (
	"regexp"
	"testing"
	"time"
)

func TestSubjectCatalog(t *testing.T) {
	subjects := []string{
		SubjectUserCreated, SubjectUserUpdated, SubjectUserStatus, SubjectUserDeleted,
		SubjectGroupCreated, SubjectGroupUpdated, SubjectGroupDeleted,
		SubjectMembershipAdded, SubjectMembershipRevoked,
		SubjectAttributeSchemaPublished,
		SubjectTenantConfigUpdated,
	}
	re := regexp.MustCompile(`^iam\.v1\.(user|group|membership|attribute_schema|tenant_config)\.[a-z_.]+$`)
	seen := map[string]bool{}
	for _, s := range subjects {
		if !re.MatchString(s) {
			t.Errorf("subject %q does not match the iam.v1 catalog form", s)
		}
		if seen[s] {
			t.Errorf("duplicate subject %q", s)
		}
		seen[s] = true
	}
	if Source != "directory" {
		t.Errorf("Source=%q, want directory", Source)
	}
}

func TestNewRelayDefaults(t *testing.T) {
	r := NewRelay(nil, nil, 0, 0, nil)
	if r.poll != 500*time.Millisecond {
		t.Errorf("poll=%v, want 500ms", r.poll)
	}
	if r.batch != 100 {
		t.Errorf("batch=%d, want 100", r.batch)
	}
}
