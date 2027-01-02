package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"io"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	gtfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"golang.org/x/image/font/sfnt"
)

func newTestRenderer(tb testing.TB, opts Options) *Renderer {
	tb.Helper()
	r, err := NewRenderer(&opts)
	if err != nil {
		tb.Skipf("no fonts: %v", err)
	}
	return r
}

// newScreen returns a terminal without a shell, whose output the test
// writes, and a renderer sized to it.
func newScreen(tb testing.TB, cols, rows int) (*Terminal, *Renderer) {
	tb.Helper()
	opts := DefaultVHSOptions()
	r := newTestRenderer(tb, opts)
	term := newTerminal(cols, rows)
	term.SetTheme(opts.Theme)
	w, h := r.CellSize()
	r.SetSize(cols*w, rows*h, cols, rows)
	return term, r
}

func write(tb testing.TB, term *Terminal, s string) {
	tb.Helper()
	if _, err := term.emu.Write([]byte(s)); err != nil {
		tb.Fatal(err)
	}
}

// render renders a frame even if nothing changed since the last one.
func render(tb testing.TB, term *Terminal, r *Renderer, now time.Time) (text, cursor *image.RGBA) {
	tb.Helper()
	r.drawn = false
	text, cursor = r.Frame(term, now)
	if text == nil || cursor == nil {
		tb.Fatal("expected a frame")
	}
	return text, cursor
}

// cellCenter returns the color at the center of a cell.
func cellCenter(img *image.RGBA, r *Renderer, col, row int) color.RGBA {
	w, h := r.CellSize()
	return img.RGBAAt(col*w+w/2, row*h+h/2)
}

func TestRendererCellMetrics(t *testing.T) {
	opts := DefaultVHSOptions()
	base := newTestRenderer(t, opts)
	if base.cellW <= 0 || base.cellH <= 0 {
		t.Fatalf("invalid cell size %dx%d", base.cellW, base.cellH)
	}

	opts.LetterSpacing = 3
	if r := newTestRenderer(t, opts); r.cellW != base.cellW+2 {
		t.Errorf("letter spacing 3: expected cell width %d, got %d", base.cellW+2, r.cellW)
	}

	opts = DefaultVHSOptions()
	opts.LineHeight = 2
	if r := newTestRenderer(t, opts); r.cellH != 2*base.cellH {
		t.Errorf("line height 2: expected cell height %d, got %d", 2*base.cellH, r.cellH)
	}
}

func TestRendererCellWidthLikeChrome(t *testing.T) {
	// JetBrains Mono's W is 12px wide at 20px, but Chrome measured it as
	// 11.99998, so xterm.js made 12px cells with the 1px letter spacing.
	opts := DefaultVHSOptions()
	opts.FontFamily = "JetBrains Mono"
	for size, want := range map[int]int{15: 10, 20: 12, 25: 16, 30: 18, 35: 22, 40: 24, 50: 30} {
		opts.FontSize = size
		r := newTestRenderer(t, opts)
		f := r.fonts.face('W', styleRegular).fontFace
		if name, _ := f.font.Name(&f.buf, sfnt.NameIDFamily); !strings.HasPrefix(strings.ReplaceAll(name, " ", ""), "JetBrainsMono") {
			t.Skipf("JetBrains Mono is not installed, got %q", name)
		}
		if r.cellW != want {
			t.Errorf("size %d: expected %dpx cells, got %d", size, want, r.cellW)
		}
	}
}

func TestRendererMonospaceFallback(t *testing.T) {
	// A family that isn't installed must fall back to a monospace font, not
	// to the symbol fonts that come next.
	opts := DefaultVHSOptions()
	opts.FontFamily = "Font That Does Not Exist"
	r := newTestRenderer(t, opts)
	wide, _ := r.fonts.face('W', styleRegular).face.GlyphAdvance('W')
	narrow, _ := r.fonts.face('i', styleRegular).face.GlyphAdvance('i')
	if wide != narrow {
		t.Fatalf("expected a monospace font, 'W' is %v wide and 'i' %v", wide, narrow)
	}
}

