package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// machineResultInfoJSON is a child's recorded result (ADR 0050).
type machineResultInfoJSON struct {
	Verdict    string  `json:"verdict"`
	Outcome    string  `json:"outcome"`
	Report     *string `json:"report"`
	RecordedAt string  `json:"recorded_at"`
	// Data is the result data when it is at most maxInlineData bytes, else
	// null; DataFile is its path then (design §5.2).
	Data     json.RawMessage `json:"data"`
	DataFile *string         `json:"data_file"`
}

const (
	// maxInlineData is the largest result data shown inline, in bytes.
	maxInlineData = 16 << 10
	// maxResultData is the largest result data ws accepts, in bytes.
	maxResultData = 256 << 10
)

// resultInfo is rec's result, or nil when it has none.
func resultInfo(rec *machine.Record) *machineResultInfoJSON {
	if rec.Result == nil {
		return nil
	}
	outcome, _ := rec.Outcome()
	info := &machineResultInfoJSON{
		Verdict:    rec.Result.Verdict,
		Outcome:    string(outcome),
		Report:     optional(rec.ReportPath),
		RecordedAt: formatTime(rec.Result.RecordedAt),
	}
	info.Data, info.DataFile = inlineData(rec.DataPath)
	return info
}

// inlineData is the data in path when it is at most maxInlineData bytes and
// valid JSON; otherwise nil and path itself. "" has neither.
func inlineData(path string) (json.RawMessage, *string) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, &path
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxInlineData+1))
	if err != nil || len(raw) > maxInlineData || !json.Valid(raw) {
		return nil, &path
	}
	return raw, nil
}

// machineResultJSON is ws machine result's output.
type machineResultJSON struct {
	ID       string                `json:"id"`
	Root     string                `json:"root"`
	Role     *string               `json:"role"`
	Result   machineResultInfoJSON `json:"result"`
	Warnings []string              `json:"warnings"`
}

// machineChildJSON is ws list's workspace plus its role and result.
type machineChildJSON struct {
	listWorkspaceJSON
	Role     *string                `json:"role"`
	Result   *machineResultInfoJSON `json:"result"`
	Progress *progressJSON          `json:"progress"`
	Rollup   *rollupJSON            `json:"rollup"`
	// Environment is a remote child's environment, absent for a local one.
	Environment *string `json:"environment,omitempty"`
	// Messages are the open questions and approval requests the child or its
	// descendants have asked the caller: subject and options only.
	Messages []askMessageJSON `json:"messages,omitzero"`
}

// machineChildrenJSON is ws machine children's output.
type machineChildrenJSON struct {
	Workspaces  []machineChildJSON `json:"workspaces"`
	HiddenCount int                `json:"hidden_count"`
	Warnings    []string           `json:"warnings"`
}

// resultLong is ws machine result --help: what the guide says an agent most
// needs, and a pointer to the rest.
const resultLong = "Record your verdict, and a report, for the agent that started you. It waits on you with `ws machine wait`.\n\n" +
	"Run this as your last step, once your work is pushed. The verdict is one word such as PASS or FAIL (your role may name others).\n\n" +
	"Give the report with --file <path>, or --file - to read it from stdin; it is not an argument. It is free-form markdown, one line is fine, " +
	"and it must be 1 byte to 1 MiB. Without --file no report is recorded and the agent waiting on you sees report: null, so always give one.\n\n" +
	"A passing verdict also sets your `ws machine progress` done to total, if you declared a total.\n\n" +
	"If you were given a result schema, print it with --schema and give data that matches it with --data <json-file> (or --data - for stdin, with the report in a file). " +
	"Bad data is result_invalid with details.errors; nothing is recorded, so fix it and run again.\n\n" +
	"Run `ws llm machine result` for the verdicts, exit codes and BLOCKED."

// resultArgs wants exactly one argument, the verdict, and says where the
// report goes, since agents try it as a second argument.
func resultArgs(cmd *cobra.Command, args []string) error {
	if schemaOnly, _ := cmd.Flags().GetBool("schema"); schemaOnly {
		return nil
	}
	switch len(args) {
	case 1:
		return nil
	case 0:
		return usageErrorf("%s needs a verdict such as PASS or FAIL; pass the report with --file PATH or --file - (stdin)", commandName(cmd))
	}
	return usageErrorf("%s takes exactly one verdict, got %d arguments; pass the report with --file PATH or --file - (stdin)", commandName(cmd), len(args))
}

