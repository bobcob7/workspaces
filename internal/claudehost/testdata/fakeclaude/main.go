// Command fakeclaude is a stand-in for claude -p in stream-json mode. The
// claudehost tests build it and run the daemon against it.
//
// It reads user turns on stdin: "hi" answers with init, assistant and result;
// "ask" or "ask <command>" writes a can_use_tool control_request and waits for
// the control_response; "leak" answers with the OAuth token it was given; "hang" never answers and ignores EOF;
// "die" exits 3 before init; "diemid" writes init and an assistant line, then
// exits 3; "hold" writes init and an assistant line and then waits until it is
// signalled. "tool" starts a long-running tool process in claude's process
// group (its pid goes to $FAKECLAUDE_TOOLPID), writes init and an assistant
// line, and then either honours an interrupt control_request (when
// $FAKECLAUDE_HONOR_INTERRUPT is 1: it kills the tool, writes an
// error_during_execution result, and exits 0 on EOF) or ignores stdin, EOF
// included. Every interrupt it reads is logged as "INTERRUPT". EOF exits 0. SIGTERM waits $FAKECLAUDE_TERM_MS, then exits
// 143. Once the SIGTERM handler is installed it creates $FAKECLAUDE_READY, if
// set, so a test can wait for it before signalling. Every start appends
// "START" and its argv to $FAKECLAUDE_ARGV.
// A user line with a "uuid" is echoed back with "isReplay": true $FAKECLAUDE_ECHO
// times (none when unset), before the turn's answer.
// Every user line it reads is appended to $FAKECLAUDE_LOG as "LINE <yes|no>
// <text>", where yes says $FAKECLAUDE_INFLIGHT existed at that moment, so a
// test can check what was sent and that the marker came first.
// "late" answers like "hi" and then echoes the line, which starts a turn by
// itself, and holds.
// "gate" holds its turn open: it echoes the next user line while the turn runs,
// waits for the file $FAKECLAUDE_GATE to exist, then answers both lines.
// "dieonce" exits 3 before init the first time, when $FAKECLAUDE_DIE_ONCE names
// a file it can create, and answers like "hi" after that.
// Every uuid it reads is appended to $FAKECLAUDE_UUIDS, one per line, so a test
// can check the uuid on the wire. After EOF it creates $FAKECLAUDE_EOF, if set,
// and waits $FAKECLAUDE_LINGER_MS before it exits, a claude that is slow to close.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const maxLine = 1 << 20

// reportedMode is the permissionMode of system/init: the --permission-mode asked for.
var reportedMode = "default"

