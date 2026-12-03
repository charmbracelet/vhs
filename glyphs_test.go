package main

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

// emojiFonts returns the color emoji fonts on this machine: Apple's (sbix)
// and Noto's (CBDT), from the system or the Go module cache.
func emojiFonts(t *testing.T) []string {
	t.Helper()
	candidates := []string{
		"/System/Library/Fonts/Apple Color Emoji.ttc",
		"/usr/share/fonts/truetype/noto/NotoColorEmoji.ttf",
		"/usr/share/fonts/noto/NotoColorEmoji.ttf",
		"/usr/share/fonts/google-noto-emoji/NotoColorEmoji.ttf",
	}
	if out, err := exec.Command("go", "env", "GOMODCACHE").Output(); err == nil {
		matches, _ := filepath.Glob(filepath.Join(strings.TrimSpace(string(out)),
			"github.com/go-text/typesetting-utils@*/opentype/bitmap/NotoColorEmoji.ttf"))
		candidates = append(candidates, matches...)
	}
	var found []string
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			found = append(found, p)
		}
	}
	if len(found) == 0 {
		t.Skip("no color emoji font found")
	}
	return found
}

func TestColorGlyphs(t *testing.T) {
	for _, path := range emojiFonts(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			coll, err := opentype.ParseCollectionReaderAt(f)
			if err != nil {
				t.Fatal(err)
			}
			ft, err := coll.Font(0)
			if err != nil {
				t.Fatal(err)
			}
			colors, err := readColorGlyphs(f, 0)
			if err != nil || colors == nil {
				t.Fatalf("expected color glyphs, got %v", err)
			}
			var buf sfnt.Buffer
			gid, err := ft.GlyphIndex(&buf, '😀')
			if err != nil || gid == 0 {
				t.Fatalf("no glyph for an emoji: %v", err)
			}
			for _, ppem := range []int{8, 22, 64, 1000} {
				img, got, err := colors.glyph(gid, ppem)
				if err != nil || img.Bounds().Dx() < 8 || got <= 0 {
					t.Fatalf("ppem %d: expected an image, got %v (%v)", ppem, img, err)
				}
			}
			if _, _, err := colors.glyph(0, 22); err == nil {
				t.Fatal("expected no image for the missing glyph")
			}
		})
	}
}

func TestReadColorGlyphsOfTextFont(t *testing.T) {
	opts := DefaultVHSOptions()
	r := newTestRenderer(t, opts)
	f := r.fonts.face('W', styleRegular)
	if f.color != nil {
		t.Fatal("expected a text font to have no color glyphs")
	}
}

func TestEmojiAreDrawnInColor(t *testing.T) {
	emojiFonts(t)
	term, r := newScreen(t, 6, 1)
	write(t, term, "😀")
	text, _ := render(t, term, r, term.LastInput())
	w, h := r.CellSize()
	colors := map[[3]uint8]bool{}
	for y := range h {
		for x := range 2 * w {
			c := text.RGBAAt(x, y)
			colors[[3]uint8{c.R, c.G, c.B}] = true
		}
	}
	if len(colors) < 20 {
		t.Fatalf("expected a color image, got %d colors", len(colors))
	}
}

func TestFontFallbacks(t *testing.T) {
	r := newTestRenderer(t, DefaultVHSOptions())
	fs := r.fonts
	if f := fs.face('日', styleRegular); f == nil {
		t.Skip("no CJK font installed")
	}
	// Only checked where a color emoji font is installed: CI runners may have
	// none, and then emoji come from a monochrome font.
	if fs.emojiFace('😀') == nil {
		t.Log("no color emoji font installed; skipping the emoji check")
	} else if f := fs.face('😀', styleRegular); f == nil || f.color == nil {
		t.Error("expected emoji to come from a color font")
	}
	// Private use characters are only drawn from listed fonts, since they
	// mean something different in each font. The system monospace font may be
	// a Nerd Font, which is listed and so may draw them.
	if fs.resolve('\U000f0001', styleRegular) != nil {
		t.Log("a listed font has the private use character; skipping that check")
	} else if f := fs.face('\U000f0001', styleRegular); f != nil {
		t.Error("expected no face for an unlisted private use character")
	}
	// Bold falls back to the regular face, made bold.
	if f := fs.face('W', styleBold); f == nil {
		t.Error("expected a bold face")
	}
}

