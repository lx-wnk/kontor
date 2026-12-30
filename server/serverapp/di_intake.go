package serverapp

import (
	"context"
	"net/http"
	"time"

	intakeapi "github.com/lx-wnk/kontor/server/internal/api/intake"
	"github.com/lx-wnk/kontor/server/internal/api/tasks"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/intake"
	"github.com/lx-wnk/kontor/server/internal/mailapproval"
	"github.com/lx-wnk/kontor/server/internal/secretbox"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

// provideIntake wires the rules that turn new mails and tickets into tasks.
func provideIntake(client *ent.Client, box *secretbox.Box, taskHandler *tasks.Handler, mails *mailapproval.Service) (*intake.Service, *intakeapi.Handler) {
	if client == nil || taskHandler == nil || mails == nil {
		return nil, nil
	}
	taskRepo := repo.NewTaskRepo(client)
	svc := intake.New(intake.Deps{
		Settings: repo.NewAppSettingRepo(client),
		Tasks:    taskRepo,
		Projects: repo.NewProjectRepo(client),
		Folders:  repo.NewProjectFolderRepo(client),
		Apps:     repo.NewMCPApplicationRepo(client),
		Jira:     tracker.JiraConnections{Resources: repo.NewResourceRepo(client), Secrets: repo.NewApplicationSecretRepo(client, box)},
		HTTP:     &http.Client{Timeout: 30 * time.Second},
		OpenInbox: func(ctx context.Context, resourceID, account, folder string) (intake.Inbox, error) {
			return mails.OpenInbox(ctx, resourceID, account, folder)
		},
		Create: func(ctx context.Context, t intake.NewTask) (string, error) {
			return createFromOutside(ctx, taskHandler, taskRepo, t)
		},
	})
	return svc, intakeapi.NewHandler(svc)
}

// createFromOutside makes a task out of text that others wrote: in the backlog,
// where nothing runs before the user starts it, and with every permission asked
// for instead of granted.
func createFromOutside(ctx context.Context, h *tasks.Handler, taskRepo repo.TaskRepo, t intake.NewTask) (string, error) {
	manual := "manual"
	task, err := h.CreateTaskFromInput(ctx, tasks.CreateTaskParams{
		Slug:        t.Slug,
		Title:       t.Title,
		Description: &t.Description,
		Cwd:         t.Cwd,
		Stage:       db.DefaultStage,
		Autonomy:    &manual,
		ProjectID:   t.ProjectID,
		SpawnerID:   t.SpawnerID,
		UserID:      &t.UserID,
	})
	if err != nil {
		return "", err
	}
	if t.Ticket.URL == "" {
		return task.ID, nil
	}
	if _, err := taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{Ticket: &t.Ticket}); err != nil {
		return "", err
	}
	h.BroadcastTaskUpdate(task.ID)
	return task.ID, nil
}
