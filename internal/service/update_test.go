package service_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/service"
	"github.com/jabiOP/clindar/internal/store"
	"github.com/jabiOP/clindar/internal/testutil"
)

func TestUpdateOneOffMovesKeepingDuration(t *testing.T) {
	e := newEnv(t)
	ev := testutil.Timed("e1", "Dentist", e.at(16, 9, 0), 45*time.Minute)
	ev.ETag = `"v1"`
	e.put(ev)

	got, err := e.svc.Update(e.ctx, "e1", service.Changes{Start: ptr(e.at(17, 14, 0))}, service.ScopeNone)

	if err != nil {
		t.Fatal(err)
	}
	if !got.End.Equal(e.at(17, 14, 45)) {
		t.Errorf("End = %v, want 14:45 (duration kept)", got.End)
	}
	ops := e.ops()
	if len(ops) != 1 || ops[0].Kind != store.OpPatch || ops[0].IfMatch != `"v1"` {
		t.Errorf("ops = %+v, want one patch with If-Match \"v1\"", ops)
	}
}

func TestUpdateInstanceRequiresScope(t *testing.T) {
	e := newEnv(t)
	e.series()
	id := model.InstanceID("std", e.at(16, 9, 0), false)

	_, err := e.svc.Update(e.ctx, id, service.Changes{Title: ptr("x")}, service.ScopeNone)

	if !errors.Is(err, service.ErrNeedScope) {
		t.Errorf("err = %v, want ErrNeedScope", err)
	}
}

func TestUpdateThisInstanceOnly(t *testing.T) {
	e := newEnv(t)
	e.series()
	id := model.InstanceID("std", e.at(16, 9, 0), false)

	if _, err := e.svc.Update(e.ctx, id, service.Changes{Title: ptr("Retro")}, service.ScopeThis); err != nil {
		t.Fatal(err)
	}

	if got := e.titlesOn(16); !equalStrings(got, []string{"09:00 Retro"}) {
		t.Errorf("Nov 16 = %v", got)
	}
	if got := e.titlesOn(23); !equalStrings(got, []string{"09:00 Standup"}) {
		t.Errorf("Nov 23 = %v (other instances must be unchanged)", got)
	}
	if ops := e.ops(); len(ops) != 1 || ops[0].EventID != id || ops[0].IfMatch != "" {
		t.Errorf("ops = %+v, want one unconditional patch of the instance", ops)
	}
}

func TestUpdateAllShiftsSeries(t *testing.T) {
	e := newEnv(t)
	e.series()
	id := model.InstanceID("std", e.at(16, 9, 0), false)

	// Move this instance 09:00 → 10:30, applied to all: every instance shifts by 90m.
	if _, err := e.svc.Update(e.ctx, id, service.Changes{Start: ptr(e.at(16, 10, 30))}, service.ScopeAll); err != nil {
		t.Fatal(err)
	}

	if got := e.titlesOn(9); !equalStrings(got, []string{"10:30 Standup"}) {
		t.Errorf("Nov 9 = %v", got)
	}
	if ops := e.ops(); len(ops) != 1 || ops[0].EventID != "std" || ops[0].IfMatch != `"m1"` {
		t.Errorf("ops = %+v, want one patch of the master", ops)
	}
}

func TestUpdateFollowingSplitsSeries(t *testing.T) {
	e := newEnv(t)
	e.series()
	id := model.InstanceID("std", e.at(16, 9, 0), false)

	next, err := e.svc.Update(e.ctx, id, service.Changes{Title: ptr("Standup v2")}, service.ScopeFollowing)

	if err != nil {
		t.Fatal(err)
	}
	if got := e.titlesOn(9); !equalStrings(got, []string{"09:00 Standup"}) {
		t.Errorf("Nov 9 = %v", got)
	}
	for _, day := range []int{16, 23, 30} {
		if got := e.titlesOn(day); !equalStrings(got, []string{"09:00 Standup v2"}) {
			t.Errorf("Nov %d = %v", day, got)
		}
	}
	ops := e.ops()
	if len(ops) != 2 || ops[0].Kind != store.OpPatch || ops[0].EventID != "std" ||
		ops[1].Kind != store.OpInsert || ops[1].EventID != next.ID {
		t.Errorf("ops = %+v, want patch(master) then insert(new series)", ops)
	}
}

func TestUpdateFollowingAtFirstInstanceUpdatesAll(t *testing.T) {
	e := newEnv(t)
	e.series()
	first := model.InstanceID("std", e.at(2, 9, 0), false)

	if _, err := e.svc.Update(e.ctx, first, service.Changes{Title: ptr("New")}, service.ScopeFollowing); err != nil {
		t.Fatal(err)
	}

	if ops := e.ops(); len(ops) != 1 || ops[0].EventID != "std" {
		t.Errorf("ops = %+v, want a single patch of the master", ops)
	}
}

