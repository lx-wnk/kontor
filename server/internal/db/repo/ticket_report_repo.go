package repo

import (
	"context"
	"fmt"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/ent/task"
	"github.com/lx-wnk/kontor/server/internal/db/tickets"
)

// TicketReportRepo stores what Kontor wrote into the tickets of tasks.
type TicketReportRepo struct{ client *ent.Client }

func NewTicketReportRepo(client *ent.Client) *TicketReportRepo {
	return &TicketReportRepo{client: client}
}

// ListLinked returns every task that has a ticket.
func (r *TicketReportRepo) ListLinked(ctx context.Context) ([]*ent.Task, error) {
	tasks, err := r.client.Task.Query().Where(task.TicketURLNEQ("")).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("ticket_report.ListLinked: %w", err)
	}
	return tasks, nil
}

// Save stores report, unless the task was linked to another ticket meanwhile.
func (r *TicketReportRepo) Save(ctx context.Context, t *ent.Task, report tickets.Report) error {
	err := r.client.Task.Update().
		Where(task.ID(t.ID), task.TicketURL(t.TicketURL), task.TicketConnectionID(t.TicketConnectionID)).
		SetTicketReport(&report).Exec(ctx)
	if err != nil {
		return fmt.Errorf("ticket_report.Save: %w", err)
	}
	return nil
}
