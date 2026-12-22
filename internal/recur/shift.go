package recur

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jabiOP/clindar/internal/model"
)

// ErrRuleFixedToDays means a series can't follow a move to another day: its
// rule names several days in a way that has no obvious shift.
var ErrRuleFixedToDays = errors.New("this series repeats on days that can't be shifted: move only this occurrence, or edit the rule in Google Calendar")

// Shift applies to a whole series the time change made to one of its
// occurrences (from → to): the start moves by as many days and as much clock
// time (so changes to summer time in between don't matter), and the length
// changes by as much. The rule moves with it: a weekly series on Mondays
// dragged one day later repeats on Tuesdays.
func Shift(master, from, to model.Event) (model.Event, error) {
	oldLoc := location(master)
	out := master.Clone()
	out.AllDay, out.TimeZone = to.AllDay, to.TimeZone
	newLoc := location(out)
	if !out.AllDay && out.TimeZone == "" {
		newLoc = to.Start.Location()
	}
	delta := wall(to.Start, newLoc).Sub(wall(from.Start, oldLoc))
	move := func(t time.Time) time.Time { return fromWall(wall(t, oldLoc).Add(delta), newLoc) }

	length := master.Duration() + to.Duration() - from.Duration()
	if master.AllDay != out.AllDay || length <= 0 {
		length = to.Duration()
	}
	out.Start = move(master.Start)
	out.End = out.Start.Add(length)
	if delta == 0 && master.AllDay == out.AllDay {
		return out, nil // the rule's dates stay true
	}

	set, err := ruleSet(master)
	if err != nil {
		return out, err
	}
	days := int(day(wall(out.Start, newLoc)).Sub(day(wall(master.Start, oldLoc))) / (24 * time.Hour))
	out.Recurrence = nil
	for _, line := range master.Recurrence {
		body, isRule := strings.CutPrefix(line, "RRULE:")
		switch {
		case strings.HasPrefix(line, "EXDATE"), strings.HasPrefix(line, "RDATE"):
			continue // below
		case !isRule:
			out.Recurrence = append(out.Recurrence, line)
			continue
		}
		parts := ruleParts(body)
		if days != 0 {
			if parts, err = shiftDays(parts, days, wall(master.Start, oldLoc), wall(out.Start, newLoc)); err != nil {
				return out, err
			}
		}
		if _, ok := partValue(parts, "UNTIL"); ok {
			until := set.GetRRule().GetUntil()
			parts = withPart(parts, "UNTIL", shiftUntil(until, parts, master, out, oldLoc, newLoc, days, move))
		}
		out.Recurrence = append(out.Recurrence, "RRULE:"+strings.Join(parts, ";"))
	}
	shifted := func(dates []time.Time) []time.Time {
		var moved []time.Time
		for _, t := range dates {
			moved = append(moved, move(t))
		}
		return moved
	}
	if set.GetRRule() != nil || len(set.GetRDate()) > 1 { // without a rule, ruleSet adds the start itself
		out.Recurrence = append(out.Recurrence, dateLines("RDATE", shifted(set.GetRDate()), out.AllDay)...)
	}
	out.Recurrence = append(out.Recurrence, dateLines("EXDATE", shifted(set.GetExDate()), out.AllDay)...)
	if days != 0 && from.IsInstance() { // the occurrence must land where it was dropped (not so for the 30th → the 1st)
		moved, err := ruleSet(out)
		if err != nil {
			return out, err
		}
		if !isSlot(moved, move(from.OriginalStart)) {
			return out, ErrRuleFixedToDays
		}
	}
	return out, nil
}

// shiftUntil moves a series' end with it. It becomes the end of the last day
// that could have an occurrence, so the same number of them fit whatever the
// new time of day; a rule that repeats within a day moves to the second.
func shiftUntil(until time.Time, parts []string, old, now model.Event, oldLoc, newLoc *time.Location, days int, move func(time.Time) time.Time) string {
	switch freq, _ := partValue(parts, "FREQ"); strings.ToUpper(freq) {
	case "HOURLY", "MINUTELY", "SECONDLY":
		return untilValue(move(until), now.AllDay)
	}
	last := wall(until, oldLoc)
	start := wall(old.Start, oldLoc)
	if last.Sub(day(last)) < start.Sub(day(start)) { // it ends before that day's occurrence
		last = last.AddDate(0, 0, -1)
	}
	last = day(last).AddDate(0, 0, days)
	if now.AllDay {
		return untilValue(last, true)
	}
	return untilValue(fromWall(last.Add(24*time.Hour-time.Second), newLoc), false)
}

