package booking

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"time"

	_ "golang.org/x/image/webp" // decode WebP uploads

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
	"golang.org/x/image/draw"
)

// Pictures: the venue's logo and offer photos for the widget. Uploads are
// decoded and drawn anew (no metadata such as GPS survives, nothing but
// pixels), at most MaxPictureSide wide or high, and stored as JPEG, or PNG
// when they have transparency. The config refers to them by id.
const (
	MaxPictureUpload    = 10 << 20 // bytes
	MaxPictureSide      = 1600     // px
	MaxPicturePixels    = 40_000_000
	MaxPicturesPerVenue = 60
	// unusedPictureAge: uploads no saved config uses are removed after this
	// (an upload is first used by the next save of the settings).
	unusedPictureAge = 24 * time.Hour
)

// ErrPicture: not a picture we can use.
var ErrPicture = errors.New("upload a JPEG, PNG or WebP picture")

func pictureKey(venueID, id string) string { return "pictures/" + venueID + "/" + id }

// AddPicture stores an uploaded picture and returns its id.
func (s *Service) AddPicture(ctx context.Context, venueID string, data []byte) (string, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return "", err
	}
	if len(data) == 0 || len(data) > MaxPictureUpload {
		return "", fmt.Errorf("%w: pictures can be at most %d MB", ErrInvalid, MaxPictureUpload>>20)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !slices.Contains([]string{"jpeg", "png", "webp"}, format) {
		return "", fmt.Errorf("%w: %w", ErrInvalid, ErrPicture)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPicturePixels {
		return "", fmt.Errorf("%w: the picture is too large (at most %d megapixels)", ErrInvalid, MaxPicturePixels/1_000_000)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalid, ErrPicture)
	}
	out, ext, ct, err := encodePicture(img)
	if err != nil {
		return "", err
	}
	// room for it: drop old uploads no saved config uses, then count
	used := e.Venue().PictureIDs()
	files, err := s.Store.ListFiles(ctx, pictureKey(venueID, ""))
	if err != nil {
		return "", err
	}
	n := 0
	for _, f := range files {
		id := strings.TrimPrefix(f.Key, pictureKey(venueID, ""))
		if !slices.Contains(used, id) && s.Now().Sub(f.Modified) > unusedPictureAge {
			_ = s.Store.DeleteFile(ctx, f.Key)
			continue
		}
		n++
	}
	if n >= MaxPicturesPerVenue {
		return "", fmt.Errorf("%w: at most %d pictures per venue", ErrInvalid, MaxPicturesPerVenue)
	}
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b[:]) + ext
	if err := s.Store.PutFile(ctx, pictureKey(venueID, id), ct, out); err != nil {
		return "", err
	}
	return id, nil
}

// Picture returns a stored picture (for the widget; public).
func (s *Service) Picture(ctx context.Context, venueID, id string) ([]byte, string, error) {
	if !engine.PictureID(id) {
		return nil, "", store.ErrNotFound
	}
	if _, err := s.Engine(ctx, venueID); err != nil {
		return nil, "", err
	}
	data, _, err := s.Store.GetFile(ctx, pictureKey(venueID, id))
	if err != nil {
		return nil, "", err
	}
	ct := "image/jpeg"
	if strings.HasSuffix(id, ".png") {
		ct = "image/png"
	}
	return data, ct, nil
}

// encodePicture: scaled to MaxPictureSide, PNG if any pixel is (partly)
// transparent, else JPEG.
func encodePicture(src image.Image) ([]byte, string, string, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > MaxPictureSide || h > MaxPictureSide {
		if w >= h {
			w, h = MaxPictureSide, max(1, h*MaxPictureSide/b.Dx())
		} else {
			w, h = max(1, w*MaxPictureSide/b.Dy()), MaxPictureSide
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	var buf bytes.Buffer
	if !dst.Opaque() {
		if err := png.Encode(&buf, dst); err != nil {
			return nil, "", "", err
		}
		return buf.Bytes(), ".png", "image/png", nil
	}
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, "", "", err
	}
	return buf.Bytes(), ".jpg", "image/jpeg", nil
}
