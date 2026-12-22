package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/recur"
	"github.com/jabiOP/clindar/internal/store"
)

// Changes lists fields to modify; nil means "leave as is". Setting Start
// without End moves the event, keeping its duration.
type Changes struct {
	Title, Description, Location *string
	Start, End                   *time.Time
	AllDay                       *bool
	Invite                       *[]string // replaces the attendee list
	ColorID                      *string   // "" = back to the calendar's color
	LabelID                      *string   // a color label of the calendar; "" = none
	CalendarID                   *string   // name or ID: moves the event (an instance's whole series: scope all)

	zone string // the calendar's time zone, for an event that has none yet (set by Update)
}

func (c Changes) withoutTiming() Changes {
	c.Start, c.End, c.AllDay = nil, nil, nil
	return c
}

func (c Changes) apply(e *model.Event) error {
	if c.Title != nil {
		e.Title = strings.TrimSpace(*c.Title)
	}
	if c.Description != nil {
		e.Description = *c.Description
	}
	if c.Location != nil {
		e.Location = *c.Location
	}
	if c.ColorID != nil {
		e.ColorID = *c.ColorID
	}
	if c.LabelID != nil && *c.LabelID != e.LabelID {
		e.LabelID, e.LabelChanged = *c.LabelID, true
	}
	if c.Invite != nil {
		setInvites(e, *c.Invite)
	}
	duration := e.Duration()
	if c.AllDay != nil && *c.AllDay != e.AllDay {
		if c.Start == nil {
			return fmt.Errorf("%w: switching all-day on or off needs a new start time", ErrInvalidEvent)
		}
		e.AllDay = *c.AllDay
		duration = time.Hour
		if e.AllDay {
			duration = 24 * time.Hour
		}
	}
	if c.Start != nil {
		e.Start = *c.Start
		e.End = e.Start.Add(duration)
	}
	if c.End != nil {
		e.End = *c.End
	}
	if e.AllDay {
		e.Start, e.End, e.TimeZone = dateOnly(e.Start), dateOnly(e.End), ""
	} else if c.Start != nil {
		if e.TimeZone == "" { // it was all-day
			e.TimeZone = c.zone
		}
		e.TimeZone = zoneName(c.Start.Location(), e.TimeZone)
	}
	return validate(*e)
}

// Update changes an event. For instances of a series, scope is required.
func (s *Service) Update(ctx context.Context, id string, ch Changes, scope Scope) (model.Event, error) {
	e, err := s.Get(ctx, id)
	if err != nil {
		return model.Event{}, err
	}
	cal, err := s.writableCalendar(ctx, e.CalendarID)
	if err != nil {
		return model.Event{}, err
	}
	if ch.CalendarID != nil {
		to, err := s.writableCalendar(ctx, *ch.CalendarID)
		if err != nil {
			return model.Event{}, err
		}
		rest := ch
		rest.CalendarID = nil
		if to.ID != e.CalendarID {
			return s.move(ctx, e, to.ID, rest, scope)
		}
		ch = rest // already there: just the other changes
	}
	ch.zone = cal.TimeZone
	if e.IsMaster() { // a series addressed directly
		return s.updateAll(ctx, e, ch)
	}
	if !e.IsInstance() {
		if err := ch.apply(&e); err != nil {
			return model.Event{}, err
		}
		return e, s.store.InTx(ctx, func(tx *store.Store) error { return s.save(ctx, tx, e, store.OpPatch) })
	}
	switch scope {
	case ScopeThis:
		if err := ch.apply(&e); err != nil {
			return model.Event{}, err
		}
		return e, s.store.InTx(ctx, func(tx *store.Store) error { return s.save(ctx, tx, e, store.OpPatch) })
	case ScopeAll:
		return s.updateAll(ctx, e, ch)
	case ScopeFollowing:
		return s.updateFollowing(ctx, e, ch)
	default:
		return model.Event{}, ErrNeedScope
	}
}

// CanMove says whether e may move out of its calendar (from): you own it, the
// calendar is writable, and it's a one-off or a series (an instance moves its
// whole series). The destination must be writable too; Update checks that.
func CanMove(e model.Event, from model.Calendar) error {
	_, _, _, occurrence := model.ParseInstanceID(e.ID)
	switch {
	case !from.Writable():
		return fmt.Errorf("%s: %w", from.Name, ErrReadOnly)
	case e.IsInvitation():
		return ErrInvitation
	case occurrence && !e.IsInstance(): // an orphan occurrence, shown as a one-off
		return ErrMoveOccurrence
	}
	return nil
}

