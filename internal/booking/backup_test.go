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

func TestRestoreRefusesBadRowsBeforeDeleting(t *testing.T) {
	s, mem, _ := setup(t)
	bk, err := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	if err != nil {
		t.Fatal(err)
	}
	info, _ := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	data, _ := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)
	load := func() booking.Backup {
		var b booking.Backup
		zr, _ := gzip.NewReader(bytes.NewReader(data))
		if err := json.NewDecoder(zr).Decode(&b); err != nil || len(b.Allocations) == 0 {
			t.Fatalf("%v %+v", err, b)
		}
		return b
	}
	cases := map[string]func(b *booking.Backup){
		"booking of another venue":  func(b *booking.Backup) { b.Bookings[0].VenueID = "other" },
		"allocation of other venue": func(b *booking.Backup) { b.Allocations[0].VenueID = "other" },
		"duplicate booking":         func(b *booking.Backup) { b.Bookings = append(b.Bookings, b.Bookings[0]) },
		"duplicate allocation":      func(b *booking.Backup) { b.Allocations = append(b.Allocations, b.Allocations[0]) },
		"allocation without booking": func(b *booking.Backup) {
			b.Allocations[0].BookingID = "gone"
		},
	}
	for name, change := range cases {
		b := load()
		change(&b)
		raw, _ := json.Marshal(b)
		if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", gz(t, raw)); !errors.Is(err, booking.ErrBackup) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// a gzip bomb is refused with a clear reason, without unpacking it all
	var bomb bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&bomb, gzip.BestCompression)
	chunk := bytes.Repeat([]byte(" "), 1<<20)
	for i := 0; i < 300; i++ {
		_, _ = zw.Write(chunk)
	}
	_ = zw.Close()
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", bomb.Bytes()); !errors.Is(err, booking.ErrBackup) {
		t.Errorf("bomb: %v", err)
	}
	if bs, _ := mem.Bookings(ctx, "schwarzlicht-insel", store.AllFrom, store.AllTo); len(bs) != 1 || bs[0].ID != bk.ID {
		t.Fatalf("a refused file must change nothing: %+v", bs)
	}
	if list, _ := s.Backups(ctx, "schwarzlicht-insel"); len(list) != 1 {
		t.Fatalf("no safety backups for refused files: %d", len(list))
	}
}

func TestWritesRefusedWhileRestoring(t *testing.T) {
	s, mem, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	info, _ := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	data, _ := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)

	// another instance is restoring (or a restore failed halfway)
	if err := mem.Lock(ctx, "quiet-schwarzlicht-insel", "restore", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "ben@example.com", "", at(16, 0))); !errors.Is(err, booking.ErrBusy) {
		t.Errorf("book: %v", err)
	}
	if _, err := s.Cancel(ctx, b.ID); !errors.Is(err, booking.ErrBusy) {
		t.Errorf("cancel: %v", err)
	}
	if err := s.SetGuestNote(ctx, "schwarzlicht-insel", b.GuestKey, "x"); !errors.Is(err, booking.ErrBusy) {
		t.Errorf("note: %v", err)
	}
	if _, err := s.AddAttachment(ctx, b.ID, "a.pdf", pdf); !errors.Is(err, booking.ErrBusy) {
		t.Errorf("attachment: %v", err)
	}
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", b.GuestKey); !errors.Is(err, booking.ErrBusy) {
		t.Errorf("forget: %v", err)
	}
	// running the restore again takes over a failed one's marker, and
	// writes work again afterwards
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "ben@example.com", "", at(16, 0))); err != nil {
		t.Fatalf("after restore: %v", err)
	}
	// a backup or restore already running: a second one is refused
	if err := mem.Lock(ctx, "venue-schwarzlicht-insel", "other", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); !errors.Is(err, booking.ErrBusy) {
		t.Errorf("parallel restore: %v", err)
	}
	if _, err := s.CreateBackup(ctx, "schwarzlicht-insel", "manual"); !errors.Is(err, booking.ErrBusy) {
		t.Errorf("backup during restore: %v", err)
	}
}

