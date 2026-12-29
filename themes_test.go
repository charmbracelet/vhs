package main

import (
	"errors"
	"image/color"
	"reflect"
	"sort"
	"testing"
)

func TestFindAllThemes(t *testing.T) {
	themes, err := sortedThemeNames()
	if err != nil {
		t.Fatal(err)
	}
	expect := 348
	if l := len(themes); l != expect {
		t.Errorf("expected to load %d themes, got %d", expect, l)
	}
}

func TestFindTheme(t *testing.T) {
	tests := []struct {
		tname string
		theme string
		err   error
	}{
		{
			tname: "exact match",
			theme: "Catppuccin Latte",
			err:   nil,
		},
		{
			tname: "match found",
			theme: "caTppuccin ltt",
			err:   ThemeNotFoundError{"caTppuccin ltt", []string{"Catppuccin Latte"}},
		},
		{
			tname: "no match found",
			theme: "stArf1sh",
			err:   ThemeNotFoundError{"stArf1sh", []string{}},
		},
		{
			tname: "single char",
			theme: "s",
			err:   ThemeNotFoundError{"s", []string{}},
		},
		{
			tname: "empty string",
			theme: "",
			err:   ThemeNotFoundError{"", []string{}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.tname, func(t *testing.T) {
			_, err := findTheme(tc.theme)
			if tc.err != nil {
				if err == nil {
					t.Fatal("expected an error:", tc.err)
				}
				// check we got the right error
				var perr ThemeNotFoundError
				if !errors.As(err, &perr) {
					t.Fatal(err)
				}
				gotErr := err.(ThemeNotFoundError)
				wantErr := tc.err.(ThemeNotFoundError)
				// check suggestions
				sort.Strings(gotErr.Suggestions)
				sort.Strings(wantErr.Suggestions)
				if !reflect.DeepEqual(gotErr.Suggestions, wantErr.Suggestions) {
					t.Fatalf("got != want. got: %v, want: %v", err, tc.err)
				}
				// check names
				if !reflect.DeepEqual(gotErr.Theme, wantErr.Theme) {
					t.Fatalf("got != want. got: %v, want: %v", err, tc.err)
				}
			}
			if err != nil && tc.err == nil {
				t.Fatal("unexpected error:", err)
			}
		})
	}
}

func TestThemeDefaultsLikeXterm(t *testing.T) {
	// Colors a JSON theme leaves out are xterm.js' defaults.
	theme, err := getJSONTheme(`{"green": "#00ff00"}`)
	if err != nil {
		t.Fatal(err)
	}
	palette := theme.palette()
	for i, want := range map[int]color.RGBA{
		1: {0xcc, 0, 0, 0xff},
		2: {0, 0xff, 0, 0xff},
		9: {0xef, 0x29, 0x29, 0xff},
	} {
		if got := toRGBA(palette[i]); got != want {
			t.Errorf("color %d: expected %v, got %v", i, want, got)
		}
	}
	fg, bg, cursor, accent := theme.colors()
	white, black := color.RGBA{0xff, 0xff, 0xff, 0xff}, color.RGBA{0, 0, 0, 0xff}
	for name, c := range map[string]struct{ got, want color.RGBA }{
		"foreground": {toRGBA(fg), white}, "background": {toRGBA(bg), black},
		"cursor": {toRGBA(cursor), white}, "cursor accent": {toRGBA(accent), black},
	} {
		if c.got != c.want {
			t.Errorf("%s: expected %v, got %v", name, c.want, c.got)
		}
	}
}

func BenchmarkFindTheme(b *testing.B) {
	for _, name := range []string{"Catppuccin Latte", "Catppuccin Ltte"} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				_, _ = findTheme(name)
			}
		})
	}
}
