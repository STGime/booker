package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif" // the formats emails can show
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strings"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// MaxEmailImageBytes: the largest email image (logo or banner).
// EmailImagesPerHour and MaxEmailImages: uploads per venue and hour, and
// images a venue keeps (old ones stay: emails already sent show them).
const (
	MaxEmailImageBytes = 1 << 20
	EmailImagesPerHour = 20
	MaxEmailImages     = 50
)

// safeVenue: a venue id that can be part of a storage key.
func safeVenue(id string) bool {
	return id != "" && !strings.ContainsAny(id, "/\\") && !strings.Contains(id, "..")
}

var emailImageExt = map[string]string{"png": "png", "jpeg": "jpg", "gif": "gif"}
var emailImageType = map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif"}

func emailImageKey(venue, name string) string { return "email-images/" + venue + "/" + name }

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
		writeJSON(w, 413, apiError{Code: "too_large", Message: "the image may be at most 1 MB"})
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
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:]) + "." + ext
	if err := a.svc.Store.PutFile(r.Context(), emailImageKey(venueID, name), emailImageType[ext], data); err != nil {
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
	data, _, err := a.svc.Store.GetFile(r.Context(), emailImageKey(venueID, name))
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
