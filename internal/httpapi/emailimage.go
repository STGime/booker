package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif" // the formats emails can show
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// MaxEmailImageBytes: the largest upload (it is made smaller for emails).
// EmailImagesPerHour and MaxEmailImages: uploads per venue and hour, and
// images a venue keeps (old ones stay: emails already sent show them).
const (
	MaxEmailImageBytes = 5 << 20
	EmailImagesPerHour = 20
	MaxEmailImages     = 50
)

// safeVenue: a venue id that can be part of a storage key.
func safeVenue(id string) bool {
	return id != "" && !strings.ContainsAny(id, "/\\") && !strings.Contains(id, "..")
}

var emailImageExt = map[string]string{"png": "png", "jpeg": "jpg", "gif": "gif"}
var emailImageType = map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif"}

// uploadEmailImage stores a logo or banner for the venue's emails. The
// body is the image itself (PNG, JPEG or GIF). The name is the content's
// hash, so an image never changes under its address and emails already
// sent keep showing theirs. The venue's settings then refer to it
// (emails.look.image).
func (a *API) uploadEmailImage(w http.ResponseWriter, r *http.Request) {
	venueID := r.PathValue("venue")
	if !safeVenue(venueID) {
		http.NotFound(w, r)
		return
	}
	if _, err := a.svc.Engine(r.Context(), venueID); err != nil {
		fail(w, err)
		return
	}
	if !a.imgUp.allow(venueID) {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "too many images uploaded, try again later"})
		return
	}
	if files, err := a.svc.Store.ListFiles(r.Context(), "email-images/"+venueID+"/"); err == nil && len(files) >= MaxEmailImages {
		writeJSON(w, 409, apiError{Code: "too_many_images", Message: "this venue has reached its number of email images"})
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxEmailImageBytes))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeJSON(w, 413, apiError{Code: "too_large", Message: "the image may be at most 5 MB"})
		return
	}
	if err != nil {
		bad(w, "could not read the image")
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	ext := emailImageExt[format]
	if err != nil || ext == "" {
		writeJSON(w, 400, apiError{Code: "not_an_image", Message: "a PNG, JPEG or GIF image is needed"})
		return
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > engine.MaxEmailImageSide || cfg.Height > engine.MaxEmailImageSide {
		writeJSON(w, 400, apiError{Code: "image_size", Message: "the image may be at most 4000 × 4000 pixels"})
		return
	}
	// as large as it is shown, sharp on phones (twice the size), and no
	// more: every email carries it. Re-encoding also drops metadata such as
	// a photo's location.
	data, ext, cfg.Width, cfg.Height, err = shrinkEmailImage(data, format, r.URL.Query().Get("for"), cfg)
	if err != nil {
		writeJSON(w, 400, apiError{Code: "not_an_image", Message: "the image could not be read"})
		return
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:]) + "." + ext
	if err := a.svc.Store.PutFile(r.Context(), store.EmailImageKey(venueID, name), emailImageType[ext], data); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"image": name, "width": cfg.Width, "height": cfg.Height})
}

// emailImage serves an email image to anyone (email clients load it).
func (a *API) emailImage(w http.ResponseWriter, r *http.Request) {
	venueID, name := r.PathValue("venue"), r.PathValue("name")
	if !safeVenue(venueID) || !engine.EmailImageName(name) {
		http.NotFound(w, r)
		return
	}
	data, _, err := a.svc.Store.GetFile(r.Context(), store.EmailImageKey(venueID, name))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", emailImageType[name[len(name)-3:]])
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	_, _ = w.Write(data)
}

// The largest size an email image is kept at: logos are shown at most 80 px
// high and 240 wide, banners 560 wide; twice that stays sharp on phones.
var emailImageBox = map[string][2]int{"logo": {480, 160}, "banner": {1120, 800}}

// shrinkEmailImage scales an image down to fit its use (never up) and
// encodes it again: PNG stays PNG (transparency), JPEG stays JPEG. A GIF
// that already fits is kept as it is (it may be animated).
func shrinkEmailImage(data []byte, format, use string, cfg image.Config) ([]byte, string, int, int, error) {
	box, ok := emailImageBox[use]
	if !ok {
		box = emailImageBox["banner"]
	}
	w, h := cfg.Width, cfg.Height
	if w > box[0] {
		w, h = box[0], max(1, h*box[0]/w)
	}
	if h > box[1] {
		w, h = max(1, w*box[1]/h), box[1]
	}
	if format == "gif" && w == cfg.Width && h == cfg.Height {
		return data, "gif", w, h, nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", 0, 0, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	var out bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85})
		return out.Bytes(), "jpg", w, h, err
	}
	err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, dst)
	return out.Bytes(), "png", w, h, err
}
