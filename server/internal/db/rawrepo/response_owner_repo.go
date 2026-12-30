package rawrepo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// ResponseOwnerRepo remembers which session a response counts for. A forked session
// starts with a copy of the responses of its original, under the same message.id.
type ResponseOwnerRepo interface {
	// Claim makes sessionID the owner of every response in ids that has none yet and
	// returns those that another session owns.
	Claim(ctx context.Context, sessionID string, ids []string) (copied map[string]bool, err error)
}

type sqlResponseOwnerRepo struct{ db *sql.DB }

// NewResponseOwnerRepo returns a ResponseOwnerRepo backed by db.
func NewResponseOwnerRepo(db *sql.DB) ResponseOwnerRepo {
	return &sqlResponseOwnerRepo{db: db}
}

func (r *sqlResponseOwnerRepo) Claim(ctx context.Context, sessionID string, ids []string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("response_owners.Claim: %w", err)
	}
	if _, err := r.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO response_owners (response_id, session_id) SELECT value, ? FROM json_each(?)`, sessionID, string(list),
	); err != nil {
		return nil, fmt.Errorf("response_owners.Claim: %w", err)
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT response_id FROM response_owners WHERE response_id IN (SELECT value FROM json_each(?)) AND session_id <> ?`, string(list), sessionID)
	if err != nil {
		return nil, fmt.Errorf("response_owners.Claim: %w", err)
	}
	defer func() { _ = rows.Close() }()
	copied := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("response_owners.Claim: %w", err)
		}
		copied[id] = true
	}
	return copied, rows.Err()
}