func (a *App) newMachineResultCmd() *cobra.Command {
	var file, data string
	var schema bool
	cmd := &cobra.Command{
		Use:   "result <VERDICT> [--file <PATH> | --file -] [--data <PATH> | --data -] | --schema",
		Short: "Record your verdict and report for the agent that started you",
		Long:  resultLong,
		Example: "  printf 'Counted to 10\\n' | ws machine result PASS --file -\n" +
			"  ws machine result FAIL --file .ws-out/report.md\n" +
			"  ws machine result PASS --file .ws-out/report.md --data .ws-out/result.json\n" +
			"  ws machine result --schema",
		Args: resultArgs,
		RunE: runE(a.withConfig(func(_ *cobra.Command, args []string) error {
			if schema {
				return a.runMachineResultSchema()
			}
			return a.runMachineResult(args[0], file, data)
		})),
	}
	cmd.Flags().StringVar(&file, "file", "", "copy this file as the report; - reads it from stdin")
	cmd.Flags().StringVar(&data, "data", "", "structured result data: a JSON file, or - for stdin; it must match your result schema")
	cmd.Flags().BoolVar(&schema, "schema", false, "print the result schema you were spawned with, and record nothing")
	return cmd
}

// runMachineResult records the caller's verdict and report under its root,
// and prints the result as it now reads back.
func (a *App) runMachineResult(verdict, file, dataSource string) error {
	caller, err := a.caller()
	if err != nil {
		return err
	}
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	root := machine.Root(list, caller)
	v, err := machine.NormalizeVerdict(verdict)
	if err != nil {
		return newError(codeResultInvalid, err)
	}
	if v == machine.VerdictBlocked {
		if err = a.checkBlocked(caller, root, file); err != nil {
			return err
		}
	}
	store := machine.NewStore(a.paths.State)
	rec, err := store.Read(root, caller)
	if err != nil {
		return fmt.Errorf("reading %s's machine record: %w", caller, err)
	}
	if err = checkInputs(rec.Spawn, v, file, dataSource); err != nil {
		return err
	}
	report, err := a.readReport(file)
	if err != nil {
		return err
	}
	data, schemaSHA, err := a.checkResultData(store, root, caller, v, dataSource)
	if err != nil {
		return err
	}
	result := &machine.Result{
		Verdict:      v,
		Ancestors:    machine.Ancestors(list, caller),
		RecordedAt:   a.now().UTC().Truncate(time.Second),
		SchemaSHA256: schemaSHA,
	}
	if err = store.WriteResultData(root, caller, result, report, data); err != nil {
		return fmt.Errorf("recording %s's result: %w", caller, err)
	}
	a.recordStructured(caller, v, data, resultDataPath(store, root, caller), schemaSHA)
	if err = a.completeProgress(store, root, caller, machine.OutcomeOf(rec.Spawn, v)); err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't finish %s's progress: %v", caller, err))
	}
	rec, err = store.Read(root, caller)
	if err != nil {
		return fmt.Errorf("reading %s's machine record: %w", caller, err)
	}
	info := resultInfo(&rec)
	if info == nil {
		return fmt.Errorf("reading back %s's result: none recorded", caller)
	}
	a.announceResult(machine.Ancestors(list, caller), caller, info, v, report)
	return a.writeJSON(machineResultJSON{ID: caller, Root: root, Role: optional(rec.Role()), Result: *info, Warnings: a.warnings()})
}

// checkInputs refuses a verdict outside the role's lists, and both the report
// and the data on stdin.
func checkInputs(spawn *machine.Spawn, v, file, dataSource string) error {
	if spawn != nil && !spawn.Allows(v) {
		allowed := strings.Join(slices.Concat(spawn.Pass, spawn.Fail), ", ")
		return newError(codeResultInvalid, fmt.Errorf("verdict %s isn't one of role %s's: %s", v, spawn.Role, allowed))
	}
	if file == "-" && dataSource == "-" {
		return usageErrorf("--file - and --data - can't both read stdin")
	}
	return nil
}

