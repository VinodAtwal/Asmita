# 024e — Sessions & security console wireframes (UX.4, pages C1, C9–C12)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframes drawn (C1 is in `024a`; C9–C12 here);
> self-grill round 1 recorded in the parent (`024` §8.1); independent `design-critic` round
> recorded 2026-10-19 in the parent (`024` §8.2, APPROVED WITH CHANGES, findings applied); user
> approval pending. **Not yet approved.**
> **Parent**: [`024-console-wireframes.md`](024-console-wireframes.md) — read §0–§7 first (shared
> contract, patterns P1–P4, state triad, confirmation ladder, render-time RBAC, §6.4 secrets).
> **Pages**: C9, C10, C11, C12 (C1 → `024a`) · **Feeds**: `M5.1` (UI), `M2.2` (C9 sessions),
> `M2.8`/`G1` (C10 keys + token policy), `M2.6` (C11), `M2.1` (C12), `016` §13 #17 (resolved by `035` §3.1), `UX.6`.
> **Research**: `R` (security group is its own console area — keys/tokens/federation/clients).

Drawn **inside the console shell** (`020c` §3.4) — the nav's **Security** item expands to its three
children exactly as `019` §5.3/`020c` §3.4 list them (keys · idp · clients); names are quoted, not
re-invented. `020b` components by name only; fictional example data on `.example` (parent
constraints 4/9).

> **Scope note (parent §8.1 S1 / Q1):** C9–C12 come from `019` §6's assignment of all of Family C
> to `UX.4`; the `MILESTONES` UX.4 row does not enumerate them. They are drawn here so `UX.6`/`M5.1`
> have no documented hole; trimming them at review is the user's call (parent Q1).

---

## 0. Why we're building this

### Problem statement

The tenant-wide sessions view (C9) and the three security surfaces — signing keys + token policy
(C10), identity providers (C11) and OIDC clients (C12) — have no wireframes, yet they are where
**tokens get their trust anchors and where apps get their credentials**: the keystore's four-state
vocabulary (`active`/`next`/`retiring`/`retired`, shipped in `M2.1`) has an admin UI contract
unclear enough that `016` §13 still carries an open invariant question; the client secret is one of
exactly two reveal-once surfaces in the product; and federation metadata entry is pure P3 form work
with an irreversible delete at the end. Improvised designs here fail in the expensive direction:
a viewable client secret, a rotation action that pretends to be instant, or a session list that
leaks IP/PII beyond tenant policy.

### Value

Drawing them on the shared patterns fixes once: sessions as a filterable P1 table with **policy-aware
columns**; the keystore as a **state table with two distinct confirmed actions** (Generate next /
Promote next — parent Q8) that draws the shipped vocabulary without pre-empting the open `016` §13
decision; clients with the **reveal-once creation flow** (parent Q7) and redirect-URI validation
copy; IdPs as list + full-page editor. Each is a shape its feeding task (`M2.x`) must satisfy.

### Criticality & priority

*Product*, part of `UX.4`, **now** — C9–C12 are Family C pages in `019` §6's `UX.4` assignment and
feed `M5.1`'s proof gate (tenant security administration). Blast radius if absent/wrong: a client
secret shown twice is a credential leak; a rotation UI that misstates key state breaks trust in the
OP; a session list ignoring `M3.4`/policy classification is a PII defect. **Task id + Depends →
Done when:** `UX.4` · `UX.0`, `UX.1` → *wireframes approved; feeds 5.1 + 5.5*. Design-only;
parallel-safe with `UX.2`/`UX.3`/`UX.5`.

---

## C9 — Sessions (tenant-wide view / revoke)

`GET/POST /t/{tenant}/admin/sessions` · UI owner `M5.1` (data `M2.2`) · `019` §5.1 C9 · pattern **P1**

**Purpose.** Tenant-wide session table for admin response (compromise, offboarding): search by user,
filter by state, per-row **Revoke** behind a **light confirm**. Columns are **policy-aware**:
user, device, last active always; **IP address only if tenant policy shows it** (same classification
rule as `022` B8 — device + approximate location first, IP per policy), keeping C9 consistent with
the self-service view rather than inventing a second session schema. **No admin step-up in v1**
(parent §6.2/S9): confirmation + render-time RBAC + append-only audit instead.

