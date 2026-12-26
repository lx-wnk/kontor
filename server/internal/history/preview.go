package history

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/parser"
)

// previewBytes is read from each end of a transcript: the first prompt sits near
// the start, a generated or custom title is repeated near the end.
const previewBytes = 64 * 1024

// Preview describes a session the importer has not stored yet: title and project
// by the importer's own rules, activity from the file time, and no usage or cost,
// which need the whole transcript.
func (imp *Importer) Preview(ctx context.Context, file parser.SessionFile) (repo.AgentCostRow, error) {
	row := repo.AgentCostRow{SessionID: file.SessionID, RecordedAt: file.ModTime}
	f, err := os.Open(file.Path)
	if err != nil {
		return row, fmt.Errorf("open: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return row, fmt.Errorf("stat: %w", err)
	}

	var src io.Reader = f
	if info.Size() > 2*previewBytes {
		// The line break ends the line the head was cut in.
		src = io.MultiReader(io.NewSectionReader(f, 0, previewBytes), strings.NewReader("\n"),
			io.NewSectionReader(f, info.Size()-previewBytes, previewBytes))
	}
	stats, err := parseSession(src)
	if err != nil {
		return row, err
	}

	row.Title, row.Cwd = stats.Title, stats.Cwd
	if stats.Cwd != "" {
		row.ProjectPath, row.ProjectName = stats.Cwd, filepath.Base(stats.Cwd)
		if imp.resolver != nil {
			row.ProjectPath, row.ProjectName = imp.resolver.Resolve(ctx, stats.Cwd)
		}
	}
	return row, nil
}
