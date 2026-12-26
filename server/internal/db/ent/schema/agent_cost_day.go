package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AgentCostDay is what one session used on one day. The rows of a session add up
// to its AgentCostTrend row.
type AgentCostDay struct{ ent.Schema }

func (AgentCostDay) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").StorageKey("id").Immutable(),
		field.String("session_id"),
		// day is YYYY-MM-DD in the local time of the machine that imported the session.
		field.String("day"),
		field.Int("input_tokens").Default(0),
		field.Int("output_tokens").Default(0),
		field.Int("cache_read_tokens").Default(0),
		field.Int("cache_creation_tokens").Default(0),
		field.Float("cost_usd").Default(0),
		field.Int64("agent_ms").Default(0),
		// cost_unknown_model is true when cost_usd leaves out usage of a model without a price.
		field.Bool("cost_unknown_model").Default(false),
	}
}

func (AgentCostDay) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("session_id", "day").Unique(),
		index.Fields("day"),
	}
}
