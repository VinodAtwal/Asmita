package main

import (
	"context"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestFormDefinitionSpecValidates(t *testing.T) {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile("../../docs/openapi/form-definition.yaml")
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("spec invalid: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Errorf("OpenAPI = %q, want 3.1.0", doc.OpenAPI)
	}
	if doc.Paths.Len() != 4 {
		t.Errorf("paths = %d, want 4", doc.Paths.Len())
	}
}
