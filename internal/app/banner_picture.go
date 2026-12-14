package app

import (
	"encoding/binary"
	"image"
	"image/draw"
	"os"

	"github.com/nsgo-dev/nsgo/core"
)

// A stencil retains the ink role and coverage of each pixel so a palette
// change needs only a new color lookup, without decoding the image again.
type bannerStencil struct {
	size   image.Point
	shades []uint16
}

const (
	bannerBackground = iota
	bannerText
	bannerAccent
	bannerMuted
	bannerColorCount
)

// bannerStrip is the least width to height of a banner that is a strip of
// text made for a phone's width, which bannerStripWidth caps. Any other
// banner is capped at bannerMaxWidth, so a wide window does not stretch it
// to a poster.
const (
	bannerStrip      = 6
	bannerStripWidth = 400
	bannerMaxWidth   = 640
)

func (a *App) bannerPicture(cx *core.Scope, url string) core.Node {
	path := a.imageFile(cx, func() string { return url })
	type result struct {
		path    string
		stencil *bannerStencil
	}
	analyzed := core.NewSignal(cx, result{})
	cx.Effect(func() {
		file := path()
		if file == "" {
			return
		}
		ctx := cx.Context()
		go func() {
			stencil := readBannerStencil(file)
			cx.Post(func() {
				if ctx.Err() == nil && path() == file {
					analyzed.Set(result{file, stencil})
				}
			})
		}()
	})
	picture := cachedPicture(path, core.Cover, "", fillAbs)
	picture.SourceFunc = func() core.ImageSource {
		r := analyzed.Get()
		if r.path != path() {
			return core.ImageSource{}
		}
		if r.stencil == nil {
			return core.Src(r.path)
		}
		p := cx.Palette()
		background, _ := p.Color("secondary-container")
		ink, _ := p.Color("on-secondary-container")
		return core.ImageSource{Pixels: r.stencil.render([bannerColorCount]core.Color{
			background, ink, p.Accent, p.TextMuted,
		})}
	}
	return picture
}

func readBannerStencil(path string) *bannerStencil {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	// Short UI strips are wide and small enough to decode at their original resolution.
	if err != nil || cfg.Height <= 0 || cfg.Width/bannerStrip < cfg.Height || cfg.Width > (1<<20)/cfg.Height {
		return nil
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	return newBannerStencil(src)
}

type bannerRGB struct{ r, g, b float64 }

func bannerChannels(pixel uint32) bannerRGB {
	return bannerRGB{float64(pixel >> 24), float64(pixel >> 16 & 255), float64(pixel >> 8 & 255)}
}

func (c bannerRGB) sub(other bannerRGB) bannerRGB {
	return bannerRGB{c.r - other.r, c.g - other.g, c.b - other.b}
}

func (c bannerRGB) dot(other bannerRGB) float64 {
	return c.r*other.r + c.g*other.g + c.b*other.b
}

// projectBannerInk finds the coverage of the ink over the original
// background. The error is the squared distance to that blend.
func projectBannerInk(pixel, ink bannerRGB) (coverage, err float64) {
	norm := ink.dot(ink)
	dot := pixel.dot(ink)
	coverage = min(max(dot/norm, 0), 1)
	return coverage, max(pixel.dot(pixel)-2*coverage*dot+coverage*coverage*norm, 0)
}

func newBannerStencil(src image.Image) *bannerStencil {
	size := src.Bounds().Size()
	raster := image.NewNRGBA(image.Rectangle{Max: size})
	draw.Draw(raster, raster.Bounds(), src, src.Bounds().Min, draw.Src)
	const opaque = 255
	bg := binary.BigEndian.Uint32(raster.Pix)
	if bg&255 != opaque ||
		binary.BigEndian.Uint32(raster.Pix[(size.X-1)*4:]) != bg ||
		binary.BigEndian.Uint32(raster.Pix[(size.Y-1)*raster.Stride:]) != bg ||
		binary.BigEndian.Uint32(raster.Pix[len(raster.Pix)-4:]) != bg {
		return nil
	}

	area := size.X * size.Y
	histogram := make(map[uint32]int)
	for i := 0; i < len(raster.Pix); i += 4 {
		pixel := binary.BigEndian.Uint32(raster.Pix[i:])
		if pixel&255 != opaque {
			return nil
		}
		histogram[pixel]++
		// A few flat inks and their antialiased edges produce a small histogram.
		if len(histogram) > 4096 {
			return nil
		}
	}
	foreground := area - histogram[bg]
	if foreground == 0 || histogram[bg]*4 < area*3 {
		return nil
	}
	delete(histogram, bg)
	background := bannerChannels(bg)
	// Allow the small deviations from linear blending in the CDN's
	// antialiased text. A new ink must explain pixels beyond this tolerance.
	const blendTolerance = 12 * 12
	var inks []bannerRGB
	for len(inks) < bannerColorCount-1 {
		var best bannerRGB
		var bestPixel uint32
		largest := 0
		for pixel, count := range histogram {
			if count < max(8, area/5000) || count < largest || count == largest && pixel > bestPixel {
				continue
			}
			ink := bannerChannels(pixel).sub(background)
			errorSquared := ink.dot(ink)
			for _, prior := range inks {
				_, err := projectBannerInk(ink, prior)
				errorSquared = min(errorSquared, err)
			}
			if errorSquared > blendTolerance {
				best, bestPixel, largest = ink, pixel, count
			}
		}
		if largest == 0 {
			break
		}
		inks = append(inks, best)
	}
	if len(inks) == 0 {
		return nil
	}

	// Chromatic inks are accents. Of the neutral inks, the strongest
	// contrast is body text and any lighter shapes use the muted role.
	var roles [bannerColorCount - 1]int
	body := -1
	for i, ink := range inks {
		r, g, b := background.r+ink.r, background.g+ink.g, background.b+ink.b
		switch {
		case max(r, g, b)-min(r, g, b) >= 32:
			roles[i] = bannerAccent
		default:
			roles[i] = bannerMuted
			if body < 0 || ink.dot(ink) > inks[body].dot(inks[body]) {
				body = i
			}
		}
	}
	if body >= 0 {
		roles[body] = bannerText
	}

	colors := make(map[uint32]uint16, len(histogram))
	unmatched := 0
	for pixel, count := range histogram {
		delta := bannerChannels(pixel).sub(background)
		bestError := delta.dot(delta)
		for i, ink := range inks {
			coverage, err := projectBannerInk(delta, ink)
			if err < bestError {
				bestError = err
				colors[pixel] = uint16(roles[i]<<8) | uint16(coverage*255+0.5)
			}
		}
		if bestError > blendTolerance {
			unmatched += count
		}
	}
	if unmatched*100 > foreground {
		return nil
	}
	stencil := &bannerStencil{size: size, shades: make([]uint16, area)}
	for i := range stencil.shades {
		stencil.shades[i] = colors[binary.BigEndian.Uint32(raster.Pix[i*4:])]
	}
	return stencil
}

func (s *bannerStencil) render(palette [bannerColorCount]core.Color) *image.RGBA {
	var shades [bannerColorCount * 256]uint32
	bg := palette[bannerBackground]
	for role, ink := range palette {
		for alpha := range 256 {
			shades[role*256+alpha] = uint32(ink.Faded(float32(alpha) / 255).Over(bg))
		}
	}
	pixels := image.NewRGBA(image.Rectangle{Max: s.size})
	for i, shade := range s.shades {
		binary.BigEndian.PutUint32(pixels.Pix[i*4:], shades[shade])
	}
	return pixels
}
