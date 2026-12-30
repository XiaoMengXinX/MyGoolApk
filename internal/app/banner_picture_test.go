package app

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestBannerStencilUsesUprightPixels(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 32, 240))
	draw.Draw(src, src.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(src, image.Rect(8, 16, 24, 48), image.Black, image.Point{}, draw.Src)
	path := filepath.Join(t.TempDir(), "banner.jpg")
	if err := os.WriteFile(path, exifJPEG(t, src, 6), 0600); err != nil {
		t.Fatal(err)
	}
	stencil := readBannerStencil(t.Context(), path)
	if stencil == nil || stencil.size != image.Pt(240, 32) {
		t.Fatal("rotated banner was not recognized as a horizontal strip")
	}
	got := stencil.render([bannerColorCount]core.Color{core.RGB(0xffffff), core.RGB(0)})
	if got.RGBAAt(208, 16).R != 0 || got.RGBAAt(32, 16).R != 255 {
		t.Error("expected the ink on the right after a clockwise turn")
	}
}

func TestBannerStencilUsesCurrentPalette(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 240, 32))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{220, 240, 230, 255}), image.Point{}, draw.Src)
	draw.Draw(src, image.Rect(10, 6, 40, 26), image.NewUniform(color.RGBA{16, 156, 88, 255}), image.Point{}, draw.Src)
	draw.Draw(src, image.Rect(45, 6, 85, 26), image.NewUniform(color.RGBA{33, 33, 33, 255}), image.Point{}, draw.Src)
	src.SetRGBA(9, 8, color.RGBA{118, 198, 159, 255})

	stencil := newBannerStencil(src)
	if stencil == nil {
		t.Fatal("flat text banner was not recognized")
	}
	for _, palette := range [][bannerColorCount]core.Color{
		{core.RGB(0xf6dec3), core.RGB(0x2a190a), core.RGB(0x805322), core.RGB(0x524539)},
		{core.RGB(0x554532), core.RGB(0xffe2c7), core.RGB(0xf5bb81), core.RGB(0xd7c4b0)},
	} {
		got := stencil.render(palette)
		for _, sample := range []struct {
			x    int
			want core.Color
		}{
			{0, palette[bannerBackground]},
			{10, palette[bannerAccent]},
			{45, palette[bannerText]},
			{9, palette[bannerAccent].Faded(0.5).Over(palette[bannerBackground])},
		} {
			c := got.RGBAAt(sample.x, 8)
			value := core.RGB(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B))
			if value != sample.want {
				t.Errorf("pixel at x=%d = %08x, want %08x", sample.x, value, sample.want)
			}
		}
	}
}

func TestBannerStencilRejectsTexturedArtwork(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 240, 32))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{219, 240, 230, 255}), image.Point{}, draw.Src)
	// A detailed inset can have a flat surrounding color without being a text banner.
	for y := 6; y < 26; y++ {
		for x := 10; x < 80; x++ {
			src.SetRGBA(x, y, color.RGBA{uint8(x * 7), uint8(y * 11), uint8(x + y*17), 255})
		}
	}
	if newBannerStencil(src) != nil {
		t.Fatal("textured artwork should retain its original colors")
	}
}
