package flows

import (
	"net/http"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
)

// samlPrefix is the SAML surface's route prefix on the flows router. The
// routes are /saml/metadata, /saml/login and /saml/acs (D031 §5.4).
const samlPrefix = "/saml"

// serveSAML dispatches the SAML surface. It is mounted before the suffix-based
// routing, because /saml/login would otherwise be swallowed by the /login case.
func (h *handler) serveSAML(w http.ResponseWriter, r *http.Request) {
	if h.deps.SAML == nil {
		httperr.Write(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	h.deps.SAML.ServeHTTP(w, r)
}
