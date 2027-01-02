package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

// VideoSegment represents a segment of recording emitted via Split.
type VideoSegment struct {
	Path       string
	StartFrame int
	EndFrame   int
}

// VHS is the object that controls the setup.
type VHS struct {
	Options        *Options
	Errors         []error
	term           *Terminal
	renderer       *Renderer
	mutex          *sync.Mutex
	started        bool
	recording      bool
	totalFrames    int
	currentFrame   int
	lastSplitFrame int
	segments       []VideoSegment
	close          func() error
	widthExplicit  bool
	heightExplicit bool
	outputFile     *os.File
	// stopped is closed when the recording stops.
	stopped chan struct{}
}

// Options is the set of options for the setup.
type Options struct {
	Shell         Shell
	FontFamily    string
	FontSize      int
	LetterSpacing float64
	LineHeight    float64
	TypingSpeed   time.Duration
	Theme         Theme
	Test          TestOptions
	Video         VideoOptions
	LoopOffset    float64
	WaitTimeout   time.Duration
	WaitPattern   *regexp.Regexp
	CursorBlink   bool
	Screenshot    ScreenshotOptions
	Style         StyleOptions
}

const (
	defaultFontSize      = 22
	defaultTypingSpeed   = 50 * time.Millisecond
	defaultLineHeight    = 1.0
	defaultLetterSpacing = 1.0
	fontsSeparator       = ","
	defaultCursorBlink   = true
	defaultWaitTimeout   = 15 * time.Second

	// The terminal starts at this size, and is resized to fit the video
	// once the settings are known.
	initialColumns = 80
	initialRows    = 24

	// Before running the tape, the shell is given time to show its prompt:
	// it is ready once it has been quiet for shellQuietTime.
	shellQuietTime    = 100 * time.Millisecond
	shellStartTimeout = 5 * time.Second

	// ttyd padded the terminal by 5 pixels on each side, and xterm.js kept
	// 15 pixels on the right for its scrollbar. The grid is sized with what
	// is left, as it was then.
	ttydPadding    = 10
	scrollbarWidth = 15

	dimensionProbeAttempts      = 6
	dimensionCorrectionAttempts = 5
)

var defaultWaitPattern = regexp.MustCompile(">$")

var defaultFontFamily = strings.Join([]string{
	"JetBrains Mono",
	"DejaVu Sans Mono",
	"Menlo",
	"Bitstream Vera Sans Mono",
	"Inconsolata",
	"Roboto Mono",
	"Hack",
	"Consolas",
	"ui-monospace",
	"monospace",
}, fontsSeparator)

// symbolsFallback are fonts used for symbols the chosen fonts lack. The Nerd
// Font ones draw Nerd Font icons when they are installed.
var symbolsFallback = []string{
	"Apple Symbols",
	"Symbols Nerd Font Mono",
	"Symbols Nerd Font",
}

// DefaultVHSOptions returns the default set of options to use for the setup function.
func DefaultVHSOptions() Options {
	style := DefaultStyleOptions()
	video := DefaultVideoOptions()
	video.Style = style
	screenshot := NewScreenshotOptions(video.Input, style)

	return Options{
		FontFamily:    defaultFontFamily,
		FontSize:      defaultFontSize,
		LetterSpacing: defaultLetterSpacing,
		LineHeight:    defaultLineHeight,
		TypingSpeed:   defaultTypingSpeed,
		Shell:         Shells[defaultShell],
		Theme:         DefaultTheme,
		CursorBlink:   defaultCursorBlink,
		Video:         video,
		Screenshot:    screenshot,
		WaitTimeout:   defaultWaitTimeout,
		WaitPattern:   defaultWaitPattern,
	}
}

// New creates a VHS instance with the default options.
func New() VHS {
	mu := &sync.Mutex{}
	opts := DefaultVHSOptions()
	return VHS{
		Options:   &opts,
		recording: true,
		mutex:     mu,
	}
}

// Start starts the shell in a terminal.
func (vhs *VHS) Start(ctx context.Context) error {
	vhs.mutex.Lock()
	defer vhs.mutex.Unlock()

	if vhs.started {
		return fmt.Errorf("vhs is already started")
	}

	term, err := StartTerminal(ctx, vhs.Options.Shell, initialColumns, initialRows)
	if err != nil {
		return err
	}
	term.WaitReady(ctx, shellQuietTime, shellStartTimeout)

	vhs.term = term
	vhs.close = term.Close
	vhs.started = true
	return nil
}

