// Package ui is Asmita's server-rendered UI foundation: the design-token
// stylesheet (020a), the base-component partials (020b), the five layout
// shells (020c), per-tenant branding resolution (020a §8) and the HTML
// security headers (020c §5, D13/Q3-B). It has zero runtime dependencies —
// stdlib only (020 §0c "small-libs"; the only import is the lib→lib
// libs/tenantconfig registry seam).
//
// Composition model (032b D1/D2/D3): a package-level html/template base holds
// every define; Render clones it per request and injects the page's parse tree
// as the "content" template, so the shared base is never executed concurrently.
// A startup guard fails loudly on any duplicate {{define}} across files.
//
// Security posture: every page is rendered under a per-response CSP nonce
// (SecurityHeaders); no inline script or style attribute is ever emitted; the
// only hx-* emission in S1b is the gallery fixture, stamped element-side with
// the page nonce (D12).
//
// Static assets are embedded and content-hashed (MountPath /assets); branding
// overrides are emitted as a nonce'd <style> with an sRGB-hex fallback line
// before each oklch() value (020a F9/D19).
package ui
