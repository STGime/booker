package booking_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

func TestBackupAndRestore(t *testing.T) {
	s, mem, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	_ = s.SetGuestNote(ctx, "schwarzlicht-insel", b.GuestKey, "VIP")
	att, _ := s.AddAttachment(ctx, b.ID, "Vertrag.pdf", pdf)
	if _, _, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{ResourceIDs: []string{"lane-6"}, Start: at(18, 0), End: at(20, 0), Reason: "Feier"}); err != nil {
		t.Fatal(err)
	}
	info, err := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	if err != nil || info.Size == 0 {
		t.Fatalf("%+v %v", info, err)
	}
	data, err := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)
	if err != nil {
		t.Fatal(err)
	}
	var content booking.Backup
	zr, _ := gzip.NewReader(bytes.NewReader(data))
	if err := json.NewDecoder(zr).Decode(&content); err != nil || len(content.Bookings) != 1 || len(content.Blocks) != 1 ||
		len(content.Allocations) != 2 || len(content.GuestNotes) != 1 || len(content.Attachments) != 1 || content.Config.ID != "schwarzlicht-insel" {
		t.Fatalf("content: %+v %v", content, err)
	}

	// things change afterwards: a cancel, a new booking, a renamed venue
	_, _ = s.Cancel(ctx, b.ID)
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Later", "later@example.com", "", at(16, 0)))
	cfg, _ := mem.GetVenue(ctx, "schwarzlicht-insel")
	cfg.Name = "Renamed"
	_ = s.SetVenue(ctx, cfg)

	safety, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data)
	if err != nil || safety.Kind != "pre-restore" {
		t.Fatalf("restore: %+v %v", safety, err)
	}
	bs, _ := mem.Bookings(ctx, "schwarzlicht-insel", store.AllFrom, store.AllTo)
	if len(bs) != 1 || bs[0].ID != b.ID || bs[0].Status != store.Confirmed {
		t.Fatalf("bookings after restore: %+v", bs)
	}
	if e, _ := s.Engine(ctx, "schwarzlicht-insel"); e.Venue().Name == "Renamed" {
		t.Fatal("config not restored (or engine cache stale)")
	}
	if _, f, err := s.AttachmentFile(ctx, b.ID, att.ID); err != nil || !bytes.Equal(f, pdf) {
		t.Fatalf("attachment after restore: %v", err)
	}
	if g, _, _ := s.GuestDetail(ctx, "schwarzlicht-insel", b.GuestKey); g.Note != "VIP" {
		t.Fatal("note not restored")
	}
	// lanes are taken again: the restored booking blocks lane 1 at 14:00
	if _, err := s.Book(ctx, "schwarzlicht-insel", booking.Request{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60, Start: at(14, 0),
		Name: "X", Channel: engine.Staff, Resources: []string{"lane-1"}}); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("restored allocation not active: %v", err)
	}
	// the safety backup undoes the restore
	undo, _ := s.BackupFile(ctx, "schwarzlicht-insel", safety.Name)
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", undo); err != nil {
		t.Fatal(err)
	}
	if bs, _ := mem.Bookings(ctx, "schwarzlicht-insel", store.AllFrom, store.AllTo); len(bs) != 2 {
		t.Fatalf("undo: %d bookings", len(bs))
	}
	list, _ := s.Backups(ctx, "schwarzlicht-insel")
	kinds := map[string]int{}
	for _, b := range list {
		kinds[b.Kind]++
	}
	if len(list) != 3 || kinds["pre-restore"] != 2 || kinds["manual"] != 1 {
		t.Fatalf("backups: %+v", list)
	}
}

func TestRestoreRefusesForeignOrBrokenFiles(t *testing.T) {
	s, mem, _ := setup(t)
	info, _ := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	data, _ := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)
	other := map[string][]byte{"not gzip": []byte("hello"), "empty gzip": gz(t, []byte("{}"))}
	// a backup of another venue
	var b booking.Backup
	zr, _ := gzip.NewReader(bytes.NewReader(data))
	_ = json.NewDecoder(zr).Decode(&b)
	b.VenueID, b.Config.ID = "other", "other"
	raw, _ := json.Marshal(b)
	other["other venue"] = gz(t, raw)
	for name, d := range other {
		if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", d); !errors.Is(err, booking.ErrBackup) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if list, _ := s.Backups(ctx, "schwarzlicht-insel"); len(list) != 1 {
		t.Fatalf("a refused restore must not take a safety backup: %d", len(list))
	}
	if _, err := s.BackupFile(ctx, "schwarzlicht-insel", "../../attachments/x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("path in name")
	}
	_ = mem
}

func TestDailyBackupsOncePerDayAndPruned(t *testing.T) {
	s, mem, c := setup(t)
	c.set(time.Date(2026, 12, 5, 2, 0, 0, 0, berlin))
	if errs := s.DailyBackups(ctx, 3); len(errs) != 0 {
		t.Fatal(errs)
	}
	if list, _ := s.Backups(ctx, "schwarzlicht-insel"); len(list) != 0 {
		t.Fatal("before 03:00 nothing happens")
	}
	c.set(time.Date(2026, 12, 5, 3, 10, 0, 0, berlin))
	for i := 0; i < 3; i++ {
		_ = s.DailyBackups(ctx, 3)
	}
	if list, _ := s.Backups(ctx, "schwarzlicht-insel"); len(list) != 1 || list[0].Kind != "daily" {
		t.Fatalf("one per day: %+v", list)
	}
	// 40 days later: old daily backups go, manual ones stay
	_, _ = s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	for d := 1; d <= 40; d++ {
		c.set(time.Date(2026, 12, 5+d, 3, 10, 0, 0, berlin))
		_ = s.DailyBackups(ctx, 3)
	}
	list, _ := s.Backups(ctx, "schwarzlicht-insel")
	daily, manual := 0, 0
	for _, b := range list {
		if b.Kind == "daily" {
			daily++
		} else if b.Kind == "manual" {
			manual++
		}
	}
	if daily != booking.BackupKeepDays+1 || manual != 1 {
		t.Fatalf("daily %d manual %d", daily, manual)
	}
	_ = mem
}

func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}
