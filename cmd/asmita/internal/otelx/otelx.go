// Package otelx wires the OpenTelemetry tracer provider (trace export stub).
//
// The exporter is a dev/demo stub: "off" by default (empty/off/none => no-op
// provider, so unit tests and CI never touch the network). When
// OTEL_EXPORTER_OTLP_ENDPOINT is set it exports OTLP/HTTP to that endpoint
// (compose "otel" profile exposes one at :4318).
package otelx

import (
	"context"
	"net/url"
	"os"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// exportURL appends the default OTLP traces path when the configured endpoint
// carries none (OTEL_EXPORTER_OTLP_ENDPOINT is scheme://host:port per spec).
func exportURL(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1/traces"
	}
	return u.String(), nil
}

// Setup returns a tracer provider (nil when export is off) and sets it as the
// OTel global. The caller owns Shutdown() when tp is non-nil.
func Setup(service string) (*sdktrace.TracerProvider, error) {
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if endpoint == "" || strings.EqualFold(endpoint, "off") || strings.EqualFold(endpoint, "none") {
		return nil, nil
	}

	ep, err := exportURL(endpoint)
	if err != nil {
		return nil, err
	}

	exp, err := otlptracehttp.New(context.Background(),
		otlptracehttp.WithEndpointURL(ep),
	)
	if err != nil {
		return nil, err
	}

	res := resource.NewSchemaless(attribute.String("service.name", service))

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	return tp, nil
}
