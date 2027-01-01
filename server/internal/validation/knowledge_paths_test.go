package validation_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/validation"
)

func TestKnowledgePaths(t *testing.T) {
	got := validation.KnowledgePaths(" docs/ \n\n.agent-context\r\npackages/*/docs\n*.md")
	if want := []string{"docs", ".agent-context", "packages/*/docs", "*.md"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, s := range []string{
		"", " \n ", "/etc", ".", "..", "../x", "docs/../..", "./docs", "docs//a", ".git", "a/.GIT/b", `a\b`, "docs\na\x00b", "[",
		strings.Repeat("d", 256), strings.Repeat("docs\n", 51), "docs\n/etc",
	} {
		if got := validation.KnowledgePaths(s); got != nil {
			t.Errorf("KnowledgePaths(%q) = %q, want nil", s, got)
		}
	}
}
