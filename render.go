package main

import (
	"fmt"
	"hash/maphash"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
	"golang.org/x/text/unicode/norm"
)

// cursorBlinkInterval is how long the cursor stays on, then off, while
// blinking, matching xterm.js.
const cursorBlinkInterval = 600 * time.Millisecond

// Renderer rasterizes the terminal into frames: an opaque text layer and a
// transparent cursor layer, the same two layers xterm.js used to draw.
type Renderer struct {
	fonts *fontSet

	// Cell size in pixels, where text sits in a cell, and the thickness of
	// drawn lines.
	cellW, cellH      int
	glyphX, baseline  int
	charTop           int
	strikeY, lineW    int
	width, height     int
	origin            image.Point
	blink             bool
	cursor, accent    color.Color
	glyphs            map[glyphKey]*glyphMask
	colorGlyphs       map[colorKey]*image.RGBA
	custom            map[rune]*image.Alpha
	seed              maphash.Seed
	textPool, curPool sync.Pool

	// What the last frame drew, to tell when the layers change, and memory
	// reused from frame to frame.
	lastText, lastCursor uint64
	drawn                bool
	snapshot             uv.ScreenBuffer
	cells                []cellDraw
}

type glyphKey struct {
	r      rune
	face   font.Face
	italic bool
	// gid is set instead of r for glyphs of shaped clusters.
	gid sfnt.GlyphIndex
}

// colorKey is a color glyph drawn over a number of cells.
type colorKey struct {
	face  *fontFace
	gid   sfnt.GlyphIndex
	cells int
}

// glyphMask is a rasterized glyph and where it goes relative to the top-left
// of its cell.
type glyphMask struct {
	mask *image.Alpha
	rect image.Rectangle
}

// NewRenderer loads the fonts and measures the cells for the given options.
func NewRenderer(opts *Options) (*Renderer, error) {
	fonts, err := newFontSet(opts.FontFamily, opts.FontSize)
	if err != nil {
		return nil, err
	}
	gf := fonts.face('W', styleRegular)
	face := gf.face
	adv, _ := face.GlyphAdvance('W')
	charW := adv.Floor()
	if a, ok := gf.browserAdvance('W', fonts.size); ok {
		charW = int(math.Floor(a))
	}
	m := face.Metrics()

	// Cell metrics follow xterm.js: the character width, as Chrome measured
	// it, is floored and the letter spacing rounded, the character height is
	// the font's ascent and descent, each rounded like Chrome does, and line
	// height scales it with the text centered vertically.
	spacing := int(math.Round(opts.LetterSpacing))
	ascent, descent := gf.verticalMetrics(fonts.size)
	charH := int(math.Round(ascent) + math.Round(descent))
	r := &Renderer{
		fonts:       fonts,
		cellW:       max(1, charW+spacing),
		cellH:       max(1, int(math.Floor(float64(charH)*opts.LineHeight))),
		glyphX:      max(0, spacing/2),                                  //nolint:mnd
		lineW:       max(1, int(math.Round(float64(opts.FontSize)/15))), //nolint:mnd
		blink:       opts.CursorBlink,
		glyphs:      map[glyphKey]*glyphMask{},
		colorGlyphs: map[colorKey]*image.RGBA{},
		custom:      map[rune]*image.Alpha{},
		seed:        maphash.MakeSeed(),
	}
	top := 0
	if r.cellH != charH {
		top = int(math.Round(float64(r.cellH-charH) / 2)) //nolint:mnd
	}
	r.charTop = top
	r.baseline = top + int(math.Round(ascent))
	xHeight := m.XHeight.Round()
	if xHeight <= 0 {
		xHeight = m.Ascent.Round() * 2 / 3 //nolint:mnd
	}
	r.strikeY = r.baseline - xHeight/2 //nolint:mnd
	_, _, r.cursor, r.accent = opts.Theme.colors()
	return r, nil
}

// CellSize returns the size of a terminal cell in pixels.
func (r *Renderer) CellSize() (w, h int) { return r.cellW, r.cellH }

// SetSize sets the size of the frames in pixels, and of the terminal in
// cells, which is centered in the frames.
func (r *Renderer) SetSize(w, h, cols, rows int) {
	r.width, r.height = w, h
	r.origin = image.Pt(max(0, (w-cols*r.cellW)/2), max(0, (h-rows*r.cellH)/2)) //nolint:mnd
}

