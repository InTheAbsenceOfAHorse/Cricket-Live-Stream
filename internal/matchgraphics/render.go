package matchgraphics

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // Canva downloads PNG or JPEG
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"cricketstream/internal/assets"
)

// BuiltinFonts are the fonts built into the app (fonts/, OFL), so a template made on one
// laptop looks the same on another. A club adds its own (Store.AddFont) for a Canva look.
var BuiltinFonts = []string{"Barlow Condensed Medium", "Barlow Condensed SemiBold", "Barlow Condensed Bold",
	"Barlow Condensed ExtraBold", "Barlow Condensed Black"}

var builtinFile = map[string]string{
	"Barlow Condensed Medium": "fonts/BarlowCondensed-Medium.ttf", "Barlow Condensed SemiBold": "fonts/BarlowCondensed-SemiBold.ttf",
	"Barlow Condensed Bold": "fonts/BarlowCondensed-Bold.ttf", "Barlow Condensed ExtraBold": "fonts/BarlowCondensed-ExtraBold.ttf",
	"Barlow Condensed Black": "fonts/BarlowCondensed-Black.ttf",
}

var (
	fontMu    sync.Mutex
	fontCache = map[string]*sfnt.Font{}
)

func parseFont(data []byte) (*sfnt.Font, error) { return opentype.Parse(data) }

// loadFont is a box's font: a built-in one by name, or an added one by file name. An
// unknown or broken one falls back to Barlow Condensed Bold rather than fail the graphic.
func (s Store) loadFont(name string) *sfnt.Font {
	fontMu.Lock()
	defer fontMu.Unlock()
	key := s.Dir + "|" + name
	if f, ok := fontCache[key]; ok {
		return f
	}
	var data []byte
	var err error
	if file, ok := builtinFile[name]; ok {
		data, err = assets.Read(file)
	} else if name != "" && name == filepath.Base(name) {
		data, err = os.ReadFile(filepath.Join(s.FontDir(), name))
	} else {
		err = fmt.Errorf("no font")
	}
	var f *sfnt.Font
	if err == nil {
		f, err = parseFont(data)
	}
	if err != nil {
		if name == "Barlow Condensed Bold" {
			panic("built-in font missing: " + err.Error())
		}
		fontMu.Unlock()
		f = s.loadFont("Barlow Condensed Bold")
		fontMu.Lock()
	}
	fontCache[key] = f
	return f
}

func face(f *sfnt.Font, size float64) font.Face {
	fc, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil
	}
	return fc
}

var hexColour = regexp.MustCompile(`^#?([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$`)

// ParseColour reads #rrggbb or #rgb; anything else is white.
func ParseColour(s string) color.NRGBA {
	m := hexColour.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return color.NRGBA{255, 255, 255, 255}
	}
	h := m[1]
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	v, _ := strconv.ParseUint(h, 16, 32)
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

var placeholder = regexp.MustCompile(`\{([a-z0-9_]+)\}`)

// Fill puts the card's values into a box's words. An unknown field is left blank.
func Fill(text string, data map[string]string) string {
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		return data[m[1:len(m)-1]]
	})
}

// Render draws a card on its template. bg is the template's background (nil = the plain
// built-in one, in the template's colour, or colour, the club's, if it has none); pictures are the card's photo, sponsor and badges (any may be
// missing: that box is left empty).
func (s Store) Render(t Template, bg image.Image, colour string, c Card, pictures map[string]image.Image) *image.NRGBA {
	w, h := t.Width, t.Height
	if w <= 0 || h <= 0 {
		w, h = 1080, 1350
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if bg != nil {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), bg, bg.Bounds(), draw.Src, nil)
	} else {
		if t.Colour != "" {
			colour = t.Colour // the template's own choice beats the club's colour
		}
		plainBackground(dst, ParseColour(colour))
	}
	for _, b := range t.Boxes {
		switch b.Type {
		case "image":
			if p := pictures[b.Image]; p != nil {
				drawPicture(dst, p, b)
			}
		default:
			s.drawText(dst, b, Fill(b.Text, c.Data))
		}
	}
	return dst
}

