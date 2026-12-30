package schema

import (
	"time"

	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Project holds the schema definition for the Project entity.
type Project struct{ ent.Schema }

// Fields of the Project.
func (Project) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").StorageKey("id").Immutable(),
		field.String("slug").Unique(),
		field.String("name"),
		field.String("description").Optional().Nillable(),
		field.String("color").Optional().Nillable(),
		field.String("default_spawner_id").Optional().Nillable(),
		field.String("setup_command").Optional().Nillable(),
		// Run by Kontor itself after every implementation run, see pipeline/project_check.go.
		field.String("check_command").Optional().Nillable(),
		// Starts the project's app for a picture of the result, see pipeline/try_out.go.
		field.String("start_command").Optional().Nillable(),
		// Overrides the setting git.allowPush for the project's tasks; NULL follows it.
		field.Bool("allow_push").Optional().Nillable(),
		// How Kontor merges the approved pull requests of the project's tasks, see
		// package prmerge; "" is never.
		field.String("pr_merge").Optional().Default(""),
		field.String("vault_folder").Optional().Nillable(),
		// What Kontor writes into the tickets of this project's tasks, see
		// internal/ticketreport: "" nothing, "comments", or "full" for the status too.
		field.String("ticket_updates").Optional().Default(""),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Edges of the Project.
func (Project) Edges() []ent.Edge {
	cascade := entsql.Annotation{OnDelete: entsql.Cascade}
	return []ent.Edge{
		edge.To("folders", ProjectFolder.Type).Annotations(cascade),
	}
}

// Indexes of the Project.
func (Project) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("slug"),
	}
}
