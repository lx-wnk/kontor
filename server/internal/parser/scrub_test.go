package parser

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScrubSecrets_APIKey(t *testing.T) {
	input := "set api_key=supersecretvalue123 in config"
	out := ScrubSecrets(input)
	require.NotContains(t, out, "supersecretvalue123")
	require.Contains(t, out, "[REDACTED]")
}

func TestScrubSecrets_OpenAIKey(t *testing.T) {
	input := "use sk-abcdefghijklmnopqrstuvwxyz012345678 to call the API"
	out := ScrubSecrets(input)
	require.NotContains(t, out, "sk-abcdef")
	require.Contains(t, out, "[REDACTED]")
}

func TestScrubSecrets_GitHubPAT(t *testing.T) {
	input := "token: ghp_abcdefghijklmnopqrstuvwxyz12345678901"
	out := ScrubSecrets(input)
	require.NotContains(t, out, "ghp_")
	require.Contains(t, out, "[REDACTED]")
}

func TestScrubSecrets_CleanTextUnchanged(t *testing.T) {
	input := "The quick brown fox jumps over the lazy dog."
	out := ScrubSecrets(input)
	require.Equal(t, input, out)
}

func TestScrubSecrets_EmptyString(t *testing.T) {
	require.Equal(t, "", ScrubSecrets(""))
}

func TestScrubSecrets_MultiplePatterns(t *testing.T) {
	input := "api_key=mykey123\nsk-" + strings.Repeat("x", 32)
	out := ScrubSecrets(input)
	require.NotContains(t, out, "mykey123")
	require.NotContains(t, out, strings.Repeat("x", 32))
}

func TestScrubKnownSecrets_Assignments(t *testing.T) {
	const pat = "github_pat_" + "11ABCDEFG0abcdefghijkl_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	for in, want := range map[string]string{
		"AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG": "AWS_[REDACTED]",
		"Authorization: Bearer abc.def":               "[REDACTED]",
		"authorization: basic dXNlcjpwYXNz":           "[REDACTED]",
		`{"Authorization": "Bearer abc"}`:             `{"[REDACTED]`,
		"DB_PASSWORD=hunter2 next":                    "DB_[REDACTED] next",
		"clone with " + pat + " now":                  "clone with [REDACTED] now",
		"jwt.secret.key=abc123":                       "jwt.[REDACTED]",
		"jwt.secret.key: abc123":                      "jwt.[REDACTED]",

		"server/internal/token.go:42:5: undefined: Foo": "server/internal/token.go:42:5: undefined: Foo",
		"src/password.ts:7:1 error":                     "src/password.ts:7:1 error",
		"expected token:\n  func main()":                "expected token:\n  func main()",
	} {
		require.Equal(t, want, ScrubKnownSecrets(in))
	}
}
