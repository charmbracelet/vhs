package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScreenshot(t *testing.T) {
	t.Run("makeScreenshot should add screenshot to map and disable capture", func(t *testing.T) {
		path := "sample.png"
		targetFrame := 60
		opts := ScreenshotOptions{
			nextScreenshotPath: path,
			frameCapture:       true,
			screenshots:        make(map[string]shotFrame),
		}

		opts.makeScreenshot(shotFrame{frame: targetFrame})

		frame, ok := opts.screenshots[path]
		if !ok {
			t.Errorf("Unable to create screenshot: %s", path)
		}

		if frame.frame != targetFrame {
			t.Errorf("Unable to create screenshot: %s", path)
		}

		if opts.frameCapture {
			t.Error("frameCapture should be false after invoking makeScreenshot")
		}
	})

	t.Run("enableFrameCapture", func(t *testing.T) {
		path := "sample.png"

		opts := ScreenshotOptions{
			frameCapture: false,
		}

		opts.enableFrameCapture(path)

		if !opts.frameCapture {
			t.Error("frameCapture should be true after invoking enableFrameCapture")
		}

		if opts.nextScreenshotPath != path {
			t.Errorf("nextScreenshotPath: %s, expected: %s", opts.nextScreenshotPath, path)
		}
	})
}

func TestMakeScreenshotsCreatesDirectories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shots", "nested", "shot.png")
	opts := NewScreenshotOptions(t.TempDir(), DefaultStyleOptions())
	opts.screenshots[path] = shotFrame{frame: 1}
	MakeScreenshots(context.Background(), opts)
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		t.Fatalf("expected the screenshot's folder to be created: %v", err)
	}
}
