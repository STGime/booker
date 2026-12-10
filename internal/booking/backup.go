package booking

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Backups: a venue's whole data (config, bookings, blocks, allocations,
// guest notes, attachment list) as one gzip'd JSON file in the storage, at
// backups/<venue>/<YYYY-MM-DD>T<HHMMSS>-<random>-<kind>.json.gz. Attachment files
// themselves stay where they are (storage is separate from the database).
//
// Our own job until venues move to a database with pg_dump: daily, kept
// BackupKeepDays, downloadable, and restorable (which first takes a safety
// backup of the current state, so a restore can be undone).

const (
	backupFormat  = "booker-venue-backup"
	backupVersion = 1
	// BackupKeepDays: daily backups older than this are deleted.
	BackupKeepDays = 30
	// MaxBackupSize: a backup file larger than this is refused on restore.
	MaxBackupSize = 100 << 20
	// maxBackupJSON: the most a backup may unpack to (guards gzip bombs).
	maxBackupJSON = 256 << 20
)

// Backup is the content of a backup file.
type Backup struct {
	Format      string             `json:"format"`
	Version     int                `json:"version"`
	VenueID     string             `json:"venueId"`
	Created     time.Time          `json:"created"`
	Kind        string             `json:"kind"` // daily | manual | pre-restore
	Config      engine.Venue       `json:"config"`
	Bookings    []store.Booking    `json:"bookings"`
	Blocks      []store.Block      `json:"blocks"`
	Allocations []store.Allocation `json:"allocations"`
	GuestNotes  []store.GuestNote  `json:"guestNotes"`
	Attachments []store.Attachment `json:"attachments"`
	// Conversations with the platform (inbox; without internal notes):
	// part of the venue's data, not restored (they are the platform's too).
	Conversations []ThreadDetail `json:"conversations,omitempty"`
}

// BackupInfo describes a stored backup.
type BackupInfo struct {
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
}

