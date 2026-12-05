package command

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/config"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func loginCmd(a *App) *cobra.Command {
	var token string
	var noBrowser bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in with your organization's identity provider (Keycloak, Authorization Code + PKCE)",
		RunE: func(cmd *cobra.Command, args []string) error {
			where, err := a.Session.Login(ctx(cmd), a.Client, token, !noBrowser, func(f string, v ...any) { fmt.Fprintf(os.Stderr, f, v...) })
			if err != nil {
				return err
			}
			// Credentials are stored per API URL: remember the URL used to log
			// in so later commands (without --api-url) find them.
			if a.flagAPI != "" {
				a.viper.Set("api_url", a.cfg.APIURL)
				if err := config.Save(a.viper); err != nil {
					return fmt.Errorf("logged in, but saving the API URL failed (run `observe context set --api-url %s`): %w", a.cfg.APIURL, err)
				}
			}
			a.Printer.Message("Logged in to %s (credentials stored in %s)", a.cfg.APIURL, where)
			return nil
		},
	}
	cmd.Flags().StringVar(&token, "token", "", "development token (platforms running auth.mode=dev)")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "print the login URL instead of opening a browser")
	return cmd
}

func logoutCmd(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove stored credentials",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.Session.Logout(); err != nil {
				return err
			}
			a.Printer.Message("Logged out from %s", a.cfg.APIURL)
			return nil
		},
	}
}

func whoamiCmd(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the authenticated user and organizations",
		RunE: func(cmd *cobra.Command, args []string) error {
			var me contract.WhoAmI
			if err := a.Client.Get(ctx(cmd), "/api/v1/me", nil, &me); err != nil {
				return err
			}
			rows := [][]string{}
			for _, m := range me.Organizations {
				rows = append(rows, []string{me.Subject, me.Email, m.OrganizationSlug, m.OrganizationID, m.Role})
			}
			return a.Printer.Print(me, []string{"SUBJECT", "EMAIL", "ORG", "ORG ID", "ROLE"}, rows)
		},
	}
}
