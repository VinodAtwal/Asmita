package attributeschema

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	attributeNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

	// reservedNames are the fixed column-backed fields (decision A4/B1, F5 —
	// code-owned, never redeclarable) plus the document keyword. Adding username
	// here is NOT needed: it will live in the typed identifiers table at M1.4
	// (decision G3), never in the schema vocabulary.
	reservedNames = map[string]bool{
		"name": true, "email": true, "status": true, "attributes": true,
	}

	// ruleKeys are the only accepted rules keys (010 §3.2); applicability per
	// kind is enforced in compileRules.
	ruleKeys = map[string]bool{
		"max_length": true, "min_length": true, "pattern": true,
		"min": true, "max": true, "enum": true, "max_items": true, "unique_items": true,
	}

	dateLayout = "2006-01-02"
)

type document struct {
	Attributes []map[string]json.RawMessage `json:"attributes"`
}

type attrSpec struct {
	Name        string                     `json:"name"`
	Bag         string                     `json:"bag"`
	DisplayName string                     `json:"display_name"`
	Description string                     `json:"description"`
	Kind        string                     `json:"kind"`
	Required    bool                       `json:"required"`
	Sensitive   bool                       `json:"sensitive"`
	WritableBy  string                     `json:"writable_by"`
	ReadableBy  string                     `json:"readable_by"`
	Rules       map[string]json.RawMessage `json:"rules"`
	Default     json.RawMessage            `json:"default"`
}

// knownAttrKeys are the only accepted attribute-level keys (010 §3.2). Unknown
// keys are rejected (deny-closed), so a typo like "requred" never silently
// publishes a spec the tenant believes is stricter than it is.
var knownAttrKeys = map[string]bool{
	"name": true, "bag": true, "display_name": true, "description": true,
	"kind": true, "required": true, "sensitive": true, "writable_by": true,
	"readable_by": true, "rules": true, "default": true,
}

// Compile parses + validates a spec document (010 §3.2/§3.4). Returns the
// compiled schema and its compiled_hash (010 §3.3: sha256 of the canonical
// SEMANTIC rule set — refactor-stable; a semantic change yields a new hash, so
// an already-published version can be detected as drifted). Everything wrong
// fails here, before any publish (compile-or-fail). Error strings never contain
// attribute values.
func Compile(spec []byte, log *slog.Logger) (*Schema, string, error) {
	dec := json.NewDecoder(bytes.NewReader(spec))
	dec.UseNumber()
	var doc document
	if err := dec.Decode(&doc); err != nil {
		return nil, "", fmt.Errorf("attribute schema: invalid document: %w", err)
	}

	s := &Schema{}
	seen := make(map[string]bool, len(doc.Attributes))
	for i, rawAttr := range doc.Attributes {
		a, err := compileAttr(rawAttr)
		if err != nil {
			return nil, "", fmt.Errorf("attribute schema: attribute %d: %w", i, err)
		}
		if seen[a.Name] {
			return nil, "", fmt.Errorf("attribute schema: duplicate attribute name %q", a.Name)
		}
		seen[a.Name] = true
		s.Attributes = append(s.Attributes, a)
	}
	if len(s.Attributes) == 0 {
		return nil, "", errors.New("attribute schema: document declares no attributes")
	}

	h := hash(canonicalize(semanticRules(s)))
	if log != nil {
		log.Debug("attribute schema compiled", "attributes", len(s.Attributes), "compiled_hash", h)
	}
	return s, h, nil
}

