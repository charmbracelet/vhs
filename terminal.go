package main

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"log"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/xpty"
)

// Terminal is a shell running on a pseudo-terminal whose output is fed into a
// virtual terminal emulator.
type Terminal struct {
	// pty and cmd are nil when the shell could not be started.
	pty xpty.Pty
	emu *cvt.SafeEmulator
	cmd *exec.Cmd

	// lastOutput is when the shell last wrote, in Unix nanoseconds.
	lastOutput atomic.Int64

	mu sync.Mutex

	closeOnce sync.Once
	closeErr  error
	// scrollTop is the scrollback line at the top of the viewport while the
	// user has scrolled up, so new output doesn't move what is being viewed.
	scrollTop int
	scrolled  bool
	// lastInput is when input was last sent, used to restart cursor blink.
	lastInput time.Time
	// palette is the theme's ANSI colors, which OSC 104 restores.
	palette [16]color.Color
	// cellW and cellH are the size of a cell in pixels, for size reports.
	cellW, cellH int
	// margins are the scroll regions set with DECSTBM on the main and
	// alternate screens, as 1-based top and bottom rows, zero when unset.
	margins [2][2]int
}

// StartTerminal starts the given shell on a new pseudo-terminal of the given
// size.
func StartTerminal(ctx context.Context, shell Shell, cols, rows int) (*Terminal, error) {
	if len(shell.Command) == 0 {
		return nil, errors.New("no shell command")
	}

	t := newTerminal(cols, rows)

	cmd := exec.CommandContext(ctx, shell.Command[0], shell.Command[1:]...) //nolint:gosec
	if cmd.Err != nil {
		// Like ttyd did, record a terminal with nothing running in it.
		go io.Copy(io.Discard, t.emu) //nolint:errcheck
		log.Printf("could not find shell %s, recording an empty terminal: %v", shell.Command[0], cmd.Err)
		return t, nil //nolint:nilerr
	}
	// The environment, which Env commands set, overrides the shell's
	// settings, as it did with ttyd, which also set TERM.
	cmd.Env = slices.Concat(shell.Env, os.Environ(), []string{"TERM=xterm-256color"})

	pty, err := xpty.NewPty(cols, rows)
	if err != nil {
		_ = t.emu.Close()
		return nil, fmt.Errorf("could not create pty: %w", err)
	}
	if err := pty.Start(cmd); err != nil {
		_ = pty.Close()
		_ = t.emu.Close()
		return nil, fmt.Errorf("could not start shell %s: %w", shell.Command[0], err)
	}
	t.pty, t.cmd = pty, cmd
	// The shell has its own copy of the slave end. Keeping ours open would
	// keep echoing what is typed after the shell exits.
	if p, ok := pty.(*xpty.UnixPty); ok {
		_ = p.Slave().Close()
	}

	// Shell output to the emulator, and emulator replies and input to the
	// shell.
	go t.readOutput()
	go io.Copy(pty, t.emu) //nolint:errcheck

	return t, nil
}

// newTerminal returns a terminal emulator of the given size without a shell.
func newTerminal(cols, rows int) *Terminal {
	t := &Terminal{emu: cvt.NewSafeEmulator(cols, rows), lastInput: time.Now()}
	t.registerHandlers()
	return t
}

// readOutput feeds the shell's output to the emulator until the shell exits.
func (t *Terminal) readOutput() {
	buf := make([]byte, 32*1024) //nolint:mnd
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			if _, err := t.emu.Write(buf[:n]); err != nil {
				return
			}
			t.lastOutput.Store(time.Now().UnixNano())
		}
		if err != nil {
			return
		}
	}
}

// WaitReady waits until the shell has written something, its prompt, and
// then been quiet for the given time, so that what runs next doesn't depend
// on how fast it started. It gives up after timeout.
func (t *Terminal) WaitReady(ctx context.Context, quiet, timeout time.Duration) {
	if t.cmd == nil {
		return
	}
	deadline := time.After(timeout)
	tick := time.NewTicker(WaitTick)
	defer tick.Stop()
	for {
		if last := t.lastOutput.Load(); last != 0 && time.Since(time.Unix(0, last)) >= quiet {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-deadline:
			return
		case <-tick.C:
		}
	}
}

