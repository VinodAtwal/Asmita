// Package credentials persists active credential hashes for users (D011 §3.4).
// Every method runs on the tenant_app pool inside tenancy.Begin (RLS is the
// only gate). Hashes are secrets: nothing here logs phc_hash or plaintext.
//
// Zero-lease contract: SetPassword zeroes the caller's plaintext slice in place
// after hashing. Callers MUST pass a fresh slice per call and MUST NOT read it
// afterwards; the store itself never retains or reads it again.
package credentials
