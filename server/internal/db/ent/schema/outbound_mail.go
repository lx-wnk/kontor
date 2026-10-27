package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// OutboundMail is an agent-drafted email waiting for operator approval before
// the dashboard sends it.
type OutboundMail struct{ ent.Schema }

func (OutboundMail) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").StorageKey("id").Immutable(),
		field.String("task_id").Immutable(),
		field.String("stage_run_id").Immutable(),
		field.String("resource_id").Immutable(),
		// draft_ref identifies the draft in the mailbox: account, uid, folder.
		field.JSON("draft_ref", map[string]any{}).Immutable(),
		// status is one of: pending, approved, rejected, sent, failed, expired, changed.
		field.String("status").Default("pending"),
		// content is the fetched draft: to, cc, bcc, subject, body, attachments.
		field.JSON("content", map[string]any{}).Optional(),
		// content_hash is the SHA-256 of the fetched content; a mismatch at send
		// time means the draft changed after the operator saw it.
		field.String("content_hash").Default(""),
		// has_attachments is reserved: v1 refuses drafts with attachments.
		field.Bool("has_attachments").Default(false),
		// idempotency_key is derived from stage_run_id and the draft_ref hash.
		field.String("idempotency_key").Unique(),
		field.Time("requested_at").Default(time.Now).Immutable(),
		field.Time("decided_at").Optional().Nillable(),
		field.String("decided_by").Optional().Nillable(),
		// note carries the rejection reason.
		field.String("note").Optional().Nillable(),
		// sent_message_id is the Message-ID the SMTP server returned after sending.
		field.String("sent_message_id").Optional().Nillable(),
		field.String("error").Default(""),
	}
}

func (OutboundMail) Edges() []ent.Edge { return nil }

func (OutboundMail) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("task_id"),
		index.Fields("stage_run_id"),
		index.Fields("status"),
	}
}
