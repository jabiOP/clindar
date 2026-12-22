package tui

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/service"
)

var (
	errNoChange = errors.New("dropped where it already is")
	errInverted = errors.New("it would end before it starts")
)

// dragChanges turns a drop into an edit (design: mouse §2). from is the day the
// event was grabbed on, to the day it was dropped on. Clock times are kept;
// only days change.
//
//	body: move the whole event by (to - from) days
//	end:  the last day becomes to (not before the first day)
//	start: the first day becomes to (not after the last day)
func dragChanges(e model.Event, p part, from, to time.Time, loc *time.Location) (service.Changes, error) {
	oldStart, oldEnd := e.Span(loc)
	start, end := oldStart, oldEnd
	first, last := eventDays(e, loc)
	plus := func(t time.Time, n int) time.Time { // keeps the clock time
		if e.AllDay {
			return model.AddDays(t, n)
		}
		return t.AddDate(0, 0, n)
	}
	switch p {
	case partBody:
		n := daysBetween(from, to)
		start, end = plus(start, n), plus(end, n)
	case partEnd:
		newLast := to
		if newLast.Before(first) {
			newLast = first // clamp: a one-day event, never flipped around
		}
		end = plus(end, daysBetween(last, newLast))
	case partStart:
		newFirst := to
		if newFirst.After(last) {
			newFirst = last
		}
		start = plus(start, daysBetween(first, newFirst))
	}
	switch {
	case start.Equal(oldStart) && end.Equal(oldEnd):
		return service.Changes{}, errNoChange
	case !end.After(start): // e.g. Fri 20:00–Sun 10:00 with its start dragged to Sun
		return service.Changes{}, errInverted
	}
	return service.Changes{Start: &start, End: &end}, nil
}

// daysBetween counts calendar days from a to b (both local midnights).
// Rounding absorbs the 23- and 25-hour days around DST changes.
func daysBetween(a, b time.Time) int {
	return int(math.Round(b.Sub(a).Hours() / 24))
}

// canDrag says whether the user may move this event, and if not, why.
// Guests can't change an event's time; only its organizer can.
func canDrag(e model.Event, cal model.Calendar) (bool, string) {
	if !cal.Writable() {
		return false, cal.Name + " is read-only"
	}
	if e.IsInvitation() {
		return false, "you're a guest: only the organizer can change it"
	}
	return true, ""
}

// allowed says which detail actions can succeed for e, and why editing can't.
type allowed struct {
	edit, delete, rsvp   bool
	whyNoEdit, whyNoRSVP string
}

func permissions(e model.Event, cal model.Calendar) allowed {
	edit, why := canDrag(e, cal)
	a := allowed{edit: edit, delete: cal.Writable(), whyNoEdit: why}
	switch {
	case e.SelfAttendee() == nil:
		a.whyNoRSVP = "you are not invited to this event"
	case !cal.Writable():
		// Someone else's calendar showing your invitation: Google rejects replies there.
		a.whyNoRSVP = "can't reply here: " + cal.Name + " is read-only (answer from your own calendar)"
	default:
		a.rsvp = true
	}
	return a
}

// dragPreview is the status-bar text while dragging, e.g. `Move "Trip" → Sat 21–Sun 22`.
func dragPreview(e model.Event, p part, ch service.Changes, loc *time.Location) string {
	verb := "Resize"
	if p == partBody {
		verb = "Move"
	}
	moved := e.Clone()
	moved.Start, moved.End = *ch.Start, *ch.End
	first, last := eventDays(moved, loc)
	days := first.Format("Mon 02")
	if !last.Equal(first) {
		days += "–" + last.Format("Mon 02")
	}
	return fmt.Sprintf("%s %q → %s", verb, e.Title, days)
}
