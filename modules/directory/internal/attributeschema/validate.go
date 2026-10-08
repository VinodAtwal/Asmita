package attributeschema

import (
	"bytes"
	"encoding/json"
	"net/mail"
	"net/url"
	"regexp"
	"time"
	"unicode/utf8"
)

// phoneE164Lite is the M1 phone check (010 §3.4 rule 3): format only, NO
// numbering-plan validation (libphonenumber deferred to M2.5, rule 6).
var phoneE164Lite = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// ValidateBag is the ONLY validation authority over one bag of
// user_metadata / app_metadata (010 §3.4). Fateful edges:
//
//   - merged = input merged onto existing (never a plain replace): a PATCH that
//     omits an untouched required field does NOT fail (F8).
//   - unknown attribute names in input => error (default-deny, N1).
//   - null values = absent (rule 6); absent + required => error (defaults apply
//     first, rule 2/§3.2).
//   - errs is the full-failure set: any violation is a whole-write rejection —
//     callers refuse partial acceptance.
//
// Returns the validated merged bag (defaults applied). Error values never
// contain attribute values (§5); names + rule verdicts only.
func (s *Schema) ValidateBag(bag string, existing, input map[string]json.RawMessage) (map[string]json.RawMessage, []error) {
	var errs []error
	if bag != string(BagUserMetadata) && bag != string(BagAppMetadata) {
		return nil, []error{&Error{Bag: bag, Rule: "bag", Message: "unknown bag"}}
	}

	attrs := make([]*Attr, 0, len(s.Attributes))
	byName := make(map[string]*Attr, len(s.Attributes))
	for _, a := range s.Attributes {
		if a.Bag.String() == bag {
			attrs = append(attrs, a)
			byName[a.Name] = a
		}
	}

	merged := make(map[string]json.RawMessage, len(existing)+len(input))
	for name, raw := range existing {
		merged[name] = raw
	}

	// Rule 1 (default-deny) + rule 6 (null = absent, applied by delete).
	for name, raw := range input {
		a := byName[name]
		if a == nil {
			errs = append(errs, &Error{Bag: bag, Attr: name, Rule: "unknown", Message: "not declared in the active schema for this bag"})
			continue
		}
		if isNullJSON(raw) {
			delete(merged, name)
			continue
		}
		merged[name] = raw
	}

	for _, a := range attrs {
		raw, present := merged[a.Name]
		if !present {
			if a.Required && a.Default != nil && !isNullJSON(a.Default) {
				merged[a.Name] = a.Default
				raw, present = a.Default, true
			}
			if !present {
				if a.Required {
					errs = append(errs, &Error{Bag: bag, Attr: a.Name, Rule: "required", Message: "required attribute missing"})
				}
				continue
			}
		}
		if isNullJSON(raw) {
			if a.Required {
				errs = append(errs, &Error{Bag: bag, Attr: a.Name, Rule: "required", Message: "required attribute missing"})
			}
			delete(merged, a.Name)
			continue
		}
		errs = append(errs, a.validateValue(bag, raw)...)
	}

	// Rule 5: per-bag encoded-size cap.
	var size int
	for name, raw := range merged {
		if _, ok := byName[name]; ok {
			size += len(bytes.TrimSpace(raw))
		}
	}
	if size > MaxBagSize {
		errs = append(errs, &Error{Bag: bag, Rule: "size", Message: "bag exceeds 32 KiB cap"})
	}

	return merged, errs
}

