package principals

import "testing"

// TestParseIDs pins `036a` U9: malformed ids are dropped (defensive — the
// ANY($2::uuid[]) array would error the whole query on one bad id), well-
// formed ids survive, and duplicates collapse.
func TestParseIDs(t *testing.T) {
	good := "01990000-0000-7000-8000-000000000001"
	other := "01990000-0000-7000-8000-000000000002"
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"empty", nil, []string{}},
		{"all valid", []string{good, other}, []string{good, other}},
		{"malformed dropped", []string{good, "not-a-uuid", "", "01990000-0000-7000-8000-00000000000z", "12345"}, []string{good}},
		{"duplicates collapse", []string{good, good, good}, []string{good}},
		{"mixed", []string{"junk", good, good, other, "1"}, []string{good, other}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := parseIDs(c.in)
			if len(got) != len(c.want) {
				t.Fatalf("parseIDs(%v) = %v, want %v", c.in, got, c.want)
			}
			for i := range c.want {
				if got[i] != c.want[i] {
					t.Fatalf("parseIDs(%v) = %v, want %v", c.in, got, c.want)
				}
			}
		})
	}
}