// Setup sets up the VHS instance and performs the necessary actions to reflect
// the options that are default and set by the user.
func (vhs *VHS) Setup() error {
	style := vhs.Options.Video.Style

	// By this point the setting commands have been executed, so the options
	// are final.
	renderer, err := NewRenderer(vhs.Options)
	if err != nil {
		return err
	}
	vhs.term.SetTheme(vhs.Options.Theme)

	// Account for the padding, margin, and window bar that will be added
	// during the render to determine the terminal size.
	padding := style.Padding
	margin := 0
	if style.MarginFill != "" {
		margin = style.Margin
	}
	bar := 0
	if style.WindowBar != "" {
		bar = style.WindowBarSize
	}

	cellW, cellH := renderer.CellSize()
	if style.Rows > 0 || style.Columns > 0 {
		if err := resolveRowsColumns(style, padding, margin, bar, cellW, cellH); err != nil {
			return err
		}
	}

	width := style.Width - double(padding) - double(margin)
	height := style.Height - double(padding) - double(margin) - bar
	if width <= 0 || height <= 0 {
		return fmt.Errorf("could not fit the terminal in %dx%d pixels", width, height)
	}
	cols, rows := fitGrid(width, height, cellW, cellH)

	renderer.SetSize(width, height, cols, rows)
	if err := vhs.term.Resize(cols, rows); err != nil {
		return err
	}
	vhs.term.SetCellSize(cellW, cellH)
	vhs.renderer = renderer

	_ = os.RemoveAll(vhs.Options.Video.Input)
	_ = os.MkdirAll(vhs.Options.Video.Input, 0o750)

	return nil
}

// fitGrid returns the number of columns and rows xterm.js gave a terminal
// of w×h pixels in ttyd.
func fitGrid(w, h, cellW, cellH int) (cols, rows int) {
	return max(2, (w-ttydPadding-scrollbarWidth)/cellW), max(1, (h-ttydPadding)/cellH) //nolint:mnd
}

// resolveRowsColumns derives the pixel Width/Height that give the requested
// Rows/Columns, overwriting style.Width/Height.
//
// It finds the same size VHS did when it measured xterm.js: it estimates
// the cell size from the grid that fits at the current size, then nudges the
// size until the grid is the one asked for. An error is returned rather than
// settling for a grid that doesn't match.
func resolveRowsColumns(style *StyleOptions, padding, margin, bar, cellW, cellH int) error {
	measure := func(w, h int) (int, int) { return fitGrid(w, h, cellW, cellH) }

	probeWidth := style.Width - double(padding) - double(margin)
	probeHeight := style.Height - double(padding) - double(margin) - bar

	var cellWidth, cellHeight float64
	var measured bool
	var lastCols, lastRows int
	for range dimensionProbeAttempts {
		cols, rows := measure(probeWidth, probeHeight)
		lastCols, lastRows = cols, rows
		if (style.Columns == 0 || cols >= style.Columns) && (style.Rows == 0 || rows >= style.Rows) {
			cellWidth = float64(probeWidth) / float64(cols)
			cellHeight = float64(probeHeight) / float64(rows)
			measured = true
			break
		}
		probeWidth = double(probeWidth)
		probeHeight = double(probeHeight)
	}
	if !measured {
		return fmt.Errorf(
			"could not fit %s: terminal measured %d columns x %d rows at %dx%d pixels after %d attempts",
			describeGrid(style.Columns, style.Rows),
			lastCols, lastRows, probeWidth, probeHeight, dimensionProbeAttempts,
		)
	}

	contentWidth, contentHeight := probeWidth, probeHeight
	if style.Columns > 0 {
		contentWidth = int(math.Round(cellWidth * float64(style.Columns)))
	}
	if style.Rows > 0 {
		contentHeight = int(math.Round(cellHeight * float64(style.Rows)))
	}

	var corrected bool
	for range dimensionCorrectionAttempts {
		cols, rows := measure(contentWidth, contentHeight)
		lastCols, lastRows = cols, rows
		converged := true
		if style.Columns > 0 && cols != style.Columns {
			contentWidth += int(math.Round(float64(style.Columns-cols) * cellWidth))
			converged = false
		}
		if style.Rows > 0 && rows != style.Rows {
			contentHeight += int(math.Round(float64(style.Rows-rows) * cellHeight))
			converged = false
		}
		if converged {
			corrected = true
			break
		}
	}
	if !corrected {
		return fmt.Errorf(
			"could not resolve a viewport for %s: closest match was %d columns x %d rows after %d attempts",
			describeGrid(style.Columns, style.Rows),
			lastCols, lastRows, dimensionCorrectionAttempts,
		)
	}

	if style.Columns > 0 {
		style.Width = roundUpToEven(contentWidth + double(padding) + double(margin))
	}
	if style.Rows > 0 {
		style.Height = roundUpToEven(contentHeight + double(padding) + double(margin) + bar)
	}
	return nil
}