// runMachineResultSchema prints the result schema the caller was spawned
// with, or null, and records nothing.
func (a *App) runMachineResultSchema() error {
	caller, err := a.caller()
	if err != nil {
		return err
	}
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	schema, err := machine.NewStore(a.paths.State).ReadSchema(machine.Root(list, caller), caller)
	if err != nil {
		return fmt.Errorf("reading %s's result schema: %w", caller, err)
	}
	out := struct {
		Schema json.RawMessage `json:"schema"`
	}{Schema: schema}
	return a.writeJSON(out)
}

// checkResultData reads and checks --data for caller's verdict v (design
// §5.2 steps 3-4). It returns the data to keep, nil when none was given, and
// the hash of the schema it matched, "" without one. A failure records
// nothing.
func (a *App) checkResultData(store *machine.Store, root, caller, v, source string) (data []byte, schemaSHA string, err error) {
	raw, err := store.ReadSchema(root, caller)
	if err != nil {
		return nil, "", fmt.Errorf("reading %s's result schema: %w", caller, err)
	}
	if source == "" {
		if raw != nil {
			return nil, "", resultErrors(errors.New("this child has a result schema; give data that matches it with --data"),
				[]machine.SchemaError{{Message: "no --data given; print the schema with `ws machine result --schema`"}})
		}
		return nil, "", nil
	}
	if data, err = a.readResultData(source); err != nil {
		return nil, "", err
	}
	if raw == nil {
		if !json.Valid(data) {
			return nil, "", resultErrors(errors.New("the data is not valid JSON"), []machine.SchemaError{{Message: "not JSON"}})
		}
		return data, "", nil
	}
	schema, err := machine.CompileSchema(raw)
	if err != nil {
		return nil, "", fmt.Errorf("compiling %s's result schema: %w", caller, err)
	}
	if errs := machine.ValidateData(schema, data); len(errs) > 0 {
		return nil, "", resultErrors(fmt.Errorf("the data doesn't match the result schema (%d problems)", len(errs)), errs)
	}
	if err = checkVerdictMatch(raw, data, v); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return data, hex.EncodeToString(sum[:]), nil
}

// resultErrors is result_invalid carrying errs as details.errors.
func resultErrors(err error, errs []machine.SchemaError) *cliError {
	ce := newError(codeResultInvalid, err)
	ce.details = map[string]any{"errors": errs}
	return ce
}

// checkVerdictMatch is result_mismatch when the schema's top-level
// properties.verdict exists and data has a different verdict than v.
func checkVerdictMatch(rawSchema, data []byte, v string) error {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(rawSchema, &schema); err != nil {
		return fmt.Errorf("decoding the result schema: %w", err)
	}
	if _, ok := schema.Properties["verdict"]; !ok {
		return nil
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return newError(codeResultInvalid, fmt.Errorf("decoding the data: %w", err))
	}
	fields, _ := doc.(map[string]any)
	got, ok := fields["verdict"].(string)
	if !ok || got == v {
		return nil
	}
	return newError(codeResultMismatch, fmt.Errorf("the data's verdict %q isn't the verdict %s you are recording", got, v))
}

// readResultData reads --data: - is a.stdin, anything else a file. Over
// maxResultData is message_too_large; unreadable or empty is result_invalid.
func (a *App) readResultData(source string) ([]byte, error) {
	src := a.stdin
	if source != "-" {
		f, err := os.Open(source)
		if err != nil {
			return nil, newError(codeResultInvalid, fmt.Errorf("reading the data: %w", err))
		}
		defer func() { _ = f.Close() }()
		src = f
	}
	data, err := io.ReadAll(io.LimitReader(src, maxResultData+1))
	if err != nil {
		return nil, newError(codeResultInvalid, fmt.Errorf("reading the data: %w", err))
	}
	switch {
	case len(data) > maxResultData:
		return nil, newError(codeMessageTooLarge, fmt.Errorf("the data is over %d bytes", maxResultData))
	case len(bytes.TrimSpace(data)) == 0:
		return nil, newError(codeResultInvalid, errors.New("the data is empty"))
	}
	return data, nil
}

// recordStructured appends data's structured_result event to caller's
// transcript; a failure is a warning, since the result is already kept.
func (a *App) recordStructured(caller, verdict string, data []byte, dataPath, schemaSHA string) {
	if data == nil {
		return
	}
	if err := a.appendStructuredResult(caller, verdict, data, dataPath, schemaSHA); err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't add %s's structured result to its transcript: %v", caller, err))
	}
}

