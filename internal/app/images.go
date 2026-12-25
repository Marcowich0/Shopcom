package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	imagePath = "/api/images/"
	maxImage  = 8 << 20
	// imageWait is how long a browser waits for a picture that is being downloaded.
	imageWait = 25 * time.Second
	// imagePause is when to ask again for a picture that is not there yet, and
	// slowImagePause when its shop did not answer in time.
	imagePause     = 3 * time.Second
	slowImagePause = 5 * time.Minute
	// retryImagesAfter is when a picture that failed gets another chance.
	retryImagesAfter = 24 * time.Hour
)

// Pictures are downloaded once, when they are first needed, and served from the
// database after that. Shops therefore never see who looks at the list, and the list
// also works when they change their pictures.
type imageState struct {
	mu      sync.Mutex
	pending map[int64]chan struct{} // closed when the download is over
	paused  map[int64]time.Time     // when to try again, if the shop did not answer
}

// Image returns a picture and its type. It returns a *PendingError if the shop has not
// sent it yet, and an *Error with CodeNotFound if it cannot be had.
func (a *App) Image(ctx context.Context, id int64) (contentType string, data []byte, err error) {
	img, err := a.image(ctx, id)
	if err != nil {
		return "", nil, missing("The picture", err)
	}
	if img.Data == nil && img.FailedAt.IsZero() {
		wait := time.NewTimer(imageWait)
		defer wait.Stop()
		select {
		case <-a.download(id, img.SourceURL):
		case <-wait.C:
		case <-ctx.Done():
			return "", nil, ctx.Err()
		case <-a.ctx.Done():
			return "", nil, &PendingError{imagePause}
		}
		if img, err = a.image(ctx, id); err != nil {
			return "", nil, missing("The picture", err)
		}
	}
	switch {
	case img.Data == nil && img.FailedAt.IsZero():
		return "", nil, &PendingError{a.images.wait(id, a.now())}
	case img.Data == nil:
		return "", nil, &Error{CodeNotFound, "The picture was not found."}
	}
	return img.ContentType, img.Data, nil
}

func (a *App) image(ctx context.Context, id int64) (img store.Image, err error) {
	err = a.Store.View(ctx, func(tx *store.Tx) (err error) {
		img, err = tx.Image(id)
		return err
	})
	return img, err
}

// wait returns how long it takes before it helps to ask for a picture again.
func (s *imageState) wait(id int64, now time.Time) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(imagePause, s.paused[id].Sub(now))
}

// pause leaves a picture alone until a time. The zero time ends that.
func (s *imageState) pause(id int64, until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if until.IsZero() {
		delete(s.paused, id)
		return
	}
	if s.paused == nil {
		s.paused = map[int64]time.Time{}
	}
	s.paused[id] = until
}

// prefetchImage starts a download that will be needed soon.
func (a *App) prefetchImage(id int64) {
	if id == 0 {
		return
	}
	a.lanes.add("images", false, func(ctx context.Context) {
		img, err := a.image(ctx, id)
		if err != nil || img.Data != nil || !img.FailedAt.IsZero() {
			return
		}
		select {
		case <-a.download(id, img.SourceURL):
		case <-ctx.Done():
		}
	})
}

// download fetches a picture in the background and returns a channel that is closed
// when that is over. A picture is never fetched twice at the same time.
func (a *App) download(id int64, from string) <-chan struct{} {
	a.images.mu.Lock()
	defer a.images.mu.Unlock()
	if done := a.images.pending[id]; done != nil {
		return done
	}
	if a.images.pending == nil {
		a.images.pending = map[int64]chan struct{}{}
	}
	done := make(chan struct{})
	if a.now().Before(a.images.paused[id]) {
		close(done)
		return done
	}
	a.images.pending[id] = done
	finish := func() {
		a.images.mu.Lock()
		defer a.images.mu.Unlock()
		delete(a.images.pending, id)
		close(done)
	}
	started := a.lanes.add("image "+from, false, func(ctx context.Context) {
		defer finish()
		a.saveDownload(ctx, id, from)
	})
	if !started {
		delete(a.images.pending, id)
		close(done)
	}
	return done
}

func (a *App) saveDownload(ctx context.Context, id int64, from string) {
	// Many pictures can be waiting for their turn at one shop. The client limits the time
	// of each request itself, and does not count that wait.
	res, err := a.Internet.Get(ctx, from, fetch.MaxBytes(maxImage), fetch.Header("Accept", "image/avif,image/webp,image/png,image/jpeg,image/gif"))
	contentType := ""
	if err == nil {
		if contentType = pictureType(res.Body); contentType == "" {
			err = errors.New("not a picture")
		}
	}
	if a.ctx.Err() != nil {
		return // stopping; it is tried again next time
	}
	until := time.Time{}
	if err != nil {
		a.Log.Info("a picture could not be downloaded", "image", id, "error", err)
		until = tryImageAt(err, a.now())
	}
	a.images.pause(id, until)
	if !until.IsZero() {
		return
	}
	if err != nil {
		err = a.Store.Update(a.ctx, func(tx *store.Tx) error { return tx.FailImage(id, a.now()) })
	} else {
		err = a.Store.Update(a.ctx, func(tx *store.Tx) error { return tx.SaveImage(id, contentType, res.Body) })
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		a.Log.Error("a picture could not be saved", "image", id, "error", err)
	}
}

// tryImageAt returns when to ask a shop again that was too slow or wants a pause, and
// the zero time for any other error, which is about the picture.
func tryImageAt(err error, now time.Time) time.Time {
	var pause *fetch.BackoffError
	var slow interface{ Timeout() bool }
	switch {
	case errors.As(err, &pause):
		return pause.Until
	case errors.As(err, &slow) && slow.Timeout():
		return now.Add(slowImagePause)
	}
	return time.Time{}
}

// pictureType tells from the bytes which kind of picture b is, or "" if it is not one
// that is safe to show. SVG is not, since it can hold scripts.
func pictureType(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return t
	}
	// An AVIF file starts with a box "ftyp" that lists the brands it follows.
	if len(b) >= 16 && string(b[4:8]) == "ftyp" {
		size := int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3])
		if brands := b[8:max(8, min(size, len(b), 256))]; bytes.Contains(brands, []byte("avif")) || strings.HasPrefix(string(brands), "avis") {
			return "image/avif"
		}
	}
	return ""
}
