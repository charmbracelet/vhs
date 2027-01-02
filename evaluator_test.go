package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	imagegif "image/gif"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderMissingFFmpeg(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	v := New()
	v.totalFrames = 1
	t.Cleanup(func() { _ = v.Cleanup() })
	v.Options.Video.Output.GIF = filepath.Join(t.TempDir(), "output.gif")

	if err := v.Render(context.Background()); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("expected missing ffmpeg error, got %v", err)
	}
}

// requireE2E skips end-to-end tests on machines without ffmpeg or fonts.
func requireE2E(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required to run this test")
	}
	if _, err := newFontSet(defaultFontFamily, defaultFontSize); err != nil {
		t.Skipf("fonts are required to run this test: %v", err)
	}
}

func TestEvaluateRowsColumns(t *testing.T) {
	requireE2E(t)
	dir := t.TempDir()
	gifPath := filepath.Join(dir, "output.gif")
	txtPath := filepath.Join(dir, "output.txt")
	tape := fmt.Sprintf(
		"Output %q\nOutput %q\nSet Shell bash\nSet FontSize 20\nSet Padding 10\nSet Rows 8\nSet Columns 30\nType \"stty size\"\nEnter\nSleep 500ms\n",
		filepath.ToSlash(gifPath), filepath.ToSlash(txtPath),
	)
	if errs := Evaluate(context.Background(), tape, io.Discard); len(errs) != 0 {
		t.Fatalf("Evaluate failed: %v", errs)
	}

	// The terminal has exactly the rows and columns asked for.
	out, err := os.ReadFile(txtPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "\n8 30\n") {
		t.Fatalf("expected stty to report 8 rows and 30 columns, got:\n%s", out)
	}

	// The video has the size VHS found for that grid with xterm.js.
	opts := DefaultVHSOptions()
	opts.FontSize = 20
	cellW, cellH := newTestRenderer(t, opts).CellSize()
	style := DefaultStyleOptions()
	style.Padding, style.Rows, style.Columns = 10, 8, 30
	if err := resolveRowsColumns(style, style.Padding, 0, 0, cellW, cellH); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(gifPath)
	if err != nil {
		t.Fatalf("output was not created: %v", err)
	}
	defer file.Close()
	cfg, err := imagegif.DecodeConfig(file)
	if err != nil {
		t.Fatalf("output is not a valid GIF: %v", err)
	}
	if cfg.Width != style.Width || cfg.Height != style.Height {
		t.Fatalf("expected a %dx%d GIF, got %dx%d", style.Width, style.Height, cfg.Width, cfg.Height)
	}
}

func TestEvaluateOddVideoWithoutMarginFill(t *testing.T) {
	requireE2E(t)
	t.Chdir(t.TempDir())
	const tape = `Output odd.mp4
Output odd.webm
Set Shell bash
Set Width 321
Set Height 175
Set Padding 0
Set MarginFill ""
Sleep 300ms
`
	if errs := Evaluate(context.Background(), tape, io.Discard); len(errs) != 0 {
		t.Fatalf("Evaluate failed: %v", errs)
	}
	for _, path := range []string{"odd.mp4", "odd.webm"} {
		frame, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", path,
			"-frames:v", "1", "-f", "image2pipe", "-c:v", "png", "-").Output()
		if err != nil {
			t.Fatalf("decoding %s: %v", path, err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(frame))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != 322 || cfg.Height != 176 {
			t.Errorf("%s: got %dx%d, want 322x176", path, cfg.Width, cfg.Height)
		}
	}
}

func TestFitGridLikeXterm(t *testing.T) {
	// Liberation Mono at 22px in the default 1200x600 video: xterm.js fit
	// 81 columns and 18 rows of 13x25 cells.
	if cols, rows := fitGrid(1080, 480, 13, 25); cols != 81 || rows != 18 {
		t.Fatalf("expected 81x18, got %dx%d", cols, rows)
	}
	// Set Rows 24 and Set Columns 110 with 13x23 cells made a 1582x682
	// video.
	style := DefaultStyleOptions()
	style.Rows, style.Columns = 24, 110
	if err := resolveRowsColumns(style, style.Padding, 0, 0, 13, 23); err != nil {
		t.Fatal(err)
	}
	if style.Width != 1582 || style.Height != 682 {
		t.Fatalf("expected 1582x682, got %dx%d", style.Width, style.Height)
	}
}

func TestSetupExplicitGridWithoutPadding(t *testing.T) {
	v := New()
	t.Cleanup(func() { _ = v.Cleanup() })
	v.term = newTerminal(80, 24)
	t.Cleanup(func() { _ = v.term.Close() })
	style := v.Options.Video.Style
	style.Columns, style.Rows, style.Padding = 80, 24, 0
	v.Options.FontSize = 12
	probe := newTestRenderer(t, *v.Options)
	cellW, cellH := probe.CellSize()
	_ = probe.Close()
	if err := v.Setup(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = v.renderer.Close() })
	if cols, rows := v.term.Size(); cols != style.Columns || rows != style.Rows {
		t.Fatalf("expected %dx%d cells, got %dx%d", style.Columns, style.Rows, cols, rows)
	}
	wantW, wantH := style.Columns*cellW, style.Rows*cellH
	if style.Width != wantW || style.Height != wantH {
		t.Errorf("expected a %dx%d output, got %dx%d", wantW, wantH, style.Width, style.Height)
	}
	if v.renderer.width != wantW || v.renderer.height != wantH {
		t.Errorf("expected a %dx%d viewport, got %dx%d", wantW, wantH, v.renderer.width, v.renderer.height)
	}
}

