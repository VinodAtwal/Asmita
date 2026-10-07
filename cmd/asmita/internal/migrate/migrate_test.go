package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopedDSN(t *testing.T) {
	got := scopedDSN("postgres://u:p@localhost:5432/db?sslmode=disable", "audit")
	for _, want := range []string{
		"pgx5://u:p@localhost:5432/db",
		"search_path=audit",
		"default_query_exec_mode=simple_protocol",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("scopedDSN missing %q: %s", want, got)
		}
	}
}

func TestScopedDSNNoScheme(t *testing.T) {
	got := scopedDSN("host=/tmp port=5432", "meta")
	if !strings.Contains(got, "search_path=meta") || !strings.HasPrefix(got, "host=") {
		t.Errorf("unexpected fallback DSN: %s", got)
	}
}

func TestSourceFS(t *testing.T) {
	dir := filepath.Join("testdata", "probe")
	if _, err := os.Stat(filepath.Join(dir, "000001_create_probe_items.up.sql")); err != nil {
		t.Fatalf("expected fixture migration present: %v", err)
	}
}
