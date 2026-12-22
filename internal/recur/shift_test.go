package recur_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/recur"
	"github.com/jabiOP/clindar/internal/testutil"
)

// Moving one occurrence with scope "all" moves the days the rule names, its
// end and its excluded dates along with the start.
func TestShift(t *testing.T) {
	ny := testutil.NY(t)
	at := func(month time.Month, day, hour int) time.Time { return time.Date(2026, month, day, hour, 0, 0, 0, ny) }
	timed := func(e *model.Event, start time.Time) {
		e.Start, e.End = start, start.Add(e.Duration())
	}
	tests := []struct {
		name       string
		start      time.Time // of the series
		slot       time.Time // the occurrence that is changed
		change     func(e *model.Event)
		recurrence []string
		wantStart  time.Time
		want       []string
	}{
		{"weekly, one day later", at(11, 2, 9), at(11, 16, 9), func(e *model.Event) { timed(e, at(11, 17, 9)) },
			[]string{"RRULE:FREQ=WEEKLY;BYDAY=MO"}, at(11, 3, 9), []string{"RRULE:FREQ=WEEKLY;BYDAY=TU"}},
		{"weekdays named, one day earlier", at(11, 2, 9), at(11, 16, 9), func(e *model.Event) { timed(e, at(11, 15, 9)) },
			[]string{"RRULE:FREQ=WEEKLY;BYDAY=MO,TH"}, at(11, 1, 9), []string{"RRULE:FREQ=WEEKLY;BYDAY=SU,WE"}},
		{"every other week, across the start of the week", at(11, 2, 9), at(11, 16, 9), func(e *model.Event) { timed(e, at(11, 14, 9)) },
			[]string{"RRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE"}, at(10, 31, 9), []string{"RRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=SA,MO;WKST=SA"}},
		{"another time only", at(11, 2, 9), at(11, 16, 9), func(e *model.Event) { timed(e, at(11, 16, 7)) },
			[]string{"RRULE:FREQ=WEEKLY;BYDAY=MO;UNTIL=20261123T135959Z", "EXDATE;TZID=America/New_York:20261109T090000"},
			at(11, 2, 7), []string{"RRULE:FREQ=WEEKLY;BYDAY=MO;UNTIL=20261123T045959Z", "EXDATE:20261109T120000Z"}},
		{"second Monday to second Tuesday", at(11, 9, 9), at(12, 14, 9), func(e *model.Event) { timed(e, at(12, 15, 9)) },
			nil, time.Time{}, nil}, // the second Tuesday in November is the 10th, in December the 8th: refused
		{"day of the month", at(11, 9, 9), at(12, 9, 9), func(e *model.Event) { timed(e, at(12, 11, 9)) },
			[]string{"RRULE:FREQ=MONTHLY;BYMONTHDAY=9"}, at(11, 11, 9), []string{"RRULE:FREQ=MONTHLY;BYMONTHDAY=11"}},
		{"across the change to winter time", at(10, 24, 9), at(10, 31, 9), func(e *model.Event) { timed(e, at(11, 1, 9)) },
			[]string{"RRULE:FREQ=WEEKLY;BYDAY=SA"}, at(10, 25, 9), []string{"RRULE:FREQ=WEEKLY;BYDAY=SU"}},
		{"made all-day", at(11, 2, 9), at(11, 16, 9), func(e *model.Event) {
			e.AllDay, e.TimeZone = true, ""
			e.Start, e.End = time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)
		},
			[]string{"RRULE:FREQ=WEEKLY;BYDAY=MO;UNTIL=20261201T045959Z"},
			time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), []string{"RRULE:FREQ=WEEKLY;BYDAY=MO;UNTIL=20261130"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := weeklyStandup(t, "")
			timed(&m, tt.start)
			m.Recurrence = tt.recurrence
			if tt.recurrence == nil {
				m.Recurrence = []string{"RRULE:FREQ=MONTHLY;BYDAY=2MO"}
			}
			from := recur.Instance(m, tt.slot)
			to := from.Clone()
			tt.change(&to)

			got, err := recur.Shift(m, from, to)

			if tt.want == nil {
				if !errors.Is(err, recur.ErrRuleFixedToDays) {
					t.Fatalf("Shift = %v, %v; want ErrRuleFixedToDays", got.Recurrence, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !got.Start.Equal(tt.wantStart) || !equal(got.Recurrence, tt.want) {
				t.Errorf("got  %v %v\nwant %v %v", got.Start, got.Recurrence, tt.wantStart, tt.want)
			}
		})
	}
}

// The length changes by as much as the occurrence's did: the occurrence may be
// an exception with a length of its own.
func TestShiftKeepsTheSeriesLength(t *testing.T) {
	m := weeklyStandup(t, "RRULE:FREQ=WEEKLY;BYDAY=MO")
	from := recur.Instance(m, m.Start)
	from.End = from.Start.Add(3 * time.Hour)
	to := from.Clone()
	to.Start, to.End = from.Start.Add(time.Hour), from.End.Add(time.Hour)

	got, err := recur.Shift(m, from, to)

	if err != nil || got.Duration() != m.Duration() {
		t.Errorf("length = %v, %v; want %v", got.Duration(), err, m.Duration())
	}
}