// plainBackground: the club's colour, darkened towards the foot, with a lighter band, so
// the built-in templates look finished before a club adds its own.
func plainBackground(dst *image.NRGBA, c color.NRGBA) {
	b := dst.Bounds()
	h, w := float64(b.Dy()), float64(b.Dx())
	mix := func(v uint8, k float64, to float64) uint8 {
		return uint8(math.Max(0, math.Min(255, float64(v)+(to-float64(v))*k)))
	}
	for y := 0; y < b.Dy(); y++ {
		t := float64(y) / h
		for x := 0; x < b.Dx(); x++ {
			k := 0.15 + 0.55*t // darker down the card
			r, g, bl := mix(c.R, k, 0), mix(c.G, k, 0), mix(c.B, k, 0)
			// A diagonal band, the colour lifted a little, top right.
			d := (float64(x) - w*0.62) - (h-float64(y))*0.33
			if d > 0 && d < w*0.42 {
				r, g, bl = mix(r, 0.07, 255), mix(g, 0.07, 255), mix(bl, 0.07, 255)
			}
			dst.SetNRGBA(x, y, color.NRGBA{r, g, bl, 255})
		}
	}
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		out = append(out, strings.TrimSpace(l))
	}
	return out
}

// drawText sets the words in the box at the box's size, or smaller until every line fits
// across it and they all fit down it: however long a name, it never runs off its box.
func (s Store) drawText(dst *image.NRGBA, b Box, text string) {
	if b.Upper {
		text = strings.ToUpper(text)
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	ls := lines(text)
	// A line marked with Highlight is drawn in the box's highlight colour; the mark itself
	// is never drawn or measured.
	marked := make([]bool, len(ls))
	for i, l := range ls {
		if strings.HasPrefix(l, Highlight) {
			ls[i], marked[i] = strings.TrimPrefix(l, Highlight), true
		}
	}
	f := s.loadFont(b.Font)
	size := b.Size
	if size <= 0 {
		size = math.Max(b.H*0.8, 12)
	}
	const minSize = 6.0
	var fc font.Face
	var lineH float64
	for {
		fc = face(f, size)
		if fc == nil {
			return
		}
		m := fc.Metrics()
		lineH = float64(m.Ascent+m.Descent) / 64
		widest := 0.0
		for _, l := range ls {
			widest = math.Max(widest, float64(font.MeasureString(fc, l))/64)
		}
		total := lineH * (1 + 1.12*float64(len(ls)-1)) // the lines, 1.12 apart (as drawn below)
		// Centred words may spill a little either side of the box; words held at the top
		// would spill only downwards, into whatever's below (the team sheet's sponsors).
		slack := 1.15
		if b.VAlign == "top" {
			slack = 1.0
		}
		if (widest <= b.W+0.5 && total <= b.H*slack) || size <= minSize {
			break
		}
		size = math.Max(size*0.94, minSize)
	}
	m := fc.Metrics()
	ascent := float64(m.Ascent) / 64
	step := lineH * 1.12
	block := lineH + step*float64(len(ls)-1)
	y := b.Y + (b.H-block)/2 + ascent // the block centred down the box
	if b.VAlign == "top" {
		y = b.Y + ascent
	}
	src := image.NewUniform(ParseColour(b.Colour))
	hl := b.HighlightColour
	if hl == "" {
		hl = "#e3b23c" // the built-in gold
	}
	hsrc := image.NewUniform(ParseColour(hl))
	for i, l := range ls {
		src := src
		if marked[i] {
			src = hsrc
		}
		wid := float64(font.MeasureString(fc, l)) / 64
		x := b.X
		switch b.Align {
		case "centre", "center":
			x += (b.W - wid) / 2
		case "right":
			x += b.W - wid
		}
		d := font.Drawer{Dst: dst, Src: src, Face: fc,
			Dot: fixed.Point26_6{X: fixed.Int26_6(math.Round(x * 64)), Y: fixed.Int26_6(math.Round(y * 64))}}
		d.DrawString(l)
		y += step
	}
}

// drawPicture fits a picture to its box: all of it ("contain", for logos and badges) or
// filling it ("cover", for a photo), in a circle if the box says so.
func drawPicture(dst *image.NRGBA, p image.Image, b Box) {
	pb := p.Bounds()
	if pb.Dx() == 0 || pb.Dy() == 0 || b.W < 1 || b.H < 1 {
		return
	}
	sx, sy := b.W/float64(pb.Dx()), b.H/float64(pb.Dy())
	k := math.Min(sx, sy)
	if b.Fit == "cover" {
		k = math.Max(sx, sy)
	}
	w, h := float64(pb.Dx())*k, float64(pb.Dy())*k
	x, y := b.X+(b.W-w)/2, b.Y+(b.H-h)/2
	if b.VAlign == "bottom" {
		y = b.Y + b.H - h
	}
	scaled := image.NewNRGBA(image.Rect(0, 0, int(math.Round(w)), int(math.Round(h))))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), p, pb, draw.Src, nil)
	if b.Fade {
		fadeBottom(scaled, y, math.Min(y+h, b.Y+b.H))
	}
	// Only the part inside the box.
	box := image.Rect(int(math.Round(b.X)), int(math.Round(b.Y)), int(math.Round(b.X+b.W)), int(math.Round(b.Y+b.H)))
	at := image.Pt(int(math.Round(x)), int(math.Round(y)))
	var mask image.Image
	if b.Round {
		mask = circleMask{cx: b.X + b.W/2, cy: b.Y + b.H/2, r: math.Min(b.W, b.H) / 2}
	}
	r := box.Intersect(dst.Bounds())
	if mask != nil {
		draw.DrawMask(dst, r, scaled, r.Min.Sub(at), mask, r.Min, draw.Over)
	} else {
		draw.Draw(dst, r, scaled, r.Min.Sub(at), draw.Over)
	}
}