func TestSnapshotDropsStrayRows(t *testing.T) {
	s, mem, _ := setup(t)
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	// an allocation whose booking is being rolled back on another instance
	_ = mem.InsertAllocations(ctx, []store.Allocation{{ID: "stray", VenueID: "schwarzlicht-insel", BookingID: "gone", ResourceID: "lane-1", Start: at(18, 0), End: at(19, 0), Units: 1}})
	info, err := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)
	// the backup is restorable (no allocation without its booking)
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); err != nil {
		t.Fatal(err)
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", store.AllFrom, store.AllTo)
	for _, a := range as {
		if a.ID == "stray" {
			t.Fatal("stray allocation kept")
		}
	}
}

func TestRestoreWaitsForRunningWrites(t *testing.T) {
	s, mem, _ := setup(t)
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	info, _ := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	data, _ := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)
	old := booking.QuiesceTimeout
	defer func() { booking.QuiesceTimeout = old }()

	// a write on another instance is running (holds its lease)
	_ = mem.PutLease(ctx, "w-schwarzlicht-insel", "other", time.Minute)
	booking.QuiesceTimeout = 100 * time.Millisecond
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); !errors.Is(err, booking.ErrBusy) {
		t.Fatalf("restore must wait for the write and give up: %v", err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "ben@example.com", "", at(16, 0))); err != nil {
		t.Fatalf("a restore that gave up must not block writes: %v", err)
	}
	// the write finishes while the restore waits: the restore goes ahead
	booking.QuiesceTimeout = 5 * time.Second
	go func() { time.Sleep(150 * time.Millisecond); _ = mem.DeleteLease(ctx, "other") }()
	start := time.Now()
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 150*time.Millisecond {
		t.Fatal("restore did not wait for the running write")
	}
	if n, _ := mem.Leases(ctx, "w-schwarzlicht-insel"); n != 0 {
		t.Fatalf("leases left behind: %d", n)
	}
	// a backup while a failed restore's marker is still there is refused
	_ = mem.Lock(ctx, "quiet-schwarzlicht-insel", "restore", time.Minute)
	if _, err := s.CreateBackup(ctx, "schwarzlicht-insel", "manual"); !errors.Is(err, booking.ErrBusy) {
		t.Fatalf("backup of a half-restored venue: %v", err)
	}
}