func TestFontFamilies(t *testing.T) {
	symbols := "Apple Symbols,Symbols Nerd Font Mono,Symbols Nerd Font"
	tests := []struct {
		in             string
		want, fallback string
	}{
		{"DejaVu Sans Mono", "DejaVu Sans Mono,monospace", symbols},
		{"Hack, 'Fira Code' ,Apple Symbols", "Hack,Fira Code,monospace", "Apple Symbols," + symbols},
		{"Hack,monospace,Noto Sans", "Hack,monospace", "Noto Sans," + symbols},
		{"Hack,Monospace", "Hack,Monospace", symbols},
	}
	for _, tt := range tests {
		families, fallback := fontFamilies(tt.in)
		if got := strings.Join(families, ","); got != tt.want {
			t.Errorf("%q: expected families %q, got %q", tt.in, tt.want, got)
		}
		if got := strings.Join(fallback, ","); got != tt.fallback {
			t.Errorf("%q: expected fallback %q, got %q", tt.in, tt.fallback, got)
		}
	}
}

func TestFrameColors(t *testing.T) {
	term, r := newScreen(t, 10, 2)
	palette := DefaultTheme.palette()
	fg, bg, _, _ := DefaultTheme.colors()

	write(t, term, "\x1b[41m \x1b[0m")          // 0: red background
	write(t, term, "\x1b[48;5;196m \x1b[0m")    // 1: 256 color background
	write(t, term, "\x1b[48;2;1;2;3m \x1b[0m")  // 2: true color background
	write(t, term, "\x1b[7m \x1b[0m")           // 3: reverse
	write(t, term, "\x1b[31m\u2588\x1b[0m")     // 4: red full block
	write(t, term, "\x1b[1;31m\u2588\x1b[0m")   // 5: bold red is bright red
	write(t, term, "\x1b[2;31m\u2588\x1b[0m")   // 6: faint red
	write(t, term, "\x1b[38;5;3m\u2588\x1b[0m") // 7: indexed theme color
	write(t, term, "\x1b[8;31m\u2588\x1b[0m")   // 8: concealed
	// Row 1. 0: bold indexed red is bright red too, 1: past the first 8
	// colors it is the same.
	write(t, term, "\x1b[2;1H\x1b[1;38;5;1m\u2588\x1b[1;38;5;100m\u2588\x1b[0m")
	text, _ := render(t, term, r, time.Now())
	if got, want := cellCenter(text, r, 0, 1), toRGBA(palette[9]); got != want {
		t.Errorf("bold indexed red: expected %v, got %v", want, got)
	}
	if got, want := cellCenter(text, r, 1, 1), toRGBA(ansi.IndexedColor(100)); got != want {
		t.Errorf("bold indexed 100: expected %v, got %v", want, got)
	}

	tests := []struct {
		col  int
		want color.Color
	}{
		{0, palette[1]},
		{1, ansi.IndexedColor(196)},
		{2, color.RGBA{1, 2, 3, 0xff}},
		{3, fg},
		{4, palette[1]},
		{5, palette[9]},
		{6, blend(toRGBA(palette[1]), toRGBA(bg))},
		{7, palette[3]},
		{8, bg},
		{9, bg},
	}
	for _, tt := range tests {
		if got, want := cellCenter(text, r, tt.col, 0), toRGBA(tt.want); got != want {
			t.Errorf("cell %d: expected %v, got %v", tt.col, want, got)
		}
	}
}

