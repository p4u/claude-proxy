package modelmeta

import (
	"strings"
	"testing"
)

// IDs reach routing, the database and terminals: control, space and format
// characters are refused, as are over-long and invalid UTF-8 IDs.
func TestValidID(t *testing.T) {
	for _, id := range []string{"moonshotai/kimi-k3", "Mixed/Case-ID:free", "~google/gemini", strings.Repeat("x", MaxIDBytes)} {
		if !ValidID(id) {
			t.Errorf("ValidID(%q) = false", id)
		}
	}
	for _, id := range []string{"", "a b", "a\tb", "h/\u0007bell", "k\u202ebad/x", "z\u200bw", strings.Repeat("x", MaxIDBytes+1), "bad\xffutf8"} {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true", id)
		}
	}
}

// Names drop control and format characters, collapse whitespace and are cut
// to a rune limit.
func TestCleanText(t *testing.T) {
	for in, want := range map[string]string{
		"  Vendor:\tB  \n Model ": "Vendor: B Model",
		"\u001b[31mRed\u001b[0m":  "[31mRed[0m",
		"ab\u202ecd":              "abcd",
		"bad\xffbyte":             "badbyte",
		"":                        "",
	} {
		if got := CleanText(in, 200); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CleanText(strings.Repeat("é", 300), 200); got != strings.Repeat("é", 200) {
		t.Errorf("long name kept %d runes", len([]rune(got)))
	}
	if got := CleanText("abc   def", 4); got != "abc" {
		t.Errorf("cut at a space = %q", got)
	}
}
