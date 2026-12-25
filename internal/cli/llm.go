package cli

import (
	"embed"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// guideFiles are the agent guides (ADR 0014): guides/ws.md is the
// overview, and guides/ws-<command path>.md each command's guide, such as
// guides/ws-cache-search.md. They're built into the binary, so ws llm
// never touches CONFIG_DIR.
//
//go:embed guides/*.md
var guideFiles embed.FS

// guideTopics are the command paths that have a guide, in the order ws llm
// --all prints them; "" is the overview. The coverage test keeps this list,
// the guide files, and the command tree in step.
func guideTopics() []string {
	return slices.Concat(guideTopicsBeforeReview(), messageGuideTopics(), guideTopicsFromReview())
}

// guideTopicsBeforeReview are the first guides in ws llm --all's order.
func guideTopicsBeforeReview() []string {
	return []string{
		"",
		"claude",
		"shell",
		"attach",
		"list",
		"rm",
		"stop",
		"rename",
		"hide",
		"unhide",
		"restore",
		"restart",
		"continue",
		"loop",
		"loop add",
		"loop edit",
		"loop history",
		"loop memory",
		"loop memory list",
		"loop memory get",
		"loop memory set",
		"loop memory rm",
		"loop memory clear",
		"loop list",
		"loop pause",
		"loop resume",
		"loop rm",
		"loop run",
		"loop tick",
		"cache",
		"cache add",
		"cache update",
		"cache list",
		"cache search",
		"cache refs",
		"cache resolve",
		"cache path",
		"cache remove",
		"cache prune",
		"config",
		"config list",
		"config get",
		"config set",
		"config unset",
		"daemon",
		"daemon run",
		"daemon status",
		"daemon stop",
		"env",
		"env add",
		"env list",
		"env rm",
		"env rotate",
		"env ca",
		"env ca rotate",
		"env ca status",
	}
}

// messageGuideTopics are the guides of ws message, which follow the env ones
// and come before the review ones.
func messageGuideTopics() []string {
	return []string{"message", "message send", "message list", "message watch", "message reply", "message feed", "message item", "message read", "message allow", "send"}
}

// guideTopicsFromReview are the review, machine, and llm guides, in ws llm
// --all's order.
func guideTopicsFromReview() []string {
	topics := []string{
		"review",
		"review start",
		"review resolve",
		"review wait",
		"review report",
		"review context",
		"review list",
		"review decide",
		"review acted",
		"review profiles",
		"review profiles show",
		"review profiles add",
		"review profiles edit",
		"review profiles rm",
		"review prime",
		"review describe",
		"review submit",
		"machine",
		"machine spawn",
		"machine result",
		"machine wait",
		"machine children",
		"machine envs",
		"machine logs",
		"machine search",
		"machine rm",
		"machine roles",
		"machine roles show",
		"machine roles add",
		"machine roles edit",
		"machine roles rm",
		"machine memory",
		"machine memory list",
		"machine memory get",
		"machine memory set",
		"machine memory rm",
		"machine send",
		"machine ask",
		"machine reply",
		"machine inbox", "machine withdraw",
		"machine progress",
		"machine progress set",
		"machine progress step",
		"machine progress show",
		"machine progress reset",
		"machine artifact",
		"machine artifact add",
		"machine artifact list",
		"machine artifact show",
		"machine artifact get",
		"machine artifact put",
		"machine artifact rm",
		"machine artifact comment",
		"machine artifact comment list",
		"machine artifact comment add",
		"machine artifact comment resolve",
	}
	topics = slices.Concat(topics, machineReviewGuideTopics(), wikiGuideTopics())
	return append(topics, "llm")
}

// machineReviewGuideTopics are the guides of ws machine review, which follow
// the artifact ones and come before the wiki ones (ADR 0098).
func machineReviewGuideTopics() []string {
	return []string{"machine review", "machine review start", "machine review wait"}
}

// wikiGuideTopics are the guides of the wiki commands, which follow the
// artifact ones and come before llm.
func wikiGuideTopics() []string {
	return []string{
		"machine wiki",
		"machine wiki get",
		"machine wiki search",
		"machine wiki list",
		"machine wiki scopes",
		"machine wiki project",
		"machine wiki create",
		"machine wiki update",
		"machine wiki mv",
		"machine wiki rm",
		"machine wiki links",
		"machine wiki graph",
		"machine wiki check",
		"machine wiki import-outline",
		"machine publish",
		"machine published",
	}
}

func (a *App) newLLMCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "llm [<COMMAND>...]",
		Short: "Print guidance for AI agents",
		Long: "Print guidance for AI agents: the overview, or one command's guide.\n\n" +
			"Run `ws llm <command>`, such as `ws llm machine progress`, for that command's guide; " +
			"`--help` after the command prints the same guide.",
		Args: func(cmd *cobra.Command, args []string) error {
			return checkGuideArgs(cmd, all, args)
		},
		PreRunE: a.noJSON,
		RunE: runE(func(_ *cobra.Command, args []string) error {
			return a.runLLM(all, args)
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "print the overview and every command's guide")
	defaultHelp := cmd.HelpFunc()
	cmd.SetHelpFunc(func(c *cobra.Command, args []string) {
		if a.printGuideForHelp(args) {
			return
		}
		defaultHelp(c, args)
	})
	return cmd
}

// printGuideForHelp prints the guide that ws llm <command> --help names, and
// reports whether there was one; otherwise the caller prints llm's own usage.
// Cobra hands the help function every argument, flags and the leading "llm"
// included.
func (a *App) printGuideForHelp(args []string) bool {
	words := slices.DeleteFunc(slices.Clone(args), func(arg string) bool { return strings.HasPrefix(arg, "-") })
	if len(words) > 0 && words[0] == "llm" {
		words = words[1:]
	}
	topic := guideTopic(words)
	if topic == "" || !slices.Contains(guideTopics(), topic) {
		return false
	}
	return a.printGuides([]string{topic}) == nil
}

// checkGuideArgs refuses a command with --all, and a command without a
// guide, as usage errors (ADR 0016).
func checkGuideArgs(cmd *cobra.Command, all bool, args []string) error {
	if all && len(args) > 0 {
		return usageErrorf("%s --all takes no command, got %q", commandName(cmd), args[0])
	}
	topic := guideTopic(args)
	if !slices.Contains(guideTopics(), topic) {
		return usageErrorf("no guide for %q; run `ws llm` for the list of commands", topic)
	}
	return nil
}

// guideTopic is the command path args name, whether given as separate
// arguments (cache search) or as one ("cache search").
func guideTopic(args []string) string {
	return strings.Join(strings.Fields(strings.Join(args, " ")), " ")
}

// guideFile is the embedded file holding topic's guide.
func guideFile(topic string) string {
	return "guides/" + strings.Join(append([]string{"ws"}, strings.Fields(topic)...), "-") + ".md"
}

func readGuide(topic string) (string, error) {
	data, err := guideFiles.ReadFile(guideFile(topic))
	if err != nil {
		return "", fmt.Errorf("reading the guide for %q: %w", topic, err)
	}
	return string(data), nil
}

// runLLM prints the guide args name, the overview without args, or every
// guide with all.
func (a *App) runLLM(all bool, args []string) error {
	if all {
		return a.printGuides(guideTopics())
	}
	return a.printGuides([]string{guideTopic(args)})
}

// printGuides writes each topic's guide to stdout, with a blank line
// between them.
func (a *App) printGuides(topics []string) error {
	for i, topic := range topics {
		text, err := readGuide(topic)
		if err != nil {
			return err
		}
		if i > 0 {
			text = "\n" + text
		}
		if _, err := io.WriteString(a.stdout, text); err != nil {
			return fmt.Errorf("writing the guide: %w", err)
		}
	}
	return nil
}
