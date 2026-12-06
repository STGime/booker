package store

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// Memory is an in-memory Store for tests and local demos.
type Memory struct {
	mu       sync.Mutex
	venues   map[string][]byte
	allocs   []Allocation
	bookings map[string]Booking
	blocks   map[string]Block
	// BeforeInsertAllocations lets tests simulate a concurrent writer.
	BeforeInsertAllocations func()
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	return &Memory{venues: map[string][]byte{}, bookings: map[string]Booking{}, blocks: map[string]Block{}}
}

func (m *Memory) GetVenue(_ context.Context, id string) (engine.Venue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var v engine.Venue
	b, ok := m.venues[id]
	if !ok {
		return v, ErrNotFound
	}
	err := json.Unmarshal(b, &v)
	return v, err
}

func (m *Memory) PutVenue(_ context.Context, v engine.Venue) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.venues[v.ID] = b
	return nil
}

func (m *Memory) Allocations(_ context.Context, venueID string, from, to time.Time) ([]Allocation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Allocation
	for _, a := range m.allocs {
		if a.VenueID == venueID && a.Start.Before(to) && from.Before(a.End) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *Memory) InsertAllocations(_ context.Context, as []Allocation) error {
	if m.BeforeInsertAllocations != nil {
		m.BeforeInsertAllocations()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range as {
		for _, x := range m.allocs {
			if x.ID == a.ID {
				return ErrConflict
			}
		}
	}
	m.allocs = append(m.allocs, as...)
	return nil
}

func (m *Memory) deleteWhere(match func(Allocation) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.allocs[:0]
	for _, a := range m.allocs {
		if !match(a) {
			kept = append(kept, a)
		}
	}
	m.allocs = kept
}

func (m *Memory) DeleteBookingAllocations(_ context.Context, id string) error {
	if id == "" {
		return nil
	}
	m.deleteWhere(func(a Allocation) bool { return a.BookingID == id })
	return nil
}

func (m *Memory) DeleteBlockAllocations(_ context.Context, id string) error {
	if id == "" {
		return nil
	}
	m.deleteWhere(func(a Allocation) bool { return a.BlockID == id })
	return nil
}

func (m *Memory) ReassignAllocations(_ context.Context, from, to string, expires *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.allocs {
		if m.allocs[i].BookingID == from {
			m.allocs[i].BookingID = to
			m.allocs[i].ExpiresAt = expires
		}
	}
	return nil
}

func (m *Memory) ClearExpiry(_ context.Context, bookingID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.allocs {
		if m.allocs[i].BookingID == bookingID {
			m.allocs[i].ExpiresAt = nil
		}
	}
	return nil
}

func (m *Memory) InsertBooking(_ context.Context, b Booking) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.bookings[b.ID]; ok {
		return ErrConflict
	}
	m.bookings[b.ID] = b
	return nil
}

func (m *Memory) GetBooking(_ context.Context, id string) (Booking, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bookings[id]
	if !ok {
		return b, ErrNotFound
	}
	return b, nil
}

func (m *Memory) UpdateBooking(_ context.Context, b Booking) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.bookings[b.ID]; !ok {
		return ErrNotFound
	}
	m.bookings[b.ID] = b
	return nil
}

func (m *Memory) Bookings(_ context.Context, venueID string, from, to time.Time) ([]Booking, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Booking
	for _, b := range m.bookings {
		if b.VenueID == venueID && !b.Start.Before(from) && b.Start.Before(to) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func (m *Memory) InsertBlock(_ context.Context, b Block) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.blocks[b.ID]; ok {
		return ErrConflict
	}
	m.blocks[b.ID] = b
	return nil
}

func (m *Memory) GetBlock(_ context.Context, id string) (Block, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blocks[id]
	if !ok {
		return b, ErrNotFound
	}
	return b, nil
}

func (m *Memory) DeleteBlock(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.blocks[id]; !ok {
		return ErrNotFound
	}
	delete(m.blocks, id)
	return nil
}

func (m *Memory) Blocks(_ context.Context, venueID string, from, to time.Time) ([]Block, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Block
	for _, b := range m.blocks {
		if b.VenueID == venueID && b.Start.Before(to) && from.Before(b.End) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}
