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
