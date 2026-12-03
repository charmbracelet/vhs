package main

import "testing"

func TestReplaceOutputs(t *testing.T) {
	tape := VideoOutputs{GIF: "tape.gif", Frames: "frames/"}
	o := tape
	replaceOutputs(&o, nil)
	if o != tape {
		t.Fatalf("expected the tape's outputs without -o, got %+v", o)
	}
	replaceOutputs(&o, []string{"flag.mp4"})
	if want := (VideoOutputs{MP4: "flag.mp4"}); o != want {
		t.Fatalf("expected %+v, got %+v", want, o)
	}
}
