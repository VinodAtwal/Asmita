# The SAML SP Request-Tracker / State-Management Pattern

**Research axis:** how production SAML Service Providers bind an in-flight SAML AuthnRequest to a
pending authorization request, persist that binding server-side, and consume it exactly once on the
ACS leg. Written for the Asmita SAML-SP design (M2.6, "Federation: SAML-SP login").

**Date:** 2026-10-22 · **Author:** research subagent · **Scope:** global, production systems as of 2026.

**Method.** Primary source reading was done against local clones and the local Go module cache, not
against blog posts. The ZITADEL clone (`.refs/zitadel`, commit `8a54a2a0c611b244a282bab70060e6e9bc7cfce3`,
2026-10-06) and the Keycloak clone (`.refs/keycloak`, commit `3c612ce66a38840ca6707bf31f101fae58946f42`,
2026-10-03) were read directly. `crewjam/saml v0.5.1`, `zitadel/saml v0.4.1` were downloaded into the
local Go module cache and read there. `dexidp/dex`, `russellhaering/gosaml2` and `grafana/saml` were
shallow-cloned into a scratch directory. Web sources were used only for documentation prose
(IdentityServer's SameSite write-up) and for establishing which implementations are closed-source.

**A note on terminology before the findings.** Two distinct "request trackers" exist and are easy to
conflate, because ZITADEL uses *both* in the same product and because the SAML literature calls them
by the same name.

1. **The SP-side request tracker** — binds an *outgoing* AuthnRequest (which Asmita sends to a
   customer's IdP) to the *pending inbound* authorization request. This is `samlsp.RequestTracker` in
   crewjam/saml. Its job is: remember where to send the user afterwards, and remember the SAML
   request ID so the returning `InResponseTo` can be checked.
2. **The IdP-side auth-request store** — binds an *incoming* AuthnRequest (sent by a customer's SP
   application to Asmita) to the pending login. This is `provider.AuthStorage` in `zitadel/saml`.

Asmita needs **both**, because Asmita is simultaneously an OIDC OP, a SAML SP (federating *out* to
customer IdPs), and (per M2.6's "SAML-SP login") potentially a SAML IdP for customer applications.
Most of the confusion in the sources below comes from this dual role.

---

## 1. The canonical pattern

The pattern that every production implementation converges on has four parts.

**Part A — mint an opaque correlation ID and put it in `RelayState`.** The `RelayState` parameter is
the *only* field that survives the round trip to the IdP and back that the SP fully controls. SAML
Core mandates an 80-byte limit on `RelayState`, and the spec does **not** authenticate it. crewjam/saml
states this explicitly: "Firstly, it is **not** authenticated, so anything you supply must be signed to
avoid XSS or CSRF. Secondly, it is limited to 80 bytes in length, which precludes signing" [crewjam/saml
README — RelayState](https://github.com/crewjam/saml/blob/v0.5.1/README.md) (accessed 2026-10-22,
confidence: High, tier: Primary). This 80-byte ceiling is the single most important constraint in the
whole axis: **the `RelayState` cannot carry the OIDC state machine's data; it can only carry a short
opaque handle.** Everything else must live server-side. crewjam's own middleware comments this at the
call site: "relayState is limited to 80 bytes but also must be integrity protected. this means that we
cannot use a JWT because it is way to long. Instead we set a signed cookie that encodes the original
URL which we'll check against the SAML response when we get it"
[crewjam/saml — samlsp/middleware.go](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/middleware.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

**Part B — persist the SAML request ID alongside the pending authorization request.** The row that
holds "where am I in the login" also holds "what SAML request ID did I just send".

**Part C — on the ACS leg, look up by the `RelayState` handle, and validate `InResponseTo` against the
stored SAML request ID.** This is the CSRF / request-forgery defence that the SAML spec's
`InResponseTo` attribute exists for.

**Part D — mark the record consumed, atomically, in the same transaction that issues the resulting
session/code.** The stored request ID doubles as a one-time-use ledger.

The critical design insight, shared by every serious implementation, is that **B and C collapse into
one row** when the SP is also an OIDC OP: you do not need a separate "SAML request tracker" table at
all. You add one column to the *existing* authorization-request row. That is precisely what ZITADEL
does, and it is the pattern Asmita should copy.

---

## 2. ZITADEL — the closest reference

ZITADEL is the closest reference because it is a Go, multi-tenant IAM product that is *simultaneously*
an OIDC OP and a SAML SP, with a DB-backed request tracker, and because it has been reshaped in 2026
toward a relational model that Asmita's own architecture closely mirrors. It is also the only system
found in this research that implements **both** SAML directions in one product.

### 2.1 The crewjam-based SP: a `RequestTracker` shim over the OIDC auth request

ZITADEL's SAML *upstream* federation path (customer IdP → ZITADEL) is built on crewjam/saml. The
library exposes a four-method `samlsp.RequestTracker` interface, and ZITADEL implements it as a thin
shim that delegates to two function values, which are in turn bound to the OIDC auth-request store:

```go
type GetRequest func(ctx context.Context, intentID string) (*samlsp.TrackedRequest, error)
type AddRequest func(ctx context.Context, intentID, requestID string) error

type RequestTracker struct {
	addRequest AddRequest
	getRequest GetRequest
}

func (rt *RequestTracker) TrackRequest(w http.ResponseWriter, r *http.Request, samlRequestID string) (index string, err error) {
	// intentID is stored in r.URL
	intentID := r.URL.String()
	if err := rt.addRequest(r.Context(), intentID, samlRequestID); err != nil {
		return "", err
	}
	return intentID, nil
}

func (rt *RequestTracker) StopTrackingRequest(w http.ResponseWriter, r *http.Request, index string) error {
	// error is not handled in SP logic
	return nil
}

func (rt *RequestTracker) GetTrackedRequests(r *http.Request) []samlsp.TrackedRequest {
	// RelayState is the context of the auth flow and as such contains the intentID
	intentID := r.FormValue("RelayState")

	request, err := rt.getRequest(r.Context(), intentID)
	if err != nil {
		return nil
	}
	return []samlsp.TrackedRequest{
		{
			Index:         request.Index,
			SAMLRequestID: request.SAMLRequestID,
			URI:           request.URI,
		},
	}
}
```
[ZITADEL — internal/idp/providers/saml/requesttracker/request_tracker.go](https://github.com/zitadel/zitadel/blob/main/internal/idp/providers/saml/requesttracker/request_tracker.go)
(local: `.refs/zitadel/internal/idp/providers/saml/requesttracker/request_tracker.go`) (accessed
2026-10-22, confidence: High, tier: Primary).

Three things to extract from this snippet, because they are the whole trick:

- The **index** (the value that becomes `RelayState`) is *not* a SAML-generated value. It is the
  **already-existing identifier of the pending OIDC authorization request**. ZITADEL obtains it from
  `r.URL.String()` — in the login-UI path that URL's path component *is* the auth-request ID, because
  `handleIDP` calls `provider.BeginAuth(r.Context(), authReq.ID, params...)` and the SAML `Session`
  re-parses that state as a URL [ZITADEL — internal/api/ui/login/external_provider_handler.go:217](https://github.com/zitadel/zitadel/blob/main/internal/api/ui/login/external_provider_handler.go),
[ZITADEL — internal/idp/providers/saml/session.go:48-57,141-167](https://github.com/zitadel/zitadel/blob/main/internal/idp/providers/saml/session.go)
(accessed 2026-10-22, confidence: High, tier: Primary).
- The `RelayState` → auth-request lookup is **a plain primary-key read of an existing row**. No
  new table, no new index, no separate lifecycle.
- `StopTrackingRequest` is a **no-op** (`return nil`, with the comment "error is not handled in SP
  logic"). This is a deliberate and important divergence from the crewjam cookie tracker, which
  *clears a cookie* to achieve one-time-use. ZITADEL instead gets its one-time-use guarantee from the
  OIDC auth request's own state machine (see §2.2). *(Analysis: this is the correct choice for an
  OP-that-federates, because the auth request row has a richer lifecycle than "present/absent" — it
  must survive long enough to be revisited if the user opens a second tab, but must be unusable for
  issuing a second authorization code.)*

### 2.2 The DB binding: one column on the OIDC auth request

The two function values are bound to the OIDC auth-request repository:

```go
saml.WithCustomRequestTracker(
	requesttracker.New(
		func(ctx context.Context, authRequestID, samlRequestID string) error {
			useragent, _ := http_mw.UserAgentIDFromCtx(ctx)
			return l.authRepo.SaveSAMLRequestID(ctx, authRequestID, samlRequestID, useragent)
		},
		func(ctx context.Context, authRequestID string) (*samlsp.TrackedRequest, error) {
			useragent, _ := http_mw.UserAgentIDFromCtx(ctx)
			auhRequest, err := l.authRepo.AuthRequestByID(ctx, authRequestID, useragent)
			if err != nil {
				return nil, err
			}
			return &samlsp.TrackedRequest{
				SAMLRequestID: auhRequest.SAMLRequestID,
				Index:         authRequestID,
			}, nil
		},
	),
)
```
[ZITADEL — internal/api/ui/login/external_provider_handler.go:1298-1318](https://github.com/zitadel/zitadel/blob/main/internal/api/ui/login/external_provider_handler.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

The repository method is a plain read-modify-write of the auth-request row:

```go
func (repo *AuthRequestRepo) SaveSAMLRequestID(ctx context.Context, id, requestID, userAgentID string) (err error) {
	ctx, span := tracing.NewSpan(ctx)
	defer func() { span.EndWithError(err) }()
	request, err := repo.getAuthRequest(ctx, id, userAgentID)
	if err != nil {
		return err
	}
	request.SAMLRequestID = requestID
	return repo.AuthRequests.UpdateAuthRequest(ctx, request)
}
```
[ZITADEL — internal/auth/repository/eventsourcing/eventstore/auth_request.go:213-222](https://github.com/zitadel/zitadel/blob/main/internal/auth/repository/eventsourcing/eventstore/auth_request.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

The domain type carries the field as a first-class member of the auth request:

```go
type AuthRequest struct {
	ID            string
	AgentID       string
	...
	SAMLRequestID            string
	RequestLocalAuth         bool
	...
}
```
[ZITADEL — internal/domain/auth_request.go:13-69](https://github.com/zitadel/zitadel/blob/main/internal/domain/auth_request.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

**The 2026 relational rewrite is the most directly transferable artifact found in this whole axis.**
ZITADEL's current auth-request store is a single JSONB row, and the SAML request ID is simply a
field inside that JSON document:

```sql
CREATE TABLE auth.auth_requests (
    id TEXT NOT NULL,
    request JSONB NULL,
    code TEXT NULL,
    request_type INT2 NULL,
    creation_date TIMESTAMPTZ NULL,
    change_date TIMESTAMPTZ NULL,
    instance_id TEXT NOT NULL,

    PRIMARY KEY (id, instance_id)
);

CREATE INDEX auth_code_idx ON auth.auth_requests (code);
```
[ZITADEL — cmd/setup/01_sql/auth.sql:217-229](https://github.com/zitadel/zitadel/blob/main/cmd/setup/01_sql/auth.sql)
(local: `.refs/zitadel/cmd/setup/01_sql/auth.sql`) (accessed 2026-10-22, confidence: High, tier: Primary).

with the whole struct marshalled/unmarshalled as JSON:

```go
func (c *AuthRequestCache) SaveAuthRequest(ctx context.Context, request *domain.AuthRequest) error {
	return c.saveAuthRequest(ctx, request, "INSERT INTO auth.auth_requests (id, request, instance_id, creation_date, change_date, request_type) VALUES($1, $2, $3, $4, $4, $5)", request.CreationDate, request.Request.Type())
}

func (c *AuthRequestCache) UpdateAuthRequest(ctx context.Context, request *domain.AuthRequest) error {
	if request.ChangeDate.IsZero() {
		request.ChangeDate = time.Now()
	}
	return c.saveAuthRequest(ctx, request, "UPDATE auth.auth_requests SET request = $2, instance_id = $3, change_date = $4, code = $5 WHERE id = $1", request.ChangeDate, request.Code)
}
```
[ZITADEL — internal/auth_request/repository/cache/cache.go](https://github.com/zitadel/zitadel/blob/main/internal/auth_request/repository/cache/cache.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

*(Analysis: Asmita's `authn.auth_requests` is a wide, column-per-attribute table rather than a JSONB
blob — see `modules/authn/migrations/000001_authn_op.up.sql:36-63`. So the transferable lesson is not
"use JSONB" but "add a `saml_request_id` column to the existing auth-request row and reuse it as the
`RelayState` handle". ZITADEL's JSONB choice buys schema-free evolution; Asmita's columnar choice buys
indexability and typed constraints, which is more aligned with `docs/STRUCTURE.md`'s typed-column
posture.)*

Note also the **browser binding**: `SaveSAMLRequestID` and `AuthRequestByID` both take a `userAgentID`
and the underlying `getAuthRequest` refuses the read if it does not match:

```go
if request.AgentID != userAgentID {
	return nil, zerrors.ThrowPermissionDenied(nil, "EVENT-adk13", "Errors.AuthRequest.UserAgentNotCorresponding")
}
```
[ZITADEL — internal/auth/repository/eventsourcing/eventstore/auth_request.go:666-682](https://github.com/zitadel/zitadel/blob/main/internal/auth/repository/eventsourcing/eventstore/auth_request.go)
(accessed 2026-10-22, confidence: High, tier: Primary). This is a **second, independent** defence
against a stolen `RelayState`: even if an attacker injects a victim's `RelayState` into their own
browser, the auth request's agent ID will not match theirs.

### 2.3 Consuming the request: the OIDC auth-request state machine

The one-time-use guarantee is enforced by the OIDC auth request's own state machine, not by the SAML
tracker. The states are `Unspecified → Added → CodeAdded → CodeExchanged → Succeeded` (plus
`Failed`), and the code-exchange guard is:

```go
if authReqModel.ResponseType == domain.OIDCResponseTypeCode && authReqModel.AuthRequestState != domain.AuthRequestStateCodeAdded {
	return nil, "", zerrors.ThrowPreconditionFailed(nil, "COMMAND-Iung5", "Errors.AuthRequest.NoCode")
}
```
[ZITADEL — internal/command/oidc_session.go:76](https://github.com/zitadel/zitadel/blob/main/internal/command/oidc_session.go)
and the state reducer at
[ZITADEL — internal/command/auth_request_model.go:70-92](https://github.com/zitadel/zitadel/blob/main/internal/command/auth_request_model.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

*(Analysis: this is the key structural insight for Asmita. A replayed SAML `Response` will re-present
the same `InResponseTo`, and the `InResponseTo` check will still *pass* — because it is the same
request ID. The replay is therefore stopped by the **downstream** one-time-use of the authorization
code, not by the SAML layer. Any Asmita design that assumes "the `InResponseTo` check makes the ACS
leg single-use" is wrong.)*

### 2.4 The headless "intent" path — a separate, purpose-built tracker

ZITADEL also exposes a **headless** federation API (`idp/intent`) where there is no OIDC auth request
and no login UI. There, ZITADEL builds a dedicated tracker aggregate, and the SAML request ID is a
first-class column on a purpose-built table:

```sql
CREATE TYPE zitadel.idp_intent_state AS ENUM (
    'started',
    'succeeded',
    'failed',
    'consumed'
    );

CREATE TABLE zitadel.identity_provider_intents
(
    instance_id             TEXT                        NOT NULL,
    id                      TEXT                        NOT NULL CHECK ( id <> '' ),
    state                   zitadel.idp_intent_state    NOT NULL DEFAULT 'started',
    success_url             TEXT,
    failure_url             TEXT,
    created_at              TIMESTAMPTZ                 NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ                 NOT NULL DEFAULT NOW(),
    idp_id                  TEXT                        NOT NULL,
    idp_arguments           JSONB,
    idp_user                BYTEA,
    idp_user_id             TEXT,
    idp_username            TEXT,
    user_id                 TEXT,
    idp_access_token        JSONB,
    idp_id_token            TEXT,
    idp_entry_attributes    JSONB,
    request_id              TEXT,
    assertion               JSONB,
    succeeded_at            TIMESTAMPTZ,
    fail_reason             TEXT,
    failed_at               TIMESTAMPTZ,
    expires_at              TIMESTAMPTZ,

    PRIMARY KEY (instance_id, id),
    FOREIGN KEY (instance_id, idp_id) REFERENCES zitadel.identity_providers (instance_id, id) ON DELETE CASCADE
);
```
[ZITADEL — backend/v3/storage/database/dialect/postgres/migration/012_identity_provider_intents_table/up.sql](https://github.com/zitadel/zitadel/blob/main/backend/v3/storage/database/dialect/postgres/migration/012_identity_provider_intents_table/up.sql)
(accessed 2026-10-22, confidence: High, tier: Primary).

The `request_id` column is populated by a projection of the `SAMLRequestEvent`:

```go
func (p *relationalTablesProjection) reduceIDPIntentSAMLRequestEvent(evt eventstore.Event) (*handler.Statement, error) {
	...
	repo := repository.IDPIntentRepository()
	_, err := repo.Update(
		ctx, v3_sql.SQLTx(tx),
		repo.PrimaryKeyCondition(e.Aggregate().InstanceID, e.Aggregate().ID),
		repo.SetRequestID(e.RequestID),
	)
	return err
}, nil
```
[ZITADEL — internal/query/projection/idp_intent_relational.go:123-142](https://github.com/zitadel/zitadel/blob/main/internal/query/projection/idp_intent_relational.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

And the tracker closure for this path is the same shape, over the intent aggregate:

```go
return writeModel.ToSAMLProvider(
	samlRootURL,
	c.idpConfigEncryption,
	c.httpClient,
	func(ctx context.Context, intentID string) (*samlsp.TrackedRequest, error) {
		intent, err := c.GetActiveIntent(ctx, intentID)
		if err != nil {
			return nil, err
		}
		return &samlsp.TrackedRequest{
			SAMLRequestID: intent.RequestID,
			Index:         intentID,
			URI:           intent.SuccessURL.String(),
		}, nil
	},
	func(ctx context.Context, intentID, samlRequestID string) error {
		intent, err := c.GetActiveIntent(ctx, intentID)
		if err != nil {
			return err
		}
		return c.RequestSAMLIDPIntent(ctx, intent, samlRequestID)
	},
)
```
[ZITADEL — internal/command/idp_intent.go:99-121](https://github.com/zitadel/zitadel/blob/main/internal/command/idp_intent.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

The `state` enum's `consumed` member is the exactly-once ledger for the headless path:
`reduceConsumedEvent` sets `wm.State = domain.IDPIntentStateConsumed`, and `NewConsumedEvent` is
pushed from `internal/command/session.go:179`
[ZITADEL — internal/command/idp_intent_model.go:73-74,150-151](https://github.com/zitadel/zitadel/blob/main/internal/command/idp_intent_model.go),
[ZITADEL — internal/repository/idpintent/intent.go:341-366](https://github.com/zitadel/zitadel/blob/main/internal/repository/idpintent/intent.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

**TTL.** The intent's lifetime is configurable and defaults to **one hour**:

```yaml
  MaxIdPIntentLifetime: 1h # ZITADEL_SYSTEMDEFAULTS_MAXIDPINTENTLIFETIME
```
[ZITADEL — cmd/defaults.yaml:1052](https://github.com/zitadel/zitadel/blob/main/cmd/defaults.yaml)
(accessed 2026-10-22, confidence: High, tier: Primary), consumed as
`IDPIntentWriteModel.ExpiresAt()` → `wm.succeededAt.Add(wm.maxIdPIntentLifetime)`
[ZITADEL — internal/command/idp_intent_model.go:50-55](https://github.com/zitadel/zitadel/blob/main/internal/command/idp_intent_model.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

### 2.5 ZITADEL's *native* SAML SP (the other direction) — a purpose-built state machine

ZITADEL also ships its own SAML implementation (`github.com/zitadel/saml v0.4.1`), used when ZITADEL
acts as a SAML **IdP** for customer SP applications. This is the mirror image of Asmita's needs and is
the cleanest available model of a *purpose-built* SAML request store.

The library exposes a deliberately narrow storage seam — two methods, one to create and one to read:

```go
type AuthStorage interface {
	CreateAuthRequest(context.Context, *samlp.AuthnRequestType, string, string, string, string) (models.AuthRequestInt, error)
	AuthRequestByID(context.Context, string) (models.AuthRequestInt, error)
}
```
[zitadel/saml — pkg/provider/storage.go](https://github.com/zitadel/saml/blob/v0.4.1/pkg/provider/storage.go)
(local module cache: `github.com/zitadel/saml@v0.4.1/pkg/provider/storage.go`) (accessed 2026-10-22,
confidence: High, tier: Primary).

and the read model exposes exactly the fields needed to build the response and to correlate:

```go
type AuthRequestInt interface {
	GetID() string
	GetApplicationID() string
	GetRelayState() string
	GetAccessConsumerServiceURL() string
	GetBindingType() string
	GetAuthRequestID() string
	GetIssuer() string
	GetDestination() string
	GetUserID() string
	Done() bool
}
```
[zitadel/saml — pkg/provider/models/models.go](https://github.com/zitadel/saml/blob/v0.4.1/pkg/provider/models/models.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

The library's flow is: on the SSO leg, `CreateAuthRequest` persists the incoming `AuthnRequest` and the
library redirects to the login with `sp.LoginURL(authRequest.GetID())` — i.e. **the storage-generated
ID, not the SAML request ID, is the handle carried in the browser**:

```go
// persist authrequest
checkerInstance.WithLogicStep(
	func() error {
		authRequest, err = p.storage.CreateAuthRequest(
			r.Context(),
			authNRequest,
			response.AcsUrl,
			response.ProtocolBinding,
			authRequestForm.RelayState,
			sp.ID,
		)
		return err
	},
	...
)

switch response.ProtocolBinding {
case RedirectBinding, PostBinding:
	http.Redirect(w, r, sp.LoginURL(authRequest.GetID()), http.StatusSeeOther)
```
[zitadel/saml — pkg/provider/sso.go:218-244](https://github.com/zitadel/saml/blob/v0.4.1/pkg/provider/sso.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

On the callback leg, the handle comes back and the SAML request ID is recovered from the stored row:

```go
requestID := r.Form.Get("id")
if requestID == "" {
	err := fmt.Errorf("no requestID provided")
	...
}

authRequest, err := p.storage.AuthRequestByID(r.Context(), requestID)
if err != nil {
	...
}
response.RequestID = authRequest.GetAuthRequestID()
response.RelayState = authRequest.GetRelayState()
response.ProtocolBinding = authRequest.GetBindingType()
response.AcsUrl = authRequest.GetAccessConsumerServiceURL()
```
[zitadel/saml — pkg/provider/login.go:30-48](https://github.com/zitadel/saml/blob/v0.4.1/pkg/provider/login.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

**The state machine.** ZITADEL wraps this storage seam with an event-sourced aggregate whose states
are `Unspecified → Added → (Succeeded | Failed)`:

```go
type SAMLRequestState int

const (
	SAMLRequestStateUnspecified SAMLRequestState = iota
	SAMLRequestStateAdded
	SAMLRequestStateFailed
	SAMLRequestStateSucceeded
)
```
[ZITADEL — internal/domain/saml_request.go:3-10](https://github.com/zitadel/zitadel/blob/main/internal/domain/saml_request.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

and the consume guard is explicit and message-bearing:

```go
func (m *SAMLRequestWriteModel) CheckAuthenticated() error {
	if m.SessionID == "" {
		return zerrors.ThrowPreconditionFailed(nil, "AUTHR-3dNRNwSYeC", "Errors.SAMLRequest.NotAuthenticated")
	}
	// check that the requests exists, but has not succeeded yet
	if m.SAMLRequestState == domain.SAMLRequestStateAdded {
		return nil
	}
	return zerrors.ThrowPreconditionFailed(nil, "AUTHR-krQV50AlnJ", "Errors.SAMLRequest.NotAuthenticated")
}
```
[ZITADEL — internal/command/saml_request_model.go:80-90](https://github.com/zitadel/zitadel/blob/main/internal/command/saml_request_model.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

The same "already handled" guard appears on the failure path and on the session-link path:

```go
if writeModel.SAMLRequestState != domain.SAMLRequestStateAdded {
	return nil, nil, zerrors.ThrowPreconditionFailed(nil, "COMMAND-ttPKNdAIFT", "Errors.SAMLRequest.AlreadyHandled")
}
```
[ZITADEL — internal/command/saml_request.go:76-78](https://github.com/zitadel/zitadel/blob/main/internal/command/saml_request.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

**The projection row and its deletion.** The read model is a projection table whose lifecycle is
*row-deleted* on success or failure — the row's existence *is* the "pending" state:

```go
const (
	SamlRequestsProjectionTable = "projections.saml_requests"

	SamlRequestColumnID            = "id"
	SamlRequestColumnCreationDate  = "creation_date"
	SamlRequestColumnChangeDate    = "change_date"
	SamlRequestColumnSequence      = "sequence"
	SamlRequestColumnResourceOwner = "resource_owner"
	SamlRequestColumnInstanceID    = "instance_id"
	SamlRequestColumnLoginClient   = "login_client"
	SamlRequestColumnIssuer        = "issuer"
	SamlRequestColumnACS           = "acs"
	SamlRequestColumnRelayState    = "relay_state"
	SamlRequestColumnBinding       = "binding"
)
```
with the terminating reducer:

```go
func (p *samlRequestProjection) reduceSamlRequestEnded(event eventstore.Event) (*handler.Statement, error) {
	switch event.(type) {
	case *samlrequest.SucceededEvent, *samlrequest.FailedEvent:
		break
	default:
		...
	}

	return handler.NewDeleteStatement(
		event,
		[]handler.Condition{
			handler.NewCond(SamlRequestColumnID, event.Aggregate().ID),
			handler.NewCond(SamlRequestColumnInstanceID, event.Aggregate().InstanceID),
		},
	), nil
}
```
[ZITADEL — internal/query/projection/saml_request.go](https://github.com/zitadel/zitadel/blob/main/internal/query/projection/saml_request.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

Note the column set: `issuer`, `acs`, `relay_state`, `binding` are all the SP-side context needed to
*emit* the response — i.e. the full "in-flight request" is reconstructible from the row alone. There
is **no `saml_request_id` column** in this table, because in this direction the *incoming* AuthnRequest's
ID is the aggregate ID's payload (`RequestID` on the `SAMLRequest` command struct
[ZITADEL — internal/command/saml_request.go:14-26](https://github.com/zitadel/zitadel/blob/main/internal/command/saml_request.go)),
while the row's own `id` is the storage-generated handle
(`samlRequest.ID = IDPrefixV2 + id`, `internal/command/saml_request.go:36-42`). *(Analysis: this
separation — "storage handle" vs "protocol request ID" — is a good invariant, and is the same
separation Asmita should keep in its `authn.auth_requests` row: `id` is the handle; `saml_request_id`
is the protocol ID.)*

**Consume-once transaction.** The response is only minted after the session is created and the request
is marked successful, in one event push:

```go
if err = complianceCheck(ctx, samlReqModel); err != nil {
	return err
}

cmd.AddSession(ctx, sessionModel.UserID, sessionModel.UserResourceOwner, sessionModel.AggregateID, ...)

if err = cmd.AddSAMLResponse(ctx, samlResponseID, samlResponseLifetime); err != nil {
	return err
}
cmd.SetSAMLRequestSuccessful(ctx, samlReqModel.aggregate)
postCommit, err := cmd.SetMilestones(ctx)
...
_, err = cmd.PushEvents(ctx)
```
[ZITADEL — internal/command/saml_session.go:64-99](https://github.com/zitadel/zitadel/blob/main/internal/command/saml_session.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

*(Analysis: this is the model Asmita should mirror. It satisfies `docs/STRUCTURE.md` rule 3 — "DB
write + outbox + audit row in ONE tx" — and it makes the request-row state transition the *same*
transaction as the session issuance. A crash between "response minted" and "request consumed" cannot
leave a replayable pending row.)*

---

## 3. crewjam/saml — the `samlsp.RequestTracker` interface and its defaults

### 3.1 The interface

```go
// RequestTracker tracks pending authentication requests.
//
// There are two main reasons for this:
//
//  1. When the middleware initiates an authentication request it must track the original URL
//     in order to redirect the user to the right place after the authentication completes.
//
//  2. After the authentication completes, we want to ensure that the user presenting the
//     assertion is actually the one the request it, to mitigate request forgeries.
type RequestTracker interface {
	// TrackRequest starts tracking the SAML request with the given ID. It returns an
	// `index` that should be used as the RelayState in the SAMl request flow.
	TrackRequest(w http.ResponseWriter, r *http.Request, samlRequestID string) (index string, err error)

	// StopTrackingRequest stops tracking the SAML request given by index, which is a string
	// previously returned from TrackRequest
	StopTrackingRequest(w http.ResponseWriter, r *http.Request, index string) error

	// GetTrackedRequests returns all the pending tracked requests
	GetTrackedRequests(r *http.Request) []TrackedRequest

	// GetTrackedRequest returns a pending tracked request.
	GetTrackedRequest(r *http.Request, index string) (*TrackedRequest, error)
}

// TrackedRequest holds the data we store for each pending request.
type TrackedRequest struct {
	Index         string `json:"-"`
	SAMLRequestID string `json:"id"`
	URI           string `json:"uri"`
}
```
[crewjam/saml — samlsp/request_tracker.go](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/request_tracker.go)
(local module cache: `github.com/crewjam/saml@v0.5.1/samlsp/request_tracker.go`) (accessed 2026-10-22,
confidence: High, tier: Primary).

Note the two roles the interface conflates: **"where do I send the user back to"** (`URI`) and **"which
SAML request ID must the `InResponseTo` match"** (`SAMLRequestID`). A production DB-backed tracker for
Asmita must serve both, and Asmita's `URI` is the OIDC `redirect_uri` + `state` that already live on
`authn.auth_requests`.

### 3.2 The default: `CookieRequestTracker`

The default tracker writes **one cookie per pending request**, named `saml_<index>`, whose value is a
JWT-signed `TrackedRequest`, scoped to the ACS URL path:

```go
func (t CookieRequestTracker) TrackRequest(w http.ResponseWriter, r *http.Request, samlRequestID string) (string, error) {
	trackedRequest := TrackedRequest{
		Index:         base64.RawURLEncoding.EncodeToString(randomBytes(42)),
		SAMLRequestID: samlRequestID,
		URI:           r.URL.String(),
	}

	if t.RelayStateFunc != nil {
		relayState := t.RelayStateFunc(w, r)
		if relayState != "" {
			trackedRequest.Index = relayState
		}
	}

	signedTrackedRequest, err := t.Codec.Encode(trackedRequest)
	...
	http.SetCookie(w, &http.Cookie{
		Name:     t.NamePrefix + trackedRequest.Index,
		Value:    signedTrackedRequest,
		MaxAge:   int(t.MaxAge.Seconds()),
		HttpOnly: true,
		SameSite: t.SameSite,
		Secure:   t.ServiceProvider.AcsURL.Scheme == "https",
		Path:     t.ServiceProvider.AcsURL.Path,
	})

	return trackedRequest.Index, nil
}
```
[crewjam/saml — samlsp/request_tracker_cookie.go](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/request_tracker_cookie.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

The defaults wired by `samlsp.New`:

```go
func DefaultRequestTracker(opts Options, serviceProvider *saml.ServiceProvider) CookieRequestTracker {
	return CookieRequestTracker{
		ServiceProvider: serviceProvider,
		NamePrefix:      "saml_",
		Codec:           DefaultTrackedRequestCodec(opts),
		MaxAge:          saml.MaxIssueDelay,
		RelayStateFunc:  opts.RelayStateFunc,
		SameSite:        opts.CookieSameSite,
	}
}
```
[crewjam/saml — samlsp/new.go:94-106](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/new.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

where the TTL comes from the SAML clock-skew constant:

```go
// MaxIssueDelay is the longest allowed time between when a SAML assertion is
// issued and when it is consumed.
var MaxIssueDelay = time.Second * 90
```
[crewjam/saml — service_provider.go:164-168](https://github.com/crewjam/saml/blob/v0.5.1/service_provider.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

**So the crewjam default tracked-request cookie lives for 90 seconds.** *(Analysis: that is tight for a
real-world SAML login — a user typing a password, a federated IdP with an MFA prompt, or a mobile
IdP app — and 90 s is also the assertion's own issue-instant skew window, which is not the same thing
as a "login in progress" window. Asmita should not inherit the 90 s figure; it should use a
login-window TTL comparable to ZITADEL's 1 h intent lifetime or Asmita's own auth-request TTL.)*

The consume step clears the cookie:

```go
func (t CookieRequestTracker) StopTrackingRequest(w http.ResponseWriter, r *http.Request, index string) error {
	cookie, err := r.Cookie(t.NamePrefix + index)
	if err != nil {
		return err
	}
	cookie.Value = ""
	cookie.Domain = t.ServiceProvider.AcsURL.Hostname()
	cookie.Expires = time.Unix(1, 0) // past time as close to epoch as possible, but not zero time.Time{}
	cookie.Path = t.ServiceProvider.AcsURL.Path
	http.SetCookie(w, cookie)
	return nil
}
```
[crewjam/saml — samlsp/request_tracker_cookie.go](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/request_tracker_cookie.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

Note this clears the cookie **in the response to the ACS request**. The one-time-use property is
therefore "the cookie is gone in the *next* request", not "the cookie is atomically consumed". *(It is
effectively one-time because the browser will not re-send a cookie that the server has just expired —
but a concurrent double-POST of the same SAMLResponse would race.)*

### 3.3 The middleware's use of the tracker — and the IDP-initiated escape hatch

```go
func (m *Middleware) CreateSessionFromAssertion(w http.ResponseWriter, r *http.Request, assertion *saml.Assertion, redirectURI string) {
	if trackedRequestIndex := r.Form.Get("RelayState"); trackedRequestIndex != "" {
		trackedRequest, err := m.RequestTracker.GetTrackedRequest(r, trackedRequestIndex)
		if err != nil {
			if err == http.ErrNoCookie && m.ServiceProvider.AllowIDPInitiated {
				if uri := r.Form.Get("RelayState"); uri != "" {
					redirectURI = uri
				}
			} else {
				m.OnError(w, r, err)
				return
			}
		} else {
			if err := m.RequestTracker.StopTrackingRequest(w, r, trackedRequestIndex); err != nil {
				m.OnError(w, r, err)
				return
			}

			redirectURI = trackedRequest.URI
		}
	}
	...
}
```
[crewjam/saml — samlsp/middleware.go:201-227](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/middleware.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

Two things to note. First, the middleware **treats `http.ErrNoCookie` specially** — that sentinel is
the cookie tracker's "not found" signal, and it is only tolerated when `AllowIDPInitiated` is set.
A DB-backed tracker must therefore return an error that the caller can distinguish, or the middleware
will not recognise "no pending request". *(Analysis: this is a coupling wart in the interface — the
`RequestTracker` abstraction leaks the cookie implementation's sentinel error. A DB-backed
implementation must either return `http.ErrNoCookie` for "not found" or the caller must be
reworked.)*

Second, and importantly, **the tracker is not the component that validates `InResponseTo`**. That is
`ServiceProvider.ParseResponse`, which takes the *expected request IDs* as an argument:

```go
func (sp *ServiceProvider) validateRequestID(response Response, possibleRequestIDs []string) error {
	if sp.ValidateRequestID != nil {
		return sp.ValidateRequestID(response, possibleRequestIDs)
	}

	requestIDvalid := false
	if sp.AllowIDPInitiated {
		requestIDvalid = true
	} else {
		for _, possibleRequestID := range possibleRequestIDs {
			if response.InResponseTo == possibleRequestID {
				requestIDvalid = true
			}
		}
	}
	if !requestIDvalid {
		return fmt.Errorf("`InResponseTo` does not match any of the possible request IDs (expected %v)", possibleRequestIDs)
	}
	return nil
}
```
[crewjam/saml — service_provider.go:1094-1113](https://github.com/crewjam/saml/blob/v0.5.1/service_provider.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

and the assertion's `SubjectConfirmationData.InResponseTo` is checked the same way — but **skipped
entirely when `AllowIDPInitiated` is set**, with a long comment explaining why
[crewjam/saml — service_provider.go:1181-1220](https://github.com/crewjam/saml/blob/v0.5.1/service_provider.go)
(accessed 2026-10-22, confidence: High, tier: Primary). *(Analysis: this is a security-relevant
footgun. If Asmita enables IdP-initiated SAML to accommodate a customer, the `InResponseTo` check
disappears entirely — and the request tracker stops mattering for CSRF. Asmita's tenant-configurable
posture should treat "SAML IdP-initiated enabled" as a per-tenant risk decision, and the design must
make the interaction explicit.)*

### 3.4 The JWT codec

The cookie's *value* is a signed JWT, which is what makes the cookie tamper-proof without a server-side
store:

```go
type JWTTrackedRequestCodec struct {
	SigningMethod jwt.SigningMethod
	Audience      string
	Issuer        string
	MaxAge        time.Duration
	Key           crypto.Signer
}

func (s JWTTrackedRequestCodec) Encode(value TrackedRequest) (string, error) {
	now := saml.TimeNow()
	claims := JWTTrackedRequestClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Audience:  jwt.ClaimStrings{s.Audience},
			ExpiresAt: jwt.NewNumericDate(now.Add(s.MaxAge)),
			IssuedAt:  jwt.NewNumericDate(now),
			Issuer:    s.Issuer,
			NotBefore: jwt.NewNumericDate(now),
			Subject:   value.Index,
		},
		TrackedRequest:   value,
		SAMLAuthnRequest: true,
	}
	token := jwt.NewWithClaims(s.SigningMethod, claims)
	return token.SignedString(s.Key)
}
```
[crewjam/saml — samlsp/request_tracker_jwt.go](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/request_tracker_jwt.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

**The signing key is `opts.Key` — the SP's own TLS/private key** (`DefaultTrackedRequestCodec` sets
`Key: opts.Key`). *(Analysis: this is a subtle operational coupling. The tracked-request cookie is
signed with the SP's SAML signing key, so **rotating that key invalidates every in-flight SAML
login**. Asmita's keystore already models active/next/retiring/retired keys per the M2.1 design, and
it must verify tracked-request JWTs against *all* non-retired keys, or key rotation will break
in-flight federated logins. This is the single most operationally surprising consequence of the
cookie-based approach and a strong argument for the DB-backed variant, where the stored row is
key-independent.)*

### 3.5 The weaknesses of the cookie default — the specific reasons a DB-backed tracker is needed

Enumerating the concrete failures of the cookie default, each of which is a real production incident
class:

1. **`SameSite` + HTTP-POST binding = the cookie is not sent.** The default `Options.CookieSameSite`
   is the zero value (`http.SameSiteDefaultMode`), so no `SameSite` attribute is emitted and the
   browser applies its own default — `Lax` since Chrome 80. A SAML ACS POST is a **cross-site POST**,
   and `Lax` cookies are not attached to cross-site POSTs. The tracked-request cookie is therefore
   **dropped on exactly the request it exists to authenticate**. IdentityServer's SAML SP documents
   this precisely: "Our SAML SP component makes use of a correlation cookie during the SAML
   authentication flow and, if using the HTTP POST binding, is affected by these SameSite cookie
   changes. This correlation cookie remembers security data such as the request ID, relay state, and
   the ASP.NET authentication properties." Their fix is `SameSite=None` + `Secure`, which "will only
   allow cookies set with the `SameSite=None` and `Secure` cookie flags to circumvent this new
   feature, provided they are being accessed from secure connections (HTTPS)"
   [IdentityServer — Same Site Cookie Changes](https://docs.identityserver.com/saml2p/config-sp/samesitecookies/)
   (accessed 2026-10-22, confidence: High, tier: Established). The same document also warns that
   older Safari versions "do not support `SameSite=None`" and "default to `Strict`", which "will
   prevent the cookie from being sent across domains". **This is the #1 reason a cookie tracker is
   not production-safe for a SAML SP that must support HTTP-POST binding.**
2. **Multi-instance deployments need a shared signing key.** The cookie is self-contained, so it does
   *not* need sticky sessions — but it does need every instance to hold the same SP key. Any
   per-instance key (or an unlucky key distribution) breaks the flow.
3. **Key rotation invalidates in-flight requests** (§3.4).
4. **The 90-second cookie lifetime** (§3.2) is shorter than many real login journeys.
5. **One cookie per pending request**, each scoped to the ACS path, means the browser accumulates
   cookies across parallel tabs; `GetTrackedRequests` iterates all of them
   [crewjam/saml — samlsp/request_tracker_cookie.go](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/request_tracker_cookie.go)
   (accessed 2026-10-22, confidence: High, tier: Primary).
6. **The `http.ErrNoCookie` sentinel leaks the implementation** into callers (§3.3).
7. **No server-side audit trail.** With a cookie tracker, Asmita could not answer "which SAML request
   was this assertion in response to?" after the fact — it cannot satisfy the M2.6/M6.1 audit and
   evidence requirements, nor emit a durable `iam.v1.*` audit event naming the SAML correlation.

*(Analysis: items 1, 3, 4 and 7 are the ones that should drive Asmita's decision. Item 1 alone means
the cookie default is unusable if Asmita must support POST binding, which most enterprise SAML IdPs
require — including ADFS and many customer IdPs. Item 7 is decisive for Asmita specifically, because
`docs/STRUCTURE.md` requires an in-tx audit row for every mutation and M6.1 requires an evidence
bundle; a browser cookie is not an auditable record.)*

### 3.6 What a production DB-backed tracker must implement

Synthesising from the above, a DB-backed `samlsp.RequestTracker` for Asmita must satisfy all of:

- `TrackRequest` must be **idempotent per pending request** and must write the SAML request ID
  **in the same transaction** as whatever else the login step writes (per `docs/STRUCTURE.md` rule 3:
  DB write + outbox + audit in ONE tx). It must return a short, opaque, unguessable index — ZITADEL
  returns the *existing* auth-request ID, which is ideal because it requires no new allocation.
- `GetTrackedRequest` must resolve the index to a row and return `{Index, SAMLRequestID, URI}`; it must
  return a distinguishable "not found" error (crewjam's contract expects `http.ErrNoCookie`).
- `GetTrackedRequests` (plural) is used by the middleware to support IdP-initiated flows and the
  "login in multiple tabs" case; the DB implementation must scope the query by tenant.
- `StopTrackingRequest` must **atomically** transition the row to a consumed state — not merely
  "expire a cookie". This is the one-time-use ledger.
- The row must carry an **expiry** and be swept; a DB-backed tracker adds a table to the owning
  module's schema, and therefore an index on `(expires_at)` and a purge job.
- The lookup must be **tenant-scoped**, since Asmita's stores are RLS-protected and every store carries
  `tenant_id` + `region` (`docs/STRUCTURE.md` rule 4).
- The index must be **unguessable** or, better, not secret at all — it is a *correlation handle*, and
  its integrity is enforced by binding it to the auth request's browser/agent context rather than by
  secrecy. ZITADEL's agent-ID check is the model here.

---

## 4. Keycloak

Keycloak is Java, but its data model is the one production reference for "how do I persist the SAML
request ID" and it is architecturally instructive in two distinct directions.

### 4.1 Keycloak as an OP brokering to an external SAML IdP

Keycloak stores the SAML request ID as a **client note on the `AuthenticationSession`** — a DB-backed
row — at the moment it sends the AuthnRequest:

```java
// Save the current RequestID in the Auth Session as we need to verify it against the ID returned from the IdP
request.getAuthenticationSession().setClientNote(SamlProtocol.SAML_REQUEST_ID_BROKER, authnRequest.getID());
```
[Keycloak — services/src/main/java/org/keycloak/broker/saml/SAMLIdentityProvider.java:214](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/broker/saml/SAMLIdentityProvider.java)
(local: `.refs/keycloak/services/src/main/java/org/keycloak/broker/saml/SAMLIdentityProvider.java`)
(accessed 2026-10-22, confidence: High, tier: Primary).

The `RelayState` is the auth session's encoded session code, and on the ACS leg the auth session is
recovered *from the `RelayState`*:

```java
} else if (StringUtil.isNotBlank(relayState)) {
    authSession = callback.getAndVerifyAuthenticationSession(relayState);
}
```
[Keycloak — services/src/main/java/org/keycloak/broker/saml/SAMLEndpoint.java:545-551](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/broker/saml/SAMLEndpoint.java)
(accessed 2026-10-22, confidence: High, tier: Primary).

The `InResponseTo` is then checked against the client note:

```java
// Validate InResponseTo attribute: must match the generated request ID
String expectedRequestId = authSession.getClientNote(SamlProtocol.SAML_REQUEST_ID_BROKER);
if (!validateInResponseToAttribute(responseType, expectedRequestId)
        || !validateSubjectConfirmationData(responseType, expectedRequestId)) {
    event.event(EventType.IDENTITY_PROVIDER_RESPONSE);
    event.error(Errors.INVALID_SAML_RESPONSE);
    return ErrorPage.error(session, authSession, Response.Status.BAD_REQUEST, Messages.INVALID_REQUESTER);
}
```
[Keycloak — SAMLEndpoint.java:605-612](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/broker/saml/SAMLEndpoint.java)
(accessed 2026-10-22, confidence: High, tier: Primary).

and the validation itself is a strict equality plus a presence check:

```java
protected final boolean validateInResponseToAttribute(ResponseType responseType, String expectedRequestId) {
    // We are expecting a request ID so we are in SP-initiated login, attribute InResponseTo must be present
    if (responseType.getInResponseTo() == null) {
        logger.error("Response Validation Error: InResponseTo attribute was expected but not present in received response");
        return false;
    }
    String responseInResponseToValue = responseType.getInResponseTo();
    if (responseInResponseToValue.isEmpty()) {
        logger.error("Response Validation Error: InResponseTo attribute was expected but it is empty in received response");
        return false;
    }
    if (!responseInResponseToValue.equals(expectedRequestId)) {
        logger.error("Response Validation Error: received InResponseTo attribute does not match the expected request ID");
        return false;
    }
    ...
```
[Keycloak — SAMLEndpoint.java:1057-1080](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/broker/saml/SAMLEndpoint.java)
(accessed 2026-10-22, confidence: High, tier: Primary).

**Storage.** The `AuthenticationSession` is a real relational row:

```java
@Entity
@Table(name = "AUTH_SESSION")
@DynamicUpdate
@IdClass(AuthenticationSessionKey.class)
public class AuthenticationSessionEntity implements AsynchronousCommitAllowed {
    ...
    @Column(name = "CLIENT_NOTES", columnDefinition = "TEXT")
    private String clientNotes;
```
[Keycloak — model/jpa/src/main/java/org/keycloak/authentication/jpa/AuthenticationSessionEntity.java](https://github.com/keycloak/keycloak/blob/main/model/jpa/src/main/java/org/keycloak/authentication/jpa/AuthenticationSessionEntity.java)
(local: `.refs/keycloak/model/jpa/src/main/java/org/keycloak/authentication/jpa/AuthenticationSessionEntity.java`)
(accessed 2026-10-22, confidence: High, tier: Primary).

The `clientNotes` are serialised as a `Map<String,String>` JSON blob
[Keycloak — model/jpa/.../AuthenticationSessionSerialization.java:58,82](https://github.com/keycloak/keycloak/blob/main/model/jpa/src/main/java/org/keycloak/authentication/jpa/AuthenticationSessionSerialization.java)
(accessed 2026-10-22, confidence: High, tier: Primary). *(Analysis: this is architecturally the *same*
decision ZITADEL made with its JSONB auth-request row — "the pending-request context is a bag of
typed key/value notes, stored as a document" — and it is the same decision Asmita's `authn.auth_requests`
row will need to make when the SAML-specific columns start multiplying. Keycloak's `clientNotes` bag
is the closest existing analogue to what Asmita will need: `saml_request_id`, `saml_relay_state`,
`saml_acs_url`, `saml_binding`, `saml_issuer`.)*

**Replay / one-time-use.** Keycloak's protection is the *lifecycle of the auth session row*: the
`AuthenticationSession` is removed once the login completes, and `parseSessionCode` performs
`checks.verifyActiveAndValidAction(AuthenticationSessionModel.Action.AUTHENTICATE.name(), ClientSessionCode.ActionType.LOGIN)`
which fails for a stale or already-consumed code
[Keycloak — services/src/main/java/org/keycloak/services/resources/IdentityBrokerService.java:1383-1420](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/services/resources/IdentityBrokerService.java)
(accessed 2026-10-22, confidence: High, tier: Primary). This is *exactly* the same shape as
ZITADEL's auth-request state machine: the SAML layer does not provide the one-time guarantee; the
**pending-login aggregate's** lifecycle does.

### 4.2 Keycloak as a SAML IdP for its own client applications

In the mirror direction, Keycloak's own SAML clients (customer SP applications) send an AuthnRequest
to Keycloak, and Keycloak stores the request ID as a client note on the auth session:

```java
authSession.setClientNote(GeneralConstants.RELAY_STATE, relayState);
authSession.setClientNote(SamlProtocol.SAML_REQUEST_ID, requestAbstractType.getID());
```
[Keycloak — services/src/main/java/org/keycloak/protocol/saml/SamlService.java:512-513](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/protocol/saml/SamlService.java)
(accessed 2026-10-22, confidence: High, tier: Primary).

and later reuses it to build the response:

```java
String requestID = authSession.getClientNote(SAML_REQUEST_ID);
String relayState = authSession.getClientNote(GeneralConstants.RELAY_STATE);
String redirectUri = authSession.getRedirectUri();
...
SAML2LoginResponseBuilder builder = new SAML2LoginResponseBuilder();
builder.requestID(requestID)
```
[Keycloak — SamlProtocol.java:491-503](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/protocol/saml/SamlProtocol.java)
(accessed 2026-10-22, confidence: High, tier: Primary).

*(Analysis: Keycloak's approach to the IdP direction — persist the AuthnRequest ID as a note, look it
up by a storage handle, and emit it as the response's `InResponseTo` — is functionally identical to
`zitadel/saml`'s `AuthStorage` seam. Both are the right shape.)*

---

## 5. Other production Go SPs

### 5.1 Dex — the cleanest possible instance of the pattern

Dex is the most instructive example of the **OP-that-also-federates** pattern, because it does the
absolute minimum and does it cleanly: **it uses the OIDC auth request's own ID as the SAML
AuthnRequest ID.** There is no separate tracker at all.

The Dex SAML connector's `POSTData` receives a request ID and uses it *verbatim* as the SAML
AuthnRequest's `ID` attribute:

```go
func (p *provider) POSTData(s connector.Scopes, id string) (action, value string, err error) {
	r := &authnRequest{
		ProtocolBinding: bindingPOST,
		ID:              id,
		IssueInstant:    xmlTime(p.now()),
		Destination:     p.ssoURL,
		...
```
[Dex — connector/saml/saml.go:295-299](https://github.com/dexidp/dex/blob/master/connector/saml/saml.go)
(local clone: `dex/connector/saml/saml.go`) (accessed 2026-10-22, confidence: High, tier: Primary).

and the interface contract says so explicitly:

```go
// POSTData should encode the provided request ID in the returned serialized
// SAML request.
POSTData(s Scopes, requestID string) (ssoURL, samlRequest string, err error)
```
[Dex — connector/connector.go:92-97](https://github.com/dexidp/dex/blob/master/connector/connector.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

The call site passes the Dex auth request's ID, and also uses it as the `RelayState`:

```go
case connector.SAMLConnector:
    action, value, err := conn.POSTData(scopes, authReq.ID)
    ...
    <input type="hidden" name="RelayState" value="%s" />
```
[Dex — server/authflow/login.go:194-215](https://github.com/dexidp/dex/blob/master/server/authflow/login.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

On the ACS leg, Dex reads the auth request ID back out of storage and hands it to the connector as the
expected `InResponseTo`:

```go
case connector.SAMLConnector:
    if r.Method != http.MethodPost {
        ...
    }
    identity, err = conn.HandlePOST(tokens.ParseScopes(authReq.Scopes), r.PostFormValue("SAMLResponse"), authReq.ID)
```
[Dex — server/authflow/callback.go:77-83](https://github.com/dexidp/dex/blob/master/server/authflow/callback.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

and the connector validates it against both the response and the assertion:

```go
// Verify InResponseTo value matches the expected ID associated with
// the RelayState.
if resp.InResponseTo != inResponseTo {
    return ident, fmt.Errorf("expected InResponseTo value %s, got %s", inResponseTo, resp.InResponseTo)
}
```
[Dex — connector/saml/saml.go:364-368](https://github.com/dexidp/dex/blob/master/connector/saml/saml.go)
(accessed 2026-10-22, confidence: High, tier: Primary), and

```go
if data.InResponseTo != inResponseTo {
    return fmt.Errorf("expected SubjectConfirmationData InResponseTo value %q, got %q", inResponseTo, data.InResponseTo)
}
```
[Dex — connector/saml/saml.go:568-570](https://github.com/dexidp/dex/blob/master/connector/saml/saml.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

**Why this is elegant, and why Asmita should consider it.** Dex's `authReq.ID` is *already* the
server-side handle for the pending request; the storage already knows how to look it up, already
expires it, already deletes it after use. By making the SAML `AuthnRequest/@ID` **equal to the
OIDC auth request ID**, the entire "SAML request tracker" collapses into zero new state. The
`RelayState` carries the same value, so the ACS leg resolves to the same row.

The cost is that Dex's SAML request ID is not an opaque SAML-native ID — it is an OIDC-provider-shaped
ID. The SAML spec only requires `xs:ID` (an NCName), and Dex's IDs satisfy that. *(Analysis: Asmita
should strongly consider this collapse. It removes a whole table, a whole write path, a whole
synchronisation problem, and an entire class of "which ID do I put in `InResponseTo`" bugs. The one
thing it does not buy is the ability to have **multiple concurrent SAML AuthnRequests against the same
OIDC auth request** — e.g. a user who starts two parallel federated logins. If Asmita needs that, the
`RelayState` handle and the `InResponseTo` value must diverge, and a separate column is required.)*

**Dex's storage and TTL.** The Dex auth request is a DB row with an `expiry` column:

```go
type AuthRequest struct {
	// ID used to identify the authorization request.
	ID string
	...
	Expiry time.Time
```
[Dex — storage/storage.go:282-320](https://github.com/dexidp/dex/blob/master/storage/storage.go)
(accessed 2026-10-22, confidence: High, tier: Primary), and the schema comment gives the original DDL:

```sql
create table auth_request
(
    id                        text      not null  primary key,
    client_id                 text      not null,
    ...
    expiry                    timestamp not null,
    ...
);
```
[Dex — storage/ent/schema/authrequest.go](https://github.com/dexidp/dex/blob/master/storage/ent/schema/authrequest.go)
(accessed 2026-10-22, confidence: High, tier: Primary).

Dex also deletes the auth request once the flow completes —
`h.Storage.DeleteAuthRequest(ctx, authReq.ID)`
[Dex — server/authflow/response.go:34](https://github.com/dexidp/dex/blob/master/server/authflow/response.go)
(accessed 2026-10-22, confidence: High, tier: Primary) — which is Dex's one-time-use ledger.

*(Analysis: note that Dex's SAML `POSTData` posts the SAMLRequest **and** the RelayState as hidden
form fields from an auto-submitting HTML form — so Dex does not use the HTTP-Redirect binding for the
outgoing AuthnRequest, even though it accepts POST on the ACS. This sidesteps some, but not all, of
the SameSite issues — because the *ACS* POST is still cross-site.)*

### 5.2 gosaml2 (StackRox / russellhaering) — no tracker at all

`gosaml2` is the low-level SAML library used by StackRox Central. It has **no request-tracker concept
and does not validate `InResponseTo`** — a grep for `InResponseTo` across the library's non-test Go
files returns hits only in `build_logout_response.go` (logout, not login)
[gosaml2 — saml.go, decode_response.go, validate.go, retrieve_assertion.go](https://github.com/russellhaering/gosaml2/blob/main/saml.go)
(local clone: `gosaml2/`) (accessed 2026-10-22, confidence: High, tier: Primary).

*(Analysis: gosaml2 is a message codec, not an SP framework. It deliberately leaves request tracking
and `InResponseTo` validation entirely to the application. That is worth noting for Asmita's
library-selection axis: gosaml2 offers nothing here, whereas crewjam/saml offers a tracker *interface*
(and a cookie default) and zitadel/saml offers a narrow `AuthStorage` seam with no opinion about
persistence. **zitadel/saml's seam is the better fit for Asmita**, because `docs/STRUCTURE.md` rule 5
requires Asmita to own its persistence and never hard-code a seam's implementation.)*

### 5.3 Grafana — closed source; the fork adds nothing

Grafana's SAML SP implementation is an **Enterprise** feature and is not present in the open-source
repository. A tree-wide search of the OSS `grafana/grafana` clone for SAML SP code yields only docs
(`docs/sources/setup-grafana/configure-access/configure-authentication/saml/…`) and a settings
strategy (`pkg/services/ssosettings/strategies/saml_strategy.go`) — no `samlsp` usage, no client
implementation
[grafana/grafana — `git ls-tree -r HEAD --name-only | grep -i saml`](https://github.com/grafana/grafana)
(accessed 2026-10-22, confidence: High, tier: Primary).

Grafana does maintain a **fork of crewjam/saml** at `github.com/grafana/saml`, pinned in Grafana's
`go.mod` as `github.com/grafana/saml v0.4.15-0.20260916103902-393394c6d16c // @grafana/identity-access-team`
[grafana/grafana — go.mod:189](https://github.com/grafana/grafana/blob/main/go.mod) (accessed 2026-10-22,
confidence: High, tier: Primary).

Diffing that fork against upstream crewjam v0.5.1 shows the fork's `samlsp/request_tracker.go` is
**byte-identical apart from SPDX/provenance headers**, and `samlsp/request_tracker_cookie.go` differs
only in the import path and one removed line (`cookie.Path = t.ServiceProvider.AcsURL.Path` in
`StopTrackingRequest`)
[grafana/saml — samlsp/request_tracker.go](https://github.com/grafana/saml/blob/main/samlsp/request_tracker.go)
(local clone: `grafana-saml/`) (accessed 2026-10-22, confidence: High, tier: Primary).

*(Analysis: Grafana's fork contributes **nothing** to the request-tracker axis — it is a maintenance
fork of crewjam, not an architectural evolution. Since Grafana Enterprise's SAML client is closed
source, Grafana's actual tracking mechanism is **not publicly determinable**. Treat any claim about
"Grafana uses a DB-backed tracker" as unsourced.)*

### 5.4 Mattermost — closed source

Mattermost's SAML implementation now lives in the Enterprise product; the OSS tree's
`server/channels/app/saml.go` is a thin interface shim that delegates to `a.Saml()` and returns
`model.NewAppError("GetSamlMetadata", "api.admin.saml.not_available.app_error", …, http.StatusNotImplemented)`
when the enterprise implementation is absent
[Mattermost — server/channels/app/saml.go](https://github.com/mattermost/mattermost/blob/master/server/channels/app/saml.go)
(local clone: `mattermost/server/channels/app/saml.go`) (accessed 2026-10-22, confidence: High, tier: Primary).

**No sources found** for Mattermost's internal SAML request-tracking mechanism.

### 5.5 Summary table

| System | Tracker mechanism | Persisted server-side? | One-time-use enforcement | Public source? |
|---|---|---|---|---|
| ZITADEL (crewjam SP path) | `samlsp.RequestTracker` shim over the OIDC auth request | **Yes** — `SAMLRequestID` field on the auth-request row | OIDC auth-request state machine (`CodeAdded` → `CodeExchanged`) | Yes |
| ZITADEL (headless intent path) | dedicated intent aggregate + `request_id` column | **Yes** — `zitadel.identity_provider_intents.request_id` | `idp_intent_state = 'consumed'` | Yes |
| ZITADEL (native SAML IdP) | `provider.AuthStorage` seam + `SAMLRequestState` aggregate | **Yes** — `projections.saml_requests` row, deleted on success/failure | `SAMLRequestState != Added` → `AlreadyHandled` | Yes |
| Keycloak | client note on `AUTH_SESSION` row | **Yes** — `CLIENT_NOTES` TEXT column | auth-session lifecycle + `verifyActiveAndValidAction` | Yes |
| Dex | **none** — OIDC auth request ID *is* the SAML request ID | **Yes** — the existing auth-request row | `DeleteAuthRequest` after the flow | Yes |
| crewjam/saml default | `CookieRequestTracker` | **No** — browser cookie, JWT-signed with the SP key | cookie expiry in the next response | Yes |
| grafana/saml fork | identical to crewjam | No (fork adds nothing) | — | Fork yes; Grafana's client no |
| Mattermost | — | — | — | **No** (Enterprise) |
| gosaml2 | none (no `InResponseTo` validation) | — | — | Yes |

---

## 6. The OP-that-also-federates: the full state machine

This is the case Asmita actually needs for M2.6. The flow, reconstructed from ZITADEL, Keycloak and
Dex:

```
 1. RP  ──GET /authorize?client_id=…&redirect_uri=…&state=…&nonce=…──▶  Asmita OP
                                                                            │
 2. Asmita creates authn.auth_requests row:
      id            = <opaque handle H>            (this is the RelayState)
      client_id, redirect_uri, state, nonce, scopes, response_type, …
      expires_at   = now + TTL
      saml_request_id = NULL                        (not yet known)
      state        = 'pending'
                                                                            │
 3. User picks the SAML IdP → Asmita mints a SAML AuthnRequest:
      AuthnRequest/@ID = R                          (a fresh, opaque SAML request ID)
      RelayState      = H                           (must be ≤ 80 bytes)
                                                                            │
    ┌───────────────────────────────────────────────────────────────────────┐
    │  SAME TRANSACTION:                                                   │
    │    UPDATE authn.auth_requests SET saml_request_id = R WHERE id = H   │
    │    + outbox row + audit row                                         │
    └───────────────────────────────────────────────────────────────────────┘
                                                                            │
 4. Browser → customer IdP → (login) → POST /saml/acs  with
      SAMLResponse (InResponseTo = R) and RelayState = H
                                                                            │
 5. ACS handler:
      a. Look up auth request by H  (tenant-scoped; must not be expired;
         must be in state 'pending')
      b. Assert Response.InResponseTo == auth_request.saml_request_id (== R)
      c. Assert Assertion/SubjectConfirmationData/InResponseTo == R
      d. Validate signature, audience, recipient, NotOnOrAfter, clock skew
      e. ── ONE TX ──
            INSERT/UPDATE session
            UPDATE authn.auth_requests SET state = 'consumed'
            + outbox row + audit row
      f. 302 → redirect_uri?state=<RP state>&code=<auth code>
```

**What is stored, precisely.** The row carries the *entire* in-flight context: the OIDC parameters
(so the RP's `redirect_uri`/`state`/`nonce` are preserved), the SAML correlation (`saml_request_id`),
the IdP binding configuration reference, and the lifecycle (`state`, `expires_at`). Nothing about the
SAML leg is carried in the browser except the 80-byte `RelayState` handle.

**The TTL.** Two TTLs are in play, and they are *not* the same number:

- **The SAML assertion's own validity** — SAML Core mandates a short `NotOnOrAfter` window (typically
  5 minutes). crewjam enforces a **90-second** issue-instant skew allowance (`saml.MaxIssueDelay`)
  and uses it as the default tracked-request cookie lifetime
  [crewjam/saml — service_provider.go:164-168](https://github.com/crewjam/saml/blob/v0.5.1/service_provider.go)
  (accessed 2026-10-22, confidence: High, tier: Primary).
- **The pending-login window** — how long the user may take to complete the federated login. ZITADEL
  uses **1 hour** for its intent lifetime
  ([ZITADEL — cmd/defaults.yaml:1052](https://github.com/zitadel/zitadel/blob/main/cmd/defaults.yaml))
  and relies on the OIDC auth request's own expiry for the login-UI path. Asmita already has
  `authn.auth_requests.expires_at` with an index (`ix_auth_requests_expires_at`)
  (`modules/authn/migrations/000001_authn_op.up.sql:56,63`) and a `done` boolean
  (`:54`) that is the natural home for the consumed flag.

*(Analysis: Asmita should reuse the **existing** `authn.auth_requests` row and its existing
`expires_at` for the pending-login window, rather than introducing a second TTL. A separate
`saml_requests` table would introduce two expiries to reason about and a second thing to purge.)*

**Keycloak's equivalent of step 3 and step 5a.** Keycloak's `RelayState` is the auth session's
*encoded session code*, not a raw row ID; `getAndVerifyAuthenticationSession` decodes it (extracting
client ID, tab ID and client data) and then runs `SessionCodeChecks`, which validates the code's
action and type and rejects stale ones
[Keycloak — IdentityBrokerService.java:1383-1420](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/services/resources/IdentityBrokerService.java)
(accessed 2026-10-22, confidence: High, tier: Primary). *(Analysis: Keycloak's `RelayState` is
effectively a **signed, self-describing handle** — the reverse of Dex's raw row ID, and closer to
Asmita's needs if the handle must survive a multi-instance hop without a shared session store. But
Asmita already has a DB, so a raw row ID is simpler and equally valid. Note the 80-byte limit: a
Keycloak-style encoded session code is *long*, so Keycloak's `RelayState` is near or over the limit
in practice — a known SAML interop wart. A short random handle is safer.)*

---

## 7. Replay protection — what actually stops a replayed `Response`

This axis produced the most important correction to a common misconception.

**Finding: the `InResponseTo` check does not provide one-time-use, because a replayed `Response`
carries the same `InResponseTo`.** All three reference systems behave this way:

- **crewjam** validates `InResponseTo` against the stored request IDs
  [crewjam/saml — service_provider.go:1094-1113](https://github.com/crewjam/saml/blob/v0.5.1/service_provider.go);
  it does not delete anything. The one-time effect comes from `StopTrackingRequest` expiring the
  cookie — which affects the *next* request, not a concurrent one
  [crewjam/saml — samlsp/middleware.go:201-227](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/middleware.go).
- **ZITADEL (crewjam path)** has `StopTrackingRequest` as a **no-op**; the guard is the OIDC
  auth-request state machine, which refuses a second code exchange
  ([ZITADEL — internal/command/oidc_session.go:76](https://github.com/zitadel/zitadel/blob/main/internal/command/oidc_session.go)).
- **ZITADEL (native path)** guards on the aggregate state, with a dedicated error code:
  `Errors.SAMLRequest.AlreadyHandled` / `Errors.SAMLRequest.NotAuthenticated`
  ([ZITADEL — internal/command/saml_request_model.go:80-90](https://github.com/zitadel/zitadel/blob/main/internal/command/saml_request_model.go)).
- **Keycloak** guards on the auth-session's lifecycle via `verifyActiveAndValidAction`
  ([Keycloak — IdentityBrokerService.java:1396-1420](https://github.com/keycloak/keycloak/blob/main/services/src/main/java/org/keycloak/services/resources/IdentityBrokerService.java)).
- **Dex** guards on `DeleteAuthRequest` after the flow completes
  ([Dex — server/authflow/response.go:34](https://github.com/dexidp/dex/blob/master/server/authflow/response.go)).

So the correct formulation is a **two-layer** defence:

| Layer | What it stops | Where it lives |
|---|---|---|
| **L1 — correlation** | A *forged* response for a request that was never issued, or a response belonging to a *different* in-flight request. | The `InResponseTo` == `saml_request_id` equality check. Fails closed. |
| **L2 — one-time use** | A *replayed* response for a request that was already completed. | The consumed-state transition on the pending-login aggregate, **in the same tx as session issuance**. |

**What happens when an IdP replays the same `Response` in each system:**

- **ZITADEL (native):** the second attempt finds `SAMLRequestState == Succeeded`; the compliance check
  `CheckAuthenticated()` returns `Errors.SAMLRequest.NotAuthenticated` and the second response is
  refused.
- **ZITADEL (crewjam path):** the second attempt re-fetches the auth request, `InResponseTo` still
  matches, the assertion is re-parsed and re-validated — **and then the flow fails one step later**,
  at the code-exchange guard, with `Errors.AuthRequest.NoCode`. The SAML layer alone does not stop it.
- **Keycloak:** the second attempt fails the auth-session code check ("stale code") — note that
  Keycloak's own error path explicitly handles this: "Remove 'code' from browser history" via
  `BrowserHistoryHelper.getInstance().saveResponseAndRedirect(...)`.
- **Dex:** the second attempt finds no auth request (deleted) and fails.

**A subtle hole worth flagging for Asmita.** In ZITADEL's crewjam path, the replayed response is
re-parsed and the *external user is re-fetched and re-linked* before the code-exchange guard fires.
*(Analysis: for Asmita this means the L2 guard must be placed **early** — ideally at the point the
pending auth request is claimed, not only at the point the code is issued — so that a replayed
assertion cannot trigger side effects such as user auto-creation or auto-update. ZITADEL's own
`provider.IsAutoCreation` / `provider.IsAutoUpdate` flags make this hazard concrete: a replayed SAML
assertion could re-trigger an auto-update of the user profile. Asmita should **claim** the auth
request row with a conditional `UPDATE … WHERE state = 'pending' RETURNING …` at the start of the ACS
handler, so the claim is atomic and the loser of a race gets zero rows.)*

**A second hole: IdP-initiated flows disable the correlation layer entirely.** As noted in §3.3,
crewjam skips *both* the response-level and the assertion-level `InResponseTo` checks when
`sp.AllowIDPInitiated` is true
[crewjam/saml — service_provider.go:1181-1220](https://github.com/crewjam/saml/blob/v0.5.1/service_provider.go).
*(Analysis: for Asmita this means IdP-initiated SAML is **fundamentally different** and cannot be
made safe by a request tracker — there is no request to track. If Asmita supports it, it needs a
different control (e.g. a per-tenant allow-list of initiating IdPs plus an out-of-band confirmation),
and the M2.6 design should make that explicit rather than silently inheriting it from a library
default.)*

---

## 8. Multi-instance / stateless deployment

**The cookie tracker is not "stateless" in the sense of "instance-independent" — it trades server
state for client state, and the client state is fragile in four specific ways.**

1. **The `SameSite`/POST-binding failure is the dominant one.** The tracked-request cookie is dropped
   by the browser on the cross-site POST to the ACS. This is *not* a multi-instance problem — it is
   fatal on a *single* instance too, for any IdP that uses POST binding
   [IdentityServer — Same Site Cookie Changes](https://docs.identityserver.com/saml2p/config-sp/samesitecookies/)
   (accessed 2026-10-22, confidence: High, tier: Established). *A DB-backed tracker is immune to it
   because it does not depend on a cookie being attached to the ACS request at all.*
2. **Shared signing key required across instances.** The cookie's value is a JWT signed with the SP's
   private key (`DefaultTrackedRequestCodec` → `Key: opts.Key`)
   [crewjam/saml — samlsp/new.go:84-92](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/new.go).
   All instances must share it. If Asmita's keystore issues per-instance keys, this breaks — and
   Asmita's M2.1 keystore design has an explicit "one active key" invariant with rotation states,
   which means in-flight requests *will* straddle a rotation.
3. **Key rotation invalidates in-flight requests** (§3.4). The JWT codec verifies against one key;
   a rotated key makes old cookies unverifiable, so every in-flight SAML login fails at the moment of
   rotation. Asmita's keystore keeps `active/next/retiring/retired` keys, which is exactly the
   mechanism needed to verify against a retiring key — but only if the *tracker* is keyed that way too.
4. **Sticky sessions are not required** — and this is the one thing the cookie tracker gets right.
   Because the state travels with the browser, the ACS leg can land on any instance. This is a genuine
   advantage over a naive in-memory server-side tracker, and it is why crewjam's default exists.
   *(Analysis: this advantage evaporates the moment the state moves to a shared database, which is
   precisely why the DB-backed tracker is the *simpler* option at scale: a shared table has no
   affinity problem at all.)*

**The DB-backed alternative's cost.** Concretely, for Asmita:

- **One column, not one table** — if the tracker is the `authn.auth_requests` row (ZITADEL's model),
  the cost is a `saml_request_id text` column plus an index, and the state machine extends the row's
  existing `done` boolean (or a small enum). Asmita already has
  `authn.auth_requests (tenant_id, id, …, done boolean, created_at, expires_at)` with
  `UNIQUE (tenant_id, id)` and `ix_auth_requests_expires_at`
  (`modules/authn/migrations/000001_authn_op.up.sql:36-63`).
- **One extra write in the SSO step** — the `UPDATE … SET saml_request_id = $R WHERE id = $H` must
  share a transaction with the audit row (and outbox row) per `docs/STRUCTURE.md` rule 3.
- **One extra read on the ACS leg** — a primary-key read on `(tenant_id, id)`, which is
  RLS-protected and tenant-scoped (`docs/STRUCTURE.md` rule 4). Asmita's tenant context must come
  from the *verified session/token*, never from request input — which means the ACS handler must
  resolve the tenant from the `RelayState` handle's row, not from a URL parameter.
- **One purge path** — the existing `expires_at` index already supports a sweep; the purge must also
  clear any `saml_request_id` values, which it does implicitly by deleting the row.
- **A `SELECT … FOR UPDATE` or conditional-update claim** on the ACS leg, so two concurrent POSTs of
  the same `Response` cannot both proceed.

*(Analysis: against a cookie tracker, the DB-backed tracker costs one column and one indexed
read/write, and buys: POST-binding support, key-rotation tolerance, an auditable trail (M6.1
evidence bundle), a deterministic one-time-use ledger, and no reliance on browser cookie policy. The
trade is unambiguous at Asmita's scale and posture. The cookie tracker's only real advantages —
no server state and no sticky-session requirement — are both neutralised by the fact that Asmita
already has a database, a tenant-scoped RLS store, and an audit requirement that a cookie cannot
satisfy.)*

---

## 9. What this means for Asmita (analysis, not sourced)

Synthesising the above into a recommendation for the M2.6 design.

**Recommended shape: reuse `authn.auth_requests`; do not create a `saml_requests` table.**
The evidence is unambiguous that every production system that has both an OIDC OP and a SAML SP keeps
the SAML correlation **on the pending authorization request**, not in a parallel structure — ZITADEL
(`SAMLRequestID` on `domain.AuthRequest`), Keycloak (`SAML_REQUEST_ID_BROKER` client note on
`AUTH_SESSION`), Dex (the auth request ID *is* the SAML request ID). A separate table would mean
two expiries, two purges, and a synchronisation bug waiting to happen.

**Concrete shape.** Add to `authn.auth_requests`: `saml_request_id text NULL` (the SAML
`AuthnRequest/@ID` that was sent), `saml_relay_state text NULL` (if the IdP requires an opaque
`RelayState` distinct from the row ID), `saml_binding text NULL`, `saml_acs_url text NULL`, and
`saml_issuer text NULL` — the last three only if Asmita must *emit* SAML responses (IdP role) rather
than only consume them. Reuse the existing `expires_at` for the pending-login window and the existing
`done` boolean (or promote it to a small state enum, per ZITADEL's `AuthRequestState`) for the
one-time-use ledger.

**The `RelayState` decision is the one open question worth escalating to the user.** Three
options, with evidence:

- **(A) `RelayState` = the auth request's `id`.** Dex's model. Zero new state; the ACS leg is a
  primary-key read. Rejected if Asmita must support two concurrent SAML logins against one auth
  request, or if the row ID is not short enough for the 80-byte limit.
- **(B) `RelayState` = a separate short opaque handle, mapped to the auth request via a new column or
  table.** ZITADEL's native-SAML model (`sp.LoginURL(authRequest.GetID())` — a *storage-generated* ID
  distinct from the protocol request ID) and `zitadel/saml`'s `AuthStorage` seam. Costs one more
  column; buys concurrency and keeps the SAML request ID opaque and SAML-native.
- **(C) `RelayState` = a signed, self-describing token (JWT).** Keycloak's model. Requires no lookup
  on the ACS leg for the correlation itself — but **not** for the one-time-use ledger, which still
  needs server state; and risks the 80-byte limit, which is exactly why crewjam abandoned JWT
  `RelayState` ("relayState is limited to 80 bytes but also must be integrity protected. this means
  that we cannot use a JWT because it is way to long"). *(Analysis: option C is the weakest and the
  comment in crewjam's own middleware is the reason. Recommend A or B; recommend **B** if Asmita
  values a clean separation between "handle" and "protocol ID".)*

**Library choice implication.** If Asmita adopts `github.com/zitadel/saml`, the `provider.AuthStorage`
seam (§2.5) is exactly the right shape — two methods, consumer-defined persistence, no opinion about
storage — and it satisfies `docs/STRUCTURE.md` rule 5 (narrow interface, core never hard-codes a
seam). If Asmita instead uses `github.com/crewjam/saml`, the `samlsp.RequestTracker` interface is
serviceable but leaks `http.ErrNoCookie` and ships a cookie default that fails on POST binding;
Asmita would have to supply its own tracker and would still be bound by the interface's
`http.ResponseWriter`/`*http.Request` shape, which does not fit Asmita's tenant-context middleware.

**Two design questions this axis does *not* settle** (they belong to other axes or to the user):
(a) whether Asmita supports IdP-initiated SAML at all, given that it disables the `InResponseTo`
check entirely (§3.3, §7); and (b) what the SAML-side TTL should be — this axis found 90 s (crewjam,
cookie TTL), 1 h (ZITADEL intent), and the SAML-standard short assertion window, but no
authoritative guidance on the pending-login window specifically.

---

## 10. Conflicts, gaps, and explicit flags

**Conflicts flagged.**

1. **One-time-use location.** crewjam's cookie tracker puts it in the *cookie*; ZITADEL's crewjam path
   puts it in the *OIDC auth-request state machine* (`StopTrackingRequest` is a no-op); ZITADEL's native
   path, Keycloak and Dex all put it in the *pending-login aggregate's lifecycle*. **Resolution:**
   the aggregate-lifecycle model is what three of four independent implementations converge on, and
   it is the only one that survives the SAML layer's failure to detect a same-`InResponseTo` replay.
   *Not a contradiction, but a common misreading of the crewjam API.*
2. **Grafana.** Some secondary sources describe Grafana as using a DB-backed tracker. **This could not
   be confirmed** — Grafana's SAML client is closed-source Enterprise code, and the `grafana/saml` fork
   is byte-identical to upstream crewjam in the tracker files. Treat any Grafana-specific claim as
   **unsourced**.
3. **ZITADEL's two SAML implementations.** ZITADEL's `internal/idp/providers/saml` (crewjam-based,
   SAML-as-upstream-IdP) and `internal/api/saml` + `github.com/zitadel/saml` (native, SAML-as-IdP)
   are **different systems with different data models**, despite sharing a product name. The
   `projections.saml_requests` table is *not* the tracker used by the crewjam path; the crewjam path
   uses `authn.auth_requests` / `auth.auth_requests`. Any source that conflates them is unreliable.

**Gaps — "No sources found" for the following.**

- **No sources found** for how Grafana's Enterprise SAML client tracks the in-flight request.
- **No sources found** for how Mattermost's Enterprise SAML implementation tracks the in-flight
  request.
- **No sources found** for a *citable* public statement from crewjam/saml itself that cookie-based
  request tracking is unsuitable for multi-instance deployments. The library's own README documents the
  `RelayState` 80-byte and unauthenticated nature, and the `CookieRequestTracker` implementation
  demonstrates the cookie dependence, but there is no explicit maintainer statement about
  multi-instance breakage. The multi-instance analysis in §8 is therefore **this report's analysis**,
  grounded in the code, not a quoted claim. The `SameSite`/POST-binding failure, by contrast, **is**
  independently documented (IdentityServer, Established tier).
- **No sources found** for authoritative guidance on the correct **pending-login TTL** (as distinct
  from the assertion-validity window). The 90 s / 1 h figures above are what the implementations
  happen to use, not a recommendation from any standards body.

**Currency.** All local clones are 2026-era (`zitadel` 2026-10-06, `keycloak` 2026-10-03). The
`grafana/saml` fork pin in Grafana's `go.mod` (`v0.4.15-0.20260916103902-393394c6d16c`) corresponds
to a commit dated 2026-09-16, so the fork analysis is current. `crewjam/saml v0.5.1` and
`zitadel/saml v0.4.1` are the versions actually consumed by the ZITADEL clone under study
(`.refs/zitadel/go.mod:28,105`) — note that `zitadel/saml` is a *fork-and-rewrite* of crewjam's
concepts, not a wrapper, and ZITADEL has **migrated away from** crewjam/saml for its native SP role.

---

## Appendix — quick file index for the implementer

| What | Where |
|---|---|
| crewjam `RequestTracker` interface | `samlsp/request_tracker.go` in `github.com/crewjam/saml@v0.5.1` |
| crewjam cookie tracker (the default to avoid) | `samlsp/request_tracker_cookie.go` |
| crewjam JWT codec (signs with the SP key) | `samlsp/request_tracker_jwt.go` |
| crewjam middleware ACS handling | `samlsp/middleware.go` (~lines 201-227) |
| crewjam `InResponseTo` validation | `service_provider.go` (~lines 1094-1113, 1181-1220) |
| ZITADEL tracker shim | `.refs/zitadel/internal/idp/providers/saml/requesttracker/request_tracker.go` |
| ZITADEL tracker wiring (login UI) | `.refs/zitadel/internal/api/ui/login/external_provider_handler.go:1298-1318` |
| ZITADEL tracker wiring (headless intent) | `.refs/zitadel/internal/command/idp_intent.go:99-121` |
| ZITADEL `SaveSAMLRequestID` | `.refs/zitadel/internal/auth/repository/eventsourcing/eventstore/auth_request.go:213-222` |
| ZITADEL agent-ID binding check | same file, `:666-682` |
| ZITADEL auth-request table DDL | `.refs/zitadel/cmd/setup/01_sql/auth.sql:217-229` |
| ZITADEL intent table DDL | `.refs/zitadel/backend/v3/storage/database/dialect/postgres/migration/012_identity_provider_intents_table/up.sql` |
| ZITADEL native-SAML state machine | `.refs/zitadel/internal/command/saml_request_model.go:80-90` |
| ZITADEL native-SAML projection (delete-on-consume) | `.refs/zitadel/internal/query/projection/saml_request.go` |
| ZITADEL native-SAML consume transaction | `.refs/zitadel/internal/command/saml_session.go:64-99` |
| `zitadel/saml` storage seam | `github.com/zitadel/saml@v0.4.1/pkg/provider/storage.go` |
| `zitadel/saml` ACS handler | `github.com/zitadel/saml@v0.4.1/pkg/provider/login.go` |
| Keycloak broker-side request-ID note | `.refs/keycloak/services/src/main/java/org/keycloak/broker/saml/SAMLIdentityProvider.java:214` |
| Keycloak `InResponseTo` validation | `.refs/keycloak/services/src/main/java/org/keycloak/broker/saml/SAMLEndpoint.java:605-612, 1057-1080` |
| Keycloak auth-session entity | `.refs/keycloak/model/jpa/src/main/java/org/keycloak/authentication/jpa/AuthenticationSessionEntity.java` |
| Dex: auth request ID as SAML request ID | `dex/connector/saml/saml.go:295-299`; `dex/server/authflow/login.go:194-215` |
| Dex: ACS handler | `dex/server/authflow/callback.go:77-83` |
| Asmita: existing auth-request table | `modules/authn/migrations/000001_authn_op.up.sql:36-63` |
| Asmita: existing auth-request store seam | `modules/authn/internal/opstorage/authrequest.go` (`AuthRequestByID`, `SaveAuthCode`, `IsPending`, `DeleteAuthRequest`, `SetAuthRequestAuthorized`) |