func TestEvaluateGIF(t *testing.T) {
	requireE2E(t)

	for _, cancelRender := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel_render=%t", cancelRender), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			output := filepath.Join(t.TempDir(), "output.gif")
			tape := fmt.Sprintf("Output %q\nSet Shell bash\nSet Width 320\nSet Height 200\nType hello\nSleep 500ms\n", filepath.ToSlash(output))
			errs := Evaluate(ctx, tape, io.Discard, func(_ *VHS) {
				if cancelRender {
					cancel()
				}
			})
			if cancelRender {
				if len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
					t.Fatalf("expected cancellation error, got %v", errs)
				}
				return
			}
			if len(errs) != 0 {
				t.Fatalf("Evaluate failed: %v", errs)
			}
			file, err := os.Open(output)
			if err != nil {
				t.Fatalf("output was not created: %v", err)
			}
			defer file.Close()
			if _, err := imagegif.DecodeAll(file); err != nil {
				t.Fatalf("output is not a valid GIF: %v", err)
			}
		})
	}
}

func TestEvaluateCancelWhileTyping(t *testing.T) {
	// Cancelling, as Ctrl+C or an SSH client leaving does, stops the tape
	// while a command is still using the terminal.
	requireE2E(t)
	dir := t.TempDir()
	tape := fmt.Sprintf("Output %q\nOutput %q\nSet TypingSpeed 10ms\nType %q\nSleep 10s\n",
		filepath.ToSlash(filepath.Join(dir, "output.gif")), filepath.ToSlash(filepath.Join(dir, "output.txt")),
		strings.Repeat("x", 300))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(time.Second, cancel)
	start := time.Now()
	errs := Evaluate(ctx, tape, io.Discard)
	if len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
		t.Fatalf("expected cancellation error, got %v", errs)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("expected to stop when cancelled, took %v", took)
	}
}

func TestEvaluateScreenshotBeforeHide(t *testing.T) {
	requireE2E(t)
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	frames := filepath.Join(dir, "frames") + "/"
	tape := fmt.Sprintf("Output %q\nOutput %q\nSet Width 320\nSet Height 200\nType hi\nScreenshot %q\nHide\n",
		filepath.ToSlash(filepath.Join(dir, "output.gif")), filepath.ToSlash(frames), filepath.ToSlash(shot))
	if errs := Evaluate(context.Background(), tape, io.Discard); len(errs) != 0 {
		t.Fatalf("Evaluate failed: %v", errs)
	}
	if _, err := os.Stat(shot); err != nil {
		t.Fatalf("expected the screenshot to be taken: %v", err)
	}
	// The frames are kept, without the GIF palette made next to them.
	entries, err := os.ReadDir(frames)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "frame-") {
			t.Errorf("expected only frames, found %s", e.Name())
		}
	}
}

func TestEvaluateTextOutputSkipsSetup(t *testing.T) {
	requireE2E(t)
	dir := t.TempDir()
	txt := filepath.Join(dir, "o.txt")
	tape := fmt.Sprintf("Output %q\nSet Width 600\nSet Height 300\nSet FontSize 20\nType \"echo a\"\nEnter\nSleep 100ms\n", filepath.ToSlash(txt))
	if errs := Evaluate(context.Background(), tape, io.Discard); len(errs) != 0 {
		t.Fatalf("Evaluate failed: %v", errs)
	}
	b, err := os.ReadFile(txt)
	if err != nil {
		t.Fatal(err)
	}
	// One snapshot for each of the 3 commands, each as tall as the terminal.
	snapshots := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	var sizes []int
	n := 0
	for _, line := range snapshots {
		if strings.HasPrefix(line, "────") {
			sizes = append(sizes, n)
			n = 0
			continue
		}
		n++
	}
	if len(sizes) != 3 || sizes[0] != sizes[1] || sizes[1] != sizes[2] {
		t.Fatalf("expected 3 snapshots of the same height, got heights %v", sizes)
	}
}

func TestEvaluateScreenshotWhileHidden(t *testing.T) {
	requireE2E(t)
	dir := t.TempDir()
	shot := filepath.Join(dir, "hidden.png")
	last := filepath.Join(dir, "last.png")
	frames := filepath.Join(dir, "frames") + "/"
	tape := fmt.Sprintf("Output %q\nOutput %q\nSet Width 320\nSet Height 200\nType hi\nSleep 200ms\nHide\nScreenshot %q\nType \"echo AFTER\"\nEnter\nSleep 300ms\nShow\nSleep 200ms\nHide\nScreenshot %q\n",
		filepath.ToSlash(filepath.Join(dir, "output.gif")), filepath.ToSlash(frames), filepath.ToSlash(shot), filepath.ToSlash(last))
	if errs := Evaluate(context.Background(), tape, io.Discard); len(errs) != 0 {
		t.Fatalf("Evaluate failed: %v", errs)
	}
	// The screenshot at the end of the tape, while hidden, is written.
	if _, err := os.Stat(last); err != nil {
		t.Fatalf("expected the last screenshot to be taken: %v", err)
	}
	// The one taken while hidden is from before AFTER was typed, so it
	// differs from the last one.
	a, err := os.ReadFile(shot)
	if err != nil {
		t.Fatalf("expected the hidden screenshot to be taken: %v", err)
	}
	b, _ := os.ReadFile(last)
	if bytes.Equal(a, b) {
		t.Fatal("expected the hidden screenshot to show the terminal at the time it was taken")
	}
	// The saved frames are the video's only.
	hidden, _ := filepath.Glob(filepath.Join(frames, "frame-hidden-*"))
	if len(hidden) != 0 {
		t.Fatalf("expected no hidden frames among the saved frames, found %v", hidden)
	}
}
