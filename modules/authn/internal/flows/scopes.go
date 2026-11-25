package flows

import "github.com/VinodAtwal/Asmita/libs/ui"

// scopeCopy is the static per-scope copy (D13). The four standard scopes are
// protocol constants, not tenant data — no registry, no config, no i18n seam.
//
// It lives here rather than in consent.go because B9 renders the same words
// (032ed E27/A): one table, two consumers, so the connected-apps summary can
// never drift from what the user agreed to at consent time.
var scopeCopy = map[string]string{
	"openid":         "Confirm your identity",
	"profile":        "See your basic profile",
	"email":          "See your email address",
	"offline_access": "Stay signed in",
}

// scopeRows maps a stored scope set onto the render rows. An unknown scope
// keeps its raw name and gets no description — it is never dropped, because a
// silently shortened list would understate what an app was granted.
func scopeRows(scopes []string) ui.ConsentScopes {
	rows := make([]ui.Scope, 0, len(scopes))
	for _, sc := range scopes {
		rows = append(rows, ui.Scope{Name: sc, Description: scopeCopy[sc]})
	}
	return ui.ConsentScopes{Scopes: rows}
}