// move applies the other changes first (an op on the old calendar), then
// moves the event, or its whole series, in the same transaction.
func (s *Service) move(ctx context.Context, e model.Event, to string, rest Changes, scope Scope) (model.Event, error) {
	from, err := s.ResolveCalendar(ctx, e.CalendarID)
	if err != nil {
		return model.Event{}, err
	}
	if err := CanMove(e, from); err != nil {
		return model.Event{}, err
	}
	id := e.ID
	if e.IsInstance() {
		if scope != ScopeAll {
			return model.Event{}, ErrMoveOccurrence
		}
		id = e.SeriesID
	}
	var moved model.Event
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		in := *s
		in.store = tx
		if rest != (Changes{}) {
			if _, err := in.Update(ctx, Ref(e.CalendarID, e.ID), rest, scope); err != nil {
				return err
			}
		}
		cur, err := tx.GetEvent(ctx, s.account, e.CalendarID, id)
		if err != nil {
			return err
		}
		if err := tx.MoveSeries(ctx, s.account, e.CalendarID, to, id); err != nil {
			return err
		}
		moved = cur
		moved.CalendarID = to
		return tx.Enqueue(ctx, store.Op{AccountID: s.account, CalendarID: e.CalendarID, EventID: id,
			Kind: store.OpMove, Destination: to, Payload: moved, IfMatch: cur.ETag,
			SendUpdates: s.updatesFor(cur), CreatedAt: s.now()})
	})
	return moved, err
}

// updateAll applies ch to the series of inst (an occurrence, or the master).
// Time changes made relative to inst are applied to the master as a shift.
func (s *Service) updateAll(ctx context.Context, inst model.Event, ch Changes) (model.Event, error) {
	master := inst
	if inst.IsInstance() {
		var err error
		if master, err = s.store.GetEvent(ctx, s.account, inst.CalendarID, inst.SeriesID); err != nil {
			return model.Event{}, err
		}
	}
	moved := inst.Clone()
	if err := ch.apply(&moved); err != nil {
		return model.Event{}, err
	}
	if err := ch.withoutTiming().apply(&master); err != nil {
		return model.Event{}, err
	}
	if ch.Start != nil || ch.End != nil || ch.AllDay != nil { // else inst's own times (it may be an exception) don't matter
		var err error
		if master, err = recur.Shift(master, inst, moved); err != nil {
			return model.Event{}, err
		}
	}
	return master, s.store.InTx(ctx, func(tx *store.Store) error { return s.save(ctx, tx, master, store.OpPatch) })
}

// updateFollowing ends the series before inst and starts a new series at inst
// with ch applied (design §4).
func (s *Service) updateFollowing(ctx context.Context, inst model.Event, ch Changes) (model.Event, error) {
	master, err := s.store.GetEvent(ctx, s.account, inst.CalendarID, inst.SeriesID)
	if err != nil {
		return model.Event{}, err
	}
	before, after, err := recur.SplitAt(master, inst.OriginalStart)
	if errors.Is(err, recur.ErrSplitAtFirst) {
		return s.updateAll(ctx, inst, ch)
	}
	if err != nil {
		return model.Event{}, err
	}
	next := recur.Instance(master, inst.OriginalStart) // the original slot, not a moved exception
	moved := next.Clone()
	if err := ch.apply(&moved); err != nil {
		return model.Event{}, err
	}
	rest := next.Clone() // the occurrences from here on, as a series
	rest.Recurrence = after
	if rest, err = recur.Shift(rest, next, moved); err != nil {
		return model.Event{}, err
	}
	next, next.Recurrence = moved, rest.Recurrence
	next.ID, next.SeriesID, next.OriginalStart = model.NewEventID(), "", time.Time{}
	next.SplitFrom = master.ID
	master.Recurrence = before

	return next, s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.DeleteExceptionsFrom(ctx, s.account, master.CalendarID, master.ID, inst.OriginalStart); err != nil {
			return err
		}
		if err := s.save(ctx, tx, master, store.OpPatch); err != nil {
			return err
		}
		return s.save(ctx, tx, next, store.OpInsert)
	})
}
