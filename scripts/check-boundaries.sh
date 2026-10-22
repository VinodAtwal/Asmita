#!/bin/sh
# Module boundary test — docs/STRUCTURE.md §6.
# Rules:
#   cmd/asmita may import anything in the workspace (it is the composition root)
#   libs/*       may import only other libs
#   modules/<a>  may import other modules ONLY via modules/<b>/contract
#   plugins/*    may import libs and modules/<b>/contract only
set -eu
cd "$(git rev-parse --show-toplevel)"
PREFIX="github.com/VinodAtwal/Asmita/"
violations=0

note() {
	echo "BOUNDARY VIOLATION: $1" >&2
	violations=$((violations + 1))
}

for dir in $(go list -m -f '{{.Dir}}'); do
	mod=$(sed -n 's/^module //p' "$dir/go.mod")
	case "$mod" in
	"$PREFIX"cmd/*) kind=cmd ;;
	"$PREFIX"libs/*) kind=lib ;;
	"$PREFIX"plugins/*) kind=plugin ;;
	"$PREFIX"modules/*) kind=module ;;
	*) continue ;;
	esac

	# -test: test files can violate boundaries too; strip "[pkg.test]" suffixes
	pkgs=$(cd "$dir" && go list -deps -test -f '{{.ImportPath}}' ./... 2>/dev/null |
		sed 's/ \[.*//' | sort -u || true)
	for p in $pkgs; do
		case "$p" in "$PREFIX"*) ;; *) continue ;; esac
		case "$p" in
			"$mod" | "$mod"/* | "$mod.test" | "$mod"_test) continue ;;
		esac

		owner=""
		case "$p" in
		"$PREFIX"cmd/*) owner_kind=cmd ;;
		"$PREFIX"libs/*) owner_kind=lib ;;
		"$PREFIX"plugins/*) owner_kind=plugin ;;
		"$PREFIX"modules/*)
			rest=${p#"$PREFIX"}
			name=${rest#modules/}
			name=${name%%/*}
			owner="${PREFIX}modules/${name}"
			owner_kind=module
			;;
		*) continue ;;
		esac

		case "$kind" in
		cmd)
			continue
			;;
		lib)
			case "$owner_kind" in
			module | cmd | plugin) note "$mod imports $p (libs must not import modules/cmd/plugins)" ;;
			esac
			;;
		plugin)
			case "$owner_kind" in
			cmd | plugin) note "$mod imports $p (plugins must not import cmd/other plugins)" ;;
			module)
				case "$p" in
				"$owner"/contract) ;;
				*) note "$mod imports $p (plugins may import another module only via its contract package)" ;;
				esac
				;;
			esac
			;;
		module)
			case "$owner_kind" in
			cmd | plugin) note "$mod imports $p (modules must not import cmd/plugins)" ;;
			module)
				case "$p" in
				"$owner"/contract) ;;
				*) note "$mod imports $p (modules may import another module only via its contract package)" ;;
				esac
				;;
			esac
			;;
		esac
	done
done

# --- modules/authn import firewall (design 016 §7.13) ---
# The engine and JOSE libraries are confined to a few packages so swapping the
# OP stays a bounded rewrite. The main loop cannot see these (external import
# paths), so inspect the authn packages' own direct imports.
if [ -d modules/authn ]; then
	is_allowed() { # $1=pkg, then glob patterns (unquoted on purpose)
		pkg=$1
		shift
		for a in "$@"; do
			case "$pkg" in $a) return 0 ;; esac
		done
		return 1
	}
	edges=$(cd modules/authn &&
		go list -f '{{$p := .ImportPath}}{{range .Imports}}{{printf "%s %s\n" $p .}}{{end}}' ./... 2>/dev/null || true)
	old_ifs=$IFS
	IFS='
'
	for edge in $edges; do
		pkg=${edge%% *}
		imp=${edge##* }
		case "$imp" in
		github.com/zitadel/oidc/*)
			is_allowed "$pkg" '*/internal/provider' '*/internal/opstorage' '*/internal/keystore' ||
				note "$pkg imports the OIDC engine $imp (import firewall, design 016 §7.13)" ;;
		github.com/go-jose/*)
			is_allowed "$pkg" '*/internal/provider' '*/internal/opstorage' '*/internal/keystore' '*/internal/jose' '*/internal/token' ||
				note "$pkg imports JOSE $imp (import firewall, design 016 §7.13)" ;;
		github.com/go-webauthn/*)
			is_allowed "$pkg" '*/internal/webauthn' ||
				note "$pkg imports WebAuthn $imp (import firewall, design 026 D12)" ;;
		github.com/crewjam/saml|github.com/crewjam/saml/*|github.com/russellhaering/goxmldsig|github.com/russellhaering/goxmldsig/*|github.com/beevik/etree|github.com/beevik/etree/*)
			is_allowed "$pkg" '*/internal/saml' ||
				note "$pkg imports the SAML/XML-DSig library $imp (import firewall, design 031 §5.1)" ;;
		esac
	done
	IFS=$old_ifs
fi

if [ "$violations" -gt 0 ]; then
	echo "$violations boundary violation(s) — see docs/STRUCTURE.md §6" >&2
	exit 1
fi
echo "boundary OK ($(go list -m | wc -l | tr -d ' ') workspace modules)"
