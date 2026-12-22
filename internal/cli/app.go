// Package cli implements the clindar command line with cobra. Commands are thin:
// parse flags, call the service, print with the output package.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jabiOP/clindar/internal/auth"
	"github.com/jabiOP/clindar/internal/config"
	"github.com/jabiOP/clindar/internal/output"
	"github.com/jabiOP/clindar/internal/service"
	"github.com/jabiOP/clindar/internal/store"
	"github.com/jabiOP/clindar/internal/syncer"
	"github.com/jabiOP/clindar/internal/timeparse"
)

var ErrNotLoggedIn = errors.New("not logged in: run `clindar auth login` (first time? see `clindar auth setup --help`)")

// App holds everything commands need. Main builds the real one; tests build
// one with temp dirs, a fixed clock, buffers, and a fake Remote.
type App struct {
	Paths  config.Paths
	Config config.Config
	Now    func() time.Time
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	IsTTY  bool // stdout is a terminal
	// Remote builds the Google client for an account.
	Remote func(ctx context.Context, accountID string) (syncer.Remote, error)

	store *store.Store
}

// Store opens the database on first use.
func (a *App) Store() (*store.Store, error) {
	if a.store != nil {
		return a.store, nil
	}
	if err := a.Paths.EnsureDirs(); err != nil {
		return nil, err
	}
	st, err := store.Open(a.Paths.DBFile())
	if err != nil {
		return nil, err
	}
	a.store = st
	return st, nil
}

func (a *App) Close() error {
	if a.store == nil {
		return nil
	}
	return a.store.Close()
}

// Account returns the logged-in account (v1 supports exactly one).
func (a *App) Account(ctx context.Context) (string, error) {
	st, err := a.Store()
	if err != nil {
		return "", err
	}
	ids, err := st.Accounts(ctx)
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", ErrNotLoggedIn
	}
	return ids[0], nil
}

func (a *App) Service(ctx context.Context) (*service.Service, error) {
	account, err := a.Account(ctx)
	if err != nil {
		return nil, err
	}
	return service.New(a.store, account, a.Now, a.Config.SendUpdates), nil
}

func (a *App) Engine(ctx context.Context) (*syncer.Engine, error) {
	account, err := a.Account(ctx)
	if err != nil {
		return nil, err
	}
	remote, err := a.Remote(ctx, account)
	if err != nil {
		return nil, err
	}
	return &syncer.Engine{Store: a.store, Remote: remote, AccountID: account, Now: a.Now}, nil
}

// SyncNow runs one sync unless another process (the daemon) is already
// syncing, in which case ran is false and that's fine.
func (a *App) SyncNow(ctx context.Context) (ran bool, err error) {
	return a.sync(ctx, false)
}

func (a *App) sync(ctx context.Context, full bool) (ran bool, err error) {
	engine, err := a.Engine(ctx)
	if err != nil {
		return false, err
	}
	return syncer.WithLock(ctx, a.Paths.LockFile(), func(ctx context.Context) error {
		if full { // under the lock: a sync still running would store its tokens after this
			if err := a.store.ResetSyncTokens(ctx, engine.AccountID); err != nil {
				return err
			}
		}
		return engine.Sync(ctx)
	})
}

// syncWaiting is SyncNow, but waits for another process's sync to finish
// first, for as long as ctx allows. full downloads everything again.
func (a *App) syncWaiting(ctx context.Context, full bool) (ran bool, err error) {
	return waiting(ctx, func() (bool, error) { return a.sync(ctx, full) })
}

// waiting calls try until it has run, i.e. until it gets the sync lock.
func waiting(ctx context.Context, try func() (ran bool, err error)) (ran bool, err error) {
	for {
		if ran, err = try(); ran || err != nil {
			return ran, err
		}
		select {
		case <-ctx.Done():
			return false, nil
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// hintLogin says what to do about an expired login.
func (a *App) hintLogin(err error) {
	if auth.LoginExpired(err) {
		fmt.Fprintln(a.Stderr, "clindar:", auth.LoginExpiredHint)
	}
}

// syncQuietly syncs within the configured timeout, printing a warning
// instead of failing: reads and writes always work from the local store.
func (a *App) syncQuietly(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, a.Config.SyncTimeout.Duration)
	defer cancel()
	if _, err := a.SyncNow(ctx); err != nil {
		fmt.Fprintf(a.Stderr, "clindar: warning: sync failed, using local data: %v\n", err)
		a.hintLogin(err)
	}
}

// RefreshIfStale is called by read commands: sync first if the last sync is
// older than stale_after, unless --offline.
func (a *App) RefreshIfStale(ctx context.Context, offline bool) {
	if offline {
		return
	}
	account, err := a.Account(ctx)
	if err != nil {
		return // the command itself will report this
	}
	last, err := a.store.LastSync(ctx, account)
	if err == nil && a.Now().Sub(last) < a.Config.StaleAfter.Duration {
		return
	}
	a.syncQuietly(ctx)
}

// PushAfterWrite is called by write commands so edits reach Google promptly.
// If that fails, the warning says whether the change reached Google.
func (a *App) PushAfterWrite(ctx context.Context, offline bool) {
	if offline {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, a.Config.SyncTimeout.Duration)
	defer cancel()
	ran, err := a.syncWaiting(ctx, false)
	switch {
	case !ran && err == nil:
		fmt.Fprintln(a.Stderr, "clindar: warning: saved here; the daemon is busy syncing, so it goes with its next sync")
	case err == nil:
	case errors.Is(err, syncer.ErrPull) && errors.Is(err, context.DeadlineExceeded):
		fmt.Fprintln(a.Stderr, "clindar: warning: sent to Google; refreshing from Google timed out")
	case errors.Is(err, syncer.ErrPull):
		fmt.Fprintf(a.Stderr, "clindar: warning: sent to Google; refreshing from Google failed: %v\n", err)
	default:
		fmt.Fprintf(a.Stderr, "clindar: warning: saved here; not sent to Google yet (it goes with the next sync): %v\n", err)
	}
	a.hintLogin(err)
}

// Dates is the date parser the user configured.
func (a *App) Dates() timeparse.Parser {
	if a.Config.DateOrder == "mdy" {
		return timeparse.Parser{Order: timeparse.MDY}
	}
	return timeparse.Parser{}
}

// outputFlags are shared by every command that prints events.
type outputFlags struct {
	json, tsv bool
	format    string
}

func (a *App) Printer(ctx context.Context, svc *service.Service, f outputFlags) (*output.Printer, error) {
	mode, err := output.ChooseMode(f.json, f.tsv, f.format, a.IsTTY)
	if err != nil {
		return nil, usageError{err}
	}
	cals, err := svc.Calendars(ctx)
	if err != nil {
		return nil, err
	}
	p, err := output.NewPrinter(a.Stdout, mode, f.format, a.Now().Location(), cals)
	if err != nil {
		return nil, err
	}
	palette, err := svc.EventColors(ctx)
	if err != nil {
		return nil, err
	}
	p.SetPalette(palette)
	return p, nil
}