// roundUpToEven rounds n up to the nearest even number. MP4 and WebM
// encoders require even width/height, and the grid-derived dimensions above
// can land on an odd pixel count.
func roundUpToEven(n int) int {
	if n%2 != 0 {
		return n + 1
	}
	return n
}

// describeGrid names the grid size that was requested, mentioning only the
// dimension(s) the tape actually set.
func describeGrid(columns, rows int) string {
	switch {
	case columns > 0 && rows > 0:
		return fmt.Sprintf("%d columns x %d rows", columns, rows)
	case columns > 0:
		return fmt.Sprintf("%d columns", columns)
	default:
		return fmt.Sprintf("%d rows", rows)
	}
}

const cleanupWaitTime = 100 * time.Millisecond

// terminate cleans up a VHS instance and stops the shell.
func (vhs *VHS) terminate() error {
	// Give some time for any commands executed (such as `rm`) to finish.
	//
	// If a user runs a long running command, they must sleep for the required time
	// to finish.
	time.Sleep(cleanupWaitTime)
	return vhs.term.Close()
}

// Cleanup individual frames.
//
//nolint:wrapcheck
func (vhs *VHS) Cleanup() error {
	err := os.RemoveAll(vhs.Options.Video.Input)
	if err != nil {
		return err
	}
	return os.RemoveAll(vhs.Options.Screenshot.input)
}

// Render starts rendering the individual frames into a video.
func (vhs *VHS) Render(ctx context.Context) error {
	var cmds []*exec.Cmd //nolint:prealloc

	// Render segments if any
	for _, seg := range vhs.segments {
		segOpts := vhs.Options.Video
		segOpts.StartingFrame = seg.StartFrame
		segOpts.NumFrames = seg.EndFrame - seg.StartFrame + 1
		if filepath.Ext(seg.Path) == gif {
			segOpts.Output.GIF = seg.Path
			cmds = append(cmds, MakeGIF(ctx, segOpts)...)
		} else {
			cmds = append(cmds, makeMedia(ctx, segOpts, seg.Path))
		}
	}

	// Apply Loop Offset by modifying frame sequence
	if err := vhs.ApplyLoopOffset(); err != nil {
		return err
	}

	// The frames are on disk: give the memory used to record them back to
	// the system before ffmpeg needs its own.
	debug.FreeOSMemory()

	// Generate the video(s) with the frames.
	cmds = append(cmds, MakeGIF(ctx, vhs.Options.Video)...)
	// The GIF palette is made next to the frames, which can be kept: it
	// isn't one of them.
	defer func() { _ = os.Remove(paletteFile(vhs.Options.Video)) }()
	cmds = append(cmds, MakeMP4(ctx, vhs.Options.Video))
	cmds = append(cmds, MakeWebM(ctx, vhs.Options.Video))
	cmds = append(cmds, MakeScreenshots(ctx, vhs.Options.Screenshot)...)

	for _, cmd := range cmds {
		if cmd == nil {
			continue
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			log.Println(string(out))
			return fmt.Errorf("render failed: %w", err)
		}
	}

	return nil
}

// Split records a video segment up to the current point.
func (vhs *VHS) Split(path string) {
	vhs.mutex.Lock()
	defer vhs.mutex.Unlock()

	start := vhs.lastSplitFrame + vhs.Options.Video.StartingFrame
	end := vhs.currentFrame
	if end >= start {
		vhs.segments = append(vhs.segments, VideoSegment{
			Path:       path,
			StartFrame: start,
			EndFrame:   end,
		})
		vhs.lastSplitFrame = end - vhs.Options.Video.StartingFrame + 1
	}
}

