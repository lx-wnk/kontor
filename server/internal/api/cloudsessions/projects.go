package cloudsessions

import (
	"context"
	"path/filepath"
	"time"

	"github.com/lx-wnk/kontor/server/internal/cloud"
	"github.com/lx-wnk/kontor/server/internal/services"
)

// remoteControlLookup bounds reading transcripts for one list; the next list goes on where it stopped.
const remoteControlLookup = 5 * time.Second

const bridgeEnvironment = "bridge"

// remoteSessionView is a listed session with its project: a Kontor project, or for a
// Remote Control session of this computer at least the name of its folder. Both are
// empty when all Kontor knows is the repository, or nothing.
type remoteSessionView struct {
	cloud.RemoteSession
	ProjectID   string `json:"projectId,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
}

// setProjects fills in the project of every session in rows.
func (h *Handler) setProjects(ctx context.Context, rows []remoteAccountView) error {
	var oldest time.Time
	bridges, repos := false, false
	for _, row := range rows {
		for _, s := range row.Sessions {
			repos = repos || s.Repository != ""
			if s.EnvironmentKind != bridgeEnvironment {
				continue
			}
			created, _ := time.Parse(time.RFC3339, s.CreatedAt) // zero, so every transcript, when unknown
			if !bridges || created.Before(oldest) {
				oldest = created
			}
			bridges = true
		}
	}
	if !bridges && !repos {
		return nil
	}
	folders, err := h.folders.ListAll(ctx)
	if err != nil {
		return err
	}
	index := services.NewProjectFolderIndex(folders)

	type project struct{ id, name string }
	byRepo := map[string]project{}
	if repos {
		for _, f := range folders {
			if slug := services.OriginRepo(ctx, f.Path); slug != "" {
				if id, name, ok := index.Match(f.Path); ok {
					byRepo[slug] = project{id, name}
				}
			}
		}
	}
	folderOf := func(cloud.RemoteSession) string { return "" }
	if bridges {
		lookup, cancel := context.WithTimeout(ctx, remoteControlLookup)
		match := h.remoteControl.Match(lookup, oldest)
		cancel()
		folderOf = func(s cloud.RemoteSession) string { return match.Folder(s.ID, s.Title) }
	}
	names := map[string]string{} // folder outside every project → its name
	for _, row := range rows {
		for i := range row.Sessions {
			s := &row.Sessions[i]
			if s.EnvironmentKind == bridgeEnvironment {
				if dir := folderOf(s.RemoteSession); dir != "" {
					id, name, ok := index.Match(dir)
					if !ok {
						if name, ok = names[dir]; !ok {
							name = filepath.Base(dir)
							if root, ok := services.RepoRoot(ctx, dir); ok {
								name = filepath.Base(root)
							}
							names[dir] = name
						}
					}
					s.ProjectID, s.ProjectName = id, name
					continue
				}
			}
			if p, ok := byRepo[services.RepoSlug(s.Repository)]; ok {
				s.ProjectID, s.ProjectName = p.id, p.name
			}
		}
	}
	return nil
}