// registerHandlers adds what the emulator lacks compared to xterm.js, which
// VHS used to record with: replies to queries, palette changes, and
// overlines.
//
// The handlers run while the emulator is locked, so they use the emulator
// under the lock, and reply on its input pipe like its own handlers do.
func (t *Terminal) registerHandlers() {
	emu := t.emu.Emulator
	reply := func(s string) { _, _ = io.WriteString(emu.InputPipe(), s) }

	// Operating status report: xterm.js replies CSI 0 n, where the emulator
	// replies CSI ? 0 n.
	emu.RegisterCsiHandler('n', func(params ansi.Params) bool {
		if n, _, _ := params.Param(0, 0); n != 5 { //nolint:mnd
			return false
		}
		reply("\x1b[0n")
		return true
	})

	// Window size reports.
	emu.RegisterCsiHandler('t', func(params ansi.Params) bool {
		n, _, _ := params.Param(0, 0)
		t.mu.Lock()
		cellW, cellH := t.cellW, t.cellH
		t.mu.Unlock()
		switch {
		case n == 18: //nolint:mnd
			reply(fmt.Sprintf("\x1b[8;%d;%dt", emu.Height(), emu.Width()))
		case cellW == 0:
			return false
		case n == 14: //nolint:mnd
			if second, _, _ := params.Param(1, 0); second != 2 {
				reply(fmt.Sprintf("\x1b[4;%d;%dt", emu.Height()*cellH, emu.Width()*cellW))
			}
		case n == 16: //nolint:mnd
			reply(fmt.Sprintf("\x1b[6;%d;%dt", cellH, cellW))
		default:
			return false
		}
		return true
	})

	// The emulator doesn't tell its scroll region, which DECRQSS reports, so
	// it is followed here: DECSTBM sets it, like the emulator does, and a
	// reset or resize clears it.
	emu.RegisterCsiHandler('r', func(params ansi.Params) bool {
		height := emu.Height()
		top, _, _ := params.Param(0, 1)
		bottom, _, _ := params.Param(1, height)
		top = max(top, 1)
		if bottom < 1 || bottom > height {
			bottom = height
		}
		if top < bottom {
			t.mu.Lock()
			t.margins[screenIndex(emu)] = [2]int{top, bottom}
			t.mu.Unlock()
		}
		return false
	})
	emu.RegisterEscHandler('c', func() bool {
		t.mu.Lock()
		t.margins = [2][2]int{}
		t.mu.Unlock()
		return false
	})

	// Request status string (DECRQSS), answered like xterm.js does.
	emu.RegisterDcsHandler(ansi.Command(0, '$', 'q'), func(_ ansi.Params, data []byte) bool {
		var s string
		switch string(data) {
		case `"q`:
			s = `1$r0"q`
		case `"p`:
			s = `1$r61;1"p`
		case "r":
			t.mu.Lock()
			m := t.margins[screenIndex(emu)]
			t.mu.Unlock()
			if m[0] == 0 {
				m = [2]int{1, emu.Height()}
			}
			s = fmt.Sprintf("1$r%d;%dr", m[0], m[1])
		case "m":
			s = "1$r0m"
		case " q":
			style, blink := emu.CursorStyle()
			n := 2 + 2*int(style) //nolint:mnd
			if blink {
				n--
			}
			s = fmt.Sprintf("1$r%d q", n)
		default:
			s = "0$r"
		}
		reply("\x1bP" + s + "\x1b\\")
		return true
	})

	// Set and query palette colors.
	emu.RegisterOscHandler(4, func(data []byte) bool { //nolint:mnd
		args := strings.Split(string(data), ";")[1:]
		for i := 0; i+1 < len(args); i += 2 {
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 || n > 255 {
				continue
			}
			if args[i+1] == "?" {
				c := toRGBA(emu.IndexedColor(n))
				reply(fmt.Sprintf("\x1b]4;%d;rgb:%02x%02x/%02x%02x/%02x%02x\x1b\\", n, c.R, c.R, c.G, c.G, c.B, c.B))
			} else if c := ansi.XParseColor(args[i+1]); c != nil {
				emu.SetIndexedColor(n, c)
			}
		}
		return true
	})
	emu.RegisterOscHandler(104, func(data []byte) bool { //nolint:mnd
		args := strings.Split(string(data), ";")[1:]
		t.mu.Lock()
		defer t.mu.Unlock()
		resetColor := func(n int) {
			if n < len(t.palette) {
				emu.SetIndexedColor(n, t.palette[n])
			} else {
				emu.SetIndexedColor(n, nil)
			}
		}
		if len(args) == 0 || args[0] == "" {
			for n := range 256 {
				resetColor(n)
			}
		}
		for _, arg := range args {
			if n, err := strconv.Atoi(arg); err == nil && n >= 0 && n <= 255 {
				resetColor(n)
			}
		}
		return true
	})

	// ponytail: the cells have no room for an overline attribute, so SGR 53
	// and 55 are stored as rapid blink (SGR 6 and 25), which is drawn as an
	// overline. Blink isn't drawn, so a real rapid blink becomes a blink, and
	// a real blink off keeps an overline that is on. Whether it is on is
	// tracked here, which a pen restored by DECRC can get wrong. Drop this
	// when the cells get an overline attribute.
	var overline bool
	emu.RegisterEscHandler('c', func() bool {
		overline = false
		return false
	})
	emu.RegisterCsiHandler('m', func(params ansi.Params) bool {
		if len(params) == 0 {
			overline = false
		}
		for i := 0; i < len(params); i++ {
			switch v := params[i].Param(0); {
			case params[i].HasMore():
				// Sub-parameters, as in 38:2::r:g:b.
				for i < len(params) && params[i].HasMore() {
					i++
				}
			case v == 38 || v == 48 || v == 58: //nolint:mnd
				// 38;5;n and 38;2;r;g;b.
				if mode, _, _ := params.Param(i+1, 0); mode == 5 { //nolint:mnd
					i += 2
				} else if mode == 2 {
					i += 4
				}
			case v == 0:
				overline = false
			case v == 6: //nolint:mnd
				params[i] = 5
			case v == 25 && overline: //nolint:mnd
				params[i] = 5
			case v == 53: //nolint:mnd
				overline = true
				params[i] = 6
			case v == 55: //nolint:mnd
				overline = false
				params[i] = 25
			}
		}
		return false
	})
}