func TestRetryThatGivesUpKeepsFailedRestoreClosed(t *testing.T) {
	s, mem, _ := setup(t)
	info, _ := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	data, _ := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)
	old := booking.QuiesceTimeout
	defer func() { booking.QuiesceTimeout = old }()
	booking.QuiesceTimeout = 100 * time.Millisecond

	// a restore failed halfway (marker kept) and a crashed writer left a lease
	_ = mem.Lock(ctx, "quiet-schwarzlicht-insel", "restore", time.Minute)
	_ = mem.PutLease(ctx, "w-schwarzlicht-insel", "crashed", time.Minute)
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); !errors.Is(err, booking.ErrBusy) {
		t.Fatalf("retry: %v", err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "ben@example.com", "", at(16, 0))); !errors.Is(err, booking.ErrBusy) {
		t.Fatalf("half-restored venue reopened: %v", err)
	}
	// once the lease is gone, the retry completes and opens the venue again
	_ = mem.DeleteLease(ctx, "crashed")
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "ben@example.com", "", at(16, 0))); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreKeepsDeletedGuestsDeleted(t *testing.T) {
	s, mem, c := setup(t)
	anna, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	ben, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "ben@example.com", "", at(16, 0)))
	_ = s.SetGuestNote(ctx, "schwarzlicht-insel", anna.GuestKey, "nuts")
	// a backup with Anna's data in it, made before she asks to be deleted
	info, _ := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	data, _ := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)

	// refused deletions (bookings still to come) are not recorded
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", anna.GuestKey); !errors.Is(err, booking.ErrFutureBookings) {
		t.Fatal(err)
	}
	if es, _ := mem.Erasures(ctx, "schwarzlicht-insel"); len(es) != 0 {
		t.Fatalf("refused deletion recorded: %+v", es)
	}
	c.set(at(23, 0))
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", anna.GuestKey); err != nil {
		t.Fatal(err)
	}
	es, _ := mem.Erasures(ctx, "schwarzlicht-insel")
	if len(es) != 1 || es[0].Key != anna.GuestKey {
		t.Fatalf("erasure: %+v", es)
	}
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", anna.GuestKey); err != nil {
		t.Fatalf("deleting again: %v", err)
	}

	// restoring the older backup brings Anna back — and deletes her again
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); err != nil {
		t.Fatal(err)
	}
	a, _ := mem.GetBooking(ctx, anna.ID)
	if a.Name != "" || a.Email != "" || a.ManageToken != "" || a.GuestKey == anna.GuestKey {
		t.Fatalf("restored guest not deleted again: %+v", a)
	}
	if _, err := mem.GetGuestNote(ctx, "schwarzlicht-insel", anna.GuestKey); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("restored note not deleted again: %v", err)
	}
	b, _ := mem.GetBooking(ctx, ben.ID)
	if b.Name != "Ben" || b.Email != "ben@example.com" {
		t.Fatalf("other guests untouched: %+v", b)
	}
	// the log is not part of the venue's data: a restore keeps it
	if es, _ := mem.Erasures(ctx, "schwarzlicht-insel"); len(es) != 1 {
		t.Fatalf("erasures after restore: %d", len(es))
	}
}

func TestRestoreKeepsReturningGuestsNewData(t *testing.T) {
	s, mem, c := setup(t)
	old, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	info, _ := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	data, _ := s.BackupFile(ctx, "schwarzlicht-insel", info.Name)
	c.set(at(23, 0))
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", old.GuestKey); err != nil {
		t.Fatal(err)
	}
	// Anna comes back after her deletion: new booking, new note
	c.set(at(23, 30))
	next := staffReq("Anna", "anna@example.com", "", at(14, 0).AddDate(0, 0, 7))
	next.Date = at(14, 0).AddDate(0, 0, 7).Format("2006-01-02")
	nb, err := s.Book(ctx, "schwarzlicht-insel", next)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.SetGuestNote(ctx, "schwarzlicht-insel", nb.GuestKey, "back again")
	// a later backup holds both; restoring it deletes only the old data
	info2, _ := s.CreateBackup(ctx, "schwarzlicht-insel", "manual")
	data2, _ := s.BackupFile(ctx, "schwarzlicht-insel", info2.Name)
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data2); err != nil {
		t.Fatal(err)
	}
	if b, _ := mem.GetBooking(ctx, nb.ID); b.Email != "anna@example.com" || b.ManageToken == "" || b.Status != store.Confirmed {
		t.Fatalf("returning guest's new booking wiped: %+v", b)
	}
	if n, err := mem.GetGuestNote(ctx, "schwarzlicht-insel", nb.GuestKey); err != nil || n.Note != "back again" {
		t.Fatalf("new note: %+v %v", n, err)
	}
	// the older backup still has her old data: deleted again on restore
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data); err != nil {
		t.Fatal(err)
	}
	if b, _ := mem.GetBooking(ctx, old.ID); b.Email != "" {
		t.Fatalf("old booking not deleted again: %+v", b)
	}
	// deleting her again later covers the new booking too
	c.set(at(14, 0).AddDate(0, 0, 8))
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", nb.GuestKey); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreBackup(ctx, "schwarzlicht-insel", data2); err != nil {
		t.Fatal(err)
	}
	if b, _ := mem.GetBooking(ctx, nb.ID); b.Email != "" {
		t.Fatalf("second deletion not re-applied: %+v", b)
	}
}