// Close lets go of the fonts, the glyphs drawn with them, and the memory
// frames were drawn with.
func (r *Renderer) Close() error {
	clear(r.glyphs)
	clear(r.colorGlyphs)
	clear(r.custom)
	r.cells = nil
	r.snapshot = uv.ScreenBuffer{}
	r.textPool, r.curPool = sync.Pool{}, sync.Pool{}
	return r.fonts.Close()
}

// ReleaseText and ReleaseCursor return frame images to be reused once they
// have been encoded.
func (r *Renderer) ReleaseText(img *image.RGBA)   { r.textPool.Put(img) }
func (r *Renderer) ReleaseCursor(img *image.RGBA) { r.curPool.Put(img) }

func (r *Renderer) newImage(pool *sync.Pool) *image.RGBA {
	if img, ok := pool.Get().(*image.RGBA); ok && img.Rect.Dx() == r.width && img.Rect.Dy() == r.height {
		return img
	}
	return image.NewRGBA(image.Rect(0, 0, r.width, r.height))
}

// cellDraw is a cell resolved to the colors it is drawn with.
type cellDraw struct {
	x, y    int
	cell    *uv.Cell
	fg, bg  color.RGBA
	ul      color.RGBA
	style   fontStyle
	conceal bool
	// link is set for the cells of a hyperlink, which are underlined.
	link bool
}

// cursorState is what the cursor layer depends on.
type cursorState struct {
	visible bool
	pos     uv.Position
	style   cvt.CursorStyle
}

// Frame renders the terminal into its two layers, the text and the cursor.
// A layer that looks the same as in the last frame isn't drawn again, and is
// returned as nil.
func (r *Renderer) Frame(t *Terminal, now time.Time) (text, cursor *image.RGBA) {
	t.SnapshotInto(&r.snapshot)
	buf := r.snapshot
	offset := t.ViewOffset()
	defFg, defBg := t.Colors()
	fg0, bg0 := toRGBA(defFg), toRGBA(defBg)

	var palette [256]color.RGBA
	var paletteSet [256]bool
	indexed := func(i int) color.RGBA {
		if !paletteSet[i] {
			palette[i] = toRGBA(t.emu.IndexedColor(i))
			paletteSet[i] = true
		}
		return palette[i]
	}
	resolve := func(c color.Color, def color.RGBA, bold bool) color.RGBA {
		switch c := c.(type) {
		case nil:
			return def
		case ansi.BasicColor:
			if bold && c < 8 { //nolint:mnd
				c += 8
			}
			return indexed(int(c))
		case ansi.IndexedColor:
			// xterm.js brightens bold text in the first 8 colors however
			// they were set.
			if bold && c < 8 { //nolint:mnd
				c += 8
			}
			return indexed(int(c))
		default:
			return toRGBA(c)
		}
	}

	var h maphash.Hash
	h.SetSeed(r.seed)
	writeColor := func(c color.RGBA) { _, _ = h.Write([]byte{c.R, c.G, c.B, c.A}) }
	writeInt := func(i int) { _, _ = h.Write([]byte{byte(i), byte(i >> 8), byte(i >> 16)}) } //nolint:gosec,mnd
	writeColor(bg0)

	cells := r.cells[:0]
	for y := range buf.Height() {
		for x := 0; x < buf.Width(); {
			c := buf.CellAt(x, y)
			if c == nil || c.IsZero() {
				x++
				continue
			}
			st := c.Style
			bold := st.Attrs&uv.AttrBold != 0
			d := cellDraw{
				x: x, y: y, cell: c,
				fg:      resolve(st.Fg, fg0, bold),
				bg:      resolve(st.Bg, bg0, false),
				conceal: st.Attrs&uv.AttrConceal != 0,
				link:    c.Link.URL != "",
			}
			if st.Attrs&uv.AttrReverse != 0 {
				d.fg, d.bg = d.bg, d.fg
			}
			if st.Attrs&uv.AttrFaint != 0 {
				d.fg = blend(d.fg, d.bg)
			}
			d.ul = d.fg
			if st.UnderlineColor != nil {
				d.ul = resolve(st.UnderlineColor, fg0, false)
			}
			if bold {
				d.style |= styleBold
			}
			if st.Attrs&uv.AttrItalic != 0 {
				d.style |= styleItalic
			}
			cells = append(cells, d)

			_, _ = h.WriteString(c.Content)
			writeInt(x)
			writeInt(c.Width)
			_, _ = h.Write([]byte{st.Attrs, st.Underline})
			if d.link {
				_, _ = h.Write([]byte{1})
			}
			writeColor(d.fg)
			writeColor(d.bg)
			writeColor(d.ul)
			x += max(c.Width, 1)
		}
		writeInt(-1)
	}
	r.cells = cells

	// Images from the kitty graphics protocol or sixel.
	var images []cvt.ImagePlacement
	if offset == 0 {
		images = t.emu.Images()
	}
	for _, im := range images {
		_, _ = h.WriteString(fmt.Sprintf("%p", im.Image))
		for _, v := range []int{im.Bounds.Min.X, im.Bounds.Min.Y, im.Bounds.Max.X, im.Bounds.Max.Y, im.Offset.X, im.Offset.Y, im.Source.Min.X, im.Source.Min.Y, im.Source.Max.X, im.Source.Max.Y} {
			writeInt(v)
		}
	}
	textHash := h.Sum64()

	h.Reset()
	cur := r.cursorState(t, buf, offset, now)
	if cur.visible {
		writeInt(cur.pos.X)
		writeInt(cur.pos.Y)
		writeInt(int(cur.style))
		// A block cursor draws the character under it.
		if c := buf.CellAt(cur.pos.X, cur.pos.Y); c != nil && cur.style == cvt.CursorBlock {
			_, _ = h.WriteString(c.Content)
			writeInt(c.Width)
			_, _ = h.Write([]byte{c.Style.Attrs})
		}
	}
	cursorHash := h.Sum64()

	if !r.drawn || textHash != r.lastText {
		text = r.newImage(&r.textPool)
		draw.Draw(text, text.Rect, image.NewUniform(bg0), image.Point{}, draw.Src)
		for _, d := range cells {
			if d.bg != bg0 {
				draw.Draw(text, r.cellRect(d.x, d.y, d.cell.Width), image.NewUniform(d.bg), image.Point{}, draw.Src)
			}
		}
		r.drawImages(text, images, true)
		for _, d := range cells {
			r.drawCell(text, d)
		}
		r.drawImages(text, images, false)
	}
	if !r.drawn || cursorHash != r.lastCursor {
		cursor = r.newImage(&r.curPool)
		clear(cursor.Pix)
		if cur.visible {
			r.drawCursor(cursor, buf, cur)
		}
	}
	r.lastText, r.lastCursor, r.drawn = textHash, cursorHash, true
	return text, cursor
}