func compileAttr(as map[string]json.RawMessage) (*Attr, error) {
	if as == nil {
		return nil, errors.New("attribute entry is null")
	}

	// Unknown attribute-level keys are rejected (deny-closed). The raw map keeps
	// the exact keys the tenant submitted; a struct decode would drop them.
	for k := range as {
		if !knownAttrKeys[k] {
			return nil, fmt.Errorf("unknown attribute keys: %s", strings.Join(sortedKeysOf(as), ", "))
		}
	}
	var spec attrSpec
	if err := json.Unmarshal(mustMarshal(as), &spec); err != nil {
		return nil, fmt.Errorf("invalid attribute entry: %w", err)
	}

	if !attributeNameRE.MatchString(spec.Name) {
		return nil, fmt.Errorf("name %q must match ^[a-z][a-z0-9_]{0,63}$", spec.Name)
	}
	if reservedNames[spec.Name] {
		return nil, fmt.Errorf("name %q is reserved (fixed column-backed field or keyword)", spec.Name)
	}

	bag := Bag(spec.Bag)
	if bag != BagUserMetadata && bag != BagAppMetadata {
		return nil, fmt.Errorf("bag %q must be user_metadata or app_metadata", bag)
	}

	kind, ok := parseKind(spec.Kind)
	if !ok {
		return nil, fmt.Errorf("kind %q unknown", spec.Kind)
	}

	writableBy := PrincipalAdmin // Keycloak: new attributes admin-context-only until opened
	if spec.WritableBy != "" {
		var ok bool
		if writableBy, ok = parsePrincipal(spec.WritableBy); !ok {
			return nil, fmt.Errorf("writable_by %q must be self, admin, or none", spec.WritableBy)
		}
	}
	readableBy := writableBy
	if spec.ReadableBy != "" { // default = writable_by (Keycloak: edit implies view)
		var ok bool
		if readableBy, ok = parsePrincipal(spec.ReadableBy); !ok {
			return nil, fmt.Errorf("readable_by %q must be self, admin, or none", spec.ReadableBy)
		}
	}

	// Trust split invariant (010 §3.2/F1): a self-writable attribute can never
	// land in the admin/application bag.
	if writableBy == PrincipalSelf && bag != BagUserMetadata {
		return nil, fmt.Errorf("writable_by:self is only allowed in user_metadata (trust split)")
	}

	rules, err := compileRules(spec, kind)
	if err != nil {
		return nil, err
	}

	// Enum kind is a closed string set: it must resolve via rules.enum.
	if kind == KindEnum && len(rules.Enum) == 0 {
		return nil, errors.New("kind:enum requires a non-empty rules.enum")
	}

	a := &Attr{
		Name:        spec.Name,
		Bag:         bag,
		Kind:        kind,
		Required:    spec.Required,
		Sensitive:   spec.Sensitive,
		WritableBy:  writableBy,
		ReadableBy:  readableBy,
		DisplayName: spec.DisplayName,
		Description: spec.Description,
		Rules:       rules,
	}

	// Default must be non-null and pass its own rules (rule 7) — enforced now so
	// a bad default can never be published.
	if spec.Default != nil && !isNullJSON(spec.Default) {
		if errs := a.validateValue("", spec.Default); len(errs) > 0 {
			return nil, fmt.Errorf("default invalid: %w", errs[0])
		}
		a.Default = spec.Default
	}

	return a, nil
}

// mustMarshal round-trips a struct to bytes for diffing; the struct only holds
// JSON-marshalable fields so this cannot fail in practice.
func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func sortedKeysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func isStringKind(k Kind) bool {
	switch k {
	case KindString, KindEmail, KindPhone, KindURI, KindEnum:
		return true
	}
	return false
}

