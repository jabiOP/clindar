package cli_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/zalando/go-keyring"

	"github.com/jabiOP/clindar/internal/cli"
	"github.com/jabiOP/clindar/internal/config"
	"github.com/jabiOP/clindar/internal/gcal/gcaltest"
	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/syncer"
	"github.com/jabiOP/clindar/internal/testutil"
)

// harness runs clindar commands in-process against temp dirs and a fake Google.
type harness struct {
	t      *testing.T
	app    *cli.App
	google *gcaltest.Fake
	now    time.Time
	stdin  string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ny := testutil.NY(t)
	h := &harness{t: t, now: time.Date(2026, 11, 12, 10, 30, 0, 0, ny)} // Thursday
	h.google = gcaltest.NewFake(model.Calendar{AccountID: testutil.Account, ID: testutil.Calendar,
		Name: "Me", Primary: true, Selected: true, AccessRole: "owner", TimeZone: "America/New_York"})
	dir := t.TempDir()
	h.app = &cli.App{
		Paths:  config.Paths{ConfigDir: dir + "/config", DataDir: dir + "/data"},
		Config: config.Default(),
		Now:    func() time.Time { return h.now },
		Remote: func(context.Context, string) (syncer.Remote, error) { return h.google, nil },
	}
	t.Cleanup(func() { h.app.Close() })
	st, err := h.app.Store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureAccount(context.Background(), testutil.Account); err != nil { // as `auth login` would
		t.Fatal(err)
	}
	h.mustRun("sync") // and so would its first sync
	return h
}

// run executes a command line and returns stdout, stderr, and the exit code.
func (h *harness) run(args ...string) (string, string, int) {
	h.t.Helper()
	var stdout, stderr bytes.Buffer
	h.app.Stdin, h.app.Stdout, h.app.Stderr = strings.NewReader(h.stdin), &stdout, &stderr
	code := cli.Run(context.Background(), h.app, args)
	return stdout.String(), stderr.String(), code
}

// mustRun fails the test unless the command exits 0.
func (h *harness) mustRun(args ...string) string {
	h.t.Helper()
	out, errOut, code := h.run(args...)
	if code != 0 {
		h.t.Fatalf("clindar %s: exit %d\nstderr: %s", strings.Join(args, " "), code, errOut)
	}
	return out
}

func TestNotLoggedIn(t *testing.T) {
	h := newHarness(t)
	st, _ := h.app.Store()
	st.DeleteAccount(context.Background(), testutil.Account)

	_, stderr, code := h.run("sync")

	if code != 1 || !strings.Contains(stderr, "clindar auth login") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

// A daemon started before login (or on the wrong folders) waits and says
// which folder it looked in, instead of exiting and being restarted at once.
func TestDaemonNotLoggedInWaits(t *testing.T) {
	h := newHarness(t)
	st, _ := h.app.Store()
	st.DeleteAccount(context.Background(), testutil.Account)
	var stderr bytes.Buffer
	h.app.Stderr = &stderr
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	code := cli.Run(ctx, h.app, []string{"daemon", "--interval", "10s"})

	if code != 0 || !strings.Contains(stderr.String(), "not logged in") || !strings.Contains(stderr.String(), h.app.Paths.DataDir) {
		t.Errorf("exit %d, stderr:\n%s", code, stderr.String())
	}
}

// Both must wait for a sync that is running: it would store its sync tokens,
// or its events, after them.
func TestSyncFullAndLogoutWaitForAnotherSync(t *testing.T) {
	keyring.MockInit()
	h := newHarness(t)
	for _, args := range [][]string{{"sync", "--full"}, {"auth", "logout"}} {
		unlock, ok, err := syncer.TryLock(h.app.Paths.LockFile())
		if err != nil || !ok {
			t.Fatalf("lock: %v %v", ok, err)
		}
		palette := h.google.ColorCalls
		const held = 300 * time.Millisecond
		start := time.Now()
		time.AfterFunc(held, unlock)

		h.mustRun(args...)

		if d := time.Since(start); d < held {
			t.Errorf("%v took %v: it didn't wait", args, d)
		}
		if args[0] == "sync" && h.google.ColorCalls == palette {
			t.Error("sync --full downloaded nothing again")
		}
	}
}

// After a logout the daemon must stop syncing that account: it kept its login
// in memory, and filled the emptied cache again.
func TestDaemonForgetsALoggedOutAccount(t *testing.T) {
	h := newHarness(t)
	st, _ := h.app.Store()
	st.DeleteAccount(context.Background(), testutil.Account)
	built := 0
	remote := h.app.Remote
	h.app.Remote = func(ctx context.Context, account string) (syncer.Remote, error) {
		built++
		return remote(ctx, account)
	}
	ctx := context.Background()
	sync := cli.DaemonSync(h.app)
	step := func() error { return sync(ctx) }

	st.EnsureAccount(ctx, testutil.Account)
	if err := step(); err != nil {
		t.Fatal(err)
	}
	st.DeleteAccount(ctx, testutil.Account)
	if err := step(); !errors.Is(err, cli.ErrNotLoggedIn) {
		t.Errorf("after a logout: %v, want ErrNotLoggedIn", err)
	}
	if cals, _ := st.Calendars(ctx, testutil.Account); len(cals) != 0 {
		t.Errorf("the logged-out account's calendars are back: %v", cals)
	}
	st.EnsureAccount(ctx, "other@example.com")
	if err := step(); err != nil || built != 2 {
		t.Errorf("after a new login: %v, %d clients built, want 2", err, built)
	}
}
