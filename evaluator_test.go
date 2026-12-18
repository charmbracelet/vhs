package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	imagegif "image/gif"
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

func TestEvaluateFrames(t *testing.T) {
	requireE2E(t)
	for _, dirState := range []string{"missing", "empty", "nonempty"} {
		t.Run(dirState, func(t *testing.T) {
			frames := filepath.Join(t.TempDir(), "frames")
			keep := filepath.Join(frames, "keep.txt")
			var originalDir os.FileInfo
			if dirState != "missing" {
				if err := os.Mkdir(frames, 0o750); err != nil {
					t.Fatal(err)
				}
				var err error
				originalDir, err = os.Stat(frames)
				if err != nil {
					t.Fatal(err)
				}
			}
			if dirState == "nonempty" {
				if err := os.WriteFile(keep, []byte("preserve me"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			tape := fmt.Sprintf("Output %q\nSet Shell bash\nSet Width 320\nSet Height 200\nSet Framerate 5\nType hello\nSleep 500ms\n", filepath.ToSlash(frames)+"/")
			errs := Evaluate(context.Background(), tape, io.Discard)
			entries, err := os.ReadDir(frames)
			if err != nil {
				t.Fatal(err)
			}
			if originalDir != nil {
				currentDir, err := os.Stat(frames)
				if err != nil || !os.SameFile(originalDir, currentDir) {
					t.Fatalf("existing output directory was replaced: %v", err)
				}
			}
			if dirState == "nonempty" {
				if len(errs) != 1 || !strings.Contains(errs[0].Error(), "not empty") {
					t.Fatalf("expected nonempty output error, got %v", errs)
				}
				data, err := os.ReadFile(keep)
				if err != nil || string(data) != "preserve me" || len(entries) != 1 {
					t.Fatalf("existing directory changed: %v, %q, %v", entries, data, err)
				}
				return
			}
			if len(errs) != 0 || len(entries) == 0 {
				t.Fatalf("expected exported frames, got entries %v and errors %v", entries, errs)
			}
			for _, entry := range entries {
				if entry.IsDir() || !strings.HasPrefix(entry.Name(), "frame-") || !strings.HasSuffix(entry.Name(), ".png") {
					t.Fatalf("unexpected output entry %q", entry.Name())
				}
			}
		})
	}
}
