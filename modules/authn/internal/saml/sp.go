package saml

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strings"

	crewjam "github.com/crewjam/saml"
	"github.com/jackc/pgx/v5/pgxpool"
	dsig "github.com/russellhaering/goxmldsig"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

const (
	metadataPath = "/saml/metadata"
	acsPath      = "/saml/acs"

	// sha256XMLDSig is the SignatureMethod of the AuthnRequests Asmita signs.
	sha256XMLDSig = dsig.RSASHA256SignatureMethod
)

// URLs is the SP's public identity for one tenant. Every value is derived from
// the tenant's resolved issuer, never from the incoming request (D031 D14).
type URLs struct {
	EntityID string // {issuer}/saml/metadata
	ACS      string // {issuer}/saml/acs
	Metadata string // {issuer}/saml/metadata
}

// URLsFor derives the SP's entity ID, ACS and metadata URLs from the tenant
// issuer. (The design sketches this as `URLs`; that name is taken by the type.)
func URLsFor(r *issuer.Resolver, slug string) URLs {
	base := strings.TrimSuffix(r.Issuer(slug), "/")
	return URLs{
		EntityID: base + metadataPath,
		ACS:      base + acsPath,
		Metadata: base + metadataPath,
	}
}

// Builder constructs a per-tenant crewjam ServiceProvider from its IdP
// configuration and the tenant's own signing key.
type Builder struct {
	resolver *issuer.Resolver
	pool     *pgxpool.Pool
	master   keystore.MasterKey
	// Material overrides the keystore read. It exists so the SP can be built
	// without a database (unit tests); production always uses the keystore.
	Material func(ctx context.Context, t tenancy.Tenant) (keystore.SigningMaterial, error)
}

// NewBuilder wires the SP builder. Signing material is read per build from
// authn.signing_keys on the tenant pool (RLS-scoped).
func NewBuilder(resolver *issuer.Resolver, pool *pgxpool.Pool, master keystore.MasterKey) *Builder {
	return &Builder{resolver: resolver, pool: pool, master: master}
}

func (b *Builder) material(ctx context.Context, t tenancy.Tenant) (keystore.SigningMaterial, error) {
	if b.Material != nil {
		return b.Material(ctx, t)
	}
	return keystore.ActiveSigningMaterial(ctx, b.pool, t, b.master)
}

// MetadataSP returns the ServiceProvider used to publish the SP's entity
// descriptor. It needs only the tenant's own key and certificate — the IdP
// registration is deliberately NOT required: the metadata document is what an
// operator hands to the IdP administrator, so making it depend on a
// registration that has not happened yet would invert the order (D031 §5.4).
func (b *Builder) MetadataSP(ctx context.Context, t tenancy.Tenant) (*crewjam.ServiceProvider, error) {
	if t.ID == "" {
		var ok bool
		if t, ok = issuer.TenantFromContext(ctx); !ok {
			return nil, errors.New("saml: build requires a tenant")
		}
	}
	slug := issuer.SlugFromContext(ctx)
	if slug == "" {
		return nil, errors.New("saml: build requires a tenant slug")
	}
	urls := URLsFor(b.resolver, slug)
	material, err := b.material(ctx, t)
	if err != nil {
		return nil, err
	}
	acs, err := url.Parse(urls.ACS)
	if err != nil {
		return nil, fmt.Errorf("saml: acs url: %w", err)
	}
	mdu, err := url.Parse(urls.Metadata)
	if err != nil {
		return nil, fmt.Errorf("saml: metadata url: %w", err)
	}
	return &crewjam.ServiceProvider{
		Key:             material.Key,
		Certificate:     material.Cert,
		EntityID:        urls.EntityID,
		AcsURL:          *acs,
		MetadataURL:     *mdu,
		SignatureMethod: sha256XMLDSig,
	}, nil
}

// Build returns a configured ServiceProvider for the given tenant
// configuration. It returns ErrNoIDP when the tenant has no enabled SAML IdP
// configured, and keystore.ErrNoSAMLKey when the tenant's active key cannot
// sign XML-DSig (deny-closed, D13).
//
// allowIDPInitiated is per request, not per tenant: the IdP-initiated path
// needs it, and the SP-initiated path must NOT have it, because the library
// skips its `InResponseTo` checks whenever the flag is set (D4/D6). Our own
// ValidateRequestID hook is stricter than either library branch.
func (b *Builder) Build(ctx context.Context, t tenancy.Tenant, cfg *IDPConfig, allowIDPInitiated bool) (*crewjam.ServiceProvider, error) {
	if cfg == nil || !cfg.Enabled {
		return nil, ErrNoIDP
	}
	if t.ID == "" {
		var ok bool
		if t, ok = issuer.TenantFromContext(ctx); !ok {
			return nil, errors.New("saml: build requires a tenant")
		}
	}
	slug := issuer.SlugFromContext(ctx)
	if slug == "" {
		return nil, errors.New("saml: build requires a tenant slug")
	}
	urls := URLsFor(b.resolver, slug)

	material, err := b.material(ctx, t)
	if err != nil {
		return nil, err
	}
	metadata, err := idpMetadata(cfg)
	if err != nil {
		return nil, err
	}
	acs, err := url.Parse(urls.ACS)
	if err != nil {
		return nil, fmt.Errorf("saml: acs url: %w", err)
	}
	mdu, err := url.Parse(urls.Metadata)
	if err != nil {
		return nil, fmt.Errorf("saml: metadata url: %w", err)
	}

	sp := &crewjam.ServiceProvider{
		Key:               material.Key,
		Certificate:       material.Cert,
		EntityID:          urls.EntityID,
		AcsURL:            *acs,
		MetadataURL:       *mdu,
		IDPMetadata:       metadata,
		AuthnNameIDFormat: nameIDFormat(cfg.NameIDFormat),
		SignatureMethod:   sha256XMLDSig,
		AllowIDPInitiated: allowIDPInitiated,
		// The library cannot make these checks; Asmita does (D6).
		ValidateRequestID:           requestIDValidator(allowIDPInitiated),
		ValidateAudienceRestriction: audienceValidator(urls.EntityID),
	}
	if sp.IDPMetadata.EntityID != cfg.EntityID {
		return nil, fmt.Errorf("%w: metadata entity id does not match configuration", ErrInvalidConfig)
	}
	return sp, nil
}