// appendStructuredResult adds a structured_result event to caller's
// transcript when it has one (design §5.2).
func (a *App) appendStructuredResult(caller, verdict string, data []byte, dataPath, schemaSHA string) error {
	path := runner.FilesFor(a.paths.State, caller).Transcript()
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("checking the transcript: %w", err)
	}
	tr, err := agent.OpenTranscript(path, nil)
	if err != nil {
		return fmt.Errorf("opening the transcript: %w", err)
	}
	payload := map[string]any{"verdict": verdict}
	// Only small data without strings goes inline. This process doesn't hold
	// the runner's redactor, so a string could carry a secret the transcript
	// would then show; data with strings is referenced by its file instead
	// (design §3.3).
	if len(data) <= maxInlineData && !hasString(data) {
		payload["data"] = json.RawMessage(data)
	} else {
		payload["data_file"] = dataPath
	}
	if schemaSHA != "" {
		payload["schema"] = "sha256:" + schemaSHA
	}
	werr := tr.Write(agent.Event{Time: a.now().UTC(), Kind: agent.KindStructuredResult, Payload: payload})
	if cerr := tr.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// hasString reports whether the JSON in data holds a string value, or does
// not decode (then it is kept out of the transcript too).
func hasString(data []byte) bool {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return true
	}
	return anyString(v)
}

func anyString(v any) bool {
	switch x := v.(type) {
	case string:
		return true
	case []any:
		return slices.ContainsFunc(x, anyString)
	case map[string]any:
		for _, e := range x {
			if anyString(e) {
				return true
			}
		}
	}
	return false
}

// errBlockedNotRun is the refusal of BLOCKED outside a loop run's own verdict.
var errBlockedNotRun = errors.New("BLOCKED is only for a loop run's own verdict; record FAIL instead")

// checkBlocked allows caller to record BLOCKED only as a loop run's root,
// with the question in file (ADR 0057).
func (a *App) checkBlocked(caller, root, file string) error {
	if root != caller {
		return newError(codeResultInvalid, errBlockedNotRun)
	}
	_, found, err := a.loopData.ReadRunMark(caller)
	if err != nil {
		return fmt.Errorf("reading %s's run mark: %w", caller, err)
	}
	if !found {
		return newError(codeResultInvalid, errBlockedNotRun)
	}
	if file == "" {
		return newError(codeResultInvalid, errors.New("BLOCKED needs --file with your question"))
	}
	return nil
}

// announceResult sends the result message to the parent, and a BLOCKED result
// also tells the person its question (notifications design §7).
func (a *App) announceResult(ancestors []string, caller string, info *machineResultInfoJSON, verdict string, question []byte) {
	a.sendResultMessage(ancestors, caller, info)
	if verdict == machine.VerdictBlocked {
		a.reportBlockedLoop(caller, question)
	}
}

// reportBlockedLoop tells the person that loop run caller ended BLOCKED, with
// its question as the body (notifications design §7). Nothing else holds the question for the
// Inbox, so a daemon that is down is started. The result is recorded already, so a daemon that
// can't be reached is one warning, and the exit status doesn't change.
func (a *App) reportBlockedLoop(caller string, question []byte) {
	if a.dialMail == nil {
		return
	}
	mark, _, err := a.loopData.ReadRunMark(caller)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't report that %s is blocked: %v", caller, err))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), resultMessageTimeout)
	defer cancel()
	client, err := a.dialMail(ctx, true)
	if err == nil {
		_, err = client.MailReport(ctx, mailapi.ReportRequest{
			Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: caller},
			Type:   mailapi.ItemLoopBlocked,
			Title:  fmt.Sprintf("Loop %s is blocked", mark.Loop),
			Body:   reportBody(question),
			Loop:   mark.Loop,
		})
	}
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't report that loop %s is blocked: %v", mark.Loop, err))
	}
}

// reportBody is question as a message body: cut to the body limit, on a
// character boundary.
func reportBody(question []byte) string {
	if len(question) <= mail.MaxBodyBytes {
		return string(question)
	}
	n := mail.MaxBodyBytes
	for n > 0 && !utf8.RuneStart(question[n]) {
		n--
	}
	return string(question[:n])
}

