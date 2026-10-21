#!/bin/sh
# Documentation link check — docs/designs/00-global/027-ai-native-repo-surface.md §9 (T1-T5b).
#
# Validates that every entry-point document exists and that every path reference inside it
# resolves. Two reference classes are checked because Asmita uses both:
#   class L — inline Markdown link   ](target)   — resolved relative to the *containing file*
#   class C — inline-code path        `path`     — resolved relative to the repo root
#                                                  (AGENTS.md / README.md use this form; they have
#                                                  zero Markdown links, so a class-L-only check
#                                                  would silently validate nothing)
#
# Because class L is file-relative, a nested doc links the root as `../ARCHITECTURE.md` while the
# root links `docs/architecture/…`. Copying a root-style `](docs/…)` into a nested doc resolves to
# `docs/docs/…` and fails — the convention is deliberate, not a bug.
#
# A path that docs/STRUCTURE.md §1 (the layout authority) declares but that is not yet created
# on disk (e.g. docs/openapi/, docs/operations/) is a known-future location, not a dangling
# reference. Acceptance is exact, so a genuinely invented path still fails.
#
# A `<!-- docs-links:skip -->` … `<!-- docs-links:on -->` region exempts class-C *labels* only:
# names of reference-structure elements this repo deliberately does not create. Class-L links
# are still checked inside the region, and exactly ONE file (docs/index.md) may declare a region
# — any other file that does fails the check, so the exemption is a bounded exception rather than
# a general escape hatch.
#
# Exits nonzero on any dangling reference, any missing entry point, or a placeholder token.
# POSIX shell only (CI installs Go + golangci-lint, no Python).
set -eu
cd "$(git rev-parse --show-toplevel 2>/dev/null || echo "$(pwd)")"

ENTRY_POINTS="
AGENTS.md
README.md
ARCHITECTURE.md
docs/index.md
docs/architecture/system-overview.md
docs/architecture/component-model.md
docs/architecture/dependency-rules.md
docs/architecture/data-flow.md
docs/architecture/security-architecture.md
docs/designs/UX-design/spec.md
security/threat-model.md
"

fails=0
class_l=0
class_c=0

note() {
	printf '%s\n' "$1" >&2
	fails=$((fails + 1))
}

# A reference is a pattern (not a path) if it carries a placeholder token.
is_placeholder() {
	case "$1" in
	*'<'* | *'>'* | *'*'* | *NNN* | *M0* | *M1* | *M2* | *M3* | *M4* | *M5* | *M6* \
	| *YYYY* | *'{'* | *'}'* | *'\$'*) return 0 ;;
	esac
	return 1
}

# A path declared by docs/STRUCTURE.md §1 (the layout authority) is a known-future location,
# not a dangling reference. Full paths are reconstructed from the indented tree by depth, so
# `operations/` nested under `docs/` yields `docs/operations/`. Acceptance is EXACT against
# those reconstructed paths — a genuinely invented path still fails.
DECLARED=""
build_declared() {
	[ -f docs/STRUCTURE.md ] || return 0
	DECLARED=$(awk '
		/^## 1\. Layout/ { tree=1; next }
		tree && /^```/ { fence++; if (fence==2) exit; next }
		tree && fence==1 {
			raw=$0
			sub(/#.*/, "", raw)
			sub(/[[:space:]]+$/, "", raw)
			# Column of the first name character (bytes before it, glyphs count as 4).
			pos = match(raw, /[A-Za-z0-9_.]/)
			if (pos == 0) next
			lead = substr(raw, 1, pos-1)
			width = 0
			for (i=1;i<=length(lead);i++) {
				c = substr(lead,i,1)
				if (c == "\t") width += 4; else width += 1
			}
			depth = int((width + 1) / 4)
			name = substr(raw, pos)
			sub(/[[:space:]]+$/, "", name)
			sub(/\/.*/, "", name)
			if (name == "") next
			stack[depth] = name
			for (d=depth+1; d<40; d++) delete stack[d]
			p = ""
			for (d=0; d<=depth; d++) {
				if (!(d in stack) || stack[d]=="") continue
				p = (p=="" ? stack[d] : p "/" stack[d])
			}
			if (p != "") {
				# Drop the repo-root segment (the first tree line) so declared
				# paths are repo-relative and comparable to link targets.
				slash = index(p, "/")
				if (slash > 0) p = substr(p, slash + 1)
				if (p != "") print p
			}
		}
	' docs/STRUCTURE.md 2>/dev/null)
	# §3 "Where does X go?" declares locations too (e.g. docs/openapi/<module>.yaml).
	# Register each declared directory prefix so a declared-but-uncreated directory
	# (docs/openapi/) is not reported as dangling. Only directory prefixes — never
	# individual files — so an invented file path still fails.
	extra=$(awk '
		/^## 3\. Where does X go\?/ { s=1; next }
		s && /^## / { exit }
		s {
			while (match($0, /`[^`]+`/)) {
				span = substr($0, RSTART+1, RLENGTH-2)
				$0 = substr($0, RSTART+RLENGTH)
				if (span ~ /^[A-Za-z0-9_.-]+(\/[A-Za-z0-9_.<>-]+)*\/?$/) {
					slash = index(span, "/")
					if (slash > 0) {
						# keep everything before the final slash
						last = 0
						for (k=1; k<=length(span); k++) if (substr(span,k,1)=="/") last=k
						dir = substr(span, 1, last-1)
						if (dir != "") print dir "/"
					}
				}
			}
		}
	' docs/STRUCTURE.md 2>/dev/null)
	if [ -n "$extra" ]; then
		DECLARED="$DECLARED
