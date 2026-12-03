package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// --model belongs to the providers whose keys carry a model selection.
func TestAddKeyModelFlagNamesSelectionProviders(t *testing.T) {
	path, _ := cliDB(t)
	var stdout, stderr bytes.Buffer
	code := addKey(context.Background(), []string{"--provider", "glm", "--model", "glm-4.7", "--db", path},
		strings.NewReader("glm-key"), &stdout, &stderr)
	if code != 2 || strings.TrimSpace(stderr.String()) != "add-key: --model is only for --provider openrouter or boundless" {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}
