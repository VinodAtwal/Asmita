module github.com/VinodAtwal/Asmita/modules/authn

go 1.26.3

require (
	github.com/VinodAtwal/Asmita/libs/cache v0.0.0-00010101000000-000000000000
	github.com/VinodAtwal/Asmita/libs/ids v0.0.0-00010101000000-000000000000
	github.com/VinodAtwal/Asmita/libs/spi v0.0.0-00010101000000-000000000000
	github.com/VinodAtwal/Asmita/libs/tenancy v0.0.0-00010101000000-000000000000
	github.com/VinodAtwal/Asmita/libs/tenantconfig v0.0.0-20261016063811-98049e9d51fe
	github.com/VinodAtwal/Asmita/modules/audit/contract v0.0.0-00010101000000-000000000000
	github.com/VinodAtwal/Asmita/modules/directory v0.0.0-00010101000000-000000000000
	github.com/VinodAtwal/Asmita/modules/gateway v0.0.0-00010101000000-000000000000
	github.com/descope/virtualwebauthn v1.0.5
	github.com/go-chi/chi/v5 v5.3.2
	github.com/go-jose/go-jose/v4 v4.1.4
	github.com/go-webauthn/webauthn v0.18.2
	github.com/google/uuid v1.6.0
	github.com/jackc/pgx/v5 v5.9.2
	github.com/medama-io/go-useragent v1.0.2
	github.com/zitadel/oidc/v3 v3.51.14
)

require (
	github.com/VinodAtwal/Asmita/libs/evbus v0.0.0-00010101000000-000000000000 // indirect
	github.com/beevik/etree v1.1.0 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.2 // indirect
	github.com/boombuler/barcode v1.0.1-0.20190219062509-6c824513bacc // indirect
	github.com/boyter/go-string v1.0.5 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/crewjam/saml v0.4.14 // indirect
	github.com/fxamacker/cbor/v2 v2.9.4 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/gorilla/securecookie v1.1.2 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	github.com/jonboulle/clockwork v0.2.2 // indirect
	github.com/mattermost/xml-roundtrip-validator v0.1.0 // indirect
	github.com/muhlemmer/gu v0.3.1 // indirect
	github.com/muhlemmer/httpforwarded v0.1.0 // indirect
	github.com/pquerna/otp v1.4.0 // indirect
	github.com/rs/cors v1.11.1 // indirect
	github.com/russellhaering/goxmldsig v1.3.0 // indirect
	github.com/x448/float16 v0.8.4 // indirect
	github.com/zitadel/schema v1.3.2 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/otel v1.47.0 // indirect
	go.opentelemetry.io/otel/log v1.47.0 // indirect
	go.opentelemetry.io/otel/metric v1.47.0 // indirect
	go.opentelemetry.io/otel/trace v1.47.0 // indirect
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/oauth2 v0.37.0 // indirect
	golang.org/x/sync v0.23.0 // indirect
	golang.org/x/text v0.42.0 // indirect
)

replace github.com/VinodAtwal/Asmita/libs/spi => ../../libs/spi

replace github.com/VinodAtwal/Asmita/libs/tenantconfig => ../../libs/tenantconfig

replace github.com/VinodAtwal/Asmita/libs/cache => ../../libs/cache

replace github.com/VinodAtwal/Asmita/libs/tenancy => ../../libs/tenancy

replace github.com/VinodAtwal/Asmita/libs/ids => ../../libs/ids

replace github.com/VinodAtwal/Asmita/modules/audit => ../../modules/audit

replace github.com/VinodAtwal/Asmita/modules/audit/contract => ../../modules/audit

replace github.com/VinodAtwal/Asmita/modules/directory => ../../modules/directory

replace github.com/VinodAtwal/Asmita/modules/gateway => ../../modules/gateway

replace github.com/VinodAtwal/Asmita/libs/evbus => ../../libs/evbus
