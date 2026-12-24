package claude

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/bobcob7/workspaces/internal/ptyproc"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// TEMPORARY probe: what a program on a pseudoconsole reads for a bracketed
// paste in each console mode, and what reaches us of what it draws.
func TestProbeConsoleChild(t *testing.T) {
	mode := os.Getenv("WS_PROBE_CHILD")
	if mode == "" {
		t.Skip("child only")
	}
	in, out := windows.Handle(os.Stdin.Fd()), windows.Handle(os.Stdout.Fd())
	var before, outMode uint32
	_ = windows.GetConsoleMode(in, &before)
	_ = windows.GetConsoleMode(out, &outMode)
	_ = windows.SetConsoleMode(out, outMode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	raw := before &^ (windows.ENABLE_LINE_INPUT | windows.ENABLE_ECHO_INPUT | windows.ENABLE_PROCESSED_INPUT)
	switch mode {
	case "rawvt":
		_ = windows.SetConsoleMode(in, raw|windows.ENABLE_VIRTUAL_TERMINAL_INPUT)
	case "raw":
		_ = windows.SetConsoleMode(in, raw&^windows.ENABLE_VIRTUAL_TERMINAL_INPUT)
	}
	var now uint32
	_ = windows.GetConsoleMode(in, &now)
	fmt.Printf("\x1b[?2004h\x1b[2mDIMTEXT\x1b[0m \x1b[7mREV\x1b[27m\x1b[2mfaint\x1b[22m\r\nMODE before=%#x now=%#x\r\nREADY\r\n", before, now)
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		fmt.Printf("\r\nGOT %x.\r\n", buf[:n])
		if err != nil {
			return
		}
	}
}

func TestProbeConsole(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	message := pasteStart + "a\nb\tc ~ é" + pasteEnd
	look := func(name, path string, args, extra []string) {
		p, err := ptyproc.Start(ptyproc.Spec{Path: path, Args: args, Env: append(os.Environ(), extra...), Cols: ptyCols, Rows: ptyRows})
		require.NoError(t, err)
		var mu sync.Mutex
		var got bytes.Buffer
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := p.Read(buf)
				mu.Lock()
				got.Write(buf[:n])
				mu.Unlock()
				if err != nil {
					return
				}
			}
		}()
		show := func(when string) {
			mu.Lock()
			defer mu.Unlock()
			t.Logf("%s %s: %s", name, when, strconv.Quote(got.String()))
			got.Reset()
		}
		time.Sleep(3 * time.Second)
		show("start")
		_, _ = p.Write([]byte(message))
		time.Sleep(2 * time.Second)
		show("after paste")
		_, _ = p.Write([]byte("\r"))
		time.Sleep(2 * time.Second)
		show("after enter")
		_ = p.Close()
	}
	for _, mode := range []string{"cooked", "raw", "rawvt"} {
		look(mode, exe, []string{"-test.run=^TestProbeConsoleChild$", "-test.v"}, []string{"WS_PROBE_CHILD=" + mode})
	}
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	look("node-setRawMode", node, []string{"-e", `process.stdin.setRawMode(true);process.stdout.write('READY\n');process.stdin.on('data',d=>process.stdout.write('\nGOT '+d.toString('hex')+'.\n'))`}, nil)
}
