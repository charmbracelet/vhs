package main

import (
	"testing"

	"github.com/spf13/cobra"
)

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

func TestRootTapeCompletion(t *testing.T) {
	if rootCmd.ValidArgsFunction == nil {
		t.Fatal("root command does not offer tape path completion")
	}

	tests := []struct {
		name string
		args []string
		want cobra.ShellCompDirective
	}{
		{name: "first positional", want: cobra.ShellCompDirectiveDefault},
		{name: "after tape", args: []string{"example.tape"}, want: cobra.ShellCompDirectiveNoFileComp},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			completions, directive := rootCmd.ValidArgsFunction(rootCmd, tt.args, "e")
			if len(completions) != 0 || directive != tt.want {
				t.Fatalf("got completions %q with %v, want no completions with %v", completions, directive, tt.want)
			}
		})
	}
}
