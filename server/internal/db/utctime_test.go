package db_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/schema/field"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent/migrate"
)

// rawText reads a time column of the oldest row as stored; the CAST keeps the driver from parsing it.
func rawText(t *testing.T, conn *sql.DB, table, column string) string {
	t.Helper()
	var s string
	require.NoError(t, conn.QueryRow(fmt.Sprintf("SELECT CAST(`%s` AS TEXT) FROM `%s` ORDER BY rowid", column, table)).Scan(&s))
	return s
}

// TestOpen_RewritesOldTimesToUTC puts one row with old-format times into every
// table that has a time column, as an older version on a Tokyo host left it.
func TestOpen_RewritesOldTimesToUTC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	seed, err := db.Open(path)
	require.NoError(t, err)
	require.NoError(t, seed.Close())

	raw, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	times := map[string][]string{}
	for _, table := range migrate.Tables {
		var names, marks []string
		var args []any
		for _, c := range table.Columns {
			var v any = "x"
			switch c.Type {
			case field.TypeTime:
				v = "2026-12-26 18:22:00.5 +0900 JST m=+3600.000000001"
				times[table.Name] = append(times[table.Name], c.Name)
			case field.TypeJSON:
				v = nil
				if !c.Nullable {
					v = "[]"
				}
			case field.TypeString, field.TypeEnum:
			default:
				v = 1
			}
			names, marks, args = append(names, "`"+c.Name+"`"), append(marks, "?"), append(args, v)
		}
		if len(times[table.Name]) == 0 {
			continue
		}
		_, err := raw.Exec(fmt.Sprintf("INSERT INTO `%s` (%s) VALUES (%s)",
			table.Name, strings.Join(names, ","), strings.Join(marks, ",")), args...)
		require.NoError(t, err, table.Name)
	}
	require.NoError(t, raw.Close())
	require.Contains(t, times, "task_schedules")
	require.Contains(t, times, "grants")

	for range 2 { // the second start must leave the rows alone
		bundle, err := db.Open(path)
		require.NoError(t, err)
		for table, columns := range times {
			for _, column := range columns {
				assert.Equal(t, "2026-12-26 09:22:00.5 +0000 UTC", rawText(t, bundle.DB, table, column), "%s.%s", table, column)
			}
		}
		require.NoError(t, bundle.Close())
	}
}

func TestOpen_RewritesEveryKnownTimeForm(t *testing.T) {
	forms := map[string]string{
		"2026-12-26 09:47:00 +0000 UTC":        "2026-12-26 09:47:00 +0000 UTC",
		"2026-12-26 09:47:00 +0000 UTC m=+0.5": "2026-12-26 09:47:00 +0000 UTC",
		"2026-12-26 10:47:00.25 +0100 CET":     "2026-12-26 09:47:00.25 +0000 UTC",
		"2026-12-26 15:32:00 +0545 +0545":      "2026-12-26 09:47:00 +0000 UTC", // Kathmandu
		"2026-12-26T10:47:00+01:00":            "2026-12-26 09:47:00 +0000 UTC",
		"2026-12-26T09:47:00.123Z":             "2026-12-26 09:47:00.123 +0000 UTC",
		"2026-12-26 10:47:00+01:00":            "2026-12-26 09:47:00 +0000 UTC",
		"2026-12-26 09:47:00":                  "2026-12-26 09:47:00 +0000 UTC", // datetime('now')
		"not a time at all, really":            "not a time at all, really",
	}
	path := filepath.Join(t.TempDir(), "forms.db")
	seed, err := db.Open(path)
	require.NoError(t, err)
	for old := range forms {
		_, err = seed.DB.Exec(`INSERT INTO app_settings (id, key, value, created_at, updated_at) VALUES (?, ?, 'v', ?, ?)`, old, old, old, old)
		require.NoError(t, err)
	}
	require.NoError(t, seed.Close())

	bundle, err := db.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	for old, want := range forms {
		var got string
		require.NoError(t, bundle.DB.QueryRow(`SELECT CAST(updated_at AS TEXT) FROM app_settings WHERE id = ?`, old).Scan(&got))
		assert.Equal(t, want, got, old)
	}
}

// TestOpen_StoresAndReadsTimesInUTC covers both connection pools.
func TestOpen_StoresAndReadsTimesInUTC(t *testing.T) {
	bundle, err := db.Open(filepath.Join(t.TempDir(), "utc.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	at := time.Date(2026, 12, 26, 18, 22, 0, 0, time.FixedZone("JST", 9*3600))

	require.NoError(t, bundle.Client.AttentionMark.Create().SetID("a").SetItemKey("a").SetSeenThrough(at).Exec(t.Context()))
	assert.Equal(t, "2026-12-26 09:22:00 +0000 UTC", rawText(t, bundle.DB, "attention_marks", "seen_through"))
	require.NoError(t, bundle.WriteClient.AttentionMark.UpdateOneID("a").SetSeenThrough(at.Add(time.Hour)).Exec(t.Context()))
	assert.Equal(t, "2026-12-26 10:22:00 +0000 UTC", rawText(t, bundle.DB, "attention_marks", "seen_through"))

	got, err := bundle.Client.AttentionMark.Get(t.Context(), "a")
	require.NoError(t, err)
	assert.Equal(t, at.Add(time.Hour).UTC(), got.SeenThrough)
}

// TestOpen_LegacyAuditLogsReadableOnFirstStart: audit_logs rows are copied
// verbatim, so the copy has to happen before the rewrite to UTC.
func TestOpen_LegacyAuditLogsReadableOnFirstStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.db")
	seed, err := db.Open(path)
	require.NoError(t, err)
	_, err = seed.DB.Exec(`CREATE TABLE audit_logs (id TEXT PRIMARY KEY, task_id TEXT, action TEXT, actor TEXT, details TEXT, timestamp datetime)`)
	require.NoError(t, err)
	_, err = seed.DB.Exec(`INSERT INTO audit_logs VALUES ('1', 't1', 'created', 'me', '', '2026-12-26 15:32:00 +0545 +0545')`)
	require.NoError(t, err)
	require.NoError(t, seed.Close())

	bundle, err := db.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	events, err := bundle.Client.AuditEvent.Query().All(t.Context())
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, time.Date(2026, 12, 26, 9, 47, 0, 0, time.UTC), events[0].Ts)
}
