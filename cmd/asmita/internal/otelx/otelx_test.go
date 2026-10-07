package otelx

import (
	"testing"
)

func TestExportURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{in: "http://localhost:4318", want: "http://localhost:4318/v1/traces"},
		{in: "http://localhost:4318/", want: "http://localhost:4318/v1/traces"},
		{in: "http://collector:4318/custom", want: "http://collector:4318/custom"},
		{in: "", want: "/v1/traces"},
	}
	for _, c := range cases {
		got, err := exportURL(c.in)
		if err != nil {
			t.Fatalf("exportURL(%q) error: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("exportURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSetupNoopWithoutEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	tp, err := Setup("test")
	if err != nil {
		t.Fatal(err)
	}
	if tp != nil {
		t.Fatal("expected nil provider when endpoint unset")
	}
}

func TestSetupNoopWhenOff(t *testing.T) {
	for _, v := range []string{"off", "none", "OFF", "None"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", v)
			tp, err := Setup("test")
			if err != nil {
				t.Fatal(err)
			}
			if tp != nil {
				t.Fatal("expected nil provider for off/none")
			}
		})
	}
}

func TestSetupInvalidEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "://bad")
	tp, err := Setup("test")
	if err == nil {
		t.Fatal("expected error for invalid endpoint")
	}
	if tp != nil {
		t.Fatal("no provider on error")
	}
}
