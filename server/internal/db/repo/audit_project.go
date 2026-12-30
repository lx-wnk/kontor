package repo

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"reflect"
	"slices"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
)

// RecordProjectAudit records a write to a project, from every channel that can
// make one: target "project:<id>", no task. fields names what an update changed.
// Values stay out: a setup command can carry a token, and an agent writes the
// name and description. It runs after the write took effect, so a failure is
// only logged. audit may be nil: nothing is recorded then.
func RecordProjectAudit(ctx context.Context, audit AuditEventRepo, o AuditOrigin, action string, p *ent.Project, fields ...string) {
	if audit == nil {
		return
	}
	meta := o.Metadata()
	meta["slug"] = p.Slug
	if len(fields) > 0 {
		meta["fields"] = fields
	}
	if err := audit.RecordAudit(context.WithoutCancel(ctx), o.UserID, action, "project:"+p.ID, meta); err != nil {
		slog.Warn("audit: project write not recorded", "action", action, "projectId", p.ID, "err", err)
	}
}

// ChangedProjectFields names the columns in which two versions of a project
// differ, sorted. It compares every column, so a new one needs no entry here.
func ChangedProjectFields(before, after *ent.Project) []string {
	a, b := projectColumns(before), projectColumns(after)
	keys := maps.Clone(a)
	maps.Copy(keys, b)
	var changed []string
	for k := range keys {
		if !reflect.DeepEqual(a[k], b[k]) {
			changed = append(changed, k)
		}
	}
	slices.Sort(changed)
	return changed
}

func projectColumns(p *ent.Project) map[string]any {
	raw, _ := json.Marshal(p) // plain columns: cannot fail
	cols := map[string]any{}
	_ = json.Unmarshal(raw, &cols)
	delete(cols, "updated_at")
	delete(cols, "edges")
	return cols
}
