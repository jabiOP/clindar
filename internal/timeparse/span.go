package timeparse

import (
	"fmt"
	"time"

	"github.com/jabiOP/clindar/internal/model"
)

// Span is an event's timing as typed by a user: the result of interpreting
// the --at/--end/--dur/--all-day flags (CLI) or the Start/End/Duration fields (TUI).
type Span struct {
	Start, End time.Time
	AllDay     bool
}

// ParseSpan interprets the timing inputs. --end is parsed relative to the
// start ("--at 'fri 14:00' --end 15:30" means Friday 15:30). For all-day
// events --end is the last day, inclusive.
func ParseSpan(now time.Time, at, end, dur string, allDayFlag bool) (Span, error) {
	return Parser{}.ParseSpan(now, at, end, dur, allDayFlag)
}

// ParseSpan is the package-level ParseSpan with this parser's date order.
func (p Parser) ParseSpan(now time.Time, at, end, dur string, allDayFlag bool) (Span, error) {
	if at == "" {
		return Span{}, fmt.Errorf("a start time is required")
	}
	if end != "" && dur != "" {
		return Span{}, fmt.Errorf("give an end or a duration, not both")
	}
	start, dateOnly, err := p.ParseTime(at, now)
	if err != nil {
		return Span{}, fmt.Errorf("start: %w", err)
	}
	t := Span{Start: start, AllDay: allDayFlag || dateOnly}
	if t.AllDay {
		t.Start = model.StartOfDay(start)
	}
	switch {
	case end != "":
		e, _, err := p.ParseTime(end, t.Start)
		if err != nil {
			return Span{}, fmt.Errorf("end: %w", err)
		}
		if t.AllDay {
			e = model.AddDays(e, 1) // inclusive last day → exclusive end
		}
		t.End = e
	case dur != "":
		d, err := ParseDuration(dur)
		if err != nil {
			return Span{}, fmt.Errorf("duration: %w", err)
		}
		if t.End, err = End(t.Start, d, t.AllDay); err != nil {
			return Span{}, fmt.Errorf("duration: %w", err)
		}
	case t.AllDay:
		t.End = model.AddDays(t.Start, 1)
	default:
		t.End = t.Start.Add(time.Hour)
	}
	if !t.End.After(t.Start) {
		return Span{}, fmt.Errorf("end must be after start")
	}
	return t, nil
}

// End is when an event of duration d ends. An all-day event's is counted in
// days, not hours: a day the clocks change on is 23 or 25 hours long.
func End(start time.Time, d time.Duration, allDay bool) (time.Time, error) {
	if !allDay {
		return start.Add(d), nil
	}
	if d%(24*time.Hour) != 0 {
		return time.Time{}, fmt.Errorf("an all-day event lasts whole days (e.g. 2d)")
	}
	return model.AddDays(start, int(d/(24*time.Hour))), nil
}