// ApplyLoopOffset by modifying frame sequence.
func (vhs *VHS) ApplyLoopOffset() error {
	if vhs.totalFrames <= 0 {
		return errors.New("no frames")
	}

	loopOffsetPercentage := vhs.Options.LoopOffset

	// Calculate # of frames to offset from LoopOffset percentage
	loopOffsetFrames := int(math.Ceil(loopOffsetPercentage / 100.0 * float64(vhs.totalFrames)))

	// Take care of overflow and keep track of exact offsetPercentage
	loopOffsetFrames = loopOffsetFrames % vhs.totalFrames

	// No operation if nothing to offset
	if loopOffsetFrames <= 0 {
		return nil
	}

	// Move all frames in [offsetStart, offsetEnd] to end of frame sequence
	offsetStart := vhs.Options.Video.StartingFrame
	offsetEnd := loopOffsetFrames

	// New starting frame will be the next frame after offsetEnd
	vhs.Options.Video.StartingFrame = offsetEnd + 1

	// Rename all text and cursor frame files in the range concurrently
	errCh := make(chan error)
	doneCh := make(chan bool)
	var wg sync.WaitGroup

	for counter := offsetStart; counter <= offsetEnd; counter++ {
		wg.Add(1)
		go func(frameNum int) {
			defer wg.Done()
			offsetFrameNum := frameNum + vhs.totalFrames
			if err := os.Rename(
				filepath.Join(vhs.Options.Video.Input, fmt.Sprintf(cursorFrameFormat, frameNum)),
				filepath.Join(vhs.Options.Video.Input, fmt.Sprintf(cursorFrameFormat, offsetFrameNum)),
			); err != nil {
				errCh <- fmt.Errorf("error applying offset to cursor frame: %w", err)
			}
		}(counter)

		wg.Add(1)
		go func(frameNum int) {
			defer wg.Done()
			offsetFrameNum := frameNum + vhs.totalFrames
			if err := os.Rename(
				filepath.Join(vhs.Options.Video.Input, fmt.Sprintf(textFrameFormat, frameNum)),
				filepath.Join(vhs.Options.Video.Input, fmt.Sprintf(textFrameFormat, offsetFrameNum)),
			); err != nil {
				errCh <- fmt.Errorf("error applying offset to text frame: %w", err)
			}
		}(counter)
	}

	go func() {
		wg.Wait()
		close(doneCh)
	}()

	select {
	case <-doneCh:
		return nil
	case err := <-errCh:
		// Bail out in case of an error while renaming
		return err
	}
}

// encodedLayer is a layer of a frame encoded to PNG, shared by the frames in
// which it looks the same.
type encodedLayer struct {
	done chan struct{}
	png  []byte
	err  error
}

// pngBuffers lets the PNG encoder reuse its buffers from frame to frame.
type pngBuffers struct{ pool sync.Pool }

func (p *pngBuffers) Get() *png.EncoderBuffer {
	b, _ := p.pool.Get().(*png.EncoderBuffer)
	return b
}

func (p *pngBuffers) Put(b *png.EncoderBuffer) { p.pool.Put(b) }

var pngEncoder = png.Encoder{CompressionLevel: png.BestSpeed, BufferPool: &pngBuffers{}}

// writeFrame writes the layers of frame n once they are encoded.
func writeFrame(dir string, n int, text, cursor *encodedLayer, hidden bool) error {
	textFormat, cursorFormat := textFrameFormat, cursorFrameFormat
	if hidden {
		textFormat, cursorFormat = hiddenTextFrameFormat, hiddenCursorFrameFormat
	}
	for _, l := range []struct {
		layer  *encodedLayer
		format string
	}{{cursor, cursorFormat}, {text, textFormat}} {
		<-l.layer.done
		if l.layer.err != nil {
			return l.layer.err
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf(l.format, n)), l.layer.png, 0o600); err != nil {
			return fmt.Errorf("error writing frame: %w", err)
		}
	}
	return nil
}

