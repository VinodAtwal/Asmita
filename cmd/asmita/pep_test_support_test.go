//go:build integration

package main

import (
	"context"
	"net/http"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// Shared PEP test doubles (036c §4): every non-pep env passes testPEP(...) to
// NewRouter so the 31 classified routes stay callable without seeding roles.
// They exist only in tests, never assert enforcement — enforcement is proven
// by pep_integration_test.go I1–I12 and the gateway/authn unit tests.

// testPEPSubject is the fixed principal the double resolves for every request.
const testPEPSubject = "00000000-0000-7000-8000-000000000001"

// fixedPrincipalResolver returns one subject regardless of the carrier.
type fixedPrincipalResolver struct{ subject string }

func (f fixedPrincipalResolver) ResolvePrincipal(*http.Request) (*contract.Principal, error) {
	return &contract.Principal{Subject: f.subject}, nil
}

// allowAllChecker permits everything (the catalog double).
type allowAllChecker struct{}

func (allowAllChecker) Check(context.Context, authzcontract.Principal, string,
	authzcontract.Resource) (authzcontract.Decision, error) {
	return authzcontract.Decision{Allow: true, PolicyVersion: 1}, nil
}

// testPEP builds the shared PEPConfig double: fixed principal + allow-all
// checker + the env's tenant (the gate seeds it onto every request ctx).
func testPEP(t tenancy.Tenant) *gateway.PEPConfig {
	return &gateway.PEPConfig{
		Resolver: fixedPrincipalResolver{subject: testPEPSubject},
		Checker:  allowAllChecker{},
		Tenant:   t,
		Log:      testLog(),
	}
}