// drawImages draws the images below the text (z < 0) or above it, each
// scaled from its source rectangle to the cells it covers.
func (r *Renderer) drawImages(dst *image.RGBA, images []cvt.ImagePlacement, below bool) {
	for _, im := range images {
		if (im.Z < 0) != below {
			continue
		}
		minPt := image.Pt(r.origin.X+im.Bounds.Min.X*r.cellW+im.Offset.X, r.origin.Y+im.Bounds.Min.Y*r.cellH+im.Offset.Y)
		maxPt := image.Pt(r.origin.X+im.Bounds.Max.X*r.cellW, r.origin.Y+im.Bounds.Max.Y*r.cellH)
		xdraw.CatmullRom.Scale(dst, image.Rectangle{Min: minPt, Max: maxPt}, im.Image, im.Source, draw.Over, nil)
	}
}

// cursorState reports where and how the cursor is drawn, if at all.
func (r *Renderer) cursorState(t *Terminal, buf uv.ScreenBuffer, offset int, now time.Time) cursorState {
	style, blink := t.emu.CursorStyle()
	st := cursorState{
		visible: !t.emu.CursorHidden() && offset == 0,
		pos:     t.emu.CursorPosition(),
		style:   style,
	}
	if st.visible && r.blink && blink {
		st.visible = (now.Sub(t.LastInput())/cursorBlinkInterval)%2 == 0 //nolint:mnd
	}
	st.pos.X = min(max(st.pos.X, 0), buf.Width()-1)
	st.pos.Y = min(max(st.pos.Y, 0), buf.Height()-1)
	return st
}

func (r *Renderer) cellRect(x, y, width int) image.Rectangle {
	px, py := r.origin.X+x*r.cellW, r.origin.Y+y*r.cellH
	return image.Rect(px, py, px+max(width, 1)*r.cellW, py+r.cellH)
}

