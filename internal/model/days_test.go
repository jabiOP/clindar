package model_test

import (
	"testing"
	"time"

	"github.com/jabiOP/clindar/internal/model"
)

func TestSortEventsAllDayFirstThenStartThenTitle(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	at := func(h int) time.Time { return time.Date(2026, 11, 14, h, 0, 0, 0, ny) }
	events := []model.Event{
		{Title: "B", Start: at(9), End: at(10)},
		{Title: "A", Start: at(9), End: at(10)},
		{Title: "early", Start: at(8), End: at(9)},
		{Title: "holiday", AllDay: true,
			Start: time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC),
			End:   time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)},
	}

	model.SortEvents(events, ny)

	var got []string
	for _, e := range events {
		got = append(got, e.Title)
	}
	want := []string{"holiday", "early", "A", "B"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestGroupByDayPutsMultiDayEventsOnEveryDay(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	from := time.Date(2026, 11, 14, 15, 30, 0, 0, ny) // mid-day: grouping starts at that day's midnight
	trip := model.Event{Title: "trip", AllDay: true,
		Start: time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)} // Sat+Sun
	lunch := model.Event{Title: "lunch",
		Start: time.Date(2026, 11, 15, 12, 0, 0, 0, ny),
		End:   time.Date(2026, 11, 15, 13, 0, 0, 0, ny)}

	days := model.GroupByDay([]model.Event{trip, lunch}, from, 3)

	if len(days) != 3 {
		t.Fatalf("len(days) = %d, want 3", len(days))
	}
	wantCounts := []int{1, 2, 0}
	for i, d := range days {
		if len(d.Events) != wantCounts[i] {
			t.Errorf("day %d (%s): %d events, want %d", i, d.Date.Format("Mon 02"), len(d.Events), wantCounts[i])
		}
	}
	if want := time.Date(2026, 11, 14, 0, 0, 0, 0, ny); !days[0].Date.Equal(want) {
		t.Errorf("days[0].Date = %v, want %v", days[0].Date, want)
	}
}

// Scripts read TSV/JSON in list order, so the order must be by day first:
// an all-day event on Nov 17 must not come before a timed event on Nov 16.
func TestSortEventsIsByDayFirst(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	events := []model.Event{
		{Title: "birthday", AllDay: true,
			Start: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC),
			End:   time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)},
		{Title: "meeting", Start: time.Date(2026, 11, 16, 10, 0, 0, 0, ny), End: time.Date(2026, 11, 16, 11, 0, 0, 0, ny)},
	}

	model.SortEvents(events, ny)

	if events[0].Title != "meeting" || events[1].Title != "birthday" {
		t.Errorf("order = %s, %s; want meeting (Nov 16) then birthday (Nov 17)", events[0].Title, events[1].Title)
	}
}

// In some countries the clock skips midnight when summer time starts: the day
// begins at 01:00, and must still be one day of the grid, with its events.
func TestDaysWithoutMidnight(t *testing.T) {
	for zone, day := range map[string]time.Time{ // the day it happens in 2026
		"America/Santiago": time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC),
		"Africa/Cairo":     time.Date(2026, 4, 24, 0, 0, 0, 0, time.UTC),
	} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		before := day.AddDate(0, 0, -1)
		events := []model.Event{
			{ID: "all-day", AllDay: true, Start: day, End: day.AddDate(0, 0, 1)},
			{ID: "next, early", Start: time.Date(2026, day.Month(), day.Day()+1, 0, 30, 0, 0, loc), End: time.Date(2026, day.Month(), day.Day()+1, 0, 45, 0, 0, loc)},
		}

		days := model.GroupByDay(events, time.Date(2026, before.Month(), before.Day(), 12, 0, 0, 0, loc), 4)

		for i, want := range []string{"", "all-day", "next, early", ""} {
			got := ""
			for _, e := range days[i].Events {
				got += e.ID
			}
			if days[i].Date.Day() != before.AddDate(0, 0, i).Day() || got != want {
				t.Errorf("%s day %d = %v %q, want %q", zone, i, days[i].Date, got, want)
			}
		}
		if h := days[2].Date.Hour(); h != 0 {
			t.Errorf("%s: the day after starts at %d:00", zone, h)
		}
	}
}
