//go:build !windows

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func startTestShell(t *testing.T, cols, rows int) *Terminal {
	t.Helper()
	term, err := StartTerminal(context.Background(), Shell{Command: []string{"sh"}, Env: []string{"PS1=> "}}, cols, rows)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	return term
}

func TestTerminalShell(t *testing.T) {
	term := startTestShell(t, 40, 10)
	term.SendText("echo he\"\"llo\r")
	waitForText(t, term, "hello")
	waitForText(t, term, "> ")
	if got := term.CurrentLine(); got != ">" {
		t.Fatalf("expected the prompt on the current line, got %q", got)
	}
}

func TestTerminalResize(t *testing.T) {
	term := startTestShell(t, 40, 10)
	if err := term.Resize(50, 12); err != nil {
		t.Fatal(err)
	}
	term.SendText("stty size\r")
	waitForText(t, term, "12 50")
	if cols, rows := term.Size(); cols != 50 || rows != 12 {
		t.Fatalf("expected 50x12, got %dx%d", cols, rows)
	}
}

func TestTerminalCtrlC(t *testing.T) {
	// Ctrl+C only interrupts the foreground program when the shell runs with
	// the pty as its controlling terminal.
	term := startTestShell(t, 40, 10)
	// Wait until the shell has run the command, so Ctrl+C reaches sleep and
	// not a shell that is still starting up on a slow machine.
	term.SendText("echo st\"\"arted; sleep 10\r")
	waitForText(t, term, "started")
	time.Sleep(100 * time.Millisecond)
	k, _ := ctrlKey("c")
	term.SendKey(k)
	// The terminal echoes input as it is typed, so the output can follow a
	// prompt on the same line. The marker is split so the echo of the command
	// does not match it.
	term.SendText("echo do\"\"ne\r")
	// Times out before sleep would end on its own.
	waitForText(t, term, "done")
}

func TestTerminalKeysFollowModes(t *testing.T) {
	// cat -v shows the bytes the keys send.
	term := startTestShell(t, 40, 10)
	term.SendText("cat -v\r")
	time.Sleep(200 * time.Millisecond)
	term.SendKey(uv.KeyPressEvent{Code: keyLeft.Code, Mod: uv.ModCtrl})
	term.SendKey(keyEnter)
	waitForText(t, term, "^[[1;5D")
}

