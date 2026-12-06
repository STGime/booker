package booking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"unicode"

	"github.com/STGime/booker/internal/store"
)

// Attachments: files staff keep with a booking (contract, menu, invoice,
// a guest's list). Stored in the venue's storage (Eurobase: France).
const (
	MaxAttachmentSize     = 20 << 20 // 20 MB per file
	MaxAttachmentsPerBook = 20
)

// ErrFileType: a type we don't accept (only documents and pictures).
var ErrFileType = errors.New("this file type is not allowed")

// attachmentTypes: extension → content type. Nothing a browser would run
// (no HTML, SVG, scripts): downloads are always served as attachments too.
var attachmentTypes = map[string]string{
	".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".webp": "image/webp", ".gif": "image/gif", ".heic": "image/heic", ".txt": "text/plain", ".csv": "text/csv",
	".doc": "application/msword", ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls": "application/vnd.ms-excel", ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".odt": "application/vnd.oasis.opendocument.text", ".ods": "application/vnd.oasis.opendocument.spreadsheet",
}

// cleanName keeps a file name readable but harmless: no paths, no control
// characters, at most 120 characters.
func cleanName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		// control and format characters (also bidi overrides like U+202E)
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > 120 {
		ext := []rune(path.Ext(name))
		if len(ext) > 10 { // only real extensions are kept (they are short)
			ext = nil
		}
		name = string(r[:120-len(ext)]) + string(ext)
	}
	if name == "" || name == "." {
		name = "file"
	}
	return name
}

// attachmentType checks name and content: the extension must be allowed and
// the bytes must not be something else (HTML disguised as a PDF, say).
func attachmentType(name string, data []byte) (string, error) {
	ct, ok := attachmentTypes[strings.ToLower(path.Ext(name))]
	if !ok {
		return "", ErrFileType
	}
	sniffed := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(sniffed, "text/html"), strings.HasPrefix(sniffed, "text/xml"), strings.Contains(sniffed, "javascript"):
		return "", ErrFileType
	case strings.HasPrefix(ct, "image/") && ct != "image/heic" && !strings.HasPrefix(sniffed, "image/"):
		return "", ErrFileType
	case ct == "application/pdf" && sniffed != "application/pdf":
		return "", ErrFileType
	}
	return ct, nil
}

func attachmentKey(a store.Attachment) string {
	return "attachments/" + a.VenueID + "/" + a.BookingID + "/" + a.ID
}

// AddAttachment stores a file with a booking.
func (s *Service) AddAttachment(ctx context.Context, bookingID, name string, data []byte) (store.Attachment, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return store.Attachment{}, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return store.Attachment{}, err
	}
	defer endWrite()
	if b, err = s.Store.GetBooking(ctx, bookingID); err != nil { // a restore may have run meanwhile
		return store.Attachment{}, err
	}
	if len(data) == 0 || len(data) > MaxAttachmentSize {
		return store.Attachment{}, fmt.Errorf("%w: files must be 1 byte to %d MB", ErrInvalid, MaxAttachmentSize>>20)
	}
	name = cleanName(name)
	ct, err := attachmentType(name, data)
	if err != nil {
		return store.Attachment{}, err
	}
	existing, err := s.Store.Attachments(ctx, b.VenueID, b.ID)
	if err != nil {
		return store.Attachment{}, err
	}
	if len(existing) >= MaxAttachmentsPerBook {
		return store.Attachment{}, fmt.Errorf("%w: at most %d files per booking", ErrInvalid, MaxAttachmentsPerBook)
	}
	a := store.Attachment{ID: newID(), VenueID: b.VenueID, BookingID: b.ID, Name: name, ContentType: ct,
		Size: int64(len(data)), CreatedAt: s.Now()}
	a.FileKey = attachmentKey(a)
	if err := s.Store.PutFile(ctx, a.FileKey, ct, data); err != nil {
		return store.Attachment{}, err
	}
	if err := s.Store.InsertAttachment(ctx, a); err != nil {
		// no orphan file — unless the row was written and only the answer lost
		if _, gerr := s.Store.GetAttachment(context.WithoutCancel(ctx), a.ID); gerr != nil {
			_ = s.Store.DeleteFile(context.WithoutCancel(ctx), a.FileKey)
		}
		return store.Attachment{}, err
	}
	return a, nil
}

// BookingAttachments lists a booking's files.
func (s *Service) BookingAttachments(ctx context.Context, bookingID string) ([]store.Attachment, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	return s.Store.Attachments(ctx, b.VenueID, b.ID)
}

// AttachmentFile returns a booking's file and its metadata.
func (s *Service) AttachmentFile(ctx context.Context, bookingID, id string) (store.Attachment, []byte, error) {
	a, err := s.Store.GetAttachment(ctx, id)
	if err != nil {
		return a, nil, err
	}
	if a.BookingID != bookingID {
		return a, nil, store.ErrNotFound
	}
	data, _, err := s.Store.GetFile(ctx, a.FileKey)
	return a, data, err
}

// DeleteAttachment removes a booking's file: the file first, then its
// metadata, so a failure can be retried (a missing file is fine) and never
// leaves a file nobody can find.
func (s *Service) DeleteAttachment(ctx context.Context, bookingID, id string) error {
	a, err := s.Store.GetAttachment(ctx, id)
	if err != nil {
		return err
	}
	endWrite, err := s.beginWrite(ctx, a.VenueID)
	if err != nil {
		return err
	}
	defer endWrite()
	if a, err = s.Store.GetAttachment(ctx, id); err != nil { // a restore may have run meanwhile
		return err
	}
	if a.BookingID != bookingID {
		return store.ErrNotFound
	}
	if err := s.Store.DeleteFile(ctx, a.FileKey); err != nil {
		return err
	}
	return s.Store.DeleteAttachment(context.WithoutCancel(ctx), id)
}

// deleteAllAttachments removes every file of a booking (GDPR deletion).
func (s *Service) deleteAllAttachments(ctx context.Context, b store.Booking) error {
	as, err := s.Store.Attachments(ctx, b.VenueID, b.ID)
	if err != nil {
		return err
	}
	for _, a := range as { // file first (see DeleteAttachment)
		if err := s.Store.DeleteFile(ctx, a.FileKey); err != nil {
			return err
		}
		if err := s.Store.DeleteAttachment(ctx, a.ID); err != nil {
			return err
		}
	}
	return nil
}
