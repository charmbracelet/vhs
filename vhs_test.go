package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestApplyLoopOffsetUpdatesScreenshots(t *testing.T) {
	dir := t.TempDir()
	outDir := t.TempDir()

	v := New()
	origDir := v.Options.Video.Input
	t.Cleanup(func() { _ = os.RemoveAll(origDir) })

	v.Options.Video.Input = dir
	v.Options.Screenshot.input = dir
	v.totalFrames = 10
	v.Options.LoopOffset = 50

	for i := 1; i <= v.totalFrames; i++ {
		if err := os.WriteFile(
			filepath.Join(dir, fmt.Sprintf(textFrameFormat, i)),
			[]byte(fmt.Sprintf("text-%d", i)),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, fmt.Sprintf(cursorFrameFormat, i)),
			[]byte(fmt.Sprintf("cursor-%d", i)),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf(hiddenTextFrameFormat, 1)), []byte("hidden-text-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf(hiddenCursorFrameFormat, 1)), []byte("hidden-cursor-1"), 0o600); err != nil {
		t.Fatal(err)
	}

	firstPath := filepath.Join(outDir, "first.png")
	earlyPath := filepath.Join(outDir, "early.png")
	latePath := filepath.Join(outDir, "late.png")
	hiddenPath := filepath.Join(outDir, "hidden.png")

	v.Options.Screenshot.screenshots[firstPath] = shotFrame{frame: 1}
	v.Options.Screenshot.screenshots[earlyPath] = shotFrame{frame: 5}
	v.Options.Screenshot.screenshots[latePath] = shotFrame{frame: 6}
	v.Options.Screenshot.screenshots[hiddenPath] = shotFrame{frame: 1, hidden: true}

	if err := v.ApplyLoopOffset(); err != nil {
		t.Fatalf("ApplyLoopOffset failed: %v", err)
	}

	if v.Options.Video.StartingFrame != 6 {
		t.Fatalf("expected StartingFrame 6, got %d", v.Options.Video.StartingFrame)
	}

	wantShots := map[string]struct {
		shot       shotFrame
		wantText   string
		wantCursor string
	}{
		firstPath:  {shot: shotFrame{frame: 11}, wantText: "text-1", wantCursor: "cursor-1"},
		earlyPath:  {shot: shotFrame{frame: 15}, wantText: "text-5", wantCursor: "cursor-5"},
		latePath:   {shot: shotFrame{frame: 6}, wantText: "text-6", wantCursor: "cursor-6"},
		hiddenPath: {shot: shotFrame{frame: 1, hidden: true}, wantText: "hidden-text-1", wantCursor: "hidden-cursor-1"},
	}

	for path, want := range wantShots {
		got := v.Options.Screenshot.screenshots[path]
		if got != want.shot {
			t.Errorf("%s: expected shotFrame %+v, got %+v", filepath.Base(path), want.shot, got)
		}
	}

	cmds := MakeScreenshots(context.Background(), v.Options.Screenshot)
	if len(cmds) != len(wantShots) {
		t.Fatalf("expected %d screenshot commands, got %d", len(wantShots), len(cmds))
	}

	for _, cmd := range cmds {
		// Args start with: ffmpeg -y -i <textStream> -i <cursorStream> ... <targetFile>
		target := cmd.Args[len(cmd.Args)-1]
		want, ok := wantShots[target]
		if !ok {
			t.Fatalf("unexpected screenshot target %q", target)
		}
		if len(cmd.Args) < 6 || cmd.Args[2] != "-i" || cmd.Args[4] != "-i" {
			t.Fatalf("unexpected ffmpeg args for %s: %v", filepath.Base(target), cmd.Args)
		}
		textPath, cursorPath := cmd.Args[3], cmd.Args[5]

		gotText, err := os.ReadFile(textPath)
		if err != nil {
			t.Errorf("%s: missing text frame %s: %v", filepath.Base(target), filepath.Base(textPath), err)
			continue
		}
		if string(gotText) != want.wantText {
			t.Errorf("%s: text frame %s content = %q, want %q", filepath.Base(target), filepath.Base(textPath), gotText, want.wantText)
		}

		gotCursor, err := os.ReadFile(cursorPath)
		if err != nil {
			t.Errorf("%s: missing cursor frame %s: %v", filepath.Base(target), filepath.Base(cursorPath), err)
			continue
		}
		if string(gotCursor) != want.wantCursor {
			t.Errorf("%s: cursor frame %s content = %q, want %q", filepath.Base(target), filepath.Base(cursorPath), gotCursor, want.wantCursor)
		}
	}
}

func TestApplyLoopOffsetErrorDoesNotLeakGoroutines(t *testing.T) {
	v := New()
	origDir := v.Options.Video.Input
	t.Cleanup(func() { _ = os.RemoveAll(origDir) })

	// Point to an empty directory so every frame rename fails.
	v.Options.Video.Input = t.TempDir()
	v.Options.Screenshot.input = v.Options.Video.Input
	v.totalFrames = 40
	v.Options.LoopOffset = 50
	v.Options.Screenshot.screenshots["shot.png"] = shotFrame{frame: 2}

	before := runtime.NumGoroutine()
	err := v.ApplyLoopOffset()
	if err == nil {
		t.Fatal("expected error when frames are missing, got nil")
	}

	if v.Options.Video.StartingFrame != defaultStartingFrame {
		t.Errorf("expected StartingFrame to stay %d on error, got %d", defaultStartingFrame, v.Options.Video.StartingFrame)
	}
	if got := v.Options.Screenshot.screenshots["shot.png"]; got != (shotFrame{frame: 2}) {
		t.Errorf("expected screenshot frame to stay unchanged on error, got %+v", got)
	}

	runtime.Gosched()
	after := runtime.NumGoroutine()
	if delta := after - before; delta > 5 {
		t.Fatalf("ApplyLoopOffset leaked goroutines on error: before=%d after=%d (delta=%d)", before, after, delta)
	}
}
