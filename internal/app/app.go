// Package app holds what Shopcom does: adding products, finding them at other shops,
// refreshing prices, planning where to buy, and remembering purchases. Package api
// puts it on the web.
//
//	a := app.New(app.Options{...})
//	err := a.Start(ctx) // begins background work, and resumes what a restart cut off
//	defer a.Close()     // stops it and waits
//
// Work that Marc does not wait for runs in lanes, one per shop: a shop that is slow or
// down delays nobody else, and gets one job at a time. What is left to search is
// stored, so it survives a restart.
//
// Errors meant for Marc are *Error; anything else is a fault in the server.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Marcowich0/Shopcom/internal/currency"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/parcel"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/generic"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// Internet is everything the app reads from outside.
type Internet struct {
	Shops *shop.Registry
	// Get fetches pictures. It is the Get of a fetch.Client.
	Get func(ctx context.Context, url string, opts ...fetch.Option) (*fetch.Response, error)
	// Rates gets today's exchange rates.
	Rates func(ctx context.Context) (currency.Rates, error)
	// Shipping holds the rules that shops state themselves, by shop ID.
	Shipping map[string]shop.ShippingRule
	// Keys names the API key a shop needs, by shop ID.
	Keys map[string]string
	// ReadMail finds out what a mail says about parcels. Nil if this server cannot.
	ReadMail parcel.Reader
	// Off holds the IDs of shops that this server is not set up to search.
	Off map[string]bool
}

// Options configures an App.
type Options struct {
	Store    *store.Store
	Internet Internet
	Log      *slog.Logger
	// Location decides when it is night. Default UTC.
	Location *time.Location
	Version  string
	// Now and Tick are for tests. Default time.Now, and a look at the clock every
	// minute.
	Now  func() time.Time
	Tick time.Duration
}

// App is the running application. It is safe for concurrent use.
type App struct {
	Options

	ctx    context.Context
	stop   context.CancelFunc
	lanes  *lanes
	ticker sync.WaitGroup

	rates     ratesState
	refreshes refreshState
	images    imageState
	plans     [2]planState // personal and company
	adding    keyedMutex
}

// New returns an App that is not doing anything yet.
func New(o Options) *App {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Tick <= 0 {
		o.Tick = time.Minute
	}
	if o.Location == nil {
		o.Location = time.UTC
	}
	ctx, stop := context.WithCancel(context.Background())
	a := &App{Options: o, ctx: ctx, stop: stop}
	a.lanes = newLanes(ctx, o.Log)
	return a
}

// now has the precision that the database keeps.
func (a *App) now() time.Time { return a.Now().UTC().Truncate(time.Millisecond) }

// Start registers the shops, resumes unfinished work and starts the daily refresh.
func (a *App) Start(ctx context.Context) error {
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		for _, c := range a.Internet.Shops.All() {
			if c.ID() == generic.ID {
				continue
			}
			if err := tx.NameShop(c.ID(), c.Name()); err != nil {
				return err
			}
		}
		return tx.DeleteUnusedImages()
	})
	if err != nil {
		return fmt.Errorf("prepare the database: %w", err)
	}
	if err := a.loadRates(ctx); err != nil {
		return err
	}
	if err := a.resumeSearches(ctx); err != nil {
		return err
	}
	if err := a.resumeRefresh(ctx); err != nil {
		return err
	}
	a.ticker.Go(a.clock)
	return nil
}

// Close stops all work and waits until it has stopped. What was not finished is
// picked up by the next Start.
func (a *App) Close() {
	a.stop()
	a.ticker.Wait()
	a.lanes.wait()
}

// lanes runs jobs in the background, one at a time per lane.
type lanes struct {
	ctx context.Context
	log *slog.Logger
	wg  sync.WaitGroup

	mu    sync.Mutex
	queue map[string]*lane // the lanes that are running
}

type lane struct{ urgent, normal []func(context.Context) }

func newLanes(ctx context.Context, log *slog.Logger) *lanes {
	return &lanes{ctx: ctx, log: log, queue: map[string]*lane{}}
}

// add puts a job last in a lane, or, if it is urgent, before those that are not. It
// returns false if the app is stopping; the job is then not run.
func (l *lanes) add(name string, urgent bool, job func(context.Context)) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ctx.Err() != nil {
		return false
	}
	ln, running := l.queue[name]
	if !running {
		ln = &lane{}
		l.queue[name] = ln
	}
	if urgent {
		ln.urgent = append(ln.urgent, job)
	} else {
		ln.normal = append(ln.normal, job)
	}
	if !running {
		l.wg.Go(func() { l.run(name) })
	}
	return true
}

func (l *lanes) run(name string) {
	for {
		job := l.next(name)
		if job == nil {
			return
		}
		l.do(name, job)
	}
}

func (l *lanes) next(name string) (job func(context.Context)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ln := l.queue[name]
	switch {
	case l.ctx.Err() != nil:
	case len(ln.urgent) > 0:
		job, ln.urgent = ln.urgent[0], ln.urgent[1:]
	case len(ln.normal) > 0:
		job, ln.normal = ln.normal[0], ln.normal[1:]
	}
	if job == nil {
		delete(l.queue, name)
	}
	return job
}

func (l *lanes) do(name string, job func(context.Context)) {
	defer func() {
		if r := recover(); r != nil {
			l.log.Error("background job crashed", "lane", name, "panic", fmt.Sprint(r))
		}
	}()
	job(l.ctx)
}

func (l *lanes) wait() {
	// After this no add can start a goroutine that Wait would miss.
	l.mu.Lock()
	l.mu.Unlock() //nolint:staticcheck // the lock is a barrier
	l.wg.Wait()
}

// keyedMutex is a lock per key.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyLock
}

type keyLock struct {
	mu    sync.Mutex
	users int
}

func (k *keyedMutex) lock(key string) (unlock func()) {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = map[string]*keyLock{}
	}
	l := k.locks[key]
	if l == nil {
		l = &keyLock{}
		k.locks[key] = l
	}
	l.users++
	k.mu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		k.mu.Lock()
		defer k.mu.Unlock()
		if l.users--; l.users == 0 {
			delete(k.locks, key)
		}
	}
}
