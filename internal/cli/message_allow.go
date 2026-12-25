package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/mailapi"
)

func (a *App) newMessageAllowCmd() *cobra.Command {
	var hash string
	cmd := &cobra.Command{
		Use:   "allow <ID> --sha256 <HASH>",
		Short: "Approve the action Claude Code blocked, so the agent runs it once",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("%s takes one message id, got %d arguments", commandName(cmd), len(args))
			}
			return nil
		},
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMessageAllow(cmd.Context(), args[0], hash)
		})),
	}
	cmd.Flags().StringVar(&hash, "sha256", "", "the command_sha256 of the item, for the command you were shown")
	return cmd
}

// runMessageAllow is one Mail.Allow call: the daemon types the approval into
// the agent's session.
func (a *App) runMessageAllow(ctx context.Context, id, hash string) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	if hash == "" {
		return usageErrorf("give --sha256, the command_sha256 of the item")
	}
	req := mailapi.AllowRequest{Caller: personCaller(), ID: id, SHA256: hash}
	sent, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Sent, error) { return c.MailAllow(ctx, req) })
	if err != nil {
		return err
	}
	return a.printPersonSent(&sent)
}