// fadeBottom melts the last fifth of what shows of a picture (top at y, shown down to
// bottom, both in the destination's coordinates) to nothing, eased so there's no edge.
func fadeBottom(im *image.NRGBA, y, bottom float64) {
	shown := bottom - y
	if shown <= 0 {
		return
	}
	from := shown * 0.8
	for py := int(from); py < im.Bounds().Dy(); py++ {
		t := math.Min(1, (float64(py)+0.5-from)/(shown-from))
		k := 1 - t*t*(3-2*t)
		for px := 0; px < im.Bounds().Dx(); px++ {
			i := im.PixOffset(px, py)
			im.Pix[i+3] = uint8(math.Round(float64(im.Pix[i+3]) * k))
		}
	}
}

// circleMask is an antialiased circle, in the destination's coordinates.
type circleMask struct{ cx, cy, r float64 }

func (c circleMask) ColorModel() color.Model { return color.AlphaModel }
func (c circleMask) Bounds() image.Rectangle {
	return image.Rect(int(c.cx-c.r)-1, int(c.cy-c.r)-1, int(c.cx+c.r)+2, int(c.cy+c.r)+2)
}
func (c circleMask) At(x, y int) color.Color {
	d := math.Hypot(float64(x)+0.5-c.cx, float64(y)+0.5-c.cy)
	a := math.Max(0, math.Min(1, c.r-d+0.5))
	return color.Alpha{uint8(a * 255)}
}

// PNG encodes a graphic.
func PNG(im image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, im); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DecodeImage reads a picture file (PNG, JPEG; GIF and WebP where the caller registered them).
func DecodeImage(path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	im, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	return im
}
