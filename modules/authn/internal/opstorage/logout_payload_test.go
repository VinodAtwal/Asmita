package opstorage

import (
	"encoding/json"
	"testing"
)

// U2's real-producer half (034a §4): E10's payload struct marshals to exactly
// the SH-D3 key set the outbox table pins for authn.v1.logout.deliver. The
// table lives in internal/outbox; outbox cannot import this package, so the
// producer assertion lives here.
func TestLogoutDeliveryPayloadKeys(t *testing.T) {
	raw, err := json.Marshal(LogoutDelivery{
		SessionID: "s1", ClientID: "c1", Subject: "user-1", TenantSlug: "slug",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := map[string]bool{
		"session_id": true, "client_id": true, "subject": true, "tenant_slug": true,
	}
	if len(m) != len(want) {
		t.Fatalf("keys = %v, want %v", m, want)
	}
	for k := range want {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
}