// Record begins the goroutine which renders the terminal into frames.
//
// Frames are encoded and written in the background so that slow encoding
// doesn't skew the frame timing. The text and cursor layers of a frame are
// only encoded when they change: frames that look the same as the previous
// one, in either layer, reuse its encoding.
func (vhs *VHS) Record(ctx context.Context) <-chan error {
	ch := make(chan error)
	interval := time.Second / time.Duration(vhs.Options.Video.Framerate)
	vhs.stopped = make(chan struct{})

	go func() {
		var wg sync.WaitGroup
		// Frames being encoded hold their images: bound how many.
		encoders := make(chan struct{}, max(2, runtime.NumCPU()/2)) //nolint:mnd
		encode := func(img *image.RGBA, release func(*image.RGBA)) *encodedLayer {
			l := &encodedLayer{done: make(chan struct{})}
			encoders <- struct{}{}
			wg.Go(func() {
				defer func() { <-encoders }()
				defer close(l.done)
				var b bytes.Buffer
				if err := pngEncoder.Encode(&b, img); err != nil {
					l.err = fmt.Errorf("error encoding frame: %w", err)
				}
				l.png = b.Bytes()
				release(img)
			})
			return l
		}
		var text, cursor *encodedLayer
		counter, hiddenCounter := 0, 0
		start := time.Now()
		for {
			select {
			case <-ctx.Done():
				close(vhs.stopped)
				wg.Wait()
				// The commands may still be using the terminal: it is closed,
				// but only let go of once they are done.
				_ = vhs.terminate()

				// Making the video only needs the frames: let go of what drew
				// them while ffmpeg runs.
				_ = vhs.renderer.Close()
				vhs.renderer = nil

				// Save total # of frames for offset calculation
				vhs.totalFrames = counter

				// Signal caller that we're done recording.
				close(ch)
				return

			case <-time.After(interval - time.Since(start)):
				// record last attempt
				start = time.Now()

				vhs.mutex.Lock()
				recording, capture := vhs.recording, vhs.Options.Screenshot.frameCapture
				vhs.mutex.Unlock()
				// While hidden, a frame is only drawn for a screenshot.
				if !recording && !capture {
					continue
				}

				t, c := vhs.renderer.Frame(vhs.term, start)
				if t != nil {
					text = encode(t, vhs.renderer.ReleaseText)
				}
				if c != nil {
					cursor = encode(c, vhs.renderer.ReleaseCursor)
				}

				shot := shotFrame{hidden: !recording}
				if recording {
					counter++
					shot.frame = counter
					vhs.mutex.Lock()
					vhs.currentFrame = counter
					vhs.mutex.Unlock()
				} else {
					hiddenCounter++
					shot.frame = hiddenCounter
				}
				text, cursor := text, cursor
				wg.Go(func() {
					if err := writeFrame(vhs.Options.Video.Input, shot.frame, text, cursor, shot.hidden); err != nil {
						ch <- err
					}
				})

				// Capture current frame and disable frame capturing
				if capture {
					vhs.mutex.Lock()
					vhs.Options.Screenshot.makeScreenshot(shot)
					vhs.mutex.Unlock()
				}
			}
		}
	}()

	return ch
}

// sleep waits for d, or until the recording stops. It reports whether the
// tape goes on.
func (vhs *VHS) sleep(d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-vhs.stopped:
		return false
	}
}

// ResumeRecording indicates to VHS that the recording should be resumed.
func (vhs *VHS) ResumeRecording() {
	vhs.mutex.Lock()
	defer vhs.mutex.Unlock()

	vhs.recording = true
}

// PauseRecording indicates to VHS that the recording should be paused.
func (vhs *VHS) PauseRecording() {
	vhs.mutex.Lock()
	defer vhs.mutex.Unlock()

	vhs.recording = false
}

// ScreenshotNextFrame indicates to VHS that screenshot of next frame must be
// taken, even while hidden. It waits until it is, so that what the tape does
// next, a Hide, more input or its end, doesn't change or lose it.
func (vhs *VHS) ScreenshotNextFrame(path string) {
	vhs.mutex.Lock()
	vhs.Options.Screenshot.enableFrameCapture(path)
	taken := vhs.Options.Screenshot.taken
	vhs.mutex.Unlock()

	if vhs.stopped != nil {
		select {
		case <-taken:
		case <-vhs.stopped:
		}
	}
}