**Slots.** `Title` "Sessions" · `Toolbar` search (user) + state filter (active/expired/revoked) +
result count · `Table`: User, Device, Last active, [IP], state `a-badge`, action `Revoke` ·
`a-pagination` · `LiveRegion` ("Session revoked. 41 sessions remain.") · fixed help slot.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  ▼ Sessions                                      |
| Users             |  ─────────────────────────────────────────────── |
| Groups            |  [ Search user              ] [ state ▾ ] 312    |
| Roles & perm.     |  ─────────────────────────────────────────────── |
| Attribute schema  |  | User      Device        Last active  Act     | |
| Sessions (here)   |  | Alice     Safari/macOS   now          Revoke  | |
| Security          |  | Alice     Chrome/Win     4 min ago    Revoke  | |
|  Signing keys     |  | Bob       Firefox/macOS   2 days ago   Revoke  | |
|  Id. providers    |  +-----------------------------------------------+ |
|  Clients          |  ‹ 1  2  3 … 8  ›                                   |
| Audit log         |  IP addresses shown per tenant policy.               |
| Provisioning      |                                                     |
| Compliance        |  (first run / none yet → a-empty-state              |
| Settings          |   "No active sessions")                             |
|                   |   Need help?  Console documentation               |
+-------------------+-------------------------------------------------+
   (Revoke → a-confirm-dialog "Revoke Alice's Safari/macOS session?"; no step-up in v1 — §6.2)
```

**States (V2).** loading = rows `a-skeleton`. empty = `a-empty-state` "No active sessions"
(parent §5.2). error = revoke failure restores the row + `a-alert` (amber — expected recovery
path); whole-table failure = alert + retry, never an empty 200 (attack 10). Revoked rows either
leave the result set (filter state) or show `revoked` badge with the announce — one behaviour, stated
by `M2.2`'s design, not improvised here.

---

## C10 — Security — signing keys / token policy

`GET/POST /t/{tenant}/admin/security/keys` · UI owner `M5.1` (data `M2.8`/`G1`) · `019` §5.1 C10 ·
pattern **P2 + confirmed actions**

**Purpose.** Status-before-controls (`019` §3.2): a **keystore state table** using the shipped
vocabulary — `active` / `next` / `retiring` / `retired` (`M2.1`) — with the **token policy** read
from `Effective` shown beside it (read-only here; edits belong to C14 policy groups). Two
**distinct** confirmed actions (parent Q8), with a **single placement**: both render **directly
below the keys table** — `Generate next` (create a staged key — light confirm) and `Promote next`
(make `next` active, old key moves to retiring — light confirm), with the promote consequence
sentence sitting beside them; neither is ever repeated as a danger-zone action (critic round #7).
**Annotated (closed 2026-12-01):** the `016` §13/#17 decision landed as invariant A
(`035` §3.1) — one active key per `(tenant, algorithm)` family — and its DDL (`000016`)
keeps the four-state model this wireframe draws, so no amendment was required (parent S6).

**Slots.** `Title` "Signing keys & token policy" · summary strip (JWKS endpoint, keys on file) ·
**Keys** `a-table`: Key ID (short), State (`a-badge` with text — never colour alone, C6), Created,
Active from — **no per-row action**; below the table, the two confirmed actions (`Generate next`
when absent; `Promote next` when exactly one `next` exists — disabled with reason otherwise, C5)
with the promote consequence sentence · **Token policy** `a-panel` key/value (access token format,
TTLs — effective value + source, read-only) · `Error` + `Notice` · `LiveRegion` (rotation progress —
never a bare spinner for a rotation, parent §5.1).

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  Security / Signing keys                         |
| Users             |  ▼ Signing keys & token policy                   |
| Groups            |  ─────────────────────────────────────────────── |
| Roles & perm.     |  JWKS: /t/northwind.example/keys · 2 keys on file|
| Attribute schema  |  ─────────────────────────────────────────────── |
| Sessions          |  +-- Keys -------------------------------------+ |
| Security          |  | Key       State      Created   From          | |
|  Signing keys(here)| | 7f3a…c1  ● active    2026-08   2026-08-14    | |
|  Id. providers    |  | 91be…04  ● retiring   2026-10   —  (waits)    | |
|  Clients          |  +--------------------------------------------+ |
| Audit log         |  ( Generate next )   ( Promote next )              |
| Provisioning      |  ! Promote signs the old key to retiring; apps    |
| Compliance        |    must fetch JWKS again (light confirm).        |
| Settings          |  ── Token policy (effective) ──────────────────── |
|                   |  | access_token_format  opaque     source: tenant | |
|                   |  | access_token_ttl     15m        source: profile | |
|                   |   Need help?  Console documentation              |
+-------------------+-------------------------------------------------+
   (single placement below the keys table — never a danger zone; both light confirms, no typed phrase)
```