func TestSlant(t *testing.T) {
	mask := image.NewAlpha(image.Rect(0, 0, 4, 10))
	for i := range mask.Pix {
		mask.Pix[i] = 0xff
	}
	g := slant(&glyphMask{mask: mask, rect: image.Rect(1, 5, 5, 15)}, 15)
	if g.rect.Dx() <= 4 || g.rect.Dy() != 10 {
		t.Fatalf("expected a wider glyph of the same height, got %v", g.rect)
	}
	// The top row leans right, the bottom one stays on the baseline.
	if top, bottom := g.mask.Pix[g.mask.Stride-1], g.mask.Pix[(g.rect.Dy()-1)*g.mask.Stride]; top != 0xff || bottom != 0xff {
		t.Fatalf("expected the top row moved right and the bottom one in place")
	}
}

// coverage returns how much of the rectangle of the mask is covered.
func coverage(m *image.Alpha, r image.Rectangle) float64 {
	var sum float64
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			sum += float64(m.AlphaAt(x, y).A) / 0xff
		}
	}
	return sum / float64(r.Dx()*r.Dy())
}

func TestCustomGlyphs(t *testing.T) {
	r := newTestRenderer(t, DefaultVHSOptions())
	w, h := r.CellSize()
	glyph := func(ch rune) *image.Alpha {
		t.Helper()
		if !isCustomGlyph(ch) {
			t.Fatalf("%q is not a custom glyph", ch)
		}
		return r.customGlyph(ch)
	}
	row := func(m *image.Alpha, y int) float64 { return coverage(m, image.Rect(0, y, w, y+1)) }
	col := func(m *image.Alpha, x int) float64 { return coverage(m, image.Rect(x, 0, x+1, h)) }

	// Lines run edge to edge through the middle of the cell, 1 or 3 pixels
	// wide and crisp.
	if m := glyph('─'); row(m, h/2) != 1 || coverage(m, m.Rect) != float64(w)/float64(w*h) {
		t.Errorf("expected a 1 pixel line across the middle, got %.2f", coverage(m, m.Rect))
	}
	if m := glyph('━'); coverage(m, m.Rect) != 3*float64(w)/float64(w*h) {
		t.Errorf("expected a 3 pixel heavy line, got %.2f", coverage(m, m.Rect))
	}
	if m := glyph('│'); col(m, w/2) != 1 {
		t.Error("expected a line down the middle")
	}
	// A corner reaches the bottom and the right, not the top or left.
	if m := glyph('┌'); m.AlphaAt(w/2, h-1).A == 0 || m.AlphaAt(w-1, h/2).A == 0 || row(m, 0) != 0 || col(m, 0) != 0 {
		t.Error("expected a corner going down and right")
	}
	// A rounded corner has nothing where a square one has its corner.
	if m := glyph('╭'); m.AlphaAt(w/2, h/2).A != 0 || m.AlphaAt(w/2, h-1).A == 0 || m.AlphaAt(w-1, h/2).A == 0 {
		t.Error("expected a rounded corner")
	}
	// Double lines are two lines.
	if m := glyph('═'); coverage(m, m.Rect) != 2*float64(w)/float64(w*h) {
		t.Errorf("expected two lines, got %.2f", coverage(m, m.Rect))
	}
	// Dashes leave gaps.
	if m := glyph('┄'); row(m, h/2) >= 0.9 || row(m, h/2) <= 0.3 {
		t.Errorf("expected a dashed line, got %.2f", row(m, h/2))
	}
	// Shades are patterns of their density.
	for ch, want := range map[rune]float64{'░': 0.125, '▒': 0.25, '▓': 0.75} {
		if got := coverage(glyph(ch), image.Rect(0, 0, w/4*4, h/4*4)); got != want {
			t.Errorf("%q: expected %.3f coverage, got %.3f", ch, want, got)
		}
	}
	// Blocks fill whole pixels.
	if m := glyph('▄'); coverage(m, image.Rect(0, h/2+1, w, h)) != 1 || coverage(m, image.Rect(0, 0, w, h/2-1)) != 0 {
		t.Error("expected the lower half filled")
	}
	// Powerline arrows fill the left of the cell and point right.
	if m := glyph('\ue0b0'); col(m, 0) < 0.95 || m.AlphaAt(w-1, 0).A != 0 {
		t.Error("expected a right-pointing arrow")
	}
	if isCustomGlyph('a') || isCustomGlyph('日') {
		t.Error("expected text not to be a custom glyph")
	}
}

// cellsDiffer reports whether two renders differ within the first n cells.
func cellsDiffer(a, b *image.RGBA, r *Renderer, n int) bool {
	w, h := r.CellSize()
	for y := range h {
		for x := range n * w {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				return true
			}
		}
	}
	return false
}

