// Package vhs video.go spawns the ffmpeg process to convert the frames,
// rendered from the terminal into the input folder, to a GIF, WebM, MP4.
//
// MakeGIF takes several options to modify the behaviour of the ffmpeg process,
// which can be configured through the Set command.
//
// Set MaxColors 256
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const (
	textFrameFormat   = "frame-text-%05d.png"
	cursorFrameFormat = "frame-cursor-%05d.png"
	// Frames drawn for screenshots while hidden, which the video skips.
	hiddenTextFrameFormat   = "frame-hidden-text-%05d.png"
	hiddenCursorFrameFormat = "frame-hidden-cursor-%05d.png"
	// Lists of the frames ffmpeg reads, one for each layer.
	textFrameList   = "frame-text.ffconcat"
	cursorFrameList = "frame-cursor.ffconcat"
)

const (
	mp4  = ".mp4"
	webm = ".webm"
	gif  = ".gif"
)

// randomDir returns a random temporary directory to be used for storing frames
// from screenshots of the terminal.
func randomDir() string {
	tmp, err := os.MkdirTemp(os.TempDir(), "vhs")
	if err != nil {
		log.Printf("Error creating temporary directory: %v", err)
	}
	return tmp
}

// VideoOutputs is a mapping from file type to file path for all video outputs
// of VHS.
type VideoOutputs struct {
	GIF    string
	WebM   string
	MP4    string
	Frames string
}

// VideoOptions is the set of options for converting frames to a GIF.
type VideoOptions struct {
	Framerate     int
	PlaybackSpeed float64
	Input         string
	MaxColors     int
	Output        VideoOutputs
	StartingFrame int
	// FrameCount is how many frames the video is made of.
	FrameCount int
	Style      *StyleOptions
}

const (
	defaultFramerate     = 50
	defaultStartingFrame = 1
)

// DefaultVideoOptions is the set of default options for converting frames
// to a GIF, which are used if they are not overridden.
func DefaultVideoOptions() VideoOptions {
	return VideoOptions{
		Framerate:     defaultFramerate,
		Input:         randomDir(),
		MaxColors:     defaultMaxColors,
		Output:        VideoOutputs{GIF: "", WebM: "", MP4: "", Frames: ""},
		PlaybackSpeed: defaultPlaybackSpeed,
		StartingFrame: defaultStartingFrame,
	}
}

func marginFillIsColor(marginFill string) bool {
	return strings.HasPrefix(marginFill, "#")
}

// makeMedia takes a list of images (as frames) and converts them to a GIF/WebM/MP4.
func makeMedia(ctx context.Context, opts VideoOptions, targetFile string) *exec.Cmd {
	if targetFile == "" {
		return nil
	}

	log.Println(GrayStyle.Render("Creating " + targetFile + "..."))
	ensureDir(targetFile)

	//nolint:gosec
	return exec.CommandContext(
		ctx,
		"ffmpeg",
		buildFFopts(opts, targetFile)...,
	)
}

// ensureDir ensures that the file path of the output can be created by
// creating all the necessary nested folders.
func ensureDir(output string) {
	err := os.MkdirAll(filepath.Dir(output), 0o750)
	if err != nil {
		fmt.Println(ErrorStyle.Render("Unable to create output directory: "), output)
	}
}

// buildFFopts assembles an ffmpeg command from some VideoOptions.
func buildFFopts(opts VideoOptions, targetFile string) []string {
	streamBuilder, filterBuilder := videoPipeline(opts)

	// Format-specific options
	switch filepath.Ext(targetFile) {
	case gif:
		palette := streamBuilder.counter
		streamBuilder.args = append(streamBuilder.args, "-i", paletteFile(opts))
		filterBuilder = filterBuilder.WithPaletteUse(palette)
	case webm:
		streamBuilder = streamBuilder.WithWebm()
		filterBuilder = filterBuilder.WithEvenSize()
	case mp4:
		streamBuilder = streamBuilder.WithMP4()
		filterBuilder = filterBuilder.WithEvenSize()
	}

	args := append(streamBuilder.Build(), filterBuilder.Build()...)
	return append(args, targetFile)
}