**States (V2).** loading = table `a-skeleton`; promotion shows the button busy + live-region
"Rotating…" with latency honesty ("usually takes under a minute"). empty = no keys is a **fault**
(healthy tenants always have ≥1 active key) → `a-alert` danger + retry, never an empty table.
error = promotion failure keeps the previous states and says which action failed and that **no key
state changed** (parent §5.3 integrity copy). Policy rows render from `Effective`; an unresolved
policy is fail-closed to defaults, shown as `default` source — never blank.

---

## C11 — Security — identity providers (federation)

`GET/POST /t/{tenant}/admin/security/idp` · UI owner `M5.1` (data `M2.6`) · `019` §5.1 C11 ·
patterns **P1 (list) + P3 (editor) + P4 (delete)**

**Purpose.** List of configured identity providers (SAML/OIDC — `M2.6` is SAML-SP), plus a
**full-page editor** for a provider (v1; `a-drawer` stays reserved for C8 per parent P3). The
editor lives at the detail route `…/admin/security/idp/{id}` — recorded as amendment R2 (parent
§8.3). Delete
uses the **destructive ladder** (typed phrase: provider name) because it strands users who sign in
only through that IdP; disable is the reversible primary path.

**Slots (list).** `Title` "Identity providers" + `Add identity provider` CTA · `Table`: Name,
Protocol (`a-badge` SAML/OIDC), Status (enabled/disabled), Sign-in users count?, action `Edit` ·
`a-pagination` · `LiveRegion`.
**Slots (editor).** `Title` "Add/Edit identity provider" · `Forms`: name, protocol select, SAML
metadata URL (or upload) / OIDC discovery URL, entity ID, attribute mapping (read-only note pointing
at the schema), `Enable` checkbox · `Submit` + `( Cancel )` · `Error` summary + field (URL
validation: "Metadata URL must be an absolute https:// URL.").

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  Security / Identity providers                   |
| Users             |  ▼ Identity providers              [ + Add IdP ] |
| Groups            |  ─────────────────────────────────────────────── |
| Roles & perm.     |  | Name            Protocol  Status    Act       | |
| Attribute schema  |  | Corp SAML       SAML      ● enabled Edit      | |
| Sessions          |  | Northwind OIDC  OIDC      ● enabled Edit      |
| Security          |  | Legacy b2b      SAML      ○ disabl. Edit      |
|  Signing keys     |  +-----------------------------------------------+ |
|  Id. providers(here) empty → a-empty-state "No identity providers"  |
|  Clients          |    + [=== Add identity provider ===]              |
| Audit log         |  ── Danger zone (on edit view) ───────────────── |
| Provisioning      |  ! Users who sign in only here lose access.      |
| Compliance        |    ( Delete identity provider ) ← typed phrase   |
| Settings          |   Need help?  Console documentation              |
+-------------------+-------------------------------------------------+
   (editor: [Name] [Protocol ▾] [Metadata URL …] [x] Enable  [=== Save ===] ( Cancel ))