// shiftDays moves the days a rule names. from and to are the series' old and
// new start (as wall times).
func shiftDays(parts []string, days int, from, to time.Time) ([]string, error) {
	byDay, hasDay := partValue(parts, "BYDAY")
	freq, _ := partValue(parts, "FREQ")
	freq = strings.ToUpper(freq)
	out := slices.Clone(parts)
	for _, key := range []string{"BYSETPOS", "BYYEARDAY", "BYWEEKNO", "BYEASTER"} {
		if _, ok := partValue(parts, key); ok {
			return nil, ErrRuleFixedToDays
		}
	}
	if hasDay {
		var names []string
		for _, d := range strings.Split(strings.ToUpper(byDay), ",") {
			if len(d) < 2 {
				return nil, fmt.Errorf("bad BYDAY %q", byDay)
			}
			nth, code := d[:len(d)-2], d[len(d)-2:]
			i := slices.Index(weekdayCodes[:], code)
			if i < 0 {
				return nil, fmt.Errorf("bad BYDAY %q", byDay)
			}
			if nth != "" || freq == "MONTHLY" || freq == "YEARLY" { // "the second Tuesday": only if it's the one
				if nth == "" || strings.Contains(byDay, ",") || code != weekdayCodes[from.Weekday()] {
					return nil, ErrRuleFixedToDays
				}
				names = append(names, nthWeekday(nth, to))
				continue
			}
			names = append(names, weekdayCodes[((i+days)%7+7)%7])
		}
		out = replacePart(out, "BYDAY", strings.Join(names, ","))
		if n, ok := partValue(parts, "INTERVAL"); ok && n != "1" && freq == "WEEKLY" && len(names) > 1 {
			// "Every second week, Mon and Wed" moved to Sat and Mon: the week those
			// days share must move too, or they'd fall in alternating weeks.
			first, ok := partValue(parts, "WKST")
			if !ok {
				first = "MO" // the default
			}
			if i := slices.Index(weekdayCodes[:], strings.ToUpper(first)); i >= 0 {
				out = withPart(out, "WKST", weekdayCodes[((i+days)%7+7)%7])
			}
		}
	}
	if v, ok := partValue(parts, "BYMONTHDAY"); ok {
		switch {
		case hasDay: // e.g. Friday the 13th
			return nil, ErrRuleFixedToDays
		case v == strconv.Itoa(from.Day()):
			out = replacePart(out, "BYMONTHDAY", strconv.Itoa(to.Day()))
		case v == "-1" && to.AddDate(0, 0, 1).Day() == 1: // still the last day of a month
		default:
			return nil, ErrRuleFixedToDays
		}
	}
	if v, ok := partValue(parts, "BYMONTH"); ok && from.Month() != to.Month() {
		if v != strconv.Itoa(int(from.Month())) {
			return nil, ErrRuleFixedToDays
		}
		out = replacePart(out, "BYMONTH", strconv.Itoa(int(to.Month())))
	}
	return out, nil
}

// nthWeekday names t's weekday in its month as nth ("2", or "-1" for the last)
// did the old one: "2TU", or "-1TU" while t is still the last.
func nthWeekday(nth string, t time.Time) string {
	last := t.AddDate(0, 0, 7).Month() != t.Month()
	n := strconv.Itoa((t.Day()-1)/7 + 1)
	if last && (strings.HasPrefix(nth, "-") || n == "5") {
		n = "-1"
	}
	return n + weekdayCodes[t.Weekday()]
}

func replacePart(parts []string, key, value string) []string {
	out := slices.Clone(parts)
	for i, p := range out {
		if k, _, _ := strings.Cut(p, "="); strings.EqualFold(k, key) {
			out[i] = key + "=" + value
		}
	}
	return out
}

// wall is what a clock and calendar in loc show at t, as a UTC time: wall
// times subtract without the hours that changes to summer time add.
func wall(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

func fromWall(w time.Time, loc *time.Location) time.Time {
	return time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, loc)
}

func day(t time.Time) time.Time { return t.Truncate(24 * time.Hour) }
