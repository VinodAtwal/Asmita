package passwordpolicy

import (
	_ "embed"
	"strings"
	"unicode/utf8"
)

//go:embed denylist.txt
var denyListRaw string

// denyList holds the embedded entries verbatim (comments/blank lines skipped),
// loaded once at package init.
var denyList = loadDenyList(denyListRaw)

func loadDenyList(raw string) map[string]struct{} {
	m := make(map[string]struct{}, 3000)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		m[line] = struct{}{}
	}
	return m
}

// CheckDenyList reports whether password whole-matches a listed entry. Matching
// only applies to whole passwords with at least MinLength code points (ASVS
// 6.2.4 / NIST: the entire password SHALL be compared), so a listed substring
// of a longer password is not a hit.
func CheckDenyList(p Policy, password []byte) bool {
	if utf8.RuneCount(password) < p.MinLength {
		return false
	}
	_, ok := denyList[string(password)]
	return ok
}
