package provider

import "testing"

// AC1: the shared prepaid-key rules are flags, set only on the providers that
// are configured with a key and a model selection.
func TestSelectionFlags(t *testing.T) {
	flagged := map[ID]bool{OpenRouter: true, Boundless: true}
	for _, p := range All() {
		want := flagged[p.ID]
		if p.SelectedModels != want || p.PrepaidCredit != want || p.Strip1MSuffix != want {
			t.Errorf("%s: SelectedModels %v PrepaidCredit %v Strip1MSuffix %v, want %v",
				p.ID, p.SelectedModels, p.PrepaidCredit, p.Strip1MSuffix, want)
		}
	}
	// WireModel strips [1m] by the flag: Privatemode, alias-only but
	// unflagged, keeps it.
	for in, want := range map[string]string{
		"claude-or-x[1m]":       "x",
		"claude-pm-glm-5.3[1m]": "glm-5.3[1m]",
	} {
		if got := WireModel(in); got != want {
			t.Errorf("WireModel(%q) = %q, want %q", in, got, want)
		}
	}
}
