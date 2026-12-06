package booking_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

var pdf = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")

func TestAttachments(t *testing.T) {
	s, mem, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	a, err := s.AddAttachment(ctx, b.ID, `C:\Users\x\Vertrag "final".pdf`, pdf)
	if err != nil || a.Name != "Vertrag final.pdf" || a.ContentType != "application/pdf" || a.Size != int64(len(pdf)) {
		t.Fatalf("%+v %v", a, err)
	}
	got, data, err := s.AttachmentFile(ctx, b.ID, a.ID)
	if err != nil || !bytes.Equal(data, pdf) || got.Name != a.Name {
		t.Fatalf("download: %v", err)
	}
	// another booking's id can't reach it
	other, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "ben@example.com", "", at(15, 0)))
	if _, _, err := s.AttachmentFile(ctx, other.ID, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other booking: %v", err)
	}
	if err := s.DeleteAttachment(ctx, other.ID, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete via other booking: %v", err)
	}

	bad := map[string][]byte{
		"page.html":  []byte("<html><script>alert(1)</script>"),
		"fake.pdf":   []byte("<!DOCTYPE html><html>"),
		"photo.png":  []byte("not a png at all"),
		"tool.exe":   []byte("MZ"),
		"vector.svg": []byte("<svg></svg>"),
		"notes.txt":  []byte("<html><body>hi"),
	}
	for name, body := range bad {
		if _, err := s.AddAttachment(ctx, b.ID, name, body); !errors.Is(err, booking.ErrFileType) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	for _, body := range [][]byte{{}, make([]byte, booking.MaxAttachmentSize+1)} {
		if _, err := s.AddAttachment(ctx, b.ID, "x.txt", body); !errors.Is(err, booking.ErrInvalid) {
			t.Errorf("size %d: %v", len(body), err)
		}
	}
	if _, err := s.AddAttachment(ctx, b.ID, "list.csv", []byte("name;guests\nA;4\n")); err != nil {
		t.Fatal(err)
	}
	as, _ := s.BookingAttachments(ctx, b.ID)
	if len(as) != 2 {
		t.Fatalf("%d attachments", len(as))
	}
	if err := s.DeleteAttachment(ctx, b.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mem.GetFile(ctx, a.FileKey); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("file left behind")
	}
}

func TestAttachmentLimitAndGDPR(t *testing.T) {
	s, mem, c := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	for i := 0; i < booking.MaxAttachmentsPerBook; i++ {
		if _, err := s.AddAttachment(ctx, b.ID, "n.txt", []byte("hi")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddAttachment(ctx, b.ID, "n.txt", []byte("hi")); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("limit: %v", err)
	}
	ex, _ := s.ExportGuest(ctx, "schwarzlicht-insel", b.GuestKey)
	if len(ex.Attachments) != booking.MaxAttachmentsPerBook {
		t.Fatalf("export lists %d attachments", len(ex.Attachments))
	}
	c.set(at(23, 0))
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", b.GuestKey); err != nil {
		t.Fatal(err)
	}
	if as, _ := mem.Attachments(ctx, "schwarzlicht-insel", b.ID); len(as) != 0 {
		t.Fatalf("%d attachments after deletion", len(as))
	}
	if fs, _ := mem.ListFiles(ctx, "attachments/"); len(fs) != 0 {
		t.Fatalf("%d files after deletion", len(fs))
	}
}

func TestAttachmentNamesAndOrder(t *testing.T) {
	s, mem, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	// a very long extension must not crash, just be refused
	if _, err := s.AddAttachment(ctx, b.ID, "a."+strings.Repeat("x", 200), []byte("hi")); !errors.Is(err, booking.ErrFileType) {
		t.Fatalf("long extension: %v", err)
	}
	long := strings.Repeat("ä", 300) + ".pdf"
	a, err := s.AddAttachment(ctx, b.ID, long, pdf)
	if err != nil || len([]rune(a.Name)) != 120 || !strings.HasSuffix(a.Name, ".pdf") {
		t.Fatalf("long name: %q %v", a.Name, err)
	}
	// bidi overrides are removed (no "x\u202efdp.txt" spoofing)
	a2, _ := s.AddAttachment(ctx, b.ID, "x\u202efdp.txt", []byte("hi"))
	if strings.ContainsRune(a2.Name, '\u202e') {
		t.Fatalf("bidi kept: %q", a2.Name)
	}
	// a failing file delete keeps the metadata (so it can be retried)
	fs := &failingFiles{Memory: mem}
	s.Store = fs
	if err := s.DeleteAttachment(ctx, b.ID, a.ID); err == nil {
		t.Fatal("want error")
	}
	if _, err := mem.GetAttachment(ctx, a.ID); err != nil {
		t.Fatal("metadata deleted although the file is still there")
	}
	fs.ok = true
	if err := s.DeleteAttachment(ctx, b.ID, a.ID); err != nil {
		t.Fatal(err)
	}
}

type failingFiles struct {
	*store.Memory
	ok bool
}

func (f *failingFiles) DeleteFile(ctx context.Context, key string) error {
	if !f.ok {
		return errors.New("storage down")
	}
	return f.Memory.DeleteFile(ctx, key)
}
