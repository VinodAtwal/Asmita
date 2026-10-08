package attributeschema

import (
	"errors"
	"strings"
	"testing"
)

const hashSpec = `{"attributes":[
	{"name":"alias","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"max_length":64,"pattern":"^[a-z0-9_-]+$"}},
	{"name":"level","bag":"app_metadata","kind":"number","writable_by":"admin","rules":{"min":1,"max":10}}
]}`

func TestSpecHashDeterministicAndCanonical(t *testing.T) {
	identical := `{"attributes":[{"name":"alias","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"max_length":64,"pattern":"^[a-z0-9_-]+$"}},{"name":"level","bag":"app_metadata","kind":"number","writable_by":"admin","rules":{"min":1,"max":10}}]}`
	if strings.TrimSpace(hashSpec) == identical {
		t.Fatal("test bug: specs must differ only in whitespace")
	}
	h1, err := SpecHash([]byte(hashSpec))
	if err != nil {
		t.Fatal(err)
	}
	h2, err := SpecHash([]byte(identical))
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 {
		t.Errorf("spec_hash must be canonical (whitespace-insensitive): %s vs %s", h1, h2)
	}
	same, err := SpecHash([]byte(hashSpec))
	if err != nil {
		t.Fatal(err)
	}
	if same != h1 {
		t.Errorf("spec_hash not deterministic")
	}
}

func TestCompiledHashStableAndSemantic(t *testing.T) {
	h1, h2 := mustCompileHash(t, hashSpec).hash, mustCompileHash(t, hashSpec).hash
	if h1 != h2 {
		t.Fatalf("compiled_hash not deterministic: %s vs %s", h1, h2)
	}

	// Same semantics, different key order in the document => same hash.
	reordered := `{"attributes":[
		{"kind":"number","name":"level","bag":"app_metadata","writable_by":"admin","rules":{"min":1,"max":10}},
		{"kind":"string","name":"alias","bag":"user_metadata","writable_by":"self","rules":{"pattern":"^[a-z0-9_-]+$","max_length":64}}
	]}`
	h3 := mustCompileHash(t, reordered).hash
	if h1 != h3 {
		t.Fatalf("compiled_hash must ignore document key/declaration order, got %s vs %s", h1, h3)
	}

	// A semantic change (required), even whitespace-identical otherwise, must change the hash.
	required := strings.Replace(hashSpec, `"name":"alias"`, `"name":"alias","required":true`, 1)
	h4 := mustCompileHash(t, required).hash
	if h1 == h4 {
		t.Fatal("adding required must change compiled_hash")
	}

	// A max_length change is a semantic drift signal.
	bigger := strings.Replace(hashSpec, `"max_length":64`, `"max_length":128`, 1)
	h5 := mustCompileHash(t, bigger).hash
	if h1 == h5 {
		t.Fatal("changing max_length must change compiled_hash")
	}

	// Undeclared max_length and an explicit 2048 are the SAME semantics => same hash.
	single := `{"attributes":[{"name":"alias","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"pattern":"^[a-z0-9_-]+$"}}]}`
	h7 := mustCompileHash(t, single).hash
	h6 := mustCompileHash(t, strings.Replace(single, `"pattern"`, `"max_length":2048,"pattern"`, 1)).hash
	if h7 != h6 {
		t.Fatalf("undeclared max_length must resolve to the same semantics as explicit 2048: %s vs %s", h7, h6)
	}
}

func TestSpecHashDiffersOnContentChange(t *testing.T) {
	other := strings.Replace(hashSpec, `"name":"alias"`, `"name":"handle"`, 1)
	h1, _ := SpecHash([]byte(hashSpec))
	h2, _ := SpecHash([]byte(other))
	if h1 == h2 {
		t.Fatal("spec_hash must differ when content changes")
	}
}

func TestCheckCompiledHash(t *testing.T) {
	if err := CheckCompiledHash("abc", "abc"); err != nil {
		t.Fatalf("matching hash must pass, got %v", err)
	}
	if err := CheckCompiledHash("abc", "def"); !errors.Is(err, ErrCompileDrift) {
		t.Fatalf("mismatch must return ErrCompileDrift, got %v", err)
	}
}

func TestVerifyIntegrity(t *testing.T) {
	h, _ := SpecHash([]byte(hashSpec))
	if err := VerifyIntegrity([]byte(hashSpec), h); err != nil {
		t.Fatalf("pristine spec must verify, got %v", err)
	}
	tampered := strings.Replace(hashSpec, `"name":"alias"`, `"name":"hacked"`, 1)
	if err := VerifyIntegrity([]byte(tampered), h); !errors.Is(err, ErrStaleSpec) {
		t.Fatalf("tampered spec must return ErrStaleSpec, got %v", err)
	}
}