// Erasing the whole screen with CSI 2 J fills the erased cells with the
// background that was active when the screen was erased, like xterm and
// v0.12.1 do; only text written after the reset keeps the default background.
func TestFrameEraseDisplayKeepsBackground(t *testing.T) {
	palette := DefaultTheme.palette()

	// A full-screen program sets a blue background, clears the screen,
	// resets the style and prints text.
	term, r := newScreen(t, 10, 3)
	write(t, term, "\x1b[44m\x1b[2J\x1b[0mdone")

	snap := term.Snapshot()
	for y := range 3 {
		for x := range 10 {
			c := snap.CellAt(x, y)
			if c == nil {
				t.Fatalf("cell %d,%d: missing", x, y)
			}
			if x < 4 && y == 0 {
				if want := string("done"[x]); c.Content != want {
					t.Errorf("text cell %d,%d: expected %q, got %q", x, y, want, c.Content)
				}
				if c.Style.Bg != nil {
					t.Errorf("text cell %d,%d: expected the default background, got %v", x, y, c.Style.Bg)
				}
				continue
			}
			if c.Content != " " || c.Style.Bg == nil {
				t.Errorf("cell %d,%d: expected a blank cell with the background active at the erase, got %q with background %v", x, y, c.Content, c.Style.Bg)
			}
		}
	}

	text, _ := render(t, term, r, time.Now())
	for y := range 3 {
		for x := range 10 {
			if x < 4 && y == 0 {
				continue // the text's glyphs mix their color into the cell
			}
			if got, want := cellCenter(text, r, x, y), toRGBA(palette[4]); got != want {
				t.Errorf("cell %d,%d: expected the blue background %v, got %v", x, y, want, got)
			}
		}
	}

	// A 24-bit background set with SGR is kept too.
	term, r = newScreen(t, 4, 2)
	write(t, term, "\x1b[48;2;1;2;3m\x1b[2J\x1b[0m")
	text, _ = render(t, term, r, time.Now())
	want := color.RGBA{1, 2, 3, 0xff}
	for y := range 2 {
		for x := range 4 {
			if got := cellCenter(text, r, x, y); got != want {
				t.Errorf("cell %d,%d: expected the 24-bit background %v, got %v", x, y, want, got)
			}
		}
	}

	// Erasing with the default background leaves the default background.
	term, r = newScreen(t, 4, 2)
	write(t, term, "\x1b[44m\x1b[0m\x1b[2J")
	text, _ = render(t, term, r, time.Now())
	_, bg, _, _ := DefaultTheme.colors()
	for y := range 2 {
		for x := range 4 {
			if got, want := cellCenter(text, r, x, y), toRGBA(bg); got != want {
				t.Errorf("cell %d,%d: expected the default background %v, got %v", x, y, want, got)
			}
		}
	}
}

func TestFrameCombiningMarks(t *testing.T) {
	term, r := newScreen(t, 6, 1)
	// 0: e and a combining acute, 2: precomposed é, 4: q and a combining
	// acute, which has no precomposed form.
	write(t, term, "e\u0301 \u00e9 q\u0301")
	text, _ := render(t, term, r, time.Now())
	w, h := r.CellSize()
	cell := func(col int) *image.RGBA {
		return text.SubImage(image.Rect(col*w, 0, (col+1)*w, h)).(*image.RGBA) //nolint:forcetypeassert
	}

	for y := range h {
		for x := range w {
			if a, b := cell(0).RGBAAt(x, y), cell(2).RGBAAt(2*w+x, y); a != b {
				t.Fatalf("expected e and a combining acute to look like é, pixel %d,%d is %v and %v", x, y, a, b)
			}
		}
	}
	_, bg, _, _ := DefaultTheme.colors()
	for y := range h {
		for x := 3 * w; x < 4*w; x++ {
			if got := text.RGBAAt(x, y); got != toRGBA(bg) {
				t.Fatalf("expected the acute over the q, not in the cell before it, found %v at %d,%d", got, x, y)
			}
		}
	}
}

func TestShapeDevanagari(t *testing.T) {
	r := newTestRenderer(t, DefaultVHSOptions())
	gf := r.fonts.face('\u0915', styleRegular)
	if gf == nil {
		t.Skip("no Devanagari font installed")
	}
	// क्ष is one conjunct glyph in fonts that shape Devanagari. Some, like
	// Unifont, have the letters but can't join them.
	if g := gf.shapeCluster("\u0915\u094d\u0937", r.fonts.size); len(g) != 1 {
		t.Skipf("the Devanagari font can't shape conjuncts, got %d glyphs for क्ष", len(g))
	}
	// The vowel sign of कि goes before the consonant.
	g := gf.shapeCluster("\u0915\u093f", r.fonts.size)
	if len(g) != 2 || g[1].gid != gf.glyphIndex('\u0915') || g[1].x <= g[0].x {
		t.Errorf("कि: expected the vowel sign first, got %+v", g)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4*r.cellW, r.cellH))
	if !r.drawShaped(img, 0, 0, "\u0915\u093f", styleRegular, image.White) {
		t.Error("expected कि to be drawn shaped")
	}
	if r.drawShaped(img, 0, 0, "e\u0301", styleRegular, image.White) {
		t.Error("expected Latin to be drawn as before")
	}
	// Clusters are shaped once.
	a := gf.shapeCluster("\u0915\u093f", r.fonts.size)
	if b := gf.shapeCluster("\u0915\u093f", r.fonts.size); &a[0] != &b[0] {
		t.Error("expected the shaped cluster to be cached")
	}
}

