package projects

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/knowledge"
)

// maxKnowledgeQuery bounds a search text, in runes.
const maxKnowledgeQuery = 200

// knowledgeView mirrors ProjectKnowledge in src/features/knowhow/projectDocs.ts;
// keep the two in step by hand.
type knowledgeView struct {
	Folders   []folderView      `json:"folders"`
	FolderID  string            `json:"folderId"`
	States    []knowledge.State `json:"states"`
	Files     []knowledge.File  `json:"files"`
	Truncated bool              `json:"truncated"`
}

// openKnowledge reads the folder (?folder=, else the default one) in the state (?state=,
// else as it is on disk) the request names.
func (h *Handler) openKnowledge(r *http.Request) (*knowledge.View, knowledgeView, error) {
	res := knowledgeView{Folders: []folderView{}, States: []knowledge.State{}, Files: []knowledge.File{}}
	p, err := h.projects.GetWithFolders(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, res, apierr.NewAppError(http.StatusNotFound, "project not found")
		}
		return nil, res, err
	}
	id := r.URL.Query().Get("folder")
	var folder *ent.ProjectFolder
	for _, f := range p.Edges.Folders {
		res.Folders = append(res.Folders, toFolderView(f, p.ID))
		if f.ID == id || (id == "" && folder == nil) {
			folder = f
		}
	}
	if folder == nil {
		if id == "" {
			return &knowledge.View{}, res, nil
		}
		return nil, res, apierr.NewAppError(http.StatusNotFound, "folder not found")
	}
	res.FolderID = folder.ID
	states, err := knowledge.States(r.Context(), folder.Path)
	if err != nil {
		return nil, res, knowledgeError(err)
	}
	state, err := knowledge.ByID(states, r.URL.Query().Get("state"))
	if err != nil {
		return nil, res, knowledgeError(err)
	}
	v, err := knowledge.Open(r.Context(), folder.Path, knowledge.PathsOf(p), state)
	if err != nil {
		return nil, res, knowledgeError(err)
	}
	res.States, res.Files, res.Truncated = states, v.Files, v.Truncated
	return v, res, nil
}

func knowledgeError(err error) error {
	for _, e := range []error{knowledge.ErrNoState, knowledge.ErrNoFile, knowledge.ErrNoFolder} {
		if errors.Is(err, e) {
			return apierr.NewAppError(http.StatusNotFound, err.Error())
		}
	}
	if errors.Is(err, knowledge.ErrTooLarge) {
		return apierr.NewAppError(http.StatusRequestEntityTooLarge, err.Error())
	}
	return err
}

// Knowledge lists a project's documents in one state of its folder.
// GET /api/projects/{id}/knowledge
func (h *Handler) Knowledge(w http.ResponseWriter, r *http.Request) error {
	_, res, err := h.openKnowledge(r)
	if err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, res)
	return nil
}

// KnowledgeFile returns the text of one listed document.
// GET /api/projects/{id}/knowledge/file?path=
func (h *Handler) KnowledgeFile(w http.ResponseWriter, r *http.Request) error {
	v, _, err := h.openKnowledge(r)
	if err != nil {
		return err
	}
	f, body, err := v.Read(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		return knowledgeError(err)
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]string{"path": f.Path, "version": f.Version, "body": body})
	return nil
}

// KnowledgeSearch finds documents by what they say.
// GET /api/projects/{id}/knowledge/search?q=
func (h *Handler) KnowledgeSearch(w http.ResponseWriter, r *http.Request) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || utf8.RuneCountInString(q) > maxKnowledgeQuery {
		return apierr.NewAppError(http.StatusBadRequest, "q must hold 1 to 200 characters")
	}
	v, _, err := h.openKnowledge(r)
	if err != nil {
		return err
	}
	hits, truncated, err := v.Search(r.Context(), q)
	if err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]any{"hits": hits, "truncated": truncated})
	return nil
}
