package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// exifJPEG is a JPEG of img with an EXIF orientation tag of o.
func exifJPEG(t *testing.T, img image.Image, o uint16) []byte {
	var body bytes.Buffer
	if err := jpeg.Encode(&body, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	var tiff bytes.Buffer
	tiff.WriteString("MM")
	binary.Write(&tiff, binary.BigEndian, uint16(42))
	binary.Write(&tiff, binary.BigEndian, uint32(8))
	binary.Write(&tiff, binary.BigEndian, uint16(1))
	binary.Write(&tiff, binary.BigEndian, []uint16{0x0112, 3})
	binary.Write(&tiff, binary.BigEndian, uint32(1))
	binary.Write(&tiff, binary.BigEndian, []uint16{o, 0})
	binary.Write(&tiff, binary.BigEndian, uint32(0))
	app1 := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	binary.Write(&out, binary.BigEndian, uint16(len(app1)+2))
	out.Write(app1)
	out.Write(body.Bytes()[2:])
	return out.Bytes()
}

func TestCropRejectsOversizedPhotoBeforeEditing(t *testing.T) {
	// Reuse one scanline for the whole image to keep this fixture small.
	img := &image.Paletted{
		Pix: make([]byte, 12288), Rect: image.Rect(0, 0, 12288, 9216),
		Palette: color.Palette{color.White, color.Black},
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareCropImage(t.Context(), backend.UploadImage{Data: data.Bytes()}); !errors.Is(err, core.ErrImageTooLarge) {
		t.Fatalf("preparing an oversized photo returned %v", err)
	}
}

func TestCropUsesUprightJPEGCoordinates(t *testing.T) {
	// 40 wide and 20 tall, red on the left half: orientation 6 is a quarter
	// turn clockwise, which puts the red on top.
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			c := color.RGBA{0, 0, 255, 255}
			if x < 20 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	original := exifJPEG(t, img, 6)
	file, err := prepareCropImage(t.Context(), backend.UploadImage{Name: "photo.jpg", Data: original})
	if err != nil {
		t.Fatal(err)
	}
	if file.Width != 20 || file.Height != 40 {
		t.Fatalf("crop dimensions = %dx%d, want 20x40", file.Width, file.Height)
	}
	if !bytes.Equal(file.Data, original) {
		t.Fatal("preparing the preview re-encoded the original")
	}
	top, err := cropImage(t.Context(), file, core.Bounds{Size: core.Size{Width: 20, Height: 20}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	out, err := jpeg.Decode(bytes.NewReader(top.Data))
	if err != nil {
		t.Fatal(err)
	}
	if b := out.Bounds(); b.Dx() != 20 || b.Dy() != 20 {
		t.Fatalf("size %v, want 20x20", b)
	}
	for _, y := range []int{2, 17} {
		if r, _, bl, _ := out.At(17, y).RGBA(); r <= bl {
			t.Errorf("pixel at (17, %d) is outside the red half", y)
		}
	}
}
