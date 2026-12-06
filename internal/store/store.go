// Package store defines persistence for venues, bookings, blocks and
// allocations, with an in-memory implementation (tests, demo) and a Eurobase
// REST implementation.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when inserting a record whose id already exists.
var ErrConflict = errors.New("already exists")

// Status of a booking.
type Status string

const (
	// PendingPayment: allocations are held until HoldExpires while the guest pays the deposit.
	PendingPayment Status = "pending_payment"
	// Requested: waits for staff confirmation (request-only offers).
	Requested Status = "requested"
	Confirmed Status = "confirmed"
	Cancelled Status = "cancelled"
)

// Booking is one guest intent: one confirmation, one payment.
type Booking struct {
	ID        string           `json:"id"`
	VenueID   string           `json:"venue_id"`
	OfferID   string           `json:"offer_id"`
	Status    Status           `json:"status"`
	Channel   engine.Channel   `json:"channel"`
	Guests    int              `json:"guests"`
	Date      string           `json:"date"`
	Duration  engine.Minutes   `json:"duration"`
	Start     time.Time        `json:"start_at"`
	End       time.Time        `json:"end_at"`
	Name      string           `json:"name"`
	Email     string           `json:"email"`
	Phone     string           `json:"phone"`
	Notes     string           `json:"notes"`
	Lang      string           `json:"lang"`
	Price     int64            `json:"price"`
	Deposit   int64            `json:"deposit"`
	Lines     []engine.Line    `json:"lines"`
	Selection engine.Selection `json:"selection"`
	// RefundDue: deposit amount to pay back after a cancellation (paid out
	// through the payment provider).
	RefundDue   int64      `json:"refund_due"`
	HoldExpires *time.Time `json:"hold_expires_at"`
	ManageToken string     `json:"manage_token"`
	PaymentID   string     `json:"payment_id"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Block is a non-guest occupation (private event, maintenance).
type Block struct {
	ID          string    `json:"id"`
	VenueID     string    `json:"venue_id"`
	ResourceIDs []string  `json:"resource_ids"`
	Start       time.Time `json:"start_at"`
	End         time.Time `json:"end_at"`
	Reason      string    `json:"reason"`
	CreatedAt   time.Time `json:"created_at"`
}

// Allocation is a stored claim on a resource by a booking or a block.
type Allocation struct {
	ID         string     `json:"id"`
	VenueID    string     `json:"venue_id"`
	BookingID  string     `json:"booking_id"`
	BlockID    string     `json:"block_id"`
	ResourceID string     `json:"resource_id"`
	Start      time.Time  `json:"start_at"`
	End        time.Time  `json:"end_at"`
	Units      int        `json:"units"`
	ExpiresAt  *time.Time `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Active reports whether the allocation occupies its resource at now.
func (a Allocation) Active(now time.Time) bool {
	return a.ExpiresAt == nil || a.ExpiresAt.After(now)
}

// Engine converts to the engine's allocation type.
func (a Allocation) Engine() engine.Allocation {
	return engine.Allocation{ResourceID: a.ResourceID, Start: a.Start, End: a.End, Units: a.Units}
}

// Store persists everything for all venues.
type Store interface {
	GetVenue(ctx context.Context, id string) (engine.Venue, error)
	PutVenue(ctx context.Context, v engine.Venue) error

	// Allocations overlapping [from, to) for a venue, including expired holds.
	Allocations(ctx context.Context, venueID string, from, to time.Time) ([]Allocation, error)
	InsertAllocations(ctx context.Context, as []Allocation) error
	// DeleteBookingAllocations removes all allocations of a booking.
	DeleteBookingAllocations(ctx context.Context, bookingID string) error
	// DeleteBlockAllocations removes all allocations of a block.
	DeleteBlockAllocations(ctx context.Context, blockID string) error
	// ReassignAllocations moves allocations written under a temporary owner
	// id to a booking and sets their expiry (nil = permanent).
	ReassignAllocations(ctx context.Context, fromOwner, toBooking string, expires *time.Time) error
	// ClearExpiry makes a booking's held allocations permanent.
	ClearExpiry(ctx context.Context, bookingID string) error

	InsertBooking(ctx context.Context, b Booking) error
	GetBooking(ctx context.Context, id string) (Booking, error)
	UpdateBooking(ctx context.Context, b Booking) error
	// Bookings starting in [from, to).
	Bookings(ctx context.Context, venueID string, from, to time.Time) ([]Booking, error)

	InsertBlock(ctx context.Context, b Block) error
	GetBlock(ctx context.Context, id string) (Block, error)
	DeleteBlock(ctx context.Context, id string) error
	Blocks(ctx context.Context, venueID string, from, to time.Time) ([]Block, error)
}
