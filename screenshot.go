package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
)

// ScreenshotOptions holds options related with screenshots.
type ScreenshotOptions struct {
	// frameCapture holds a flag indicating if screenshots must be taken.
	frameCapture bool

	// nextScreenshotPath holds the path of new screenshot.
	nextScreenshotPath string

	// taken is closed once the next screenshot is taken.
	taken chan struct{}

	// screenshots holds the frame of each screenshot, by its path.
	screenshots map[string]shotFrame

	// Input represents location of cursor and text frames png files.
	input string

	style *StyleOptions
}

// NewScreenshotOptions returns ScreenshotOptions by given input.
func NewScreenshotOptions(input string, style *StyleOptions) ScreenshotOptions {
	return ScreenshotOptions{
		frameCapture:       false,
		nextScreenshotPath: "",
		screenshots:        make(map[string]shotFrame),
		input:              input,
		style:              style,
	}
}

// shotFrame is the frame a screenshot is made from. A hidden frame was drawn
// while recording was paused, and isn't part of the video.
type shotFrame struct {
	frame  int
	hidden bool
}

// makeScreenshot stores in screenshots map the target frame of the screenshot.
// After storing frame it disables frame capture.
func (opts *ScreenshotOptions) makeScreenshot(frame shotFrame) {
	opts.screenshots[opts.nextScreenshotPath] = frame

	opts.frameCapture = false
	opts.nextScreenshotPath = ""
	if opts.taken != nil {
		close(opts.taken)
		opts.taken = nil
	}
}

// captureNextFrame prepares capture of next frame by given path.
func (opts *ScreenshotOptions) enableFrameCapture(path string) {
	opts.frameCapture = true
	opts.nextScreenshotPath = path
	opts.taken = make(chan struct{})
}

// MakeScreenshots generates screenshots by given ScreenshotOptions.
func MakeScreenshots(ctx context.Context, opts ScreenshotOptions) []*exec.Cmd {
	cmds := []*exec.Cmd{} //nolint:prealloc

	for path, shot := range opts.screenshots {
		ensureDir(path)
		textFormat, cursorFormat := textFrameFormat, cursorFrameFormat
		if shot.hidden {
			textFormat, cursorFormat = hiddenTextFrameFormat, hiddenCursorFrameFormat
		}
		cursorStream := filepath.Join(opts.input, fmt.Sprintf(cursorFormat, shot.frame))
		textStream := filepath.Join(opts.input, fmt.Sprintf(textFormat, shot.frame))

		args := opts.buildFFopts(path, textStream, cursorStream)

		cmds = append(cmds, exec.CommandContext(
			ctx,
			"ffmpeg",
			args...,
		))
	}

	return cmds
}

// buildFFopts assembles an ffmpeg command from some VideoOptions.
func (opts *ScreenshotOptions) buildFFopts(targetFile, textStream, cursorStream string) []string {
	var args []string //nolint:prealloc
	streamCounter := 2

	streamBuilder := NewStreamBuilder(streamCounter, opts.input, opts.style)
	// Input frame options, used no matter what
	// Stream 0: text frames
	// Stream 1: cursor frames
	streamBuilder.args = append(streamBuilder.args,
		"-y",
		"-i", textStream,
		"-i", cursorStream,
	)

	streamBuilder = streamBuilder.
		WithMargin().
		WithBar().
		WithCorner()

	filterBuilder := NewScreenshotFilterComplexBuilder(opts.style).
		WithWindowBar(streamBuilder.barStream).
		WithBorderRadius(streamBuilder.cornerStream).
		WithMarginFill(streamBuilder.marginStream)

	args = append(args, streamBuilder.Build()...)
	args = append(args, filterBuilder.Build()...)
	args = append(args, targetFile)

	return args
}
