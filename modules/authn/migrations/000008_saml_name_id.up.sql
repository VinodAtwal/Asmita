-- D031 M2.6 (D11, user decision 2026-10-22 Q-B): which directory attribute
-- the assertion's NameID maps to is PER TENANT — the IdP registration names
-- it. `email` is the default (the common shape); an organisation whose IdP
-- asserts an employee number or another identifier names that attribute key
-- instead, and the directory resolves it against its trusted identity only.
ALTER TABLE authn.saml_idps
  ADD COLUMN IF NOT EXISTS name_id_attribute text NOT NULL DEFAULT 'email'
  CHECK (name_id_attribute <> '');

-- No new RLS policy and no new grants: authn.saml_idps already carries FORCE
-- RLS with the tenant policy from 000005.