func TestFrameOverlineAndLinks(t *testing.T) {
	term, r := newScreen(t, 5, 1)
	// 0: overline, 1: overline off, 2: color 53 isn't an overline.
	write(t, term, "\x1b[53m \x1b[55m \x1b[38;5;53m \x1b[0m")
	// 3: a hyperlink, 4: after it.
	write(t, term, "\x1b]8;;https://charm.land\x1b\\ \x1b]8;;\x1b\\ ")
	text, _ := render(t, term, r, time.Now())
	w, _ := r.CellSize()
	fg, bg, _, _ := DefaultTheme.colors()
	underline := min(r.cellH-r.lineW, r.baseline+r.lineW)

	tests := []struct {
		name string
		x, y int
		want color.Color
	}{
		{"overline", w / 2, r.charTop, fg},
		{"overline off", w + w/2, r.charTop, bg},
		{"color 53", 2*w + w/2, r.charTop, bg},
		{"link underline", 3 * w, underline, fg},
		{"after the link", 4 * w, underline, bg},
	}
	for _, tt := range tests {
		if got, want := text.RGBAAt(tt.x, tt.y), toRGBA(tt.want); got != want {
			t.Errorf("%s: expected %v, got %v", tt.name, want, got)
		}
	}
}

func TestFrameOverlineAndBlink(t *testing.T) {
	term, r := newScreen(t, 4, 1)
	// 0: rapid blink isn't an overline, 1: overline, 2: blink off keeps it,
	// 3: reset clears it.
	write(t, term, "\x1b[6m \x1b[0;53m \x1b[5;25m \x1b[0m\x1b[25m ")
	text, _ := render(t, term, r, time.Now())
	w, _ := r.CellSize()
	fg, bg, _, _ := DefaultTheme.colors()
	for i, want := range []color.Color{bg, fg, fg, bg} {
		if got := text.RGBAAt(i*w+w/2, r.charTop); got != toRGBA(want) {
			t.Errorf("cell %d: expected %v, got %v", i, toRGBA(want), got)
		}
	}
}

func TestFontFamilyAliases(t *testing.T) {
	// Fonts are found by any of their family names, not only the one the
	// index of the system fonts has.
	system, err := fontscan.SystemFonts(log.New(io.Discard, "", 0), fontCacheDir())
	if err != nil {
		t.Skipf("no fonts: %v", err)
	}
	for _, fp := range system {
		if !fp.Runes.Contains('W') || fp.Aspect.Style != gtfont.StyleNormal || fp.Aspect.Weight != gtfont.WeightNormal {
			continue
		}
		for _, name := range familyNames(fp.Location.File, int(fp.Location.Index)) {
			if gtfont.NormalizeFamily(name) == fp.Family {
				continue
			}
			fs, err := newFontSet(name, defaultFontSize)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = fs.Close() })
			got := fs.face('W', styleRegular).file.(*os.File).Name() //nolint:forcetypeassert
			if got != fp.Location.File {
				t.Fatalf("expected %q to be %s, got %s", name, fp.Location.File, got)
			}
			return
		}
	}
	t.Skip("no font with more than one family name")
}