// cellsBlank reports whether the cells from col on are the background.
func cellsBlank(img *image.RGBA, r *Renderer, col int) bool {
	w, h := r.CellSize()
	bg := img.RGBAAt(img.Rect.Max.X-1, img.Rect.Max.Y-1)
	for y := range h {
		for x := col * w; x < 8*w; x++ {
			if img.RGBAAt(x, y) != bg {
				return false
			}
		}
	}
	return true
}

func TestEmojiSequences(t *testing.T) {
	emojiFonts(t)
	draw := func(s string) (*image.RGBA, *Renderer) {
		term, r := newScreen(t, 8, 1)
		if r.fonts.emojiFace('👋') == nil {
			t.Skip("no color emoji font installed")
		}
		write(t, term, s)
		text, _ := render(t, term, r, term.LastInput())
		return text, r
	}

	hand, r := draw("👋")
	toned, _ := draw("👋🏽")
	if !cellsDiffer(hand, toned, r, 2) {
		t.Error("expected a skin tone to change the emoji")
	}
	if !cellsBlank(toned, r, 2) {
		t.Error("expected a skin tone to be part of the emoji, not drawn next to it")
	}

	for name, s := range map[string]string{
		"family":  "👨\u200d👩\u200d👧",
		"flag":    "🇺🇸",
		"couple":  "🧑🏽\u200d💻",
		"heart":   "❤\ufe0f",
		"rainbow": "🏳\ufe0f\u200d🌈",
	} {
		img, r := draw(s)
		if isTransparent(img) {
			t.Errorf("%s: expected an image", name)
		}
		if !cellsBlank(img, r, 2) {
			t.Errorf("%s: expected one emoji in two cells, found more drawn after them", name)
		}
	}

	// A sequence is a different image than its first emoji.
	man, r := draw("👨")
	family, _ := draw("👨\u200d👩\u200d👧")
	if !cellsDiffer(man, family, r, 2) {
		t.Error("expected a family to look different from one person")
	}
	// Flags are not drawn as the two letters of their country.
	flag, r := draw("🇺🇸")
	letters, _ := draw("US")
	if !cellsDiffer(flag, letters, r, 2) {
		t.Error("expected a flag, not letters")
	}
}

func TestClusterShaper(t *testing.T) {
	for _, path := range emojiFonts(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			s, err := newClusterShaper(f, 0)
			if err != nil {
				t.Fatal(err)
			}
			base := s.glyph("👋")
			if base == 0 {
				t.Fatal("expected a glyph for a single emoji")
			}
			seen := map[string]bool{}
			for _, seq := range []string{"👋🏽", "👨\u200d👩\u200d👧", "🇺🇸", "🇯🇵", "🧑🏽\u200d💻"} {
				g := s.glyph(seq)
				if g == 0 || g == base {
					t.Errorf("%q: expected its own glyph, got %d (single emoji is %d)", seq, g, base)
				}
				if seen[fmt.Sprint(g)] {
					t.Errorf("%q: expected a glyph of its own, got a repeat", seq)
				}
				seen[fmt.Sprint(g)] = true
			}
			// Text with no emoji sequence has more than one glyph.
			if g := s.glyph("ab"); g != 0 {
				t.Errorf("expected no single glyph for two letters, got %d", g)
			}
			// The selector is ignored when the font keeps it as a glyph.
			if g := s.glyph("❤\ufe0f"); g == 0 {
				t.Error("expected a glyph for a heart with the emoji selector")
			}
		})
	}
}

func TestSlimFontKeepsGlyphNumbers(t *testing.T) {
	for _, path := range emojiFonts(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			data, err := slimFont(f, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(data) > 8<<20 {
				t.Fatalf("expected a font without images, got %d bytes", len(data))
			}
			orig, err := opentype.ParseCollectionReaderAt(f)
			if err != nil {
				t.Fatal(err)
			}
			ft, _ := orig.Font(0)
			shaper, err := newClusterShaper(f, 0)
			if err != nil {
				t.Fatal(err)
			}
			var buf sfnt.Buffer
			for _, r := range "😀👍a" {
				want, _ := ft.GlyphIndex(&buf, r)
				got, _ := shaper.face.NominalGlyph(r)
				if sfnt.GlyphIndex(got) != want {
					t.Errorf("%q: glyph %d in the font, %d in the slim copy", r, want, got)
				}
			}
		})
	}
}
