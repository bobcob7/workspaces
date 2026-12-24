package claude

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// maxInstructionsBytes is the largest --append-system-prompt-file ws reads.
const maxInstructionsBytes = 65536

// The options of claude that append to its system prompt.
const (
	appendPromptFlag     = "--append-system-prompt"
	appendPromptFileFlag = "--append-system-prompt-file"
)

// ErrInstructionsArg means an appended system prompt among the caller's
// arguments can't be taken.
var ErrInstructionsArg = errors.New("--append-system-prompt through ws takes a text, and --append-system-prompt-file a regular file of at most 64 KiB where ws adds its own instructions")

// appendInstructions returns the option that appends opts.Instructions to
// claude's system prompt, "" when there are none, and the caller's args to
// pass after it. Without instructions of ws's, args are returned unchanged.
// Otherwise the caller's own texts are taken out of args, since claude keeps
// only the last of a repeated option, and joined after ws's in
// opts.InstructionsFile: a file's content then never shows in claude's
// arguments, which other users can read and ws logs and puts in errors, and
// can't pass the system's limit on one argument.
func appendInstructions(opts *StartOptions, args []string) (option string, rest []string, err error) {
	if opts.Instructions == "" {
		return "", args, nil
	}
	appended, rest, err := splitInstructions(args, instructionsReader(opts.Dir))
	if err != nil {
		return "", nil, err
	}
	if appended == "" {
		return appendPromptFlag + "=" + opts.Instructions, rest, nil
	}
	if opts.InstructionsFile == "" {
		return "", nil, errors.New("no file to put the appended system prompt in")
	}
	if err := os.WriteFile(opts.InstructionsFile, []byte(joinInstructions(opts.Instructions, appended)), 0o600); err != nil {
		return "", nil, fmt.Errorf("writing the appended system prompt: %w", err)
	}
	return appendPromptFileFlag + "=" + opts.InstructionsFile, rest, nil
}

// splitInstructions removes --append-system-prompt and
// --append-system-prompt-file (as "--flag v" or "--flag=v") before any "--"
// from args, and returns their texts joined by blank lines, in order, and the
// rest of args. readFile reads a named file.
func splitInstructions(args []string, readFile func(string) ([]byte, error)) (text string, rest []string, err error) {
	wanted := ""
	rest = make([]string, 0, len(args))
	for i, arg := range args {
		var flag, value string
		name, after, hasValue := strings.Cut(arg, "=")
		switch {
		case wanted != "":
			flag, value, wanted = wanted, arg, ""
		case arg == "--":
			return text, append(rest, args[i:]...), nil
		case arg == appendPromptFlag || arg == appendPromptFileFlag:
			wanted = arg
			continue
		case hasValue && (name == appendPromptFlag || name == appendPromptFileFlag):
			flag, value = name, after
		default:
			rest = append(rest, arg)
			continue
		}
		if flag == appendPromptFileFlag {
			data, err := readFile(value)
			if err != nil {
				return "", nil, fmt.Errorf("%w: %w", ErrInstructionsArg, err)
			}
			value = string(data)
		}
		text = joinInstructions(text, value)
	}
	if wanted != "" {
		return "", nil, fmt.Errorf("%w: no value after %s", ErrInstructionsArg, wanted)
	}
	return text, rest, nil
}

// joinInstructions is a and b with a blank line between them, or the one that
// isn't empty.
func joinInstructions(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "\n\n" + b
}

// instructionsReader reads a regular file of at most maxInstructionsBytes,
// taking a relative path from dir, as claude running there would.
func instructionsReader(dir string) func(string) ([]byte, error) {
	return func(path string) (data []byte, err error) {
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		// O_NONBLOCK so that opening a FIFO doesn't wait for a writer.
		f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return nil, err
		}
		defer func() { err = errors.Join(err, f.Close()) }()
		info, err := f.Stat()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s isn't a regular file", path)
		}
		data, err = io.ReadAll(io.LimitReader(f, maxInstructionsBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxInstructionsBytes {
			return nil, fmt.Errorf("%s is over %d bytes", path, maxInstructionsBytes)
		}
		return data, nil
	}
}
