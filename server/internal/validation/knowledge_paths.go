package validation

import (
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxKnowledgePaths   = 50
	maxKnowledgePathLen = 255
)

// KnowledgePathsMessage describes the KnowledgePaths rule.
const KnowledgePathsMessage = "knowledgePaths must be up to 50 lines, each a file or folder inside the project such as docs or packages/*/docs, without .. or .git"

// KnowledgePaths splits a project's knowledge paths, one per line, and returns nil when
// there is none or one of them is not allowed.
func KnowledgePaths(s string) []string {
	var out []string
	for line := range strings.Lines(s) {
		p := strings.TrimSuffix(strings.TrimSpace(line), "/")
		if p == "" {
			continue
		}
		_, badPattern := path.Match(p, "")
		if badPattern != nil || path.IsAbs(p) || path.Clean(p) != p || p == "." || utf8.RuneCountInString(p) > maxKnowledgePathLen ||
			strings.Contains(p, `\`) || strings.ContainsFunc(p, unicode.IsControl) ||
			slices.ContainsFunc(strings.Split(p, "/"), func(seg string) bool { return seg == ".." || strings.EqualFold(seg, ".git") }) {
			return nil
		}
		out = append(out, p)
	}
	if len(out) > maxKnowledgePaths {
		return nil
	}
	return out
}