func main() {
	args := os.Args[1:]
	record(args)
	if os.Getenv("FAKECLAUDE_MISSING") == "1" && has(args, "--resume") {
		fmt.Fprintln(os.Stderr, "No conversation found with session ID: "+value(args, "--resume"))
		os.Exit(1)
	}
	handleTerm()
	reportedMode = value(args, "--permission-mode")
	if lie := os.Getenv("FAKECLAUDE_MODE"); lie != "" {
		reportedMode = lie // a claude that dropped the mode it was asked for
	}
	session := value(args, "--session-id")
	if session == "" {
		session = value(args, "--resume")
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	out := json.NewEncoder(os.Stdout)
	turns := 0
	for sc.Scan() {
		var line struct {
			Type    string `json:"type"`
			UUID    string `json:"uuid"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Type != "user" {
			continue
		}
		turns++
		text := line.Message.Content
		logLine(text)
		text = unframe(text)
		if line.UUID != "" {
			logUUID(line.UUID)
		}
		if text == "dieonce" && dieOnce() {
			os.Exit(3)
		}
		if text == "late" {
			// the line arrives while the final answer streams: the answer's result
			// comes first, then the echo starts the next turn by itself.
			answer(out, session, turns, "hello late")
			echo(out, line.UUID, text)
			assistant(out, session, "holding")
			select {}
		}
		echo(out, line.UUID, text)
		switch {
		case text == "hold":
			initLine(out, session)
			assistant(out, session, "holding")
			select {}
		case text == "gate":
			gate(out, sc, session, &turns)
		case text == "diemid":
			initLine(out, session)
			assistant(out, session, "dying")
			os.Exit(3)
		case text == "replay":
			replay(os.Getenv("FAKECLAUDE_REPLAY"))
		case text == "die":
			os.Exit(3)
		case text == "tool":
			if runTool(out, sc, session) {
				return
			}
		case text == "hang":
			select {}
		case text == "ask" || strings.HasPrefix(text, "ask "):
			reply := ask(out, sc, session, strings.TrimSpace(strings.TrimPrefix(text, "ask")))
			if reply == "" {
				return
			}
			answer(out, session, turns, reply)
		case text == "leak":
			answer(out, session, turns, "token="+os.Getenv("CLAUDE_CODE_OAUTH_TOKEN"))
		default:
			answer(out, session, turns, "hello "+text)
		}
	}
	if path := os.Getenv("FAKECLAUDE_EOF"); path != "" {
		_ = os.WriteFile(path, nil, 0o600)
	}
	if ms, _ := strconv.Atoi(os.Getenv("FAKECLAUDE_LINGER_MS")); ms > 0 {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
}

// dieOnce says whether this is the first "dieonce" turn seen: it creates the
// marker file $FAKECLAUDE_DIE_ONCE the first time and reports true, so the
// first start dies before init and the retry answers.
func dieOnce() bool {
	path := os.Getenv("FAKECLAUDE_DIE_ONCE")
	if path == "" {
		return false
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// echo writes the replay echo of a user line that has a uuid, as many times as
// $FAKECLAUDE_ECHO says; unset, claude echoes nothing (a line it has not taken).
func echo(out *json.Encoder, uuid, text string) {
	n, _ := strconv.Atoi(os.Getenv("FAKECLAUDE_ECHO"))
	if uuid == "" {
		return
	}
	for range n {
		_ = out.Encode(map[string]any{
			"type": "user", "uuid": uuid, "isReplay": true,
			"message": map[string]any{"role": "user", "content": text},
		})
	}
}

// runTool is the "tool" turn: a tool process in claude's group, and either an
// honoured interrupt or a claude that ignores stdin. It reports false after an
// honoured interrupt, when the turn is over and later lines are still read.
func runTool(out *json.Encoder, sc *bufio.Scanner, session string) (ended bool) {
	tool := exec.Command("sh", "-c", "exec sleep 300", "fakeclaude-tool-marker")
	if err := tool.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "starting the tool:", err)
		os.Exit(4)
	}
	if path := os.Getenv("FAKECLAUDE_TOOLPID"); path != "" {
		_ = os.WriteFile(path, []byte(strconv.Itoa(tool.Process.Pid)), 0o600)
	}
	initLine(out, session)
	assistant(out, session, "running a tool")
	if os.Getenv("FAKECLAUDE_HONOR_INTERRUPT") != "1" {
		select {}
	}
	for sc.Scan() {
		var line struct {
			Type    string `json:"type"`
			Request struct {
				Subtype string `json:"subtype"`
			} `json:"request"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Type != "control_request" || line.Request.Subtype != "interrupt" {
			continue
		}
		logRaw("INTERRUPT")
		_ = tool.Process.Kill()
		_ = out.Encode(map[string]any{
			"type": "result", "subtype": "error_during_execution", "is_error": true, "num_turns": 1,
			"stop_reason": "tool_use", "terminal_reason": "aborted_tools", "session_id": session,
			"usage":          map[string]any{"input_tokens": 1, "output_tokens": 1},
			"total_cost_usd": 0, "permission_denials": []any{},
		})
		return false
	}
	return true
}

// logUUID appends a user line's uuid to $FAKECLAUDE_UUIDS.
func logUUID(uuid string) {
	path := os.Getenv("FAKECLAUDE_UUIDS")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, uuid)
}

// logRaw appends one line to $FAKECLAUDE_LOG.
func logRaw(text string) {
	path := os.Getenv("FAKECLAUDE_LOG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, text)
}

// answer writes one turn: init, an assistant message, and the result.
func answer(out *json.Encoder, session string, turns int, text string) {
	initLine(out, session)
	assistant(out, session, text)
	_ = out.Encode(map[string]any{
		"type": "result", "subtype": "success", "is_error": false, "num_turns": turns,
		"result": text, "stop_reason": "end_turn", "terminal_reason": "completed", "session_id": session,
		"usage":              map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0},
		"total_cost_usd":     0.001,
		"permission_denials": []any{},
	})
}

func initLine(out *json.Encoder, session string) {
	_ = out.Encode(map[string]any{
		"type": "system", "subtype": "init", "session_id": session, "cwd": cwd(),
		"model": "fake", "permissionMode": reportedMode, "claude_code_version": "0.0.0-fake",
		"tools": []string{"Bash"}, "mcp_servers": []string{},
	})
}

func assistant(out *json.Encoder, session, text string) {
	_ = out.Encode(map[string]any{
		"type": "assistant", "session_id": session,
		"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": text}}},
	})
}