func (r *Renderer) drawCell(dst *image.RGBA, d cellDraw) {
	c := d.cell
	rect := r.cellRect(d.x, d.y, c.Width)
	px, py := rect.Min.X, rect.Min.Y
	if !d.conceal && c.Content != "" && c.Content != " " {
		r.drawText(dst, px, py, max(c.Width, 1), c.Content, d.style, d.fg)
	}

	width := rect.Dx()
	switch {
	case d.link:
		// xterm.js draws hyperlinks with a dashed underline, whatever the
		// underline style.
		r.drawUnderline(dst, px, py, width, uv.UnderlineDashed, d.ul)
	case c.Style.Underline != uv.UnderlineNone:
		r.drawUnderline(dst, px, py, width, c.Style.Underline, d.ul)
	}
	if c.Style.Attrs&uv.AttrStrikethrough != 0 {
		fill(dst, image.Rect(px, py+r.strikeY, px+width, py+r.strikeY+r.lineW), d.fg)
	}
	// Overlines are stored as rapid blink, see Terminal.registerHandlers.
	if c.Style.Attrs&uv.AttrRapidBlink != 0 {
		fill(dst, image.Rect(px, py+r.charTop, px+width, py+r.charTop+r.lineW), d.fg)
	}
}

// drawText draws a grapheme cluster over a number of cells, with its
// top-left at px, py.
func (r *Renderer) drawText(dst *image.RGBA, px, py, cells int, s string, style fontStyle, fg color.RGBA) {
	first, n := utf8.DecodeRuneInString(s)
	if n < len(s) {
		// Letters followed by combining marks are drawn precomposed when
		// Unicode has them, like browsers do.
		s = norm.NFC.String(s)
		first, n = utf8.DecodeRuneInString(s)
	}
	if n == len(s) && r.drawCustomGlyph(dst, px, py, first, fg) {
		return
	}
	// Emoji are drawn from the images in their font. A variation selector
	// asks for the emoji of a character that also has a text form, and
	// some characters are emoji unless one asks for the text form.
	gf := r.fonts.face(first, style)
	if strings.ContainsRune(s, emojiPresentation) ||
		unicode.Is(emojiByDefault, first) && !strings.ContainsRune(s, textPresentation) {
		if e := r.fonts.emojiFace(first); e != nil {
			gf = e
		}
	}
	if gf != nil && gf.color != nil {
		// A sequence (a skin tone, a ZWJ sequence, a flag) is one image if
		// the font has one for it, found by shaping it.
		if n < len(s) {
			if gid := gf.sequenceGlyph(s); gid != 0 && r.drawColorGlyph(dst, px, py, cells, gf, gid) {
				return
			}
		}
		if r.drawColorGlyph(dst, px, py, cells, gf, gf.glyphIndex(first)) {
			return
		}
	}
	// A flag the font has no image for is made of two regional indicators.
	// Draw their letters, the country code, instead.
	if isRegionalIndicator(first) {
		x := px
		for _, ch := range s {
			if isRegionalIndicator(ch) {
				r.drawText(dst, x, py, 1, string('A'+ch-regionalIndicatorA), style, fg)
				x += r.cellW
			}
		}
		return
	}

	src := image.NewUniform(fg)
	if n < len(s) && r.drawShaped(dst, px, py, s, style, src) {
		return
	}
	var base *glyphMask
	for _, ch := range s {
		if unicode.Is(unicode.Variation_Selector, ch) {
			// They choose how the character before is drawn, and some
			// fonts have a visible placeholder glyph for them.
			continue
		}
		gf := r.fonts.face(ch, style)
		if gf == nil || gf.color != nil {
			continue
		}
		g := r.glyph(ch, gf.face, gf.fakeItalic)
		if g == nil {
			continue
		}
		dr := g.rect.Add(image.Pt(px+r.glyphX, py))
		if base != nil && unicode.In(ch, unicode.Mn, unicode.Me) {
			// Fonts place combining marks relative to the letter in
			// different ways, which shaping sorts out. Center them over it
			// instead, as text shapers do for fonts that don't say.
			dr = dr.Add(image.Pt((base.rect.Min.X+base.rect.Max.X-g.rect.Min.X-g.rect.Max.X)/2, 0)) //nolint:mnd
		} else {
			base = g
		}
		draw.DrawMask(dst, dr, src, image.Point{}, g.mask, image.Point{}, draw.Over)
		if gf.fakeBold {
			draw.DrawMask(dst, dr.Add(image.Pt(1, 0)), src, image.Point{}, g.mask, image.Point{}, draw.Over)
		}
	}
}

