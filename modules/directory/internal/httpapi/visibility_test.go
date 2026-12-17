package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	"github.com/google/uuid"
)

// Pure visibility proofs (036d §4 T1–T6): no DB — the projection compiles
// from a spec through newProjection, the pure half of adminProjection.

func compileT(t *testing.T, spec string) *attributeschema.Schema {
	t.Helper()
	s, _, err := attributeschema.Compile([]byte(spec),
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return s
}

// TestProjectionMatrix is T1: all 9 combinations of readable_by × bag (plus
// defaults) → the admin projection contains exactly the admin keys, per bag.
func TestProjectionMatrix(t *testing.T) {
	spec := `{"attributes":[
		{"name":"u_self","bag":"user_metadata","kind":"string","readable_by":"self"},
		{"name":"u_admin","bag":"user_metadata","kind":"string","readable_by":"admin"},
		{"name":"u_none","bag":"user_metadata","kind":"string","readable_by":"none"},
		{"name":"a_self","bag":"app_metadata","kind":"string","readable_by":"self"},
		{"name":"a_admin","bag":"app_metadata","kind":"string","readable_by":"admin"},
		{"name":"a_none","bag":"app_metadata","kind":"string","readable_by":"none"},
		{"name":"d_user","bag":"user_metadata","kind":"string"},
		{"name":"d_app","bag":"app_metadata","kind":"string"},
		{"name":"d_self","bag":"user_metadata","kind":"string","writable_by":"self"}
	]}`
	p := newProjection(compileT(t, spec))

	wantUser := map[string]bool{"u_admin": true, "d_user": true}
	wantApp := map[string]bool{"a_admin": true, "d_app": true}
	for _, n := range []string{"u_self", "u_none", "a_self", "a_none", "d_self"} {
		wantUser[n] = false
		wantApp[n] = false
	}
	check := func(label string, got map[string]struct{}, want map[string]bool) {
		t.Helper()
		if len(got) != 2 {
			t.Errorf("%s set = %v, want exactly 2 admin keys", label, got)
		}
		for n, in := range want {
			_, ok := got[n]
			if in && !ok {
				t.Errorf("%s: %q missing from projection", label, n)
			}
			if !in && ok {
				t.Errorf("%s: %q must not render on the admin path", label, n)
			}
		}
	}
	check("user_metadata", p.userMeta, wantUser)
	check("app_metadata", p.appMeta, wantApp)
	// Cross-bag leak check: a bag's names never land in the other bag's set.
	if _, ok := p.userMeta["a_admin"]; ok {
		t.Error("app_metadata attribute leaked into user_metadata set")
	}
	if _, ok := p.appMeta["u_admin"]; ok {
		t.Error("user_metadata attribute leaked into app_metadata set")
	}
}

func testRow(t *testing.T, userBag, appBag string) store.UserRow {
	t.Helper()
	return store.UserRow{
		ID:       uuid.MustParse("22222222-3333-4444-5555-666666666666"),
		TenantID: "t1", Region: "r1",
		Email: "a@example.com", Name: "A", Status: "active",
		UserMetadata: json.RawMessage(userBag),
		AppMetadata:  json.RawMessage(appBag),
	}
}

// TestApplyNilProjection is T2: no schema → both bags {}; core columns
// byte-identical (a stored NULL bag also renders {}, never null).
func TestApplyNilProjection(t *testing.T) {
	u := testRow(t, `{"attr_admin":"v","attr_self":"v"}`, `{"a_admin":"v"}`)
	core := u
	out, withheld := (*projection)(nil).apply(u)
	if string(out.UserMetadata) != "{}" || string(out.AppMetadata) != "{}" {
		t.Errorf("bags = %s / %s, want {}", out.UserMetadata, out.AppMetadata)
	}
	if len(withheld) == 0 {
		t.Error("withheld must report the dropped names")
	}
	if out.ID != core.ID || out.Email != core.Email || out.Name != core.Name ||
		out.Status != core.Status || !out.CreatedAt.Equal(core.CreatedAt) {
		t.Error("core columns must pass through untouched")
	}
	// A stored NULL bag renders {}, never null.
	nullRow := testRow(t, "", "")
	out2, _ := (*projection)(nil).apply(nullRow)
	if string(out2.UserMetadata) != "{}" {
		t.Errorf("NULL bag rendered %s, want {}", out2.UserMetadata)
	}
}

// TestApplyDropsUndeclared is T3: a stored key the schema no longer declares
// (schema shrank) is dropped, exactly like an undeclared-but-stored key.
func TestApplyDropsUndeclared(t *testing.T) {
	p := newProjection(compileT(t,
		`{"attributes":[{"name":"kept","bag":"user_metadata","kind":"string","readable_by":"admin"}]}`))
	out, withheld := p.apply(testRow(t, `{"kept":"v","gone":"v"}`, `{"app_gone":"v"}`))
	if string(out.UserMetadata) != `{"kept":"v"}` {
		t.Errorf("user bag = %s, want {kept}", out.UserMetadata)
	}
	if string(out.AppMetadata) != "{}" {
		t.Errorf("app bag = %s, want {}", out.AppMetadata)
	}
	want := []string{"app_gone", "gone"}
	if strings.Join(withheld, ",") != strings.Join(want, ",") {
		t.Errorf("withheld = %v, want %v", withheld, want)
	}
}

// TestApplyUnparseableBag is T4: an unparseable stored bag renders {} with
// no panic (deny-closed; jsonb is valid by construction — belt).
func TestApplyUnparseableBag(t *testing.T) {
	p := newProjection(compileT(t, `{"attributes":[
		{"name":"kept","bag":"user_metadata","kind":"string","readable_by":"admin"},
		{"name":"akept","bag":"app_metadata","kind":"string","readable_by":"admin"}
	]}`))
	out, withheld := p.apply(testRow(t, `not-json`, `{"akept":"v"}`))
	if string(out.UserMetadata) != "{}" {
		t.Errorf("unparseable user bag = %s, want {}", out.UserMetadata)
	}
	if string(out.AppMetadata) != `{"akept":"v"}` {
		t.Errorf("app bag = %s, want {akept}", out.AppMetadata)
	}
	// Nothing enumerable in the unparseable bag — no phantom withheld names.
	if len(withheld) != 0 {
		t.Errorf("withheld = %v, want none (unparseable bag reports nothing)", withheld)
	}
}

// TestApplyNoSignals is T5 (the oracle probe): withheld keys are absent from
// the marshalled DTO — no null, no *_set, no extra keys, no name or value.
func TestApplyNoSignals(t *testing.T) {
	p := newProjection(compileT(t, `{"attributes":[
		{"name":"attr_admin","bag":"user_metadata","kind":"string","readable_by":"admin"},
		{"name":"attr_self","bag":"user_metadata","kind":"string","readable_by":"self"},
		{"name":"attr_none","bag":"app_metadata","kind":"string","readable_by":"none"}
	]}`))
	row, _ := p.apply(testRow(t,
		`{"attr_admin":"canary-admin-1","attr_self":"canary-self-1","attr_none":"canary-none-1"}`,
		`{"attr_none":"canary-app-1"}`))
	raw, err := json.Marshal(userDTO(row))
	if err != nil {
		t.Fatalf("marshal DTO: %v", err)
	}
	body := string(raw)
	for _, secret := range []string{"attr_self", "attr_none", "canary-self", "canary-none", "canary-app"} {
		if strings.Contains(body, secret) {
			t.Errorf("withheld %q leaked into the DTO: %s", secret, body)
		}
	}
	if !strings.Contains(body, "canary-admin-1") {
		t.Errorf("admin-readable value missing from the DTO: %s", body)
	}
	if strings.Contains(body, "null") || strings.Contains(body, "_set") {
		t.Errorf("existence signal in the DTO: %s", body)
	}
	// Exactly the DTO's own keys plus the one allowed bag key — no extras.
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal DTO: %v", err)
	}
	if len(m) != 8 { // contract.User's 8 fields — no extras, no *_set
		t.Errorf("DTO key count = %d, want 8: %v", len(m), m)
	}
}

// TestApplyDeterministic is T6: kept keys sort (Go map-marshal order), so the
// output is byte-stable across renders — no diff noise.
func TestApplyDeterministic(t *testing.T) {
	p := newProjection(compileT(t, `{"attributes":[
		{"name":"zebra","bag":"user_metadata","kind":"string","readable_by":"admin"},
		{"name":"alpha","bag":"user_metadata","kind":"string","readable_by":"admin"},
		{"name":"mid","bag":"app_metadata","kind":"string","readable_by":"admin"}
	]}`))
	bag := `{"zebra":"1","alpha":"2","mid":"3"}`
	first, _ := p.apply(testRow(t, bag, `{"mid":"3"}`))
	second, _ := p.apply(testRow(t, bag, `{"mid":"3"}`))
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if string(a) != string(b) {
		t.Errorf("renders differ:\n%s\n%s", a, b)
	}
	if !strings.Contains(string(first.UserMetadata), `{"alpha":"2","zebra":"1"}`) {
		t.Errorf("kept keys not sorted: %s", first.UserMetadata)
	}
}