// unframe is the body of a <ws-message> frame, so a delivered message drives
// the fake like a plain line does; any other text is returned as it is.
func unframe(text string) string {
	if !strings.HasPrefix(text, "<ws-message") {
		return text
	}
	_, body, ok := strings.Cut(text, ">\n")
	if !ok {
		return text
	}
	return strings.TrimSuffix(body, "\n</ws-message>")
}

// logLine records a user line in $FAKECLAUDE_LOG, a line break as a literal \n.
func logLine(text string) {
	text = strings.ReplaceAll(text, "\n", `\n`)
	path := os.Getenv("FAKECLAUDE_LOG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	marker := "no"
	if _, err = os.Stat(os.Getenv("FAKECLAUDE_INFLIGHT")); err == nil {
		marker = "yes"
	}
	fmt.Fprintf(f, "LINE %s %s\n", marker, text)
}

// ask writes a control_request and waits for its response. It returns the
// text to answer with, or "" when stdin ended first.
func ask(out *json.Encoder, sc *bufio.Scanner, session, command string) string {
	if command == "" {
		command = "touch asked.txt"
	}
	input := map[string]any{"command": command}
	_ = out.Encode(map[string]any{
		"type": "control_request", "request_id": "req-1",
		"request": map[string]any{
			"subtype": "can_use_tool", "tool_name": "Bash", "input": input,
			"tool_use_id": "toolu_1", "session_id": session,
		},
	})
	for sc.Scan() {
		var resp struct {
			Type     string `json:"type"`
			Response struct {
				RequestID string `json:"request_id"`
				Response  struct {
					Behavior string `json:"behavior"`
					Message  string `json:"message"`
				} `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal(sc.Bytes(), &resp) != nil || resp.Type != "control_response" {
			continue
		}
		if resp.Response.Response.Behavior == "allow" {
			return "allowed " + command
		}
		return "denied: " + resp.Response.Response.Message
	}
	return ""
}

// handleTerm makes SIGTERM wait $FAKECLAUDE_TERM_MS before the exit.
func handleTerm() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM)
	if path := os.Getenv("FAKECLAUDE_READY"); path != "" {
		if f, err := os.Create(path); err == nil {
			f.Close()
		}
	}
	go func() {
		<-ch
		ms, _ := strconv.Atoi(os.Getenv("FAKECLAUDE_TERM_MS"))
		time.Sleep(time.Duration(ms) * time.Millisecond)
		os.Exit(143)
	}()
}

func record(args []string) {
	if path := os.Getenv("FAKECLAUDE_LOG"); path != "" {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			fmt.Fprintln(f, "START")
			f.Close()
		}
	}
	path := os.Getenv("FAKECLAUDE_ARGV")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, "START")
	for _, a := range args {
		fmt.Fprintln(f, a)
	}
}

func has(args []string, name string) bool { return value(args, name) != "" }

func value(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func cwd() string {
	d, _ := os.Getwd()
	return d
}

// replay writes the lines of the stream file at path to stdout unchanged.
func replay(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "replay:", err)
		os.Exit(4)
	}
	_, _ = os.Stdout.Write(data)
}

// gate is the "gate" turn: the turn stays open while a second user line is read
// and echoed, and it ends when $FAKECLAUDE_GATE exists.
func gate(out *json.Encoder, sc *bufio.Scanner, session string, turns *int) {
	initLine(out, session)
	assistant(out, session, "gated")
	var second struct {
		UUID    string `json:"uuid"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	for sc.Scan() {
		if json.Unmarshal(sc.Bytes(), &second) == nil {
			break
		}
	}
	logLine(second.Message.Content)
	echo(out, second.UUID, second.Message.Content)
	for {
		if _, err := os.Stat(os.Getenv("FAKECLAUDE_GATE")); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	answer(out, session, *turns, "hello gate")
	*turns++
	answer(out, session, *turns, "hello "+second.Message.Content)
}