// shapedScripts are the scripts whose clusters are drawn as the font shapes
// them: their vowel signs are reordered and their consonants joined into
// conjuncts, which drawing each character on its own gets wrong.
var shapedScripts = []*unicode.RangeTable{
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati,
	unicode.Oriya, unicode.Tamil, unicode.Telugu, unicode.Kannada,
	unicode.Malayalam, unicode.Sinhala, unicode.Tibetan, unicode.Myanmar,
	unicode.Khmer,
}

// drawShaped draws a cluster of one of shapedScripts with the glyphs its font
// shapes it to. It reports false if the cluster isn't one, or its font can't
// draw all of it.
func (r *Renderer) drawShaped(dst *image.RGBA, px, py int, s string, style fontStyle, src image.Image) bool {
	first, _ := utf8.DecodeRuneInString(s)
	if !unicode.In(first, shapedScripts...) {
		return false
	}
	gf := r.fonts.face(first, style)
	if gf == nil || gf.color != nil {
		return false
	}
	for _, ch := range s {
		if !gf.has(ch) {
			return false
		}
	}
	glyphs := gf.shapeCluster(s, r.fonts.size)
	if len(glyphs) == 0 {
		return false
	}
	for _, sg := range glyphs {
		g := r.indexGlyph(gf.fontFace, sg.gid, gf.fakeItalic)
		if g == nil {
			continue
		}
		dr := g.rect.Add(image.Pt(px+r.glyphX+sg.x.Round(), py+sg.y.Round()))
		draw.DrawMask(dst, dr, src, image.Point{}, g.mask, image.Point{}, draw.Over)
		if gf.fakeBold {
			draw.DrawMask(dst, dr.Add(image.Pt(1, 0)), src, image.Point{}, g.mask, image.Point{}, draw.Over)
		}
	}
	return true
}

// indexGlyph rasterizes a glyph of a font by its index, like glyph does by
// rune, with its origin on the baseline.
func (r *Renderer) indexGlyph(f *fontFace, gid sfnt.GlyphIndex, italic bool) *glyphMask {
	key := glyphKey{face: f.face, italic: italic, gid: gid}
	if g, ok := r.glyphs[key]; ok {
		return g
	}
	var g *glyphMask
	segs, err := f.font.LoadGlyph(&f.buf, gid, fixed.Int26_6(math.Round(r.fonts.size*64)), nil) //nolint:mnd
	if b := segs.Bounds(); err == nil && !b.Empty() {
		rect := image.Rect(b.Min.X.Floor(), b.Min.Y.Floor(), b.Max.X.Ceil(), b.Max.Y.Ceil())
		ox, oy := float32(rect.Min.X), float32(rect.Min.Y)
		pt := func(p fixed.Point26_6) (float32, float32) {
			return float32(p.X)/64 - ox, float32(p.Y)/64 - oy //nolint:mnd
		}
		z := vector.NewRasterizer(rect.Dx(), rect.Dy())
		for _, seg := range segs {
			switch seg.Op {
			case sfnt.SegmentOpMoveTo:
				z.MoveTo(pt(seg.Args[0]))
			case sfnt.SegmentOpLineTo:
				z.LineTo(pt(seg.Args[0]))
			case sfnt.SegmentOpQuadTo:
				x1, y1 := pt(seg.Args[0])
				x2, y2 := pt(seg.Args[1])
				z.QuadTo(x1, y1, x2, y2)
			case sfnt.SegmentOpCubeTo:
				x1, y1 := pt(seg.Args[0])
				x2, y2 := pt(seg.Args[1])
				x3, y3 := pt(seg.Args[2])
				z.CubeTo(x1, y1, x2, y2, x3, y3)
			}
		}
		a := image.NewAlpha(image.Rect(0, 0, rect.Dx(), rect.Dy()))
		z.Draw(a, a.Rect, image.Opaque, image.Point{})
		boostCoverage(a)
		g = &glyphMask{mask: a, rect: rect.Add(image.Pt(0, r.baseline))}
		if italic {
			g = slant(g, r.baseline)
		}
	}
	r.glyphs[key] = g
	return g
}