func TestTerminalCloseTwice(t *testing.T) {
	term := startTestShell(t, 40, 10)
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTerminalNoEchoAfterExit(t *testing.T) {
	term := startTestShell(t, 40, 10)
	term.SendText("echo by\"\"e; exit\r")
	waitForText(t, term, "bye")
	time.Sleep(300 * time.Millisecond)
	term.SendText("typed after exit\r")
	time.Sleep(300 * time.Millisecond)
	if screen := strings.Join(term.Lines(), "\n"); strings.Contains(screen, "typed after exit") {
		t.Fatalf("expected nothing echoed after the shell exited, screen:\n%s", screen)
	}
}

func TestTerminalEnvOverridesShell(t *testing.T) {
	// Env commands set the environment, which wins over the shell's
	// settings, and COLORTERM is left as it is.
	t.Setenv("PS1", "custom$ ")
	t.Setenv("COLORTERM", "256color")
	term := startTestShell(t, 40, 10)
	term.SendText("echo [$COLORTERM] [$TERM]\r")
	waitForText(t, term, "[256color] [xterm-256color]")
	waitForText(t, term, "custom$ ")
}

func TestTerminalMissingShell(t *testing.T) {
	// Like ttyd did, a shell that isn't installed records an empty terminal.
	term, err := StartTerminal(context.Background(), Shell{Command: []string{"vhs-no-such-shell"}}, 40, 10)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	term.WaitReady(context.Background(), time.Second, time.Minute)
	term.SendText("echo hi\r")
	if err := term.Resize(50, 12); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(term.Lines(), ""); got != "" {
		t.Fatalf("expected an empty terminal, got %q", got)
	}
}

func TestTerminalQueries(t *testing.T) {
	term := newTerminal(80, 24)
	t.Cleanup(func() { _ = term.Close() })
	term.SetTheme(DefaultTheme)
	term.SetCellSize(10, 20)

	tests := []struct{ name, query, want string }{
		{"operating status", "\x1b[5n", "\x1b[0n"},
		{"size in cells", "\x1b[18t", "\x1b[8;24;80t"},
		{"size in pixels", "\x1b[14t", "\x1b[4;480;800t"},
		{"cell size", "\x1b[16t", "\x1b[6;20;10t"},
		{"palette color", "\x1b]4;1;?\x1b\\", "\x1b]4;1;rgb:d7d7/4e4e/6f6f\x1b\\"},
		{"set palette color", "\x1b]4;1;#010203\x1b\\\x1b]4;1;?\x07", "\x1b]4;1;rgb:0101/0202/0303\x1b\\"},
		{"reset palette color", "\x1b]104;1\x1b\\\x1b]4;1;?\x07", "\x1b]4;1;rgb:d7d7/4e4e/6f6f\x1b\\"},
		{"SGR", "\x1bP$qm\x1b\\", "\x1bP1$r0m\x1b\\"},
		{"scroll region", "\x1bP$qr\x1b\\", "\x1bP1$r1;24r\x1b\\"},
		{"set scroll region", "\x1b[2;5r\x1bP$qr\x1b\\", "\x1bP1$r2;5r\x1b\\"},
		{"cursor style", "\x1b[4 q\x1bP$q q\x1b\\", "\x1bP1$r4 q\x1b\\"},
		{"unknown setting", "\x1bP$qx\x1b\\", "\x1bP0$r\x1b\\"},
	}
	for _, tt := range tests {
		replies := make(chan string, 1)
		go func() {
			buf := make([]byte, 64)
			n, _ := term.emu.Read(buf)
			replies <- string(buf[:n])
		}()
		write(t, term, tt.query)
		select {
		case got := <-replies:
			if got != tt.want {
				t.Errorf("%s: expected %q, got %q", tt.name, tt.want, got)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s: no reply to %q", tt.name, tt.query)
		}
	}
}

func TestWideCharacterWrapAtRightMargin(t *testing.T) {
	// Full-width digits are double-width. With 10 columns, five digits fill a
	// row; the sixth must wrap instead of being dropped (issue #810).
	term := newTerminal(10, 2)
	write(t, term, "０１２３４５６")
	lines := term.Lines()
	if len(lines) < 2 {
		t.Fatalf("expected 2 lines, got %v", lines)
	}
	line0 := strings.TrimRight(lines[0], " ")
	line1 := strings.TrimRight(lines[1], " ")
	if line0 != "０１２３４" {
		t.Errorf("line 0: got %q, want ０１２３４", line0)
	}
	if line1 != "５６" {
		t.Errorf("line 1: got %q, want ５６", line1)
	}
}

func TestWideCharacterStartsInLastColumn(t *testing.T) {
	// A double-width character that would start in the last column wraps whole.
	term := newTerminal(4, 2)
	write(t, term, "abc世x")
	lines := term.Lines()
	if len(lines) < 2 {
		t.Fatalf("expected 2 lines, got %v", lines)
	}
	line0 := strings.TrimRight(lines[0], " ")
	line1 := strings.TrimRight(lines[1], " ")
	if line0 != "abc" || line1 != "世x" {
		t.Errorf("got lines %q and %q, want abc and 世x", line0, line1)
	}
}

func TestWideCharacterFillsLastTwoColumns(t *testing.T) {
	// A wide character filling the last two columns leaves pending wrap so the
	// next character appears on the following row.
	term := newTerminal(4, 2)
	write(t, term, "ab世x")
	lines := term.Lines()
	line0 := strings.TrimRight(lines[0], " ")
	line1 := strings.TrimRight(lines[1], " ")
	if line0 != "ab世" || line1 != "x" {
		t.Errorf("got lines %q and %q, want ab世 and x", line0, line1)
	}
}