// validateValue checks one value against the attribute's kind + rules
// (010 §3.4 rules 3–5). It never reveals the value in messages.
func (a *Attr) validateValue(bag string, raw json.RawMessage) []error {
	var errs []error
	add := func(rule, msg string) {
		errs = append(errs, &Error{Bag: bag, Attr: a.Name, Rule: rule, Message: msg})
	}

	if d := jsonDepth(raw); d > MaxDepth {
		add("depth", "value nesting exceeds max depth 4")
	}

	switch a.Kind {
	case KindNumber:
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		tok, err := dec.Token()
		if err != nil {
			add("kind", "expected a number")
			break
		}
		n, isNumber := tok.(json.Number)
		if !isNumber {
			add("kind", "expected a number")
			break
		}
		f, _ := n.Float64()
		if a.Rules.MinNumber != "" {
			if m, _ := a.Rules.MinNumber.Float64(); f < m {
				add("min", "value below the declared minimum")
			}
		}
		if a.Rules.MaxNumber != "" {
			if m, _ := a.Rules.MaxNumber.Float64(); f > m {
				add("max", "value above the declared maximum")
			}
		}

	case KindBoolean:
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			add("kind", "expected a boolean")
		}

	case KindArrayString:
		var elems []json.RawMessage
		if err := json.Unmarshal(raw, &elems); err != nil {
			add("kind", "expected an array")
			break
		}
		if a.Rules.MaxItems > 0 && len(elems) > a.Rules.MaxItems {
			add("max_items", "too many elements")
		}
		seen := make(map[string]bool, len(elems))
		for _, e := range elems {
			var s string
			if err := json.Unmarshal(e, &s); err != nil {
				add("kind", "expected an array of strings")
				break
			}
			if utf8.RuneCountInString(s) > a.Rules.MaxLength {
				add("max_length", "element exceeds the declared maximum length")
			}
			if a.Rules.UniqueItems {
				if seen[s] {
					add("unique_items", "duplicate elements")
				}
				seen[s] = true
			}
		}

	case KindDate:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			add("kind", "expected a date string")
			break
		}
		t, err := time.Parse(dateLayout, s)
		if err != nil {
			add("kind", "expected ISO-8601 date YYYY-MM-DD")
			break
		}
		if !a.Rules.MinDate.IsZero() && t.Before(a.Rules.MinDate) {
			add("min", "value before the declared minimum date")
		}
		if !a.Rules.MaxDate.IsZero() && t.After(a.Rules.MaxDate) {
			add("max", "value after the declared maximum date")
		}

	case KindEnum, KindString, KindEmail, KindPhone, KindURI:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			add("kind", "expected a string")
			break
		}
		switch a.Kind {
		case KindEmail:
			if addr, err := mail.ParseAddress(s); err != nil || addr.Address != s {
				add("kind", "expected a valid email address")
				break
			}
		case KindPhone:
			if !phoneE164Lite.MatchString(s) {
				add("kind", "expected an E.164 phone number")
				break
			}
		case KindURI:
			if _, err := url.ParseRequestURI(s); err != nil {
				add("kind", "expected a valid URI")
				break
			}
		}
		a.validateStringish(s, add)
	}
	return errs
}

func (a *Attr) validateStringish(s string, add func(rule, msg string)) {
	n := utf8.RuneCountInString(s)
	if n > a.Rules.MaxLength {
		add("max_length", "value exceeds the declared maximum length")
	}
	if a.Rules.MinLength > 0 && n < a.Rules.MinLength {
		add("min_length", "value is shorter than the declared minimum length")
	}
	if a.Rules.Pattern != nil && !a.Rules.Pattern.MatchString(s) {
		add("pattern", "value does not match the declared pattern")
	}
	if a.Kind == KindEnum || len(a.Rules.Enum) > 0 {
		in := false
		for _, v := range a.Rules.Enum {
			if v == s {
				in = true
				break
			}
		}
		if !in {
			add("enum", "value is not one of the declared enum values")
		}
	}
}

// jsonDepth returns the JSON nesting depth of raw (scalar = 1, object/array =
// 1 + max(child); 0 for un-decodable or null input).
func jsonDepth(raw []byte) int {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return 0
	}
	return depthOf(v)
}

func depthOf(v any) int {
	switch t := v.(type) {
	case map[string]any:
		m := 0
		for _, c := range t {
			if d := depthOf(c); d > m {
				m = d
			}
		}
		return 1 + m
	case []any:
		m := 0
		for _, c := range t {
			if d := depthOf(c); d > m {
				m = d
			}
		}
		return 1 + m
	default:
		return 1
	}
}