// emojiPresentation is the variation selector that asks for a character to
// be drawn as an emoji.
const emojiPresentation = '\ufe0f'

// textPresentation is the variation selector that asks for a character to be
// drawn as text.
const textPresentation = '\ufe0e'

// regionalIndicatorA is the regional indicator for the letter A.
const regionalIndicatorA = 0x1f1e6

func isRegionalIndicator(r rune) bool {
	return r >= regionalIndicatorA && r < regionalIndicatorA+26
}

// drawColorGlyph draws the color image of an emoji over a number of cells.
// It reports false if the font has no image for it.
func (r *Renderer) drawColorGlyph(dst *image.RGBA, px, py, cells int, gf *glyphFace, gid sfnt.GlyphIndex) bool {
	key := colorKey{gf.fontFace, gid, cells}
	img, ok := r.colorGlyphs[key]
	if !ok {
		img = r.colorGlyph(gf, key)
		r.colorGlyphs[key] = img
	}
	if img == nil {
		return false
	}
	draw.Draw(dst, img.Rect.Add(image.Pt(px, py)), img, img.Rect.Min, draw.Over)
	return true
}

// emojiScale is how tall emoji images are drawn relative to the font size,
// which is what browsers draw Apple and Noto color emoji at.
const emojiScale = 1.1

// colorGlyph scales the image of an emoji like browsers draw it, shrunk to
// fit its cells if needed, and centers it in them.
func (r *Renderer) colorGlyph(gf *glyphFace, key colorKey) *image.RGBA {
	size := r.fonts.size * emojiScale
	src, _, err := gf.color.glyph(key.gid, int(math.Ceil(size)))
	if err != nil || src == nil || src.Bounds().Empty() {
		return nil
	}
	w, h := float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
	fit := min(size/h, float64(key.cells*r.cellW)/w, float64(r.cellH)/h)
	dw, dh := max(1, int(math.Round(w*fit))), max(1, int(math.Round(h*fit)))
	x0, y0 := (key.cells*r.cellW-dw)/2, (r.cellH-dh)/2 //nolint:mnd
	img := image.NewRGBA(image.Rect(x0, y0, x0+dw, y0+dh))
	xdraw.CatmullRom.Scale(img, img.Rect, src, src.Bounds(), xdraw.Src, nil)
	return img
}

// italicSlant is how much synthetic italics lean: about 11 degrees.
const italicSlant = 0.2

// textGamma is the exponent applied to glyph coverage. Below 1 it makes the
// anti-aliased edges of text darker. Measured against the Chrome renders VHS
// produced before, plain coverage gave text about two thirds of the ink; 0.5
// brings it to over 80% without blurring the edges.
var textGamma = 0.5

// boostCoverage applies textGamma to the coverage of every pixel of a glyph.
func boostCoverage(a *image.Alpha) {
	var lut [256]uint8
	for i := range lut {
		lut[i] = uint8(math.Round(255 * math.Pow(float64(i)/255, textGamma)))
	}
	for i, v := range a.Pix {
		a.Pix[i] = lut[v]
	}
}

// glyph returns the rasterized glyph, cached since the rasterizer reuses its
// mask buffer between calls. Italic glyphs of fonts without an italic face are
// slanted, like browsers do.
func (r *Renderer) glyph(ch rune, face font.Face, italic bool) *glyphMask {
	key := glyphKey{r: ch, face: face, italic: italic}
	if g, ok := r.glyphs[key]; ok {
		return g
	}
	var g *glyphMask
	dr, mask, maskp, _, ok := face.Glyph(fixed.P(0, r.baseline), ch)
	if ok && !dr.Empty() {
		a := image.NewAlpha(image.Rect(0, 0, dr.Dx(), dr.Dy()))
		draw.Draw(a, a.Rect, mask, maskp, draw.Src)
		boostCoverage(a)
		g = &glyphMask{mask: a, rect: dr}
		if italic {
			g = slant(g, r.baseline)
		}
	}
	r.glyphs[key] = g
	return g
}