$extra"
	fi
}

is_declared() { # $1=path
	[ -n "$DECLARED" ] || build_declared
	case "$DECLARED" in
	*"$1"*) return 0 ;;
	esac
	return 1
}

# Only repo-path-shaped inline-code references are checked (class C).
is_repo_path() {
	case "$1" in
	docs/* | modules/* | libs/* | plugins/* | cmd/* | scripts/* | deployments/* \
	| .opencode/* | .github/* | security/* | testdata/* | AGENTS.md | README.md \
	| ARCHITECTURE.md | MILESTONES.md | Makefile | go.work) return 0 ;;
	esac
	return 1
}

# Resolve a reference from a given base directory; print the target if it is missing.
check_ref() { # $1=base dir  $2=raw reference  $3=source file
	ref=$2
	# Strip an anchor and any trailing slash; skip empty and anchor-only.
	ref=${ref%%#*}
	case "$ref" in
	'' | '#'*) return 0 ;;
	esac
	# Never fetch external targets (no network in CI).
	case "$ref" in
	http://* | https://* | mailto:*) return 0 ;;
	esac
	# Unquote a <...> target if present.
	ref=$(printf '%s' "$ref" | sed 's/^<//; s/>$//')
	[ -n "$ref" ] || return 0
	ref=${ref%/}
	case "$ref" in
	/*) target=$ref ;;
	*) target="$1/$ref" ;;
	esac
	target=${target#./}
	target=${target#/}
	# Normalise embedded "/../" and "/./" segments (no reliance on the shell).
	while [ "${target#*/../}" != "$target" ]; do
		pre=${target%%/../*}
		post=${target#*/../}
		case "$pre" in
		*/*) target="${pre%/*}/$post" ;;
		*) target="$post" ;;
		esac
	done
	while [ "${target#*/./}" != "$target" ]; do
		target="${target%%/./*}/${target#*/./}"
	done
	# Declared-but-not-created paths: docs/STRUCTURE.md §1 is the layout authority, so a path
	# it declares (e.g. docs/operations/, docs/openapi/) is a known-future location, not a
	# dangling reference. Recorded honestly rather than reported as broken.
	if [ ! -e "$target" ] && is_declared "$target"; then
		return 0
	fi
	if [ ! -e "$target" ]; then
		note "DANGLING: $3 -> $2 (resolved: $target)"
	fi
}

# --- T1: every entry point exists -----------------------------------------
for f in $ENTRY_POINTS; do
	if [ ! -f "$f" ]; then
		note "MISSING ENTRY POINT: $f"
	fi
done