// idpMetadata returns the IdP's metadata, preferring the stored document (the
// metadata-exchange fixture) and synthesizing one from the configured
// certificate + SSO URL when only those are present. The SP never fetches
// remote metadata at request time (D14).
func idpMetadata(cfg *IDPConfig) (*crewjam.EntityDescriptor, error) {
	if len(cfg.MetadataXML) > 0 {
		var ed crewjam.EntityDescriptor
		if err := xml.Unmarshal(cfg.MetadataXML, &ed); err != nil {
			return nil, fmt.Errorf("%w: idp metadata: %v", ErrInvalidConfig, err)
		}
		return &ed, nil
	}
	der, err := certificateDER(cfg.CertificatePEM)
	if err != nil {
		return nil, err
	}
	redirect := crewjam.HTTPRedirectBinding
	post := crewjam.HTTPPostBinding
	return &crewjam.EntityDescriptor{
		EntityID: cfg.EntityID,
		IDPSSODescriptors: []crewjam.IDPSSODescriptor{{
			SSODescriptor: crewjam.SSODescriptor{
				RoleDescriptor: crewjam.RoleDescriptor{
					ProtocolSupportEnumeration: "urn:oasis:names:tc:SAML:2.0:protocol",
					KeyDescriptors: []crewjam.KeyDescriptor{{
						Use: "signing",
						KeyInfo: crewjam.KeyInfo{X509Data: crewjam.X509Data{
							X509Certificates: []crewjam.X509Certificate{{
								Data: base64.StdEncoding.EncodeToString(der),
							}},
						}},
					}},
				},
				SingleLogoutServices: []crewjam.Endpoint{},
			},
			SingleSignOnServices: []crewjam.Endpoint{
				{Binding: redirect, Location: cfg.SSOURL},
				{Binding: post, Location: cfg.SSOURL},
			},
		}},
	}, nil
}

func certificateDER(pemData string) ([]byte, error) {
	if pemData == "" {
		return nil, fmt.Errorf("%w: no idp certificate", ErrInvalidConfig)
	}
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, fmt.Errorf("%w: idp certificate is not pem", ErrInvalidConfig)
	}
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return nil, fmt.Errorf("%w: idp certificate: %v", ErrInvalidConfig, err)
	}
	return block.Bytes, nil
}

func nameIDFormat(v string) crewjam.NameIDFormat {
	switch v {
	case "persistent":
		return crewjam.PersistentNameIDFormat
	case "transient":
		return crewjam.TransientNameIDFormat
	case "emailAddress":
		return crewjam.EmailAddressNameIDFormat
	default:
		return crewjam.UnspecifiedNameIDFormat
	}
}

// requestIDValidator replaces the library's correlation check (D4/D6):
//
//   - SP-initiated (possibleRequestIDs non-empty): the response must answer one
//     of them — an unsolicited assertion is never accepted on this path.
//   - IdP-initiated (possibleRequestIDs empty): only reachable when the tenant
//     opted in, and it must be genuinely unsolicited, so a response that
//     answers some request can never be replayed through this path.
func requestIDValidator(allowIDPInitiated bool) func(crewjam.Response, []string) error {
	return func(response crewjam.Response, possibleRequestIDs []string) error {
		if len(possibleRequestIDs) == 0 {
			if !allowIDPInitiated {
				return fail(ReasonIDPInitiatedDisabled, "unsolicited response")
			}
			if response.InResponseTo != "" {
				return fail(ReasonRelayState, "idp-initiated response answers a request")
			}
			return nil
		}
		for _, id := range possibleRequestIDs {
			if id != "" && response.InResponseTo == id {
				return nil
			}
		}
		return fail(ReasonAssertion, "response does not answer the pending saml request")
	}
}

// audienceValidator requires every AudienceRestriction to name our entity ID
// (the library's default only requires that one of them matches).
func audienceValidator(entityID string) func(*crewjam.Assertion) error {
	return func(assertion *crewjam.Assertion) error {
		if assertion.Conditions == nil {
			return fail(ReasonConditions, "missing conditions")
		}
		restrictions := assertion.Conditions.AudienceRestrictions
		if len(restrictions) == 0 {
			return fail(ReasonAudience, "missing audience restriction")
		}
		for _, r := range restrictions {
			if r.Audience.Value != entityID {
				return fail(ReasonAudience, "audience restriction does not name this sp")
			}
		}
		return nil
	}
}
