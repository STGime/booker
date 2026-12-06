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
	MaxBackupSize = 200 << 20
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
	if b.Bookings, err = s.Store.Bookings(ctx, venueID, store.AllFrom, store.AllTo); err != nil {
		return b, err
	}
	if b.Blocks, err = s.Store.Blocks(ctx, venueID, store.AllFrom, store.AllTo); err != nil {
		return b, err
	}
	if b.Allocations, err = s.Store.Allocations(ctx, venueID, store.AllFrom, store.AllTo); err != nil {
		return b, err
	}
	if b.GuestNotes, err = s.Store.GuestNotes(ctx, venueID); err != nil {
		return b, err
	}
	b.Attachments, err = s.Store.VenueAttachments(ctx, venueID)
	return b, err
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
	raw, err := io.ReadAll(io.LimitReader(zr, 1<<30))
	if err != nil {
		return Backup{}, ErrBackup
	}
	var b Backup
	if err := json.Unmarshal(raw, &b); err != nil || b.Format != backupFormat || b.VenueID != venueID || b.Config.ID != venueID {
		return Backup{}, ErrBackup
	}
	if b.Version > backupVersion {
		return Backup{}, fmt.Errorf("%w: made by a newer version", ErrBackup)
	}
	return b, nil
}

// CreateBackup writes a backup of the venue now.
func (s *Service) CreateBackup(ctx context.Context, venueID, kind string) (BackupInfo, error) {
	b, err := s.snapshot(ctx, venueID, kind)
	if err != nil {
		return BackupInfo{}, err
	}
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
	if _, _, err := s.Store.GetFile(ctx, backupPrefix(venueID)+name); err != nil {
		return err
	}
	return s.Store.DeleteFile(ctx, backupPrefix(venueID)+name)
}

// RestoreBackup replaces all of the venue's data with a backup (a stored
// one by name, or an uploaded file). A safety backup of the current state is
// taken first; its name is returned so the restore can be undone. All
// writes for the venue stop while it runs. Not atomic (the store has no
// transactions): if it fails halfway, run it again — it starts from scratch.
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
	unlock := s.lock(venueID)
	defer unlock()
	release, err := s.lockVenue(ctx, venueID)
	if err != nil {
		return BackupInfo{}, err
	}
	defer release()

	safety, err := s.CreateBackup(ctx, venueID, "pre-restore")
	if err != nil {
		return BackupInfo{}, fmt.Errorf("safety backup failed, nothing was changed: %w", err)
	}
	ctx = context.WithoutCancel(ctx) // finish once started
	if err := s.Store.DeleteVenueData(ctx, venueID); err != nil {
		return safety, err
	}
	if err := s.Store.PutVenue(ctx, b.Config); err != nil {
		return safety, err
	}
	for _, bk := range b.Bookings {
		if err := s.Store.InsertBooking(ctx, bk); err != nil {
			return safety, err
		}
	}
	for _, bl := range b.Blocks {
		if err := s.Store.InsertBlock(ctx, bl); err != nil {
			return safety, err
		}
	}
	for i := 0; i < len(b.Allocations); i += 500 {
		if err := s.Store.InsertAllocations(ctx, b.Allocations[i:min(i+500, len(b.Allocations))]); err != nil {
			return safety, err
		}
	}
	for _, n := range b.GuestNotes {
		if err := s.Store.PutGuestNote(ctx, n); err != nil {
			return safety, err
		}
	}
	for _, a := range b.Attachments {
		if err := s.Store.InsertAttachment(ctx, a); err != nil {
			return safety, err
		}
	}
	s.forgetEngine(venueID)
	s.guestsChanged(venueID)
	s.keysBackfilled.Delete(venueID)
	return safety, nil
}

// lockVenue: one restore or scheduled backup per venue across instances.
func (s *Service) lockVenue(ctx context.Context, venueID string) (func(), error) {
	key, tok := "venue-"+venueID, newID()
	if err := s.Store.Lock(ctx, key, tok, 30*time.Minute); err != nil {
		if errors.Is(err, store.ErrLocked) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { _ = s.Store.Unlock(context.WithoutCancel(ctx), key, tok) }, nil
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