// screenIndex is the index of the emulator's active screen: 0 for the main
// one, 1 for the alternate one.
func screenIndex(emu *cvt.Emulator) int {
	if emu.IsAltScreen() {
		return 1
	}
	return 0
}

// SetTheme sets the default and ANSI colors of the terminal.
func (t *Terminal) SetTheme(theme Theme) {
	fg, bg, cursor, _ := theme.colors()
	t.emu.SetDefaultForegroundColor(fg)
	t.emu.SetDefaultBackgroundColor(bg)
	t.emu.SetDefaultCursorColor(cursor)
	palette := theme.palette()
	t.mu.Lock()
	t.palette = palette
	t.mu.Unlock()
	for i, c := range palette {
		t.emu.SetIndexedColor(i, c)
	}
}

// SetCellSize sets the size of a cell in pixels, which programs can ask for.
func (t *Terminal) SetCellSize(w, h int) {
	t.mu.Lock()
	t.cellW, t.cellH = w, h
	t.mu.Unlock()
	t.emu.SetCellSize(w, h)
}

// Resize resizes the terminal and its pty.
func (t *Terminal) Resize(cols, rows int) error {
	t.emu.Resize(cols, rows)
	t.mu.Lock()
	t.margins = [2][2]int{}
	t.mu.Unlock()
	if t.pty == nil {
		return nil
	}
	if err := t.pty.Resize(cols, rows); err != nil {
		return fmt.Errorf("could not resize pty: %w", err)
	}
	return nil
}

// Size returns the number of columns and rows of the terminal.
func (t *Terminal) Size() (cols, rows int) {
	return t.emu.Width(), t.emu.Height()
}

// userInput scrolls back to the bottom and restarts the cursor blink, like
// xterm.js does when the user types.
func (t *Terminal) userInput() {
	t.mu.Lock()
	t.scrolled = false
	t.lastInput = time.Now()
	t.mu.Unlock()
}

