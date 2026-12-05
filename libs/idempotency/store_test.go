package idempotency

import "testing"

// TestRequestHashCanonical pins 012 §3.5: key order and whitespace do not
// change the hash; method, path and the body do. (The proof moved here with
// the hash at its second use — 036a D-idem.)
func TestRequestHashCanonical(t *testing.T) {
	a := RequestHash("POST", "/admin/v1/roles", []byte(`{"name":"x","description":"y"}`))
	b := RequestHash("POST", "/admin/v1/roles", []byte("{ \"description\":\"y\", \"name\":\"x\" }"))
	if a != b {
		t.Fatalf("hash changed with key order/whitespace: %s vs %s", a, b)
	}
	if RequestHash("PUT", "/admin/v1/roles", []byte(`{"name":"x","description":"y"}`)) == a {
		t.Fatal("hash ignored method")
	}
	if RequestHash("POST", "/admin/v1/users", []byte(`{"name":"x","description":"y"}`)) == a {
		t.Fatal("hash ignored path")
	}
	if RequestHash("POST", "/admin/v1/roles", []byte(`{"name":"z","description":"y"}`)) == a {
		t.Fatal("hash ignored body")
	}
	if RequestHash("POST", "/admin/v1/roles", nil) != RequestHash("POST", "/admin/v1/roles", []byte("   ")) {
		t.Fatal("empty and whitespace-only bodies must hash alike")
	}
}

// TestNewRejectsBadTable pins 036a F6: an unvalidated identifier never
// reaches SQL.
func TestNewRejectsBadTable(t *testing.T) {
	for _, bad := range []string{
		"keys",
		"public.keys; DROP TABLE x",
		"Public.keys",
		"public.keys--",
		"",
	} {
		if s, err := New(bad); err == nil || s != nil {
			t.Fatalf("New(%q) = %v, %v; want error", bad, s, err)
		}
	}
	if s, err := New("authz.idempotency_keys"); err != nil || s == nil {
		t.Fatalf("New(valid) = %v, %v; want a store", s, err)
	}
}
