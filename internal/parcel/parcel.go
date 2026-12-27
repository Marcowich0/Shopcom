// Package parcel holds the shared types for following parcels: what can be asked about a
// mail, and what comes out of reading it. It does no I/O.
package parcel

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Status is how far a parcel is.
type Status string

// The statuses, in the order in which a parcel passes them. Problem is outside of it.
const (
	Ordered   Status = "ordered"
	Shipped   Status = "shipped"
	OutToday  Status = "out_for_delivery"
	Ready     Status = "ready_for_pickup"
	Delivered Status = "delivered"
	Problem   Status = "problem"
)

// Statuses lists every status.
var Statuses = []Status{Ordered, Shipped, OutToday, Ready, Delivered, Problem}

// Valid reports whether s is one of Statuses.
func (s Status) Valid() bool { return slices.Contains(Statuses, s) }

// Replaces reports whether a parcel that is at old is at s now, when a mail says so. newer
// tells whether that mail is newer than what is known. Mails arrive late and out of order,
// and a shop may write about the order again after it has been sent, so a parcel only
// moves forward. Problems come and go, and only the newest mail counts for them.
func (s Status) Replaces(old Status, newer bool) bool {
	switch {
	case s == Delivered || old == Delivered:
		return s == Delivered
	case s == Problem || old == Problem:
		return newer
	}
	return slices.Index(Statuses, s) >= slices.Index(Statuses, old)
}

// Mail is a mail as it is read. Links in Text are written as "[link 1: https://…]".
type Mail struct {
	From, Subject string
	At            time.Time
	Text          string
	Cut           bool // the end of Text is missing
}

// Known is a parcel that Shopcom already follows.
type Known struct {
	ID             int64  `json:"id"`
	Shop           string `json:"shop"`
	Contents       string `json:"contents"`
	OrderNumber    string `json:"order_number"`
	Carrier        string `json:"carrier"`
	TrackingNumber string `json:"tracking_number"`
	Status         Status `json:"status"`
	Since          string `json:"since"` // the day it was first heard of
}

// Purchase is an order that was marked as bought in Shopcom.
type Purchase struct {
	ID    int64    `json:"id"`
	Shop  string   `json:"shop"`
	Day   string   `json:"day"`
	Items []string `json:"items"`
}

// Question is everything there is to know when a mail is read.
type Question struct {
	Now       time.Time
	Mail      Mail
	Parcels   []Known
	Purchases []Purchase
}

// Answer is what a mail says. A mail that is not about a parcel has no Updates.
type Answer struct {
	Summary string
	Updates []Update
}

// Update is what a mail says about one parcel. What it does not say is empty.
type Update struct {
	ParcelID       int64 // a Known, or 0 for a new one
	PurchaseID     int64 // a Purchase, or 0 if that is not clear
	Shop           string
	Contents       string
	OrderNumber    string
	Carrier        string
	TrackingNumber string
	TrackingLink   int // the number of a link in the mail, or 0
	Status         Status
	Event          string // what happened, in one short sentence
	Place          string // where the parcel is
	ExpectedFrom   string // days, as 2006-01-02
	ExpectedTo     string
	PickupPlace    string
	PickupCode     string
	PickupBy       string // a day
}

// Reader reads a mail. Its errors are the ones below, possibly wrapped, or that of ctx.
type Reader func(ctx context.Context, q Question) (Answer, error)

var (
	// ErrNeedsKey means there is no API key.
	ErrNeedsKey = errors.New("no API key")
	// ErrKeyRefused means the API key does not work.
	ErrKeyRefused = errors.New("the API key was refused")
	// ErrBusy means that trying again later may help.
	ErrBusy = errors.New("no answer now")
	// ErrUnreadable means that no usable answer came back for this mail.
	ErrUnreadable = errors.New("no usable answer")
)
