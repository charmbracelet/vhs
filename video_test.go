package main

import (
	"strings"
	"testing"
)

func TestVideoEvenSize(t *testing.T) {
	for _, tt := range []struct {
		file          string
		width, height int
		pad           bool
	}{
		{"out.mp4", 801, 300, true},
		{"out.webm", 800, 301, true},
		{"out.mp4", 800, 300, false},
		{"out.gif", 801, 301, false},
	} {
		opts := DefaultVideoOptions()
		opts.Style = DefaultStyleOptions()
		opts.Style.Width, opts.Style.Height = tt.width, tt.height
		args := strings.Join(buildFFopts(opts, tt.file), " ")
		if got := strings.Contains(args, "pad=ceil(iw/2)*2:ceil(ih/2)*2"); got != tt.pad {
			t.Errorf("%s at %dx%d: expected padding to an even size %v, got %v", tt.file, tt.width, tt.height, tt.pad, got)
		}
	}
}

func TestLoopFilterSizeAndShortest(t *testing.T) {
	opts := DefaultVideoOptions()
	opts.Style = DefaultStyleOptions()
	opts.Style.WindowBar = "Colorful"
	opts.Style.WindowBarSize = 30
	opts.Style.BorderRadius = 10

	args := strings.Join(buildFFopts(opts, "out.gif"), " ")

	if strings.Contains(args, "loop=-1[") {
		t.Errorf("expected loop filter to set size=1, got args: %s", args)
	}
	if !strings.Contains(args, "loop=-1:size=1[loopbar]") {
		t.Errorf("expected window bar loop filter to specify size=1, got args: %s", args)
	}
	if !strings.Contains(args, "overlay=0:30:shortest=1:format=auto[withbar]") {
		t.Errorf("expected window bar overlay to specify shortest=1, got args: %s", args)
	}
	if !strings.Contains(args, "loop=-1:size=1[loopmask]") {
		t.Errorf("expected border radius mask loop filter to specify size=1, got args: %s", args)
	}
	if !strings.Contains(args, "alphamerge=shortest=1[rounded]") {
		t.Errorf("expected border radius alphamerge to specify shortest=1, got args: %s", args)
	}
}
