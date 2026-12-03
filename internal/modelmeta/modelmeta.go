// Package modelmeta holds the sanitising rules shared by the metadata clients
// of the providers whose catalogue an operator picks from (OpenRouter,
// Boundless): their model IDs and names are untrusted and reach routing, the
// database and terminals.
package modelmeta

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxIDBytes bounds a model ID.
const MaxIDBytes = 256

// ValidID keeps IDs that are safe to store, route and print.
func ValidID(id string) bool {
	if id == "" || len(id) > MaxIDBytes || !utf8.ValidString(id) {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// CleanText drops control and format characters, collapses whitespace runs to
// one space and truncates to limit runes: names reach terminals, not only the
// browser.
func CleanText(s string, limit int) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = b.Len() > 0
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError:
		default:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
		}
	}
	out := b.String()
	if utf8.RuneCountInString(out) > limit {
		out = strings.TrimRight(string([]rune(out)[:limit]), " ")
	}
	return out
}