// slant leans a glyph to the right, rows above the baseline more.
func slant(g *glyphMask, baseline int) *glyphMask {
	shift := func(y int) int { return int(math.Round(float64(baseline-y) * italicSlant)) }
	lo, hi := shift(g.rect.Max.Y-1), shift(g.rect.Min.Y)
	w, h := g.rect.Dx(), g.rect.Dy()
	out := image.NewAlpha(image.Rect(0, 0, w+hi-lo, h))
	for row := range h {
		dx := shift(g.rect.Min.Y+row) - lo
		copy(out.Pix[row*out.Stride+dx:], g.mask.Pix[row*g.mask.Stride:row*g.mask.Stride+w])
	}
	return &glyphMask{mask: out, rect: image.Rect(g.rect.Min.X+lo, g.rect.Min.Y, g.rect.Max.X+hi, g.rect.Max.Y)}
}

func (r *Renderer) drawUnderline(dst *image.RGBA, px, py, width int, style uv.Underline, c color.RGBA) {
	lw := r.lineW
	uy := py + min(r.cellH-lw, r.baseline+lw)
	switch style {
	case uv.UnderlineDouble:
		top := max(py+r.baseline+1, uy-lw)
		fill(dst, image.Rect(px, top, px+width, top+lw), c)
		bottom := min(py+r.cellH-lw, top+2*lw)
		fill(dst, image.Rect(px, bottom, px+width, bottom+lw), c)
	case uv.UnderlineCurly:
		amp := float64(max(lw, 1))
		for i := range width {
			y := uy + int(math.Round(amp*math.Sin(2*math.Pi*float64(i)/float64(r.cellW))))
			fill(dst, image.Rect(px+i, y, px+i+1, y+lw), c)
		}
	case uv.UnderlineDotted:
		for i := 0; i < width; i += 2 * lw {
			fill(dst, image.Rect(px+i, uy, px+min(i+lw, width), uy+lw), c)
		}
	case uv.UnderlineDashed:
		// Like xterm.js: a dash over 60% of the cell, a gap over 30%, and a
		// dash over the rest.
		on, off := width*6/10, width*3/10 //nolint:mnd
		fill(dst, image.Rect(px, uy, px+on, uy+lw), c)
		fill(dst, image.Rect(px+on+off, uy, px+width, uy+lw), c)
	default:
		fill(dst, image.Rect(px, uy, px+width, uy+lw), c)
	}
}

func (r *Renderer) drawCursor(dst *image.RGBA, buf uv.ScreenBuffer, cur cursorState) {
	cell := buf.CellAt(cur.pos.X, cur.pos.Y)
	width := 1
	if cell != nil && cell.Width > 1 {
		width = cell.Width
	}
	rect := r.cellRect(cur.pos.X, cur.pos.Y, width)
	cc := toRGBA(r.cursor)
	switch cur.style {
	case cvt.CursorUnderline:
		fill(dst, image.Rect(rect.Min.X, rect.Max.Y-r.lineW, rect.Max.X, rect.Max.Y), cc)
	case cvt.CursorBar:
		fill(dst, image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+r.lineW, rect.Max.Y), cc)
	default:
		fill(dst, rect, cc)
		if cell != nil && cell.Content != "" && cell.Content != " " {
			var style fontStyle
			if cell.Style.Attrs&uv.AttrBold != 0 {
				style |= styleBold
			}
			if cell.Style.Attrs&uv.AttrItalic != 0 {
				style |= styleItalic
			}
			r.drawText(dst, rect.Min.X, rect.Min.Y, width, cell.Content, style, toRGBA(r.accent))
		}
	}
}

func fill(dst *image.RGBA, rect image.Rectangle, c color.RGBA) {
	draw.Draw(dst, rect, image.NewUniform(c), image.Point{}, draw.Over)
}

// toRGBA converts any color to an opaque-premultiplied RGBA.
func toRGBA(c color.Color) color.RGBA {
	if c == nil {
		return color.RGBA{A: 0xff}
	}
	if rgba, ok := c.(color.RGBA); ok {
		return rgba
	}
	return color.RGBAModel.Convert(c).(color.RGBA) //nolint:forcetypeassert
}

// blend mixes fg halfway into bg, used for faint text.
func blend(fg, bg color.RGBA) color.RGBA {
	return color.RGBA{
		R: uint8((uint16(fg.R) + uint16(bg.R)) / 2), //nolint:gosec,mnd
		G: uint8((uint16(fg.G) + uint16(bg.G)) / 2), //nolint:gosec,mnd
		B: uint8((uint16(fg.B) + uint16(bg.B)) / 2), //nolint:gosec,mnd
		A: 0xff,
	}
}
