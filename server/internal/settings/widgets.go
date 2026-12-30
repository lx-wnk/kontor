package settings

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// LayoutKey is the setting that holds the workspace layout.
const LayoutKey = "workspace.layout"

// Widget is one tile the workspace can show.
type Widget struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	DefaultColSpan int    `json:"defaultColSpan"`
	DefaultRowSpan int    `json:"defaultRowSpan"`
	MinColSpan     int    `json:"minColSpan"`
	MinRowSpan     int    `json:"minRowSpan"`
}

// The smallest size of an own tile, mirrored by OWN_TILE_MIN in
// src/features/workspace/widgetSpecs.ts.
const (
	OwnTileMinColSpan = 2
	OwnTileMinRowSpan = 2
)

// Widgets mirrors WIDGET_SPECS in src/features/workspace/widgetSpecs.ts;
// widgets_test.go compares the two.
var Widgets = []Widget{
	{"kontor", "Kontor", 6, 1, 4, 1},
	{"hub", "Hub", 6, 11, 6, 6},
	{"live-work", "Live work", 3, 5, 3, 3},
	{"agents", "Agents", 3, 3, 3, 2},
	{"pipeline", "Pipeline", 3, 3, 3, 2},
	{"routines", "Routines", 3, 4, 3, 2},
	{"github", "GitHub", 3, 3, 3, 2},
	{"memory", "Memory", 3, 3, 3, 2},
	{"cost-today", "Today", 3, 3, 2, 2},
	{"plan-usage", "Plan usage", 3, 2, 2, 1},
}

// DefaultLayout is what an empty workspace.layout shows. It mirrors
// DEFAULT_LAYOUT in src/features/workspace/layout.ts; widgets_test.go compares the two.
const DefaultLayout = `{"version":1,"pages":[{"id":"zentrale","title":"Zentrale","tiles":[` +
	`{"widget":"live-work","col":1,"row":1,"colSpan":3,"rowSpan":5},` +
	`{"widget":"agents","col":1,"row":6,"colSpan":3,"rowSpan":3},` +
	`{"widget":"routines","col":1,"row":9,"colSpan":3,"rowSpan":4},` +
	`{"widget":"hub","col":4,"row":1,"colSpan":6,"rowSpan":11},` +
	`{"widget":"kontor","col":4,"row":12,"colSpan":6,"rowSpan":1},` +
	`{"widget":"github","col":10,"row":1,"colSpan":3,"rowSpan":3},` +
	`{"widget":"pipeline","col":10,"row":4,"colSpan":3,"rowSpan":3},` +
	`{"widget":"memory","col":10,"row":7,"colSpan":3,"rowSpan":3},` +
	`{"widget":"cost-today","col":10,"row":10,"colSpan":3,"rowSpan":3}]}]}`

// checkPlaceable holds a layout to what the page's own editor allows: known
// widgets, not smaller than they can be drawn. validWorkspaceLayout stays more
// lenient, so that a stored layout survives the removal of a widget.
func checkPlaceable(raw string, ownTile func(widget string) (bool, error)) error {
	if err := validWorkspaceLayout(raw); err != nil || strings.TrimSpace(raw) == "" {
		return err
	}
	var l workspaceLayout
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		return err
	}
	for _, p := range l.Pages {
		for _, t := range p.Tiles {
			i := slices.IndexFunc(Widgets, func(w Widget) bool { return w.ID == t.Widget })
			w := Widget{MinColSpan: OwnTileMinColSpan, MinRowSpan: OwnTileMinRowSpan}
			if i >= 0 {
				w = Widgets[i]
			} else if ok, err := ownTile(t.Widget); err != nil {
				return err
			} else if !ok {
				return fmt.Errorf("page %s: there is no widget %q", p.ID, t.Widget)
			}
			if t.ColSpan < w.MinColSpan || t.RowSpan < w.MinRowSpan {
				return fmt.Errorf("page %s: %s needs at least %d columns and %d rows", p.ID, t.Widget, w.MinColSpan, w.MinRowSpan)
			}
		}
	}
	return nil
}
