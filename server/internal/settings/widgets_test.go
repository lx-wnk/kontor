package settings

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func clientSource(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile("../../../src/" + path)
	require.NoError(t, err)
	return string(raw)
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	require.NoError(t, err)
	return n
}

func TestWidgets_MatchTheClient(t *testing.T) {
	re := regexp.MustCompile(`spec\('([a-z-]+)', '([^']+)', \[(\d+), (\d+)\], \[(\d+), (\d+)\]\)`)
	var client []Widget
	for _, m := range re.FindAllStringSubmatch(clientSource(t, "features/workspace/widgetSpecs.ts"), -1) {
		client = append(client, Widget{m[1], m[2], atoi(t, m[3]), atoi(t, m[4]), atoi(t, m[5]), atoi(t, m[6])})
	}
	assert.Equal(t, client, Widgets)
}

func TestDefaultLayout_MatchesTheClient(t *testing.T) {
	require.NoError(t, checkPlaceable(DefaultLayout, nil))
	var l workspaceLayout
	require.NoError(t, json.Unmarshal([]byte(DefaultLayout), &l))
	require.Len(t, l.Pages, 1)

	re := regexp.MustCompile(`\bt\('([a-z-]+)', (\d+), (\d+), (\d+), (\d+)\)`)
	var client []workspaceTile
	for _, m := range re.FindAllStringSubmatch(clientSource(t, "features/workspace/layout.ts"), -1) {
		client = append(client, workspaceTile{m[1], atoi(t, m[2]), atoi(t, m[3]), atoi(t, m[4]), atoi(t, m[5])})
	}
	assert.Equal(t, client, l.Pages[0].Tiles)
}

func TestPalettes_MatchTheClient(t *testing.T) {
	client := []string{""}
	for _, m := range regexp.MustCompile(`\{ id: '([a-z]+)', label:`).FindAllStringSubmatch(clientSource(t, "utils/themes.ts"), -1) {
		client = append(client, m[1])
	}
	def, _ := Lookup("appearance.palette")
	assert.Equal(t, client, def.Enum)
}
