package booking_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

func pic(t *testing.T, w, h int, alpha bool, enc string) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			a := uint8(255)
			if alpha && x < w/2 {
				a = 0
			}
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 200, a})
		}
	}
	var buf bytes.Buffer
	if enc == "png" {
		_ = png.Encode(&buf, img)
	} else {
		_ = jpeg.Encode(&buf, img, nil)
	}
	return buf.Bytes()
}

func TestAddPictureScalesAndStrips(t *testing.T) {
	s, _, _ := setup(t)
	id, err := s.AddPicture(ctx, "schwarzlicht-insel", pic(t, 3200, 1000, false, "jpeg"))
	if err != nil || !engine.PictureID(id) || !strings.HasSuffix(id, ".jpg") {
		t.Fatalf("photo: %q %v", id, err)
	}
	data, ct, err := s.Picture(ctx, "schwarzlicht-insel", id)
	if err != nil || ct != "image/jpeg" {
		t.Fatalf("get: %v %s", err, ct)
	}
	cfg, _, _ := image.DecodeConfig(bytes.NewReader(data))
	if cfg.Width != booking.MaxPictureSide || cfg.Height != 500 {
		t.Fatalf("scaled to %dx%d", cfg.Width, cfg.Height)
	}
	// a logo with transparency stays PNG
	logo, err := s.AddPicture(ctx, "schwarzlicht-insel", pic(t, 200, 80, true, "png"))
	if err != nil || !strings.HasSuffix(logo, ".png") {
		t.Fatalf("logo: %q %v", logo, err)
	}
	if _, ct, _ := s.Picture(ctx, "schwarzlicht-insel", logo); ct != "image/png" {
		t.Fatalf("logo type %s", ct)
	}
}

func TestAddPictureRefusesNonPictures(t *testing.T) {
	s, _, _ := setup(t)
	for name, data := range map[string][]byte{
		"html":  []byte("<html><script>alert(1)</script></html>"),
		"svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"empty": nil,
		"huge":  make([]byte, booking.MaxPictureUpload+1),
	} {
		if _, err := s.AddPicture(ctx, "schwarzlicht-insel", data); !errors.Is(err, booking.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, _, err := s.Picture(ctx, "schwarzlicht-insel", "../../attachments/x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("path in id: %v", err)
	}
	if _, err := s.AddPicture(ctx, "nope", pic(t, 10, 10, false, "jpeg")); err == nil {
		t.Fatal("unknown venue accepted")
	}
}

// Uploads the saved settings don't use are cleaned up after a day; used
// ones stay; a venue has at most MaxPicturesPerVenue.
func TestPicturesCleanupAndLimit(t *testing.T) {
	s, mem, c := setup(t)
	mem.Now = c.now
	used, _ := s.AddPicture(ctx, "schwarzlicht-insel", pic(t, 20, 20, false, "jpeg"))
	unused, _ := s.AddPicture(ctx, "schwarzlicht-insel", pic(t, 20, 20, false, "jpeg"))
	v, _ := s.Engine(ctx, "schwarzlicht-insel")
	cfg := v.Venue()
	cfg.Offers[0].Picture = used
	if err := s.SetVenue(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	c.add(25 * time.Hour)
	if _, err := s.AddPicture(ctx, "schwarzlicht-insel", pic(t, 20, 20, false, "jpeg")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Picture(ctx, "schwarzlicht-insel", unused); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unused upload kept: %v", err)
	}
	if _, _, err := s.Picture(ctx, "schwarzlicht-insel", used); err != nil {
		t.Fatalf("used picture removed: %v", err)
	}
	for i := 0; i < booking.MaxPicturesPerVenue; i++ {
		if _, err := s.AddPicture(ctx, "schwarzlicht-insel", pic(t, 8, 8, false, "jpeg")); err != nil {
			if i < booking.MaxPicturesPerVenue-2 {
				t.Fatalf("upload %d: %v", i, err)
			}
			return
		}
	}
	t.Fatal("no limit")
}