```

**States (V2).** loading = rows `a-skeleton`; editor fields load with a form skeleton. empty =
`a-empty-state` + Add CTA (parent §5.2). error = URL/metadata validation per field + summary;
metadata that fails to parse is red (genuine fault) with copy naming the failed fetch and that
**nothing was saved**; conflict on duplicate name is amber. Delete failure restores and alerts.

---

## C12 — Security — clients (OIDC apps / redirect URIs)

`GET/POST /t/{tenant}/admin/security/clients` · UI owner `M5.1` (data `M2.1`) · `019` §5.1 C12 ·
patterns **P1 (list) + P2 (detail) + P3 (create) + P4 (delete)**

**Purpose.** List → detail for OIDC clients; the detail route is `…/admin/security/clients/{id}`
— recorded as amendment R3 (parent §8.3). **Client secret is reveal-once**: creation returns to
the detail page with the secret in an `a-alert` warning band + `a-secret` (explicit reveal, copy-chip
that clears, never logged, never in the URL — parent §6.4/Q7); afterwards the secret is **not listed
anywhere**; rotation is a later action that invalidates the old secret and says so before the confirm.
Redirect URIs are a relation list with per-row remove (light confirm) and strict validation copy.
**Delete client** = destructive ladder (typed phrase: client name).

**Slots (list).** `Title` "Clients" + `Create client` CTA · `Table`: Application (name), Client ID
(`a-code` copy-chip), Type (public/confidential `a-badge`), Redirect URIs count, Status, `Edit`/`View`.
**Slots (detail).** summary strip (type, status, created) · **Redirect URIs** list + add form
(absolute-URI validation) · **Grant types / scopes** (checkbox fieldsets, read-only where the OP
pins them) · one-time secret band (only immediately after create/rotate) · **Danger zone**
`Delete client` (typed phrase).

**Wireframe (list + create result)**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  Security / Clients                              |
| Users             |  ▼ Clients                      [ + Create client]|
| Groups            |  ─────────────────────────────────────────────── |
| Roles & perm.     |  | App          Client ID        Type     Act    | |
| Attribute schema  |  | HR portal    hr-portal-8f2a   conf.    View   | |
| Sessions          |  | Field app    field-app-31c7   public   View   | |
| Security          |  +-----------------------------------------------+ |
|  Signing keys     |                                                     |
|  Id. providers    |  after Create (redirect → detail):                |
|  Clients (here)   |  ┌──────────────────────────────────────────────┐ |
| Audit log         |  │ ! Save this client secret now — shown once.  │ |
| Provisioning      |  │ ●••••••••••••••••••••• [ Reveal ]  [ Copy ]     │ |
| Compliance        |  └──────────────────────────────────────────────┘ |
| Settings          |   Need help?  Console documentation              |
+-------------------+-------------------------------------------------+
   detail → Redirect URIs [ https://hr.example/cb ] [ + Add ]  ( Remove each )
            Danger zone ( Delete client ) ← typed phrase "HR portal"
```

**States (V2).** loading = rows/sections `a-skeleton`. empty = `a-empty-state` "No OIDC clients
yet" + `Create client`. error = redirect-URI validation ("Redirect URI must be an absolute https://
URL." — parent §5.3), duplicate-name conflict amber, delete failure restores. The one-time secret
band **never** reappears after navigation (revisit shows no secret row at all — not a masked
placeholder that invites guessing).

---

## C9–C12 cross-checks

| Check | C9 | C10 | C11 | C12 |
| --- | :-: | :-: | :-: | :-: |
| V1 wireframe drawn (boxed, named slots, default state) | ✓ | ✓ | ✓ | ✓ |
| V2a loading state drawn/annotated | ✓ | ✓ | ✓ | ✓ |
| V2b empty state drawn where reachable | ✓ | ✓ (fault) | ✓ | ✓ |
| V2c error channel drawn | ✓ | ✓ | ✓ | ✓ |
| V3 only `020b` §3 components / `022` §9.2 `a-confirm-dialog` | ✓ | ✓ | ✓ | ✓ |
| V4 ladder: light confirm (revoke/generate/promote/remove-uri) vs typed phrase (delete client/IdP) | ✓ | ✓ | ✓ | ✓ |
| V5 PRG + `M1.5` idempotency + only submit disables | ✓ | ✓ | ✓ | ✓ |
| V6 secret surfaces use `a-secret` reveal-once (C12) | n/a | n/a | n/a | ✓ |
| V7 render-time RBAC stated | ✓ | ✓ | ✓ | ✓ |
| V8 no real tenant/PII; IP per policy; examples on `.example` | ✓ | ✓ | ✓ | ✓ |
| Open item flagged (`016` §13 one-active-key invariant) | — | ✓ | — | — |

---

## 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — all open questions answered 2026-10-20; deviations applied to md + HTML companions | chat, 2026-10-20 |

Grilling record lives in the parent: self-grill `024` §8.1, independent `design-critic` round
`024` §8.2 (2026-10-19, APPROVED WITH CHANGES — findings applied). Sub-design amendments are
recorded in `024` §8.3 (this doc: R2 IdP-editor route, R3 client-detail route).
