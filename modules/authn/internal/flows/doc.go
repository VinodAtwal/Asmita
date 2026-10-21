// Package flows implements the real authentication and account flows (M2.5).
//
// It renders the approved UX surfaces (A1-A16, B1-B10) per spec.md §5.1 using
// html/template + htmx + strict CSP per ADR 003. Server-side validation is the
// only authority for attribute collection (A7). Custom CSS is never applied to
// auth pages.
package flows
