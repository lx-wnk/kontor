package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

// TaskScreenshot is the picture of a task's running app, the newest one only. It
// has its own table, so that reading a task or its runs never loads the bytes.
type TaskScreenshot struct{ ent.Schema }

func (TaskScreenshot) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("task_id").Unique().Immutable(),
		field.Bytes("image"), // WebP
	}
}

func (TaskScreenshot) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("task", Task.Type).Ref("screenshot").Field("task_id").Unique().Required().Immutable(),
	}
}