// readReport reads --file: "" is no report (nil, nil); "-" is a.stdin;
// anything else the file. Empty, over machine.MaxReportSize, or
// unreadable is result_invalid.
func (a *App) readReport(file string) ([]byte, error) {
	if file == "" {
		return nil, nil
	}
	src := a.stdin
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return nil, newError(codeResultInvalid, fmt.Errorf("reading the report: %w", err))
		}
		defer f.Close()
		src = f
	}
	report, err := io.ReadAll(io.LimitReader(src, machine.MaxReportSize+1))
	if err != nil {
		return nil, newError(codeResultInvalid, fmt.Errorf("reading the report: %w", err))
	}
	switch {
	case len(report) == 0:
		return nil, newError(codeResultInvalid, errors.New("the report is empty"))
	case len(report) > machine.MaxReportSize:
		return nil, newError(codeResultInvalid, fmt.Errorf("the report is over %d bytes", machine.MaxReportSize))
	}
	return report, nil
}

// machineChild is ws list's workspace with its role and result from store.
// A record that can't be read is a warning, and leaves both null.
func (a *App) machineChild(store *machine.Store, root string, list []workspace.Workspace, ws *listWorkspaceJSON, remote []remoteChild) machineChildJSON {
	out := machineChildJSON{listWorkspaceJSON: *ws}
	rec, err := store.Read(root, *ws.ID)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't read %s's machine record: %v", *ws.ID, err))
		return out
	}
	out.Role = optional(rec.Role())
	out.Result = resultInfo(&rec)
	out.Progress, out.Rollup = a.childProgress(store, root, list, *ws.ID, remote)
	return out
}

// completeProgress finishes the caller's declared steps once it has passed,
// so a finished task doesn't sit at 3 of 4 (ADR 0077). Any other outcome
// leaves the record as it was.
func (a *App) completeProgress(store *machine.Store, root, caller string, outcome machine.Outcome) error {
	if outcome != machine.OutcomePass {
		return nil
	}
	p, err := store.ReadProgress(root, caller)
	if err != nil {
		return fmt.Errorf("reading %s's progress: %w", caller, err)
	}
	if p == nil || !p.Complete() {
		return nil
	}
	p.UpdatedAt = a.now().UTC().Truncate(time.Second)
	if err = store.WriteProgress(root, caller, p); err != nil {
		return fmt.Errorf("recording %s's progress: %w", caller, err)
	}
	return nil
}

// resultDataPath is the path of caller's stored result.json, or "" when it
// can't be read.
func resultDataPath(store *machine.Store, root, caller string) string {
	rec, err := store.Read(root, caller)
	if err != nil {
		return ""
	}
	return rec.DataPath
}

// resultMessageTimeout bounds the append of the result message.
const resultMessageTimeout = 10 * time.Second

// resultMessageJSON is the data of a result message (design §4.2).
type resultMessageJSON struct {
	Verdict  string          `json:"verdict"`
	Outcome  string          `json:"outcome"`
	Report   *string         `json:"report"`
	Data     json.RawMessage `json:"data"`
	DataFile *string         `json:"data_file"`
}

// sendResultMessage sends a result message from caller to its parent, the
// first of ancestors, through the daemon's mail service once the result is
// recorded. A workspace with no parent sends none. The result is already
// recorded, and a daemon that is down is no reason to fail it, so a message
// that can't be stored is one warning, not a failure; no daemon is started for it.
func (a *App) sendResultMessage(ancestors []string, caller string, info *machineResultInfoJSON) {
	if a.dialMail == nil || len(ancestors) == 0 {
		return
	}
	data, err := json.Marshal(resultMessageJSON{Verdict: info.Verdict, Outcome: info.Outcome, Report: info.Report, Data: info.Data, DataFile: info.DataFile})
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't encode the result message for %s: %v", ancestors[0], err))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), resultMessageTimeout)
	defer cancel()
	client, err := a.dialMail(ctx, false)
	if err == nil {
		_, err = client.MailSend(ctx, mailapi.SendRequest{
			Caller:  mailapi.Caller{Kind: mailapi.KindAgent, Workspace: caller},
			To:      relationParent,
			Kind:    string(mail.KindResult),
			Subject: fmt.Sprintf("%s recorded verdict %s", caller, info.Verdict),
			Data:    data,
		})
	}
	if err != nil && !isDaemonDown(err) { // no daemon, no child to deliver to: the verdict is what the parent reads (design §4.11)
		a.warned = append(a.warned, fmt.Sprintf("couldn't send the result message for %s: %v", ancestors[0], err))
	}
}
