package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func newUsersCmd() *cobra.Command {
	cmd := newDBCmd("users", "List who has signed in and manage the admin role (direct DB access)")

	list := &cobra.Command{Use: "list", Short: "List users", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		return withStore(cmd, func(ctx context.Context, s *dbStore) error {
			rows, err := s.users.List(ctx)
			if err != nil {
				return err
			}
			for _, u := range rows {
				role := "user"
				if u.IsAdmin {
					role = "admin"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%-6s %-24s %s\n", role, u.ProviderLogin, u.ID)
			}
			return nil
		})
	}}

	setAdmin := func(use, short string, admin bool) *cobra.Command {
		return &cobra.Command{Use: use + " <login>", Short: short, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			return withStore(cmd, func(ctx context.Context, s *dbStore) error {
				u, err := setAdminByLogin(ctx, s, args[0], admin)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s: admin = %t\n", u.ProviderLogin, u.IsAdmin)
				return nil
			})
		}}
	}
	cmd.AddCommand(list,
		setAdmin("grant-admin", "Give a user the admin role", true),
		setAdmin("revoke-admin", "Take the admin role from a user", false))
	return cmd
}

func setAdminByLogin(ctx context.Context, s *dbStore, login string, admin bool) (*ent.User, error) {
	rows, err := s.users.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, u := range rows {
		if u.ProviderLogin != login {
			continue
		}
		u, err = s.users.SetAdmin(ctx, u.ID, admin)
		if err != nil {
			return nil, err
		}
		if err := repo.NewAuditEventRepo(s.client).RecordAudit(ctx, nil, repo.AdminAuditAction(admin), "user:"+u.ID, map[string]any{"login": login, "source": "cli"}); err != nil {
			return nil, fmt.Errorf("the role is changed, but the audit entry failed: %w", err)
		}
		return u, nil
	}
	return nil, fmt.Errorf("no user %q has signed in yet — see `kontor users list`", login)
}