// buildPaletteOpts assembles the ffmpeg command that makes the GIF palette.
func buildPaletteOpts(opts VideoOptions) []string {
	streamBuilder, filterBuilder := videoPipeline(opts)
	args := append(streamBuilder.Build(), filterBuilder.WithPaletteGen().Build()...)
	return append(args, "-update", "1", "-frames:v", "1", paletteFile(opts))
}

// paletteFile is where the GIF palette is made.
func paletteFile(opts VideoOptions) string {
	return filepath.Join(opts.Input, "palette.png")
}

// videoPipeline returns the inputs and filters that make the video from the
// frames, before the format-specific ones.
func videoPipeline(opts VideoOptions) (*StreamBuilder, *FilterComplexBuilder) {
	streamCounter := 2

	streamBuilder := NewStreamBuilder(streamCounter, opts.Input, opts.Style)

	// Input frame options, used no matter what
	// Stream 0: text frames
	// Stream 1: cursor frames
	streamBuilder.args = append(streamBuilder.args,
		"-y",
		"-f", "concat", "-i", filepath.Join(opts.Input, textFrameList),
		"-f", "concat", "-i", filepath.Join(opts.Input, cursorFrameList),
	)

	streamBuilder = streamBuilder.
		WithMargin().
		WithBar().
		WithCorner()

	filterBuilder := NewVideoFilterBuilder(&opts).
		WithWindowBar(streamBuilder.barStream).
		WithBorderRadius(streamBuilder.cornerStream).
		WithMarginFill(streamBuilder.marginStream)
	return streamBuilder, filterBuilder
}

// writeFrameLists lists, for each layer, the frames that look different from
// the one before them and how long each one stays. changed holds their
// numbers as they were recorded, in order.
//
// ffmpeg reads the lists in place of every frame, so it decodes and
// composites each look of the terminal once, however many frames it lasts.
// A frame takes one second in a list, which every time base holds exactly;
// the filters scale that back to the frame rate.
func writeFrameLists(opts VideoOptions, changed []int) error {
	// The video starts at StartingFrame and wraps around: that frame comes
	// first whether or not it differs from the one recorded before it.
	starts := []int{0}
	for _, frame := range changed {
		starts = append(starts, (frame-opts.StartingFrame+opts.FrameCount)%opts.FrameCount)
	}
	slices.Sort(starts)
	starts = slices.Compact(starts)

	for list, format := range map[string]string{textFrameList: textFrameFormat, cursorFrameList: cursorFrameFormat} {
		var b strings.Builder
		b.WriteString("ffconcat version 1.0\n")
		file := "file '" + format + "'\n"
		for i, start := range starts {
			_, _ = fmt.Fprintf(&b, file, opts.StartingFrame+start)
			if i+1 < len(starts) {
				_, _ = fmt.Fprintf(&b, "duration %d\n", starts[i+1]-start)
				continue
			}
			// The last frame is listed too, so that the video ends on it
			// whatever ffmpeg makes of the end of a list.
			if last := opts.FrameCount - 1; last > start {
				_, _ = fmt.Fprintf(&b, "duration %d\n", last-start)
				_, _ = fmt.Fprintf(&b, file, opts.StartingFrame+last)
			}
		}
		if err := os.WriteFile(filepath.Join(opts.Input, list), []byte(b.String()), 0o600); err != nil {
			return fmt.Errorf("error listing frames: %w", err)
		}
	}
	return nil
}

// MakeGIF takes a list of images (as frames) and converts them to a GIF: one
// command makes the palette, the next one the GIF.
func MakeGIF(ctx context.Context, opts VideoOptions) []*exec.Cmd {
	cmd := makeMedia(ctx, opts, opts.Output.GIF)
	if cmd == nil {
		return nil
	}
	//nolint:gosec
	return []*exec.Cmd{exec.CommandContext(ctx, "ffmpeg", buildPaletteOpts(opts)...), cmd}
}

// MakeWebM takes a list of images (as frames) and converts them to a WebM.
func MakeWebM(ctx context.Context, opts VideoOptions) *exec.Cmd {
	return makeMedia(ctx, opts, opts.Output.WebM)
}

// MakeMP4 takes a list of images (as frames) and converts them to an MP4.
func MakeMP4(ctx context.Context, opts VideoOptions) *exec.Cmd {
	return makeMedia(ctx, opts, opts.Output.MP4)
}
