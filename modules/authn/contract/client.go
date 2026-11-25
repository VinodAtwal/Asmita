package contract

import (
	"context"
	"errors"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// ErrClientNotFound is returned by ClientReader when the tenant has no such
// registered client. A15 (032ed §10) treats it exactly like a nil seam: the
// page falls to its unattributable branch, never to a guessed destination.
var ErrClientNotFound = errors.New("authn: client not found")

// Client is A15's read model (032ed §4.2): only the fields the attributable
// error branch renders and validates. PostLogoutURIs is deliberately absent —
// the RP-initiated logout interstitial was deferred (§18 Q1 = A), and when it
// lands it must read the engine's verdict through a seam rather than
// re-deriving the post-logout allow-list here.
type Client struct {
	ClientID     string
	DisplayName  string
	RedirectURIs []string
}

// ClientReader resolves a registered RP for A15's attributable mode. It MUST
// return the client's REGISTERED redirect_uris so the "Return to …" href is an
// exact allow-list match of the STORED auth request's redirect_uri, never a
// request value.
//
// Declared here, not in `flows` (032ed §15 C10): the interface returns Client,
// so declaring it in flows would force opstorage to import flows — and flows
// already imports opstorage in four non-test files, which is an import cycle.
// Both packages already import this one.
type ClientReader interface {
	Client(ctx context.Context, t tenancy.Tenant, clientID string) (Client, error)
}
