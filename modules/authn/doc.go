// Package authn is the OIDC OP bounded context (D016 M2.1): it serves the
// OpenID Provider endpoints for every tenant under its own issuer, owns the
// authn schema, and exposes OPRoutes as its whole wire surface to cmd/asmita.
//
// Internal layering is enforced by an import firewall: the OIDC engine may be
// imported only by internal/{provider,opstorage,keystore} and the JOSE library
// only by those three plus internal/{jose,token} (D016 §7.13).
package authn