var backupName = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{6})-[0-9a-f]{6}-(daily|manual|pre-restore)\.json\.gz$`)

func backupPrefix(venueID string) string { return "backups/" + venueID + "/" }

// ErrBackup: the file is not a backup of this venue.
var ErrBackup = errors.New("not a backup of this venue")

// snapshot reads everything of a venue.
func (s *Service) snapshot(ctx context.Context, venueID, kind string) (Backup, error) {
	cfg, err := s.Store.GetVenue(ctx, venueID)
	if err != nil {
		return Backup{}, err
	}
	b := Backup{Format: backupFormat, Version: backupVersion, VenueID: venueID, Created: s.Now().UTC(), Kind: kind, Config: cfg}
	// Children before parents: a writer on another instance inserts a
	// booking before its allocations and files, so everything read here
	// has its booking in the later read. Children of a booking that was
	// rolled back in between are dropped.
	var allocs []store.Allocation
	var files []store.Attachment
	if allocs, err = s.Store.Allocations(ctx, venueID, store.AllFrom, store.AllTo); err != nil {
		return b, err
	}
	if files, err = s.Store.VenueAttachments(ctx, venueID); err != nil {
		return b, err
	}
	if b.Bookings, err = s.Store.Bookings(ctx, venueID, store.AllFrom, store.AllTo); err != nil {
		return b, err
	}
	if b.Blocks, err = s.Store.Blocks(ctx, venueID, store.AllFrom, store.AllTo); err != nil {
		return b, err
	}
	if b.GuestNotes, err = s.Store.GuestNotes(ctx, venueID); err != nil {
		return b, err
	}
	if b.Conversations, err = s.VenueConversations(ctx, venueID); err != nil {
		return b, err
	}
	have := make(map[string]bool, len(b.Bookings)+len(b.Blocks))
	for _, x := range b.Bookings {
		have["b"+x.ID] = true
	}
	for _, x := range b.Blocks {
		have["k"+x.ID] = true
	}
	b.Allocations, b.Attachments = []store.Allocation{}, []store.Attachment{}
	for _, a := range allocs {
		if a.BookingID != "" && have["b"+a.BookingID] || a.BlockID != "" && have["k"+a.BlockID] {
			b.Allocations = append(b.Allocations, a)
		}
	}
	for _, f := range files {
		if have["b"+f.BookingID] {
			b.Attachments = append(b.Attachments, f)
		}
	}
	return b, nil
}

func encodeBackup(b Backup) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	enc := json.NewEncoder(zw)
	if err := enc.Encode(b); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeBackup(data []byte, venueID string) (Backup, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return Backup{}, ErrBackup
	}
	lr := &io.LimitedReader{R: zr, N: maxBackupJSON + 1}
	var b Backup
	err = json.NewDecoder(lr).Decode(&b)
	if lr.N <= 0 {
		return Backup{}, fmt.Errorf("%w: it unpacks to more than %d MB", ErrBackup, maxBackupJSON>>20)
	}
	if err != nil || b.Format != backupFormat || b.VenueID != venueID || b.Config.ID != venueID {
		return Backup{}, ErrBackup
	}
	if b.Version > backupVersion {
		return Backup{}, fmt.Errorf("%w: made by a newer version", ErrBackup)
	}
	return b, checkBackupRows(b)
}

// checkBackupRows: every row belongs to the venue, ids are unique, and
// allocations and attachments point at bookings in the file — checked
// before anything is deleted, so a bad file can't leave a half-restored
// venue or write into another one.
func checkBackupRows(b Backup) error {
	bad := func(what string) error { return fmt.Errorf("%w: %s", ErrBackup, what) }
	seen := map[string]bool{}
	unique := func(kind, id string) bool {
		k := kind + "\x00" + id
		if id == "" || seen[k] {
			return false
		}
		seen[k] = true
		return true
	}
	for _, x := range b.Bookings {
		if x.VenueID != b.VenueID || !unique("b", x.ID) {
			return bad("a booking of another venue or a duplicate booking id")
		}
	}
	for _, x := range b.Blocks {
		if x.VenueID != b.VenueID || !unique("k", x.ID) {
			return bad("a block of another venue or a duplicate block id")
		}
	}
	for _, x := range b.Allocations {
		owned := x.BookingID != "" && seen["b\x00"+x.BookingID] || x.BlockID != "" && seen["k\x00"+x.BlockID]
		if x.VenueID != b.VenueID || !unique("a", x.ID) || !owned {
			return bad("an allocation of another venue, a duplicate, or without its booking")
		}
	}
	for _, x := range b.GuestNotes {
		if x.VenueID != b.VenueID || !guestKeyOK(x.Key) || x.ID != store.GuestNoteID(x.VenueID, x.Key) || !unique("n", x.ID) ||
			x.MergedInto != "" && (!guestKeyOK(x.MergedInto) || x.MergedInto == x.Key) {
			return bad("a guest note of another venue or a duplicate")
		}
	}
	for _, x := range b.Attachments {
		if x.VenueID != b.VenueID || x.FileKey != attachmentKey(x) || !unique("f", x.ID) || !seen["b\x00"+x.BookingID] {
			return bad("a file entry of another venue, a duplicate, or without its booking")
		}
	}
	return nil
}

// CreateBackup writes a backup of the venue now. Not while a restore of
// the venue runs (ErrBusy).
func (s *Service) CreateBackup(ctx context.Context, venueID, kind string) (BackupInfo, error) {
	release, err := s.lockVenue(ctx, venueID, 30*time.Minute)
	if err != nil {
		return BackupInfo{}, err
	}
	defer release()
	// writes pause only while the venue is read (seconds), not for the upload
	// short marker: a crash mid-snapshot must not block writes for long
	quiet, err := s.quiesce(ctx, venueID, newID(), QuiesceTimeout+5*time.Minute)
	if err != nil {
		return BackupInfo{}, err
	}
	b, err := s.snapshot(ctx, venueID, kind)
	quiet(false)
	if err != nil {
		return BackupInfo{}, err
	}
	return s.storeBackup(ctx, b)
}

// writeBackup: the caller holds the venue lock and has quiesced the venue.
func (s *Service) writeBackup(ctx context.Context, venueID, kind string) (BackupInfo, error) {
	b, err := s.snapshot(ctx, venueID, kind)
	if err != nil {
		return BackupInfo{}, err
	}
	return s.storeBackup(ctx, b)
}

func (s *Service) storeBackup(ctx context.Context, b Backup) (BackupInfo, error) {
	venueID, kind := b.VenueID, b.Kind
	data, err := encodeBackup(b)
	if err != nil {
		return BackupInfo{}, err
	}
	// time first (sorts by age), a random part so two backups in one second
	// don't overwrite each other
	name := b.Created.Format("2006-01-02T150405") + "-" + newID()[:6] + "-" + kind + ".json.gz"
	if err := s.Store.PutFile(ctx, backupPrefix(venueID)+name, "application/gzip", data); err != nil {
		return BackupInfo{}, err
	}
	return BackupInfo{Name: name, Kind: kind, Size: int64(len(data)), Created: b.Created}, nil
}

// Backups lists a venue's backups, newest first.
func (s *Service) Backups(ctx context.Context, venueID string) ([]BackupInfo, error) {
	fs, err := s.Store.ListFiles(ctx, backupPrefix(venueID))
	if err != nil {
		return nil, err
	}
	out := []BackupInfo{}
	for _, f := range fs {
		name := strings.TrimPrefix(f.Key, backupPrefix(venueID))
		m := backupName.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		t, _ := time.Parse("2006-01-02T150405", m[1])
		out = append(out, BackupInfo{Name: name, Kind: m[2], Size: f.Size, Created: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// BackupFile returns a stored backup file (for download).
func (s *Service) BackupFile(ctx context.Context, venueID, name string) ([]byte, error) {
	if !backupName.MatchString(name) {
		return nil, store.ErrNotFound
	}
	data, _, err := s.Store.GetFile(ctx, backupPrefix(venueID)+name)
	return data, err
}

// DeleteBackup removes a stored backup (staff tidying up manual ones).
func (s *Service) DeleteBackup(ctx context.Context, venueID, name string) error {
	if !backupName.MatchString(name) {
		return store.ErrNotFound
	}
	fs, err := s.Store.ListFiles(ctx, backupPrefix(venueID)+name)
	if err != nil {
		return err
	}
	for _, f := range fs {
		if f.Key == backupPrefix(venueID)+name {
			return s.Store.DeleteFile(ctx, f.Key)
		}
	}
	return store.ErrNotFound
}

// RestoreBackup replaces all of the venue's data with a backup (a stored
// one by name, or an uploaded file). A safety backup of the current state is
// taken first; its name is returned so the restore can be undone. While it
// runs, every write to the venue — on any instance — fails with ErrBusy
// (see beginWrite). Not atomic (the store has no transactions): if it
// fails halfway, writes stay refused until it is run again (it starts from
// scratch) or the marker expires.
func (s *Service) RestoreBackup(ctx context.Context, venueID string, data []byte) (BackupInfo, error) {
	if len(data) > MaxBackupSize {
		return BackupInfo{}, fmt.Errorf("%w: file too large", ErrBackup)
	}
	b, err := decodeBackup(data, venueID)
	if err != nil {
		return BackupInfo{}, err
	}
	if _, err := engine.New(b.Config); err != nil {
		return BackupInfo{}, fmt.Errorf("%w: its configuration is not valid (%v)", ErrBackup, err)
	}
	// Store calls are one per row on Eurobase: size the locks to the work,
	// so a crashed restore doesn't block the venue for long.
	rows := 2*len(b.Bookings) + len(b.Blocks) + len(b.Allocations)/50 + len(b.GuestNotes) + len(b.Attachments) // bookings twice: re-applied deletions
	ttl := 10*time.Minute + time.Duration(rows)*300*time.Millisecond
	release, err := s.lockVenue(ctx, venueID, ttl)
	if err != nil {
		return BackupInfo{}, err
	}
	defer release()
	// One fixed token: a marker left by a failed restore (kept so writes
	// stay out of the half-restored venue) is taken over by the next
	// restore, which holds the venue lock, so no other restore runs.
	quiet, err := s.quiesce(ctx, venueID, "restore", ttl)
	if err != nil {
		return BackupInfo{}, err
	}
	keepMark := false
	defer func() { quiet(keepMark) }()

	safety, err := s.writeBackup(ctx, venueID, "pre-restore")
	if err != nil {
		return BackupInfo{}, fmt.Errorf("safety backup failed, nothing was changed: %w", err)
	}
	ctx = context.WithoutCancel(ctx) // finish once started
	defer func() {                   // also after a failure: the old config must not linger
		s.forgetEngine(venueID)
		s.guestsChanged(venueID)
		s.keysBackfilled.Delete(venueID)
	}()
	failed := func(err error) (BackupInfo, error) {
		keepMark = true // half-restored: keep writes out until it is run again
		return safety, err
	}
	if err := s.Store.DeleteVenueData(ctx, venueID); err != nil {
		return failed(err)
	}
	if err := s.Store.PutVenue(ctx, b.Config); err != nil {
		return failed(err)
	}
	for _, bk := range b.Bookings {
		if err := s.Store.InsertBooking(ctx, bk); err != nil {
			return failed(err)
		}
	}
	for _, bl := range b.Blocks {
		if err := s.Store.InsertBlock(ctx, bl); err != nil {
			return failed(err)
		}
	}
	for i := 0; i < len(b.Allocations); i += 500 {
		if err := s.Store.InsertAllocations(ctx, b.Allocations[i:min(i+500, len(b.Allocations))]); err != nil {
			return failed(err)
		}
	}
	for _, n := range b.GuestNotes {
		if err := s.Store.PutGuestNote(ctx, n); err != nil {
			return failed(err)
		}
	}
	for _, a := range b.Attachments {
		if err := s.Store.InsertAttachment(ctx, a); err != nil {
			return failed(err)
		}
	}
	// guests deleted (GDPR) after the backup was made stay deleted (keys of
	// old rows are computed with the restored config)
	s.forgetEngine(venueID)
	if _, err := s.reapplyErasures(ctx, venueID); err != nil {
		return failed(err)
	}
	// newsletter withdrawals made since the backup stay (opt-out log)
	if err := s.keepWithdrawals(ctx, venueID); err != nil {
		return failed(err)
	}
	return safety, nil
}

// lockVenue: one restore or backup per venue at a time, across instances.
func (s *Service) lockVenue(ctx context.Context, venueID string, ttl time.Duration) (func(), error) {
	key, tok := "venue-"+venueID, newID()
	if err := s.Store.Lock(ctx, key, tok, ttl); err != nil {
		if errors.Is(err, store.ErrLocked) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { _ = s.Store.Unlock(context.WithoutCancel(ctx), key, tok) }, nil
}

// Writes and restores across instances (the store has no transactions):
// every write to a venue holds a lease (beginWrite) while it writes; a
// restore or backup sets the venue's quiet marker and then waits until no
// lease is left (quiesce). A writer registers its lease before it looks
// for the marker, and the quiescer sets the marker before it counts
// leases, so of the two at least one sees the other: no write runs while
// a venue is read or replaced. This needs read-after-write consistency
// across requests, which a single Postgres primary (Eurobase) gives.

// writeLeaseTTL: longer than the slowest write (an attachment upload);
// a crashed writer holds up restores at most this long.
const writeLeaseTTL = 10 * time.Minute

// QuiesceTimeout: how long a restore or backup waits for running writes.
// (A writer that crashed leaves its lease until writeLeaseTTL: until then
// restores answer busy, and the daily backup retries on its next run.)
var QuiesceTimeout = 2 * time.Minute

func (s *Service) beginWrite(ctx context.Context, venueID string) (func(), error) {
	id := newID()
	if err := s.Store.PutLease(ctx, "w-"+venueID, id, writeLeaseTTL); err != nil {
		return nil, err
	}
	end := func() { _ = s.Store.DeleteLease(context.WithoutCancel(ctx), id) }
	held, err := s.Store.Locked(ctx, "quiet-"+venueID)
	if err != nil {
		end()
		return nil, err
	}
	if held {
		end()
		return nil, ErrBusy
	}
	return end, nil
}

// quiesce stops new writes to the venue and waits until running ones are
// done. The returned func lifts the stop again, unless keep is true.
func (s *Service) quiesce(ctx context.Context, venueID, token string, ttl time.Duration) (func(keep bool), error) {
	mark := "quiet-" + venueID
	// A failed restore's marker (token "restore") is taken over by the next
	// restore — and kept if that one gives up too: the venue is still
	// half restored and must stay closed to writes.
	leftover := false
	if token == "restore" {
		held, err := s.Store.Locked(ctx, mark)
		if err != nil {
			return nil, err
		}
		if held {
			if err := s.Store.Unlock(ctx, mark, token); err != nil {
				return nil, err
			}
			leftover = true
		}
	}
	if err := s.Store.Lock(ctx, mark, token, ttl); err != nil {
		if leftover { // put the failed restore's marker back
			_ = s.Store.Lock(context.WithoutCancel(ctx), mark, token, ttl)
		}
		if errors.Is(err, store.ErrLocked) {
			return nil, ErrBusy
		}
		return nil, err
	}
	lift := func(keep bool) {
		if !keep {
			_ = s.Store.Unlock(context.WithoutCancel(ctx), mark, token)
		}
	}
	giveUp := func() { lift(leftover) }
	deadline := time.Now().Add(QuiesceTimeout)
	for wait := 20 * time.Millisecond; ; wait = min(wait*2, time.Second) {
		n, err := s.Store.Leases(ctx, "w-"+venueID)
		if err != nil {
			giveUp()
			return nil, err
		}
		if n == 0 {
			return lift, nil
		}
		if time.Now().After(deadline) {
			giveUp()
			return nil, ErrBusy
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			giveUp()
			return nil, ctx.Err()
		}
	}
}

// DailyBackups takes today's backup of every venue that has none yet (after
// hour `at` in the venue's time zone) and deletes daily backups older than
// BackupKeepDays. Safe to call often and from several instances.
func (s *Service) DailyBackups(ctx context.Context, at int) []error {
	ids, err := s.Store.VenueIDs(ctx)
	if err != nil {
		return []error{err}
	}
	var errs []error
	for _, id := range ids {
		if store.IsSandbox(id) { // demo sessions: gone in hours anyway
			continue
		}
		if err := s.dailyBackup(ctx, id, at); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", id, err))
		}
	}
	return errs
}

func (s *Service) dailyBackup(ctx context.Context, venueID string, at int) error {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return err
	}
	now := s.Now().In(e.Location())
	if now.Hour() < at {
		return nil
	}
	list, err := s.Backups(ctx, venueID)
	if err != nil {
		return err
	}
	today := now.Format("2006-01-02")
	for _, b := range list {
		if b.Kind == "daily" && b.Created.In(e.Location()).Format("2006-01-02") == today {
			return s.pruneBackups(ctx, venueID, list)
		}
	}
	// one instance per venue and day
	key, tok := "backup-"+venueID+"-"+today, newID()
	if err := s.Store.Lock(ctx, key, tok, 6*time.Hour); err != nil {
		if errors.Is(err, store.ErrLocked) {
			return nil
		}
		return err
	}
	if _, err := s.CreateBackup(ctx, venueID, "daily"); err != nil {
		_ = s.Store.Unlock(context.WithoutCancel(ctx), key, tok)
		if errors.Is(err, ErrBusy) {
			return nil // a restore runs: try again on the next run
		}
		return err
	}
	list, err = s.Backups(ctx, venueID)
	if err != nil {
		return err
	}
	return s.pruneBackups(ctx, venueID, list)
}

// pruneBackups deletes daily and pre-restore backups older than
// BackupKeepDays (manual ones are kept until deleted by hand).
func (s *Service) pruneBackups(ctx context.Context, venueID string, list []BackupInfo) error {
	cut := s.Now().Add(-BackupKeepDays * 24 * time.Hour)
	for _, b := range list {
		if b.Kind != "manual" && b.Created.Before(cut) {
			if err := s.Store.DeleteFile(ctx, backupPrefix(venueID)+b.Name); err != nil {
				return err
			}
		}
	}
	return nil
}