func TestUpdateColor(t *testing.T) {
	e := newEnv(t)
	e.put(testutil.Timed("e1", "Dinner", e.at(16, 19, 0), time.Hour))

	got, err := e.svc.Update(e.ctx, "e1", service.Changes{ColorID: ptr("4")}, service.ScopeNone)

	if err != nil || got.ColorID != "4" {
		t.Fatalf("Update = %+v, %v", got.ColorID, err)
	}
	if ops := e.ops(); len(ops) != 1 || ops[0].Kind != store.OpPatch || ops[0].Payload.ColorID != "4" {
		t.Errorf("ops = %+v, want one patch carrying ColorID 4", ops)
	}
}

// Dragging an occurrence to another day with scope "all" or "following" moves
// the weekday the rule names: before, the series stayed where it was.
func TestMoveSeriesToAnotherWeekday(t *testing.T) {
	for _, scope := range []service.Scope{service.ScopeAll, service.ScopeFollowing} {
		t.Run(string(scope), func(t *testing.T) {
			e := newEnv(t)
			e.series()
			id := model.InstanceID("std", e.at(16, 9, 0), false)

			if _, err := e.svc.Update(e.ctx, id, service.Changes{Start: ptr(e.at(18, 10, 0))}, scope); err != nil {
				t.Fatal(err)
			}

			before, moved := "09:00 Standup", "" // Mon 9, Wed 11
			if scope == service.ScopeAll {
				before, moved = moved, "10:00 Standup"
			}
			for day, want := range map[int]string{9: before, 11: moved, 16: "", 18: "10:00 Standup", 23: "", 25: "10:00 Standup"} {
				if got := strings.Join(e.titlesOn(day), ","); got != want {
					t.Errorf("Nov %d = %q, want %q", day, got, want)
				}
			}
		})
	}
}

// An occurrence with its own length must not give it to the whole series when
// something else is changed for all.
func TestUpdateAllFromAnExceptionKeepsTheSeriesTimes(t *testing.T) {
	e := newEnv(t)
	e.series()
	id := model.InstanceID("std", e.at(16, 9, 0), false)
	if _, err := e.svc.Update(e.ctx, id, service.Changes{Start: ptr(e.at(17, 14, 0)), End: ptr(e.at(17, 16, 0))}, service.ScopeThis); err != nil {
		t.Fatal(err)
	}

	got, err := e.svc.Update(e.ctx, id, service.Changes{Title: ptr("Daily")}, service.ScopeAll)

	if err != nil || got.Duration() != 15*time.Minute || !got.Start.Equal(e.at(2, 9, 0)) {
		t.Errorf("series = %v +%v, %v; want Nov 2 09:00 +15m", got.Start, got.Duration(), err)
	}
}

func TestSeriesMadeAllDayKeepsItsDays(t *testing.T) {
	e := newEnv(t)
	e.series()
	id := model.InstanceID("std", e.at(16, 9, 0), false)

	got, err := e.svc.Update(e.ctx, id, service.Changes{AllDay: ptr(true), Start: ptr(e.at(16, 0, 0))}, service.ScopeAll)

	if err != nil || got.Start.Format(time.DateOnly) != "2026-11-02" || got.Duration() != 24*time.Hour {
		t.Errorf("series = %v +%v, %v; want all-day on Nov 2", got.Start, got.Duration(), err)
	}
}

// Google needs a zone for a recurring event; an all-day one has none to keep.
func TestAllDayMadeTimedGetsTheCalendarsZone(t *testing.T) {
	e := newEnv(t)
	e.put(testutil.AllDay("a", "Trip", 2026, 11, 16, 1))
	start := time.Date(2026, 11, 16, 9, 0, 0, 0, time.Local) // as typed

	got, err := e.svc.Update(e.ctx, "a", service.Changes{AllDay: ptr(false), Start: &start}, service.ScopeNone)

	if err != nil || got.TimeZone != "America/New_York" {
		t.Errorf("TimeZone = %q, %v; want the calendar's", got.TimeZone, err)
	}
}

// Guests taken off the list hear about it, and a later edit doesn't undo that.
func TestRemovedGuestsAreTold(t *testing.T) {
	e := newEnv(t)
	ev := testutil.Timed("e1", "Lunch", e.at(16, 13, 0), time.Hour)
	ev.Attendees = []model.Attendee{{Email: "sam@example.com"}}
	e.put(ev)

	for _, ch := range []service.Changes{{Invite: &[]string{""}}, {Title: ptr("Lunch alone")}} {
		got, err := e.svc.Update(e.ctx, "e1", ch, service.ScopeNone)
		if err != nil || len(got.Attendees) != 0 {
			t.Fatalf("attendees = %v, %v", got.Attendees, err)
		}
		if ops := e.ops(); len(ops) != 1 || ops[0].SendUpdates != "all" {
			t.Errorf("ops = %+v, want one that tells the guests", ops)
		}
	}
}
