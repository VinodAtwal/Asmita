package main

import (
	"fmt"
	"net/http"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// newRegistry builds the tenant-config registry with the closed 9-key
// ui.branding.* policy set (020a §8.1 / 032b §5.7). A failure here is a
// programming error — it fails closed at startup rather than booting a
// process whose tenant config would resolve nothing.
func newRegistry() (*tenantconfig.Registry, error) {
	reg := tenantconfig.NewRegistry()
	if err := ui.RegisterBranding(reg); err != nil {
		return nil, fmt.Errorf("register ui branding: %w", err)
	}
	return reg, nil
}

// uiRoutes returns the global static-asset routes (032b §5.7 / D4). They are
// unconditional: hashed assets are tenant-independent and need no tenant
// resolution, so a static-only run (no DATABASE_URL) still serves the chrome.
// HEAD is registered explicitly — chi answers 405 to HEAD on a GET-only route.
// Exempt (036c §3.4): there is no identity to authorize and nothing to
// protect — tenant-independent hashed assets.
func uiRoutes() []contract.Route {
	h := ui.StaticHandler()
	return []contract.Route{
		{Method: http.MethodGet, Path: ui.MountPath + "/*", Exempt: true, Handler: h},
		{Method: http.MethodHead, Path: ui.MountPath + "/*", Exempt: true, Handler: h},
	}
}