func compileRules(as attrSpec, kind Kind) (Rules, error) {
	var r Rules
	r.MaxLength = DefaultMaxLength

	// Rules must itself be an object when present.
	if as.Rules == nil {
		return r, nil
	}
	var ruleObj map[string]json.RawMessage
	{
		b := mustMarshal(as.Rules)
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		if err := dec.Decode(&ruleObj); err != nil {
			return r, fmt.Errorf("rules must be an object: %w", err)
		}
	}
	for k := range ruleObj {
		if !ruleKeys[k] {
			return r, fmt.Errorf("unknown rule %q", k)
		}
	}

	if raw, ok := ruleObj["max_length"]; ok {
		if !isStringKind(kind) {
			return r, fmt.Errorf("rules max_length only applies to string-ish kinds")
		}
		var n int
		if err := json.Unmarshal(raw, &n); err != nil || n < 1 {
			return r, fmt.Errorf("rule max_length must be an integer >= 1")
		}
		if n > DefaultMaxLength {
			return r, fmt.Errorf("rule max_length %d exceeds the hard ceiling %d (010 Q13)", n, DefaultMaxLength)
		}
		r.MaxLength = n
	}
	if raw, ok := ruleObj["min_length"]; ok {
		if !isStringKind(kind) {
			return r, fmt.Errorf("rules min_length only applies to string-ish kinds")
		}
		var n int
		if err := json.Unmarshal(raw, &n); err != nil || n < 0 {
			return r, fmt.Errorf("rule min_length must be an integer >= 0")
		}
		if n > r.MaxLength {
			return r, fmt.Errorf("rule min_length %d exceeds max_length %d", n, r.MaxLength)
		}
		r.MinLength = n
	}
	if raw, ok := ruleObj["pattern"]; ok {
		if !isStringKind(kind) {
			return r, fmt.Errorf("rules pattern only applies to string-ish kinds")
		}
		var p string
		if err := json.Unmarshal(raw, &p); err != nil {
			return r, fmt.Errorf("rule pattern must be a string")
		}
		re, err := regexp.Compile(p)
		if err != nil {
			return r, fmt.Errorf("rule pattern does not compile: %v", err)
		}
		r.Pattern, r.PatternText = re, p
	}
	if raw, ok := ruleObj["enum"]; ok {
		if !isStringKind(kind) {
			return r, fmt.Errorf("rules enum only applies to string-ish kinds")
		}
		var vals []string
		if err := json.Unmarshal(raw, &vals); err != nil || len(vals) == 0 {
			return r, fmt.Errorf("rule enum must be a non-empty array of strings")
		}
		r.Enum = vals
	}
	if raw, ok := ruleObj["min"]; ok {
		switch kind {
		case KindNumber:
			var n json.Number
			if err := decodeRuleNumber(raw, &n); err != nil {
				return r, err
			}
			r.MinNumber = n
		case KindDate:
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				return r, fmt.Errorf("rule min (date) must be an ISO-8601 string")
			}
			t, err := time.Parse(dateLayout, s)
			if err != nil {
				return r, fmt.Errorf("rule min (date) must be ISO-8601 YYYY-MM-DD: %v", err)
			}
			r.MinDate = t
		default:
			return r, fmt.Errorf("rules min only applies to number|date kinds")
		}
	}
	if raw, ok := ruleObj["max"]; ok {
		switch kind {
		case KindNumber:
			var n json.Number
			if err := decodeRuleNumber(raw, &n); err != nil {
				return r, err
			}
			r.MaxNumber = n
		case KindDate:
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				return r, fmt.Errorf("rule max (date) must be an ISO-8601 string")
			}
			t, err := time.Parse(dateLayout, s)
			if err != nil {
				return r, fmt.Errorf("rule max (date) must be ISO-8601 YYYY-MM-DD: %v", err)
			}
			r.MaxDate = t
		default:
			return r, fmt.Errorf("rules max only applies to number|date kinds")
		}
	}
	if r.MinNumber != "" && r.MaxNumber != "" {
		a, _ := r.MinNumber.Float64()
		b, _ := r.MaxNumber.Float64()
		if a > b {
			return r, fmt.Errorf("rule min %s exceeds max %s", r.MinNumber, r.MaxNumber)
		}
	}
	if !r.MinDate.IsZero() && !r.MaxDate.IsZero() && r.MinDate.After(r.MaxDate) {
		return r, fmt.Errorf("rule min date %s exceeds max %s", r.MinDate.Format(dateLayout), r.MaxDate.Format(dateLayout))
	}
	if raw, ok := ruleObj["max_items"]; ok {
		if kind != KindArrayString {
			return r, fmt.Errorf("rules max_items only applies to kind:array")
		}
		var n int
		if err := json.Unmarshal(raw, &n); err != nil || n < 1 {
			return r, fmt.Errorf("rule max_items must be an integer >= 1")
		}
		r.MaxItems = n
	}
	if raw, ok := ruleObj["unique_items"]; ok {
		if kind != KindArrayString {
			return r, fmt.Errorf("rules unique_items only applies to kind:array")
		}
		var u bool
		if err := json.Unmarshal(raw, &u); err != nil {
			return r, fmt.Errorf("rule unique_items must be a boolean")
		}
		r.UniqueItems = u
	}

	return r, nil
}

func decodeRuleNumber(raw json.RawMessage, dst *json.Number) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("rule must be a number: %w", err)
	}
	n, ok := tok.(json.Number)
	if !ok {
		return fmt.Errorf("rule must be a number")
	}
	*dst = n
	return nil
}

