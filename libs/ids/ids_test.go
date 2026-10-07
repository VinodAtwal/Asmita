package ids

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNewMintsUUIDv7(t *testing.T) {
	id, err := New()
	if err != nil {
		t.Fatal(err)
	}
	u, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("id %q not a UUID: %v", id, err)
	}
	if u.Version() != 7 {
		t.Errorf("version = %d, want 7", u.Version())
	}
}

func TestNewUnique(t *testing.T) {
	a, _ := New()
	b, _ := New()
	if a == b {
		t.Errorf("ids collide: %q", a)
	}
}

func TestValid(t *testing.T) {
	long := strings.Repeat("a", 129)
	cases := []struct {
		name string
		id   string
		want bool
	}{
		{name: "empty", id: "", want: false},
		{name: "printable ascii", id: "abc-123", want: true},
		{name: "exactly 128", id: strings.Repeat("a", 128), want: true},
		{name: "too long", id: long, want: false},
		{name: "space", id: "a b", want: false},
		{name: "control char", id: "a\tb", want: false},
		{name: "non-ascii", id: "aé", want: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Valid(c.id); got != c.want {
				t.Errorf("Valid(%q) = %v, want %v", c.id, got, c.want)
			}
		})
	}
}
