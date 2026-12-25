package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/mailapi"
)

func (a *App) newMachineWithdrawCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "withdraw <ID>",
		Short: "Withdraw a question you asked, so that it takes no answer",
		Args:  exactlyOneArg("a message id"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMachineWithdraw(cmd.Context(), args[0])
		})),
	}
}

func (a *App) runMachineWithdraw(ctx context.Context, id string) error {
	caller, err := a.mailCaller()
	if err != nil {
		return err
	}
	req := mailapi.WithdrawRequest{Caller: caller, ID: id}
	sent, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Sent, error) { return c.MailWithdraw(ctx, req) })
	if err != nil {
		return err
	}
	return a.writeJSON(a.sentJSON(&sent))
}