// SendKey sends a key press to the shell, encoded according to the current
// terminal modes.
func (t *Terminal) SendKey(k uv.KeyPressEvent) {
	t.userInput()
	t.emu.SendKey(k)
}

// SendText sends text to the shell as if typed.
func (t *Terminal) SendText(s string) {
	t.userInput()
	t.emu.SendText(s)
}

// LastInput returns when input was last sent.
func (t *Terminal) LastInput() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastInput
}

// Scroll moves the viewport by delta lines: negative scrolls up into the
// scrollback, positive scrolls back down.
func (t *Terminal) Scroll(delta int) {
	if t.emu.IsAltScreen() {
		return
	}
	sb := t.emu.ScrollbackLen()

	t.mu.Lock()
	defer t.mu.Unlock()
	offset := min(max(t.viewOffset(sb)-delta, 0), sb)
	t.scrolled = offset > 0
	t.scrollTop = sb - offset
}

// ViewOffset returns how many lines the viewport is scrolled up from the
// bottom.
func (t *Terminal) ViewOffset() int {
	if t.emu.IsAltScreen() {
		return 0
	}
	sb := t.emu.ScrollbackLen()
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.viewOffset(sb)
}

func (t *Terminal) viewOffset(sb int) int {
	if !t.scrolled {
		return 0
	}
	return min(max(sb-t.scrollTop, 0), sb)
}

// Snapshot returns a copy of the visible viewport, including scrollback lines
// when scrolled up.
func (t *Terminal) Snapshot() uv.ScreenBuffer {
	var buf uv.ScreenBuffer
	t.SnapshotInto(&buf)
	return buf
}

// SnapshotInto copies the visible viewport into buf like Snapshot, reusing
// its memory when it has the size of the terminal.
func (t *Terminal) SnapshotInto(buf *uv.ScreenBuffer) {
	cols, rows := t.Size()
	if buf.RenderBuffer == nil || buf.Width() != cols || buf.Height() != rows {
		*buf = uv.NewScreenBuffer(cols, rows)
	}
	t.emu.Draw(buf, buf.Bounds())

	offset := t.ViewOffset()
	if offset == 0 {
		return
	}

	// Rows are filled bottom-up: screen rows move down by offset, so each
	// source row is read before it is overwritten.
	sb := t.emu.ScrollbackLen()
	for y := rows - 1; y >= 0; y-- {
		line := sb - offset + y
		for x := 0; x < cols; {
			var c *uv.Cell
			if line >= sb {
				c = buf.CellAt(x, line-sb)
			} else {
				c = t.emu.ScrollbackCellAt(x, line)
			}
			if c == nil || c.IsZero() {
				c = &uv.EmptyCell
			}
			buf.SetCell(x, y, c)
			x += max(c.Width, 1)
		}
	}
}

// Lines returns the text of the visible viewport, one string per row, with
// trailing spaces removed.
func (t *Terminal) Lines() []string {
	buf := t.Snapshot()
	lines := make([]string, buf.Height())
	for y := range lines {
		lines[y] = strings.TrimRight(buf.Line(y).String(), " ")
	}
	return lines
}

// CurrentLine returns the text of the line the cursor is on.
func (t *Terminal) CurrentLine() string {
	cols, rows := t.Size()
	buf := uv.NewScreenBuffer(cols, rows)
	t.emu.Draw(buf, buf.Bounds())
	y := t.emu.CursorPosition().Y
	if y < 0 || y >= rows {
		return ""
	}
	return strings.TrimRight(buf.Line(y).String(), " ")
}

// Colors returns the current default foreground and background colors,
// which programs can change with OSC 10 and 11.
func (t *Terminal) Colors() (fg, bg color.Color) {
	return t.emu.ForegroundColor(), t.emu.BackgroundColor()
}

// Close stops the shell and releases the pty. It is safe to call more than
// once.
func (t *Terminal) Close() error {
	t.closeOnce.Do(func() {
		_ = t.emu.Close()
		if t.cmd == nil {
			return
		}
		if t.cmd.Process != nil {
			_ = t.cmd.Process.Kill()
			_ = xpty.WaitProcess(context.Background(), t.cmd)
		}
		if err := t.pty.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.closeErr = fmt.Errorf("could not close pty: %w", err)
		}
	})
	return t.closeErr
}
