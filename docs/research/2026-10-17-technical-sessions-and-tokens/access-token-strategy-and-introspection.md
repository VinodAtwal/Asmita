## Access token strategy — lifetime, opaque vs JWT, introspection and caching, revocation propagation


### 1. Recommended access token lifetimes (RFC 9700 / OAuth 2.1)

According to [RFC 9700: Best Current Practice for OAuth 2.0 Security](https://www.rfc-editor.org/rfc/rfc9700.html) (accessed 2026-10-17, confidence: High, tier: Primary), the OAuth 2.0 Security BCP emphasizes the use of short-lived access tokens to minimize the impact of token leakage and replay. The BCP states that refresh tokens allow authorization servers to issue access tokens with a short lifetime and reduced scope, reducing the potential impact of access token leakage. While RFC 9700 does not prescribe a universal numeric lifetime, it reinforces the principle of short-lived access tokens and stronger token binding.

The OAuth 2.1 draft ([draft-ietf-oauth-v2-1-16](https://datatracker.ietf.org/doc/draft-ietf-oauth-v2-1/), accessed 2026-10-17, confidence: Medium, tier: Primary) continues this direction by removing the implicit grant and emphasizing secure flows. OAuth 2.1 does not mandate specific lifetimes either, delegating concrete values to deployment policies and security considerations in line with BCP guidance.

Industry practice (2024–2026) commonly aligns with short access token lifetimes in the 5–15 minute range for typical web/mobile applications, with longer lifetimes only in constrained or lower-risk contexts. The security trade-off is between reduced exposure (shorter TTL) and increased refresh churn/roundtrips (shorter TTL). RFC 9700 ([Section 4.14](https://www.rfc-editor.org/rfc/rfc9700.html#name-refresh-token-protection)) highlights refresh token rotation and sender-constraining as complementary controls. 

> Conflicts noted: No single numeric recommendation is mandated by IETF BCPs (RFC 9700/OAuth 2.1) — deployments choose values based on risk posture. Common practice converges on short-lived access tokens (5–15 min) but implementations vary.
> Gaps: No authoritative universal TTL table in RFC 9700; implementers must derive from risk assessment.


### 2. Opaque vs self-contained JWT access tokens

RFC 7662 ([OAuth 2.0 Token Introspection](https://www.rfc-editor.org/rfc/rfc7662.html), accessed 2026-10-17, confidence: High, tier: Primary) states that in OAuth 2.0, token contents are opaque to clients. Structured formats like JWT ([RFC 7519](https://www.rfc-editor.org/rfc/rfc7519)) allow conveying claims, but the protocol itself does not require self-contained tokens. Introspection ([RFC 7662](https://www.rfc-editor.org/rfc/rfc7662.html)) provides a standard way for resource servers to query token metadata when tokens are opaque.

Opaque tokens are typically random strings stored (or indexed) at the authorization server; revocation is immediate by removing/flagging the record. Validation requires a call to the introspection endpoint (or internal lookup). This maximizes revocability and minimizes token size/PII exposure in transit/storage on clients, at the cost of per-request latency and dependency on the AS (or a cached lookup).

Self-contained JWT access tokens carry claims (iss, aud, sub, exp, jti, etc.) and are validated locally by resource servers using JWKS. This enables stateless horizontal scaling of resource servers and low-latency validation, but makes immediate revocation harder: a JWT remains valid until exp unless additional mechanisms (denylist by jti, or very short TTL) are used. RFC 9700 ([Section 4.10.1](https://www.rfc-editor.org/rfc/rfc9700.html#name-sender-constrained-access-t)) recommends sender-constraining access tokens (DPoP/mTLS) in either case to mitigate stolen-token misuse.

The trade-offs (revocability, latency, resource-server coupling) are well established: opaque favors central revocability/control; JWT favors statelessness/latency. Many systems use opaque refresh tokens with JWT access tokens as a pragmatic balance (e.g., Ory’s documented pattern). 

> Conflicts noted: No single correct choice; implementations differ by requirements (latency vs. immediate revocation). 
> Gaps: Operational guidance on hybrid approaches varies; choice must be driven by deployment constraints.


### 3. Introspection, caching TTLs, and the "stale allow" window

RFC 7662 ([Section 4, Security Considerations](https://www.rfc-editor.org/rfc/rfc7662.html#section-4)) explicitly addresses caching of introspection responses. It states: "The response MAY be cached by the protected resource to improve performance and reduce load on the introspection endpoint, but at the cost of liveness of the information used by the protected resource to make authorization decisions." It further requires that if the response contains the "exp" parameter, the response MUST NOT be cached beyond the time indicated therein. Highly sensitive environments may disable caching entirely.

RFC 7662 also warns that caching creates a window during which a revoked token could be used at the protected resource — the "stale allow" window. The acceptable cache validity duration depends on sensitivity of the protected resource, likelihood of revocation, and performance needs. There is no universal numeric TTL mandated; implementations must choose based on risk.

Practical guidance (2024–2026) commonly uses short cache TTLs (seconds to tens of seconds) when caching introspection results to balance latency and revocation freshness. For example, some implementations cache introspection responses for a few seconds keyed by token hash, or use token versioning to allow faster invalidation while caching. The key constraint from RFC 7662 is: do not cache beyond exp if present.

> Adjacent insight (labeled): The "stale allow" window is an inherent trade-off of caching introspection results — shorter TTL reduces this window but increases AS load/latency. 
> Conflicts noted: No fixed numeric TTL prescribed by RFC 7662; operational recommendations vary.
> Gaps: Specific TTL values depend on deployment context; no single standard value.


### 4. Revocation propagation when access tokens are JWT

JWT access tokens are self-contained and typically validated locally; once issued and signed, they remain valid until their exp time unless the authorization server can communicate revocation to all relying parties. This creates revocation propagation challenges.

Common approaches to handle revocation for JWT access tokens (2024–2026 best practices):

1. **Short TTL**: Keep access token lifetimes very short (minutes) so that tokens expire quickly even if revoked. This limits the window of misuse without requiring real-time checks. RFC 9700 encourages short-lived tokens and rotation.

2. **Denylist (revocation list) by jti**: Resource servers check presented JWTs against a denylist of revoked jti values. Entries are stored with TTL equal to token's remaining lifetime to bound list size. This enables immediate revocation but adds a lookup per request and shared state/caching considerations.

3. **Token versioning**: Include a token/version claim tied to user/session (e.g., token_version) and check against current version on resource server (often cached). Incrementing version revokes all tokens for that principal — coarse-grained but efficient and good for events like password change/logout.

4. **Introspection-at-edge**: Treat JWTs as opaque-at-validation time by calling introspection (or a fast introspection cache) on each request. This gives real-time revocation status but sacrifices pure statelessness and adds latency; caching helps as per RFC 7662 constraints.

RFC 9700 ([Section 4.9](https://www.rfc-editor.org/rfc/rfc9700.html#name-access-token-leakage-at-the) discusses token leakage and mitigation strategies; [Section 4.14](https://www.rfc-editor.org/rfc/rfc9700.html#name-refresh-token-protection) emphasizes refresh token rotation). For sender-constrained tokens, proof-of-possession (DPoP/mTLS) reduces impact of stolen tokens regardless of JWT/opaque choice.

> Adjacent insight (labeled): Revocation propagation for JWTs is inherently eventual without extra state — the "stale allow" window equals remaining lifetime unless denylist/introspection is used. Short TTL is the most common mitigation.
> Conflicts noted: Different deployments prioritize statelessness (short TTL only) vs. immediate revocability (denylist/introspection). No universal consensus on mechanism.
> Gaps: Operational complexity of denylist in distributed systems; versioning is coarse-grained.


### 5. kid/rotation ties

Key rotation is fundamental for JWT signing keys. The "kid" (key ID) claim in JWT headers ([RFC 7515](https://www.rfc-editor.org/rfc/rfc7515)) allows identifying which key signed the token, enabling seamless rotation without breaking validation of existing tokens. Authorization servers publish keys via JWKS endpoint; resource servers must be able to retrieve and cache JWKS, handling key rotation (adding new keys, retiring old ones).

Best practices: use distinct kid values, support multiple active/retiring keys during rotation windows, and ensure resource servers cache JWKS with appropriate TTLs and can refresh on unknown kid. Also consider automated key rotation and key compromise handling. While RFC 9700 focuses on security of flows, key management (rotation, kid) is essential for JWT-based access tokens.

> Conflicts noted: None identified; consensus on kid + JWKS rotation.
> Gaps: Specific rotation cadence not mandated by standards.


### 6. DPoP-bound access tokens and revocation

RFC 9700 ([Section 2.2.1](https://www.rfc-editor.org/rfc/rfc9700.html#name-access-tokens)) states: "Authorization and resource servers SHOULD use mechanisms for sender-constraining access tokens, such as mutual TLS for OAuth 2.0 [RFC8705] or OAuth 2.0 Demonstrating Proof of Possession (DPoP) [RFC9449] (see Section 4.10.1), to prevent misuse of stolen and leaked access tokens."

DPoP ([RFC 9449](https://www.rfc-editor.org/rfc/rfc9449), accessed 2026-10-17, confidence: High, tier: Primary) binds tokens to a client’s public key; the client must prove possession of the corresponding private key on each request by presenting a signed DPoP proof. The access token includes a cnf (confirmation) claim with the key thumbprint (jkt). This prevents replay/use of a stolen token by another party without the private key.

Revocation implications: sender-constraining does not eliminate the need for token revocation, but it reduces the attack surface and impact window. Even with DPoP, tokens may need to be revoked (compromised key, session termination, policy changes). For JWT access tokens, revocation still requires the mechanisms described above (short TTL, denylist by jti, token versioning, or introspection). DPoP proofs are bound to the request and typically short-lived; proof replay is mitigated by including a unique nonce/jti in the proof and checking freshness/uniqueness as per RFC 9449.

> Conflicts noted: None identified; DPoP is complementary to revocation controls.
> Gaps: Operational details of proof nonce handling and key rotation interplay.


### 7. How do Keycloak, Zitadel, ORY Hydra/Fosite implement access token typing and revocation?

- **Fosite** ([ory/fosite@a5f0b09bf31c17297b25637bb3fec2ff7a55b159](https://github.com/ory/fosite/tree/a5f0b09bf31c17297b25637bb3fec2ff7a55b159), upstream=fosite@a5f0b09b, accessed via local clone, confidence: Medium, tier: Established): Fosite is a composable OAuth2 framework. It supports both opaque (HMAC-signed token strategies) and JWT access tokens as pluggable strategies via `AccessTokenStrategy` interface. Introspection is handled by token validators (`CoreValidator` for opaque-backed storage lookups, `StatelessJWTValidator` for JWT validation). Revocation is implemented via `TokenRevocationHandler`/`TokenRevocationStorage` (RFC 7009 semantics) — revoking a token affects stored sessions; for JWT stateless validation, revocation requires additional mechanisms (e.g., denylist/versioning) as Fosite’s stateless JWT path validates without storage lookup. 
- **Zitadel** ([zitadel/zitadel@8a54a2a0c611b244a282bab70060e6e9bc7cfce3](https://github.com/zitadel/zitadel/tree/8a54a2a0c611b244a282bab70060e6e9bc7cfce3), upstream=zitadel@8a54a2a0, accessed via local clone, confidence: Medium, tier: Established): Zitadel supports configurable access token types (opaque vs JWT) per instance/user/service account (per proto/API, tokens can be opaque Bearer or JWT). It provides token introspection endpoint (OIDC) and implements revocation. Revocation affects stored tokens/refresh tokens; for JWT access tokens, revocation behavior depends on configuration — stateless JWTs have limited immediate revocability without additional controls (common pattern: short TTLs; Zitadel’s architecture includes eventing/views for token state). 
- **Keycloak** ([keycloak/keycloak@3c612ce66a38840ca6707bf31f101fae58946f42](https://github.com/keycloak/keycloak/tree/3c612ce66a38840ca6707bf31f101fae58946f42), upstream=keycloak@3c612ce6, accessed via local clone/docs, confidence: Medium, tier: Established): Keycloak issues tokens in configurable formats; access tokens are typically JWTs (self-contained) by default in modern versions, with introspection endpoint ([RFC 7662](https://www.rfc-editor.org/rfc/rfc7662.html)) supported. Keycloak supports revocation (token revocation endpoint, RFC 7009) and session management. For JWT access tokens, Keycloak can revoke by session invalidation; immediate global revocation of already-issued JWTs requires denylist or very short lifetimes. Keycloak also supports DPoP in recent versions (preview/feature support depending on release; Red Hat build docs describe DPoP support).

> Conflicts noted: Implementations differ in defaults (Keycloak defaults to JWT access tokens; Zitadel configurable; Fosite pluggable). Revocation semantics vary for stateless JWTs across implementations.
> Gaps: Exact revocation propagation details (e.g., denylist implementation specifics) require deeper code inspection beyond high-level API; DPoP support maturity varies by version.


### Implications for a tenant-configurable token policy (opaque default, JWT opt-in)

A tenant-configurable token policy with **opaque access tokens as default** and **JWT access tokens as opt-in** aligns well with security-first posture for multi-tenant IAM while preserving flexibility.

- **Default opaque**: Maximizes immediate revocability and central control (critical for tenant isolation, session termination, compliance). Easier to enforce tenant-scoped policies and audit revocations. Requires introspection or internal session lookup; acceptable with short cache TTLs per RFC 7662 (do not cache beyond exp).
- **JWT opt-in**: Enable for tenants with stateless/resource-server scaling needs (low-latency, many resource servers). Require short access token TTLs, sender-constraining (DPoP/mTLS) per RFC 9700, and explicit revocation strategy (denylist by jti with TTL bound to exp, or token versioning). Must support key rotation with kid + JWKS.
- **Policy surface**: Make lifetimes tenant-configurable (with safe bounds), token type (opaque|jwt), require DPoP flag, introspection cache TTL bounds, and revocation strategy configurable per tenant profile. Enforce fail-closed behavior.
- **Standards alignment**: Follow RFC 9700 guidance (short-lived tokens, PKCE, sender-constraining), RFC 7662 for introspection/caching, RFC 9449 for DPoP, RFC 7515/7517 for JWT/JWKS. 
- **Operational notes**: Track jti for audit; for JWT opt-in tenants, plan for denylist storage/TTL management. Ensure introspection responses respect "stale allow" window constraints.

> Synthesis: Opaque default provides strongest revocability with minimal complexity; JWT opt-in is viable with disciplined TTLs, sender-constraining, and revocation controls. Tenant configurability enables per-tenant risk trade-offs.

