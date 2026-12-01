// T7 (034b §4): the ACR constants are exactly the urn:asmita:aal{1,2} pair —
// 032d R6's end-state, Q-B5=A. The old pwd|mfa ACR vocabulary is
// gone from code (zero-grep proof runs in the verify record, §10); the consent
// branch that reads them (st.AAL >= 2) is pre-existing behaviour, covered
// end-to-end by 034b I6.
package flows

import "testing"

func TestACRConstantsAreAALVocabulary(t *testing.T) {
	cases := []struct{ got, want, name string }{
		{acrAAL1, "urn:asmita:aal1", "acrAAL1"},
		{acrAAL2, "urn:asmita:aal2", "acrAAL2"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
	if acrAAL1 == acrAAL2 {
		t.Error("acrAAL1 and acrAAL2 must differ (AAL1 vs AAL2)")
	}
}
