package main

import (
	"os"
	"path/filepath"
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

func TestWriteFrameLists(t *testing.T) {
	for _, tt := range []struct {
		name          string
		start, frames int
		changed       []int
		want          string
	}{
		{
			name: "runs", start: 1, frames: 6, changed: []int{1, 3, 4},
			want: "1 2\n3 1\n4 2\n6\n",
		},
		{
			name: "last frame differs", start: 1, frames: 3, changed: []int{1, 3},
			want: "1 2\n3\n",
		},
		{
			name: "single frame", start: 1, frames: 1, changed: []int{1},
			want: "1\n",
		},
		{
			// LoopOffset renamed frames 1 and 2 to 7 and 8: the video
			// starts at 3, in the middle of the frames that look like 2.
			name: "loop offset", start: 3, frames: 6, changed: []int{1, 2, 5},
			want: "3 2\n5 2\n7 1\n8\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			opts := DefaultVideoOptions()
			opts.Input = t.TempDir()
			opts.StartingFrame, opts.FrameCount = tt.start, tt.frames
			if err := writeFrameLists(opts, tt.changed); err != nil {
				t.Fatal(err)
			}
			for list, layer := range map[string]string{textFrameList: "text", cursorFrameList: "cursor"} {
				b, err := os.ReadFile(filepath.Join(opts.Input, list))
				if err != nil {
					t.Fatal(err)
				}
				// Each line of want is a frame and how many frames it lasts.
				got := strings.TrimPrefix(string(b), "ffconcat version 1.0\n")
				got = strings.ReplaceAll(got, "file 'frame-"+layer+"-0000", "")
				got = strings.ReplaceAll(got, ".png'\nduration ", " ")
				got = strings.ReplaceAll(got, ".png'\n", "\n")
				if got != tt.want {
					t.Errorf("%s list: got %q, want %q", layer, got, tt.want)
				}
			}
		})
	}
}
