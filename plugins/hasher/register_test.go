package hasher

import (
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/spi"
)

// TestPluginSwapsDefault proves the registry-level seam swap: a plugin registers
// its own provider and flips the default, and the consumer path (DefaultHasher →
// Hash/Verify → LookupHasher demux) needs no change (D011 §8 Q7).
func TestPluginSwapsDefault(t *testing.T) {
	if err := Register(); err != nil {
		t.Fatalf("Register: %v", err)
	}

	h, err := spi.DefaultHasher()
	if err != nil {
		t.Fatalf("DefaultHasher: %v", err)
	}
	enc, err := h.HashPassword([]byte("pw"))
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(enc, "$"+Name+"$") {
		t.Fatalf("default not swapped: %q", enc)
	}
	if ok, err := h.VerifyPassword(enc, []byte("pw")); err != nil || !ok {
		t.Fatalf("VerifyPassword = %v, %v; want true, nil", ok, err)
	}

	// Demux: the algorithm token in the stored string resolves to the plugin.
	token := strings.SplitN(enc, "$", 3)[1]
	found, err := spi.LookupHasher(token)
	if err != nil || found == nil {
		t.Fatalf("LookupHasher(%q) = %v, %v", token, found, err)
	}
}