// semanticRules builds the canonical S E M A N T I C rule set that compiled_hash
// covers (010 §3.3, F3): only what changes validation outcomes. Entries are
// sorted by name so declaration order — which does not affect validation
// outcomes — cannot cause a false drift signal. MaxLength is the RESOLVED value
// (default included) so a code drift of the default changes existing hashes.
func semanticRules(s *Schema) map[string]any {
	attrs := make([]any, 0, len(s.Attributes))
	sorted := append([]*Attr(nil), s.Attributes...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, a := range sorted {
		entry := map[string]any{
			"name":        a.Name,
			"bag":         a.Bag.String(),
			"kind":        a.Kind.String(),
			"required":    a.Required,
			"sensitive":   a.Sensitive,
			"writable_by": a.WritableBy.String(),
			"readable_by": a.ReadableBy.String(),
		}
		rules := map[string]any{"max_length": a.Rules.MaxLength}
		if a.Rules.MinLength > 0 {
			rules["min_length"] = a.Rules.MinLength
		}
		if a.Rules.PatternText != "" {
			rules["pattern"] = a.Rules.PatternText
		}
		if len(a.Rules.Enum) > 0 {
			rules["enum"] = a.Rules.Enum
		}
		switch a.Kind {
		case KindNumber:
			if a.Rules.MinNumber != "" {
				rules["min"] = string(a.Rules.MinNumber)
			}
			if a.Rules.MaxNumber != "" {
				rules["max"] = string(a.Rules.MaxNumber)
			}
		case KindDate:
			if !a.Rules.MinDate.IsZero() {
				rules["min"] = a.Rules.MinDate.Format(dateLayout)
			}
			if !a.Rules.MaxDate.IsZero() {
				rules["max"] = a.Rules.MaxDate.Format(dateLayout)
			}
		}
		if a.Kind == KindArrayString {
			if a.Rules.MaxItems > 0 {
				rules["max_items"] = a.Rules.MaxItems
			}
			if a.Rules.UniqueItems {
				rules["unique_items"] = true
			}
		}
		entry["rules"] = rules
		if a.Default != nil && !isNullJSON(a.Default) {
			entry["default"] = json.RawMessage(a.Default)
		}
		attrs = append(attrs, entry)
	}
	return map[string]any{"attributes": attrs}
}

// canonicalize returns the depth-first sorted-keys compact JSON of v — the
// canonical serialization behind both hashes (010 §3.3).
func canonicalize(v any) []byte {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b bytes.Buffer
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			qk, _ := json.Marshal(k)
			b.Write(qk)
			b.WriteByte(':')
			b.Write(canonicalize(t[k]))
		}
		b.WriteByte('}')
		return b.Bytes()
	case []any:
		var b bytes.Buffer
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(canonicalize(e))
		}
		b.WriteByte(']')
		return b.Bytes()
	default:
		b, _ := json.Marshal(v)
		return b
	}
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// SpecHash is sha256(canonicalize(spec)) (010 §3.3): the integrity hash of the
// stored document.
func SpecHash(spec []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(spec))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", fmt.Errorf("attribute schema: spec is not valid JSON: %w", err)
	}
	return hash(canonicalize(v)), nil
}

// CheckCompiledHash enforces the compiled_hash invariant at validator load
// (010 §3.3, F3): a mismatch blocks validation with ErrCompileDrift.
func CheckCompiledHash(computed, stored string) error {
	if computed == stored {
		return nil
	}
	return fmt.Errorf("%w: stored %q missing rule for compiled %q", ErrCompileDrift, stored, computed)
}

// VerifyIntegrity verifies a stored document against its spec_hash (010 §3.3):
// canonicalize(spec) must equal storedHash, else ErrStaleSpec.
func VerifyIntegrity(spec []byte, storedHash string) error {
	h, err := SpecHash(spec)
	if err != nil {
		return err
	}
	if h != storedHash {
		return fmt.Errorf("%w: stored hash %q, recomputed %q", ErrStaleSpec, storedHash, h)
	}
	return nil
}

// isNullJSON reports whether raw is JSON null (or empty). Null values = absent
// (010 §3.4 rule 6).
func isNullJSON(raw []byte) bool {
	s := bytes.TrimSpace(raw)
	if len(s) == 0 {
		return true
	}
	return string(s) == "null" || strings.EqualFold(string(s), "null")
}
