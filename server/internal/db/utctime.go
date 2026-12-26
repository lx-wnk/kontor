package db

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"entgo.io/ent/schema/field"
	"modernc.org/sqlite"

	"github.com/lx-wnk/kontor/server/internal/db/ent/migrate"
)

// SQLite has no time type: the driver stores a time.Time as text, and SQL
// compares and sorts that text. The order is only right when every value is
// written in one zone and one form, so the driver converts each time it writes
// or binds to UTC ("2026-12-26 09:47:00.5 +0000 UTC") and returns UTC on read.
const (
	timeParams    = "_timezone=UTC&_time_format=string_no_monotonic"
	storedTime    = "2006-01-02 15:04:05.999999999 -0700 MST"
	storedTimeEnd = " +0000 UTC"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("kontor_utc", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if s, ok := args[0].(string); ok {
				return toStoredTime(s), nil
			}
			return args[0], nil
		})
}

// migrateTimesToUTC rewrites times that older versions stored in the zone of
// the host or of the schedule. It has no marker on purpose: a row already in
// the stored form is not touched, and rows written during a downgrade are
// corrected on the next start.
func migrateTimesToUTC(db *sql.DB) error {
	for _, table := range migrate.Tables {
		var set, where []string
		for _, c := range table.Columns {
			if c.Type == field.TypeTime {
				set = append(set, fmt.Sprintf("`%s` = kontor_utc(`%s`)", c.Name, c.Name))
				where = append(where, fmt.Sprintf("`%s` NOT LIKE '%%%s'", c.Name, storedTimeEnd))
			}
		}
		if len(set) == 0 {
			continue
		}
		// #nosec G201 -- table and column names come from the generated ent schema.
		res, err := db.Exec(fmt.Sprintf("UPDATE `%s` SET %s WHERE %s",
			table.Name, strings.Join(set, ", "), strings.Join(where, " OR ")))
		if err != nil {
			return fmt.Errorf("%s: %w", table.Name, err)
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			slog.Warn("migration: rewrote stored times to UTC", "table", table.Name, "count", n)
		}
	}
	return nil
}

// toStoredTime returns s in the stored form, or s unchanged when it is no time.
func toStoredTime(s string) string {
	// Go's Time.String form carries the zone abbreviation and maybe a monotonic
	// clock reading. The offset alone is enough, and time.Parse rejects some
	// abbreviations, such as Kathmandu's "+0545".
	value := s
	if f := strings.Fields(s); len(f) > 3 {
		value = strings.Join(f[:3], " ")
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999 -0700",
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999-07:00",
		time.DateTime, // SQLite's datetime('now'), which is UTC
	} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC().Format(storedTime)
		}
	}
	return s
}
