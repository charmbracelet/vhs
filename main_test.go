package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestDefaultRecordShell(t *testing.T) {
	for env, want := range map[string]string{
		"":              defaultShell,
		"zsh":           "zsh",
		"/usr/bin/fish": "fish",
	} {
		t.Setenv("SHELL", env)
		if got := defaultRecordShell(); got != want {
			t.Errorf("SHELL=%q: got %q, want %q", env, got, want)
		}
	}
}

func TestRootTapeCompletion(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"rec.tape", "notes.txt", ".hidden.tape", "examples/demo.tape"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)

	noFile := cobra.ShellCompDirectiveNoFileComp
	tests := []struct {
		name      string
		args      []string
		want      []string
		directive cobra.ShellCompDirective
	}{
		{name: "empty", args: []string{""}, want: []string{"help", "new", "record", "examples" + string(filepath.Separator), "rec.tape"}, directive: noFile | cobra.ShellCompDirectiveNoSpace},
		{name: "subcommand prefix", args: []string{"r"}, want: []string{"record", "rec.tape"}, directive: noFile},
		{name: "directory", args: []string{"examples/"}, want: []string{"examples/demo.tape"}, directive: noFile},
		{name: "hidden", args: []string{".h"}, want: []string{".hidden.tape"}, directive: noFile},
		{name: "after tape", args: []string{"rec.tape", ""}, directive: noFile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			rootCmd.SetOut(&out)
			rootCmd.SetArgs(append([]string{cobra.ShellCompNoDescRequestCmd}, tt.args...))
			t.Cleanup(func() {
				rootCmd.SetOut(nil)
				rootCmd.SetArgs(nil)
			})
			if err := rootCmd.Execute(); err != nil {
				t.Fatal(err)
			}

			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			got, last := lines[:len(lines)-1], lines[len(lines)-1]
			for _, want := range tt.want {
				if !slices.Contains(got, want) {
					t.Errorf("completions %q are missing %q", got, want)
				}
			}
			for _, c := range got {
				if strings.Contains(c, "notes.txt") || (tt.args[0] == "" && c == ".hidden.tape") {
					t.Errorf("completions %q include %q", got, c)
				}
			}
			if tt.want == nil && len(got) != 0 {
				t.Errorf("got completions %q, want none", got)
			}
			if want := fmt.Sprintf(":%d", tt.directive); last != want {
				t.Errorf("got directive %s, want %s", last, want)
			}
		})
	}
}