func TestFrameBoxDrawingFillsCell(t *testing.T) {
	term, r := newScreen(t, 2, 1)
	write(t, term, "\u2500\u2502") // horizontal, vertical
	text, _ := render(t, term, r, time.Now())
	w, h := r.CellSize()
	fg, _, _, _ := DefaultTheme.colors()
	want := toRGBA(fg)

	// The lines run from edge to edge, so they connect to their neighbors.
	for _, p := range []image.Point{{0, h / 2}, {w - 1, h / 2}, {w + w/2, 0}, {w + w/2, h - 1}} {
		if got := text.RGBAAt(p.X, p.Y); got != want {
			t.Errorf("pixel %v: expected %v, got %v", p, want, got)
		}
	}
}

func TestFrameCursor(t *testing.T) {
	term, r := newScreen(t, 4, 2)
	_, _, cursorColor, _ := DefaultTheme.colors()
	start := term.LastInput()
	transparent := color.RGBA{}

	_, cursor := render(t, term, r, start.Add(100*time.Millisecond))
	if got := cellCenter(cursor, r, 0, 0); got != toRGBA(cursorColor) {
		t.Errorf("expected the cursor at 0,0, got %v", got)
	}
	if got := cellCenter(cursor, r, 1, 0); got != transparent {
		t.Errorf("expected nothing but the cursor on the cursor layer, got %v", got)
	}

	// Blinking: off in the second interval after input.
	_, cursor = render(t, term, r, start.Add(cursorBlinkInterval+100*time.Millisecond))
	if got := cellCenter(cursor, r, 0, 0); got != transparent {
		t.Errorf("expected the cursor to blink off, got %v", got)
	}

	// A steady cursor doesn't blink.
	write(t, term, "\x1b[2 q")
	_, cursor = render(t, term, r, start.Add(cursorBlinkInterval+100*time.Millisecond))
	if got := cellCenter(cursor, r, 0, 0); got != toRGBA(cursorColor) {
		t.Errorf("expected a steady cursor, got %v", got)
	}

	write(t, term, "\x1b[?25l")
	_, cursor = render(t, term, r, start)
	if got := cellCenter(cursor, r, 0, 0); got != transparent {
		t.Errorf("expected a hidden cursor, got %v", got)
	}
}

func TestFrameUnchanged(t *testing.T) {
	term, r := newScreen(t, 4, 2)
	r.blink = false
	text, cursor := r.Frame(term, time.Now())
	if text == nil || cursor == nil || text.Rect != image.Rect(0, 0, r.width, r.height) {
		t.Fatalf("expected a %dx%d frame", r.width, r.height)
	}
	if text, cursor := r.Frame(term, time.Now()); text != nil || cursor != nil {
		t.Fatal("expected no new layers when nothing changed")
	}
	// Output changes both layers: the text, and the cursor moving.
	write(t, term, "x")
	if text, cursor := r.Frame(term, time.Now()); text == nil || cursor == nil {
		t.Fatal("expected new layers after output")
	}
	// Moving the cursor back over the same text changes the cursor only.
	write(t, term, "\b")
	if text, cursor := r.Frame(term, time.Now()); text != nil || cursor == nil {
		t.Fatal("expected only a new cursor layer after moving the cursor")
	}
	// Color changes change the text only.
	write(t, term, "\x1b[31mx\x1b[0m\b")
	if text, cursor := r.Frame(term, time.Now()); text == nil || cursor != nil {
		t.Fatal("expected only a new text layer after recoloring")
	}
}

func TestTerminalScroll(t *testing.T) {
	term, r := newScreen(t, 10, 10)
	for i := 1; i <= 30; i++ {
		write(t, term, fmt.Sprintf("line %d\r\n", i))
	}
	first := func() string { return term.Lines()[0] }
	if got := first(); got != "line 22" {
		t.Fatalf("expected the bottom of the output, got %q", got)
	}

	term.Scroll(-5)
	if got := first(); got != "line 17" {
		t.Fatalf("expected to scroll up 5 lines, got %q", got)
	}
	// New output doesn't move the viewport.
	write(t, term, "line 31\r\n")
	if got := first(); got != "line 17" {
		t.Fatalf("expected the viewport to stay put, got %q", got)
	}
	// The cursor isn't drawn while scrolled up.
	if _, cursor := render(t, term, r, term.LastInput()); !isTransparent(cursor) {
		t.Error("expected no cursor while scrolled up")
	}

	term.Scroll(-100)
	if got := first(); got != "line 1" {
		t.Fatalf("expected to stop at the top, got %q", got)
	}
	term.Scroll(100)
	if got := first(); got != "line 23" {
		t.Fatalf("expected to stop at the bottom, got %q", got)
	}

	term.Scroll(-3)
	term.userInput()
	if term.ViewOffset() != 0 {
		t.Fatal("expected input to scroll back to the bottom")
	}
}

