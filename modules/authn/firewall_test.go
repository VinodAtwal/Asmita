package authn_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// D016 §8 #17: the import firewall is negative-tested. A package that pulls a
// firewalled library (go-jose) outside the allow-list must fail
// scripts/check-boundaries.sh, proving the guard is live rather than vacuous.

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.work not found above test dir")
		}
		dir = parent
	}
}

func TestFirewallRejectsJOSEOutsideAllowList(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, "modules", "authn", "internal", "flow")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir flow: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	src := "package flow\n\nimport _ \"github.com/go-jose/go-jose/v4\"\n"
	if err := os.WriteFile(filepath.Join(dir, "flow.go"), []byte(src), 0o644); err != nil {
		t.Fatalf("write flow.go: %v", err)
	}

	cmd := exec.Command("sh", filepath.Join(root, "scripts", "check-boundaries.sh"))
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("boundary check passed despite a disallowed JOSE import:\n%s", out)
	}
	if !strings.Contains(string(out), "import firewall") {
		t.Errorf("expected an import-firewall violation, got:\n%s", out)
	}
}

// D026 D12: the WebAuthn library (go-webauthn) is firewalled to
// internal/webauthn. A package that imports it elsewhere must fail the check.
func TestFirewallRejectsWebAuthnOutsideAllowList(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, "modules", "authn", "internal", "flow")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir flow: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	src := "package flow\n\nimport _ \"github.com/go-webauthn/webauthn/webauthn\"\n"
	if err := os.WriteFile(filepath.Join(dir, "flow.go"), []byte(src), 0o644); err != nil {
		t.Fatalf("write flow.go: %v", err)
	}

	cmd := exec.Command("sh", filepath.Join(root, "scripts", "check-boundaries.sh"))
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("boundary check passed despite a disallowed WebAuthn import:\n%s", out)
	}
	if !strings.Contains(string(out), "import firewall") {
		t.Errorf("expected an import-firewall violation, got:\n%s", out)
	}
}

// D031 §5.1: the SAML libraries (crewjam/saml + goxmldsig) and the XML parser
// they sign over (beevik/etree) are firewalled to internal/saml so a
// protocol-library swap stays a bounded rewrite. A package that imports them
// elsewhere must fail the check.
func TestFirewallRejectsSAMLOutsideAllowList(t *testing.T) {
	for _, lib := range []string{
		"github.com/crewjam/saml",
		"github.com/russellhaering/goxmldsig",
		"github.com/beevik/etree",
	} {
		t.Run(lib, func(t *testing.T) {
			root := repoRoot(t)
			dir := filepath.Join(root, "modules", "authn", "internal", "flow")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("mkdir flow: %v", err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })

			src := "package flow\n\nimport _ \"" + lib + "\"\n"
			if err := os.WriteFile(filepath.Join(dir, "flow.go"), []byte(src), 0o644); err != nil {
				t.Fatalf("write flow.go: %v", err)
			}

			cmd := exec.Command("sh", filepath.Join(root, "scripts", "check-boundaries.sh"))
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("boundary check passed despite a disallowed %s import:\n%s", lib, out)
			}
			if !strings.Contains(string(out), "import firewall") {
				t.Errorf("expected an import-firewall violation, got:\n%s", out)
			}
		})
	}
}
