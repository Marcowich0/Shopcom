package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/power"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// Error is a problem Marc can understand. Codes are listed in docs/api.md.
type Error struct{ Code, Message string }

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// The codes of Error.
const (
	CodeInvalid     = "invalid"
	CodeNotFound    = "not_found"
	CodeConflict    = "conflict"
	CodeBlocked     = "blocked"
	CodeNotProduct  = "not_product"
	CodeNeedsKey    = "needs_key"
	CodeUnreachable = "unreachable"
	CodeRateLimited = "rate_limited"
)

func invalid(format string, args ...any) error {
	return &Error{CodeInvalid, fmt.Sprintf(format, args...)}
}

// missing turns store.ErrNotFound into an Error that names what is missing.
func missing(what string, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return &Error{CodeNotFound, what + " was not found."}
	}
	return err
}

// PendingError means that a picture is still being fetched from its shop.
type PendingError struct{ Wait time.Duration }

func (e *PendingError) Error() string { return "the picture is still being fetched" }

// problem is what went wrong at a shop.
type problem struct {
	code       string
	message    string
	retryAt    time.Time // set if the shop is left alone for a while
	keyRefused bool      // there is an API key, but it does not work
}

// describe explains an error from the connector of a shop or from package fetch.
func (a *App) describe(shopID string, err error) problem {
	var pause *fetch.BackoffError
	switch {
	case errors.As(err, &pause) && pause.Refused:
		until := pause.Until.In(a.Location).Format("15:04")
		return problem{code: CodeUnreachable, message: "The shop keeps refusing automated requests. Shopcom can try again after " + until + ".", retryAt: pause.Until}
	case errors.As(err, &pause):
		until := pause.Until.In(a.Location).Format("15:04")
		return problem{code: CodeUnreachable, message: "The shop asked for a pause. Shopcom can try again after " + until + ".", retryAt: pause.Until}
	case errors.Is(err, shop.ErrKeyRefused):
		return problem{code: CodeNeedsKey, message: "The shop refused the API key. Check it in Settings.", keyRefused: true}
	case errors.Is(err, shop.ErrNeedsKey) && a.Internet.Keys[shopID] == "":
		return problem{code: CodeNeedsKey, message: "This server is not set up to read prices at this shop."}
	case errors.Is(err, shop.ErrNeedsKey):
		return problem{code: CodeNeedsKey, message: "This shop only works with an API key, which you can add in Settings."}
	case errors.Is(err, shop.ErrBlocked):
		return problem{code: CodeBlocked, message: "The shop does not allow automated requests."}
	case errors.Is(err, power.ErrNotReady):
		return problem{code: CodeUnreachable, message: "The list of products at this shop is still being downloaded. Shopcom tries again by itself."}
	case errors.Is(err, shop.ErrNotFound):
		return problem{code: CodeNotFound, message: "The shop says this page does not exist."}
	case errors.Is(err, shop.ErrNotProduct), errors.Is(err, shop.ErrPartial):
		return problem{code: CodeNotProduct, message: "No product was found on this page."}
	case errors.Is(err, fetch.ErrForbidden):
		return problem{code: CodeInvalid, message: "Shopcom cannot open this link. Only ordinary web shops work."}
	case errors.Is(err, context.DeadlineExceeded):
		return problem{code: CodeUnreachable, message: "The shop took too long to answer."}
	}
	return problem{code: CodeUnreachable, message: "The shop could not be reached."}
}

// asError is the problem as an answer to Marc.
func (p problem) asError() error {
	code := p.code
	if code == CodeNotFound {
		code = CodeNotProduct // "not found" is about Shopcom's own things
	}
	return &Error{code, p.message}
}

// passing reports whether trying again later may help.
func (p problem) passing() bool { return p.code == CodeUnreachable }

// guarded calls fn and turns a panic into an error, so a page that a parser cannot
// handle only costs that page.
func guarded[T any](fn func() (T, error)) (v T, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the page could not be read: %v", r)
		}
	}()
	return fn()
}