func isTransparent(img *image.RGBA) bool {
	for _, b := range img.Pix {
		if b != 0 {
			return false
		}
	}
	return true
}

func BenchmarkFrame(b *testing.B) {
	term, r := newShellTerminal(b)
	term.SendText("ls -la /usr/bin | head -15; echo DO\"\"NE\r")
	waitForText(b, term, "DONE")
	b.ReportAllocs()
	var i int64
	for b.Loop() {
		i++
		r.drawn = false
		text, cur := r.Frame(term, time.Unix(i, 0))
		r.ReleaseText(text)
		r.ReleaseCursor(cur)
	}
}

func BenchmarkEncode(b *testing.B) {
	term, r := newShellTerminal(b)
	term.SendText("ls -la /usr/bin | head -15; echo DO\"\"NE\r")
	waitForText(b, term, "DONE")
	text, _ := r.Frame(term, time.Now())
	b.ReportAllocs()
	for b.Loop() {
		var buf bytes.Buffer
		if err := pngEncoder.Encode(&buf, text); err != nil {
			b.Fatal(err)
		}
	}
}

func newShellTerminal(tb testing.TB) (*Terminal, *Renderer) {
	tb.Helper()
	opts := DefaultVHSOptions()
	r := newTestRenderer(tb, opts)
	term, err := StartTerminal(context.Background(), Shell{Command: []string{"sh"}, Env: []string{"PS1=> "}}, 60, 20)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = term.Close() })
	term.SetTheme(opts.Theme)
	w, h := r.CellSize()
	r.SetSize(60*w, 20*h, 60, 20)
	return term, r
}

// waitForText waits until the text is anywhere on the screen.
func waitForText(tb testing.TB, term *Terminal, want string) {
	tb.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(strings.Join(term.Lines(), "\n"), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	tb.Fatalf("timed out waiting for %q, screen:\n%s", want, strings.Join(term.Lines(), "\n"))
}

func TestFrameVariationSelectors(t *testing.T) {
	r := newTestRenderer(t, DefaultVHSOptions())
	draw := func(s string) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 2*r.cellW, r.cellH))
		r.drawText(img, 0, 0, 1, s, styleRegular, color.RGBA{255, 255, 255, 255})
		return img.Pix
	}
	for _, s := range []string{"\u2764\ufe0e", "a\ufe0e", "a\ufe00", "a\ufe01"} {
		if !bytes.Equal(draw(s), draw(string([]rune(s)[0]))) {
			t.Errorf("%+q: expected the variation selector to draw nothing", s)
		}
	}
}

func TestFrameEmojiByDefault(t *testing.T) {
	r := newTestRenderer(t, DefaultVHSOptions())
	if r.fonts.emojiFace('\u2705') == nil {
		t.Skip("no color emoji font")
	}
	colorful := func(s string) bool {
		img := image.NewRGBA(image.Rect(0, 0, 2*r.cellW, r.cellH))
		r.drawText(img, 0, 0, 2, s, styleRegular, color.RGBA{255, 255, 255, 255})
		for i := 0; i < len(img.Pix); i += 4 {
			if p := img.Pix[i : i+3]; p[0] != p[1] || p[1] != p[2] {
				return true
			}
		}
		return false
	}
	for _, s := range []string{"\u231a", "\u2705", "\u2b50"} {
		if !colorful(s) {
			t.Errorf("%+q: expected a color emoji", s)
		}
		// The text form needs a font that has it in text; otherwise the
		// emoji is all there is to draw.
		text := r.fonts.face([]rune(s)[0], styleRegular)
		if text != nil && text.color == nil && colorful(s+"\ufe0e") {
			t.Errorf("%+q: expected text when asked for", s+"\ufe0e")
		}
	}
}