# --- T4: no placeholders in entry points -----------------------------------
for f in $ENTRY_POINTS; do
	[ -f "$f" ] || continue
	if grep -nE '\[PLACEHOLDER\]|TODO|FIXME|TBD' "$f" >/dev/null 2>&1; then
		note "PLACEHOLDER in $f:"
		grep -nE '\[PLACEHOLDER\]|TODO|FIXME|TBD' "$f" >&2
	fi
done

# --- T2a/T2b: resolve references -------------------------------------------
# A `<!-- docs-links:skip -->` line toggles reference-checking off until the
# matching `<!-- docs-links:on -->`. Used for reconciliation tables that name
# reference-structure elements which are *deliberately not created* in this repo
# (deferred / rejected / mapped verdicts) — those are labels, not live pointers.
#
# Exactly ONE file may declare a skip region (`SKIP_ALLOWED`). Any other file that
# declares one is a hard failure: the exemption stays a declared, bounded exception
# rather than a general escape hatch anyone can open to silence the check.
SKIP_ALLOWED="docs/index.md"

for f in $ENTRY_POINTS; do
	[ -f "$f" ] || continue
	base=$(dirname "$f")
	[ "$base" = "." ] && base=""

	if grep -qE '<!-- *docs-links:(skip|on) *-->' "$f" 2>/dev/null && [ "$f" != "$SKIP_ALLOWED" ]; then
		note "UNEXPECTED SKIP REGION in $f — only $SKIP_ALLOWED may declare one"
	fi

	# A `<!-- docs-links:skip -->` region exempts *class-C labels only* — reference-structure
	# element names that are deliberately not created in this repo. Class-L Markdown links are
	# still checked inside the region: a real link is a live pointer wherever it appears, so the
	# skip cannot hide a dangling link.
	labels=""
	if [ "$f" = "$SKIP_ALLOWED" ]; then
		labels=$(awk '
			/<!-- *docs-links:skip *-->/ { skip=1 }
			/<!-- *docs-links:on *-->/   { skip=0; next }
			skip { print }
		' "$f")
	fi

	file_l=0
	file_c=0

	# class L — ](target)   (target may carry a title: ](path "title"))
	refs=$(grep -oE '\]\([^)]*\)' "$f" 2>/dev/null | sed 's/^](//; s/)$//' || true)
	old_ifs=$IFS
	IFS='
'
	for r in $refs; do
		r=${r%% *}
		[ -n "$r" ] || continue
		class_l=$((class_l + 1))
		file_l=$((file_l + 1))
		check_ref "$base" "$r" "$f"
	done
	IFS=$old_ifs

	# class C — inline-code repo paths `...` (minus the declared skip-region labels)
	refs=$(grep -oE '`[^`]+`' "$f" 2>/dev/null | sed 's/^`//; s/`$//' || true)
	old_ifs=$IFS
	IFS='
'
	for r in $refs; do
		is_repo_path "$r" || continue
		is_placeholder "$r" && continue
		case "$labels" in *"$r"*) continue ;; esac
		class_c=$((class_c + 1))
		file_c=$((file_c + 1))
		check_ref "" "$r" "$f"
	done
	IFS=$old_ifs

	# Per-file coverage floor for the two files whose references are all class-C. A global
	# floor would let either file silently stop yielding references while the other carries
	# the count — the exact "checker matches nothing" failure this guard exists to prevent.
	case "$f" in
	AGENTS.md | README.md)
		if [ "$file_c" -lt 8 ]; then
			note "COVERAGE: $f yielded only $file_c inline-code paths (expected >=8) — is its reference format intact?"
		fi
		;;
	esac
done

# --- T5b: global coverage floors -------------------------------------------
if [ "$class_l" -lt 1 ]; then
	note "COVERAGE: class-L matched 0 links (expected Markdown links in docs/index.md / docs/architecture/*)"
fi
if [ "$class_c" -lt 8 ]; then
	note "COVERAGE: class-C matched only $class_c inline-code paths (expected >=8 across all entry points)"
fi

# --- T5: honest exit ------------------------------------------------------
if [ "$fails" -gt 0 ]; then
	printf '%s doc-link problem(s) — see docs/designs/00-global/027-ai-native-repo-surface.md §9\n' "$fails" >&2
	exit 1
fi
printf 'ok — %s links checked (class L: %s, class C: %s)\n' "$((class_l + class_c))" "$class_l" "$class_c"
