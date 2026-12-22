package gcal_test

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/api/calendar/v3"

	"github.com/jabiOP/clindar/internal/gcal"
	"github.com/jabiOP/clindar/internal/model"
)

func TestFromAPITimedEvent(t *testing.T) {
	ev := &calendar.Event{
		Id: "e1", Status: "confirmed", Summary: "Standup", Etag: `"1"`,
		Start:     &calendar.EventDateTime{DateTime: "2026-11-16T09:00:00-05:00", TimeZone: "America/New_York"},
		End:       &calendar.EventDateTime{DateTime: "2026-11-16T09:15:00-05:00", TimeZone: "America/New_York"},
		Organizer: &calendar.EventOrganizer{Email: "boss@example.com"},
		Attendees: []*calendar.EventAttendee{{Email: "me@example.com", Self: true, ResponseStatus: "accepted"}},
	}

	got, err := gcal.FromAPI("acct", "cal", ev)

	if err != nil {
		t.Fatal(err)
	}
	want := model.Event{
		AccountID: "acct", CalendarID: "cal", ID: "e1", Status: "confirmed", Title: "Standup", ETag: `"1"`,
		Start:    time.Date(2026, 11, 16, 14, 0, 0, 0, time.UTC),
		End:      time.Date(2026, 11, 16, 14, 15, 0, 0, time.UTC),
		TimeZone: "America/New_York", Organizer: "boss@example.com",
		Attendees: []model.Attendee{{Email: "me@example.com", Self: true, Response: model.ResponseAccepted}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("mismatch (-want +got):\n%s", diff)
	}
}

func TestFromAPIAllDayAndCancelledInstance(t *testing.T) {
	allDay, err := gcal.FromAPI("a", "c", &calendar.Event{Id: "h", Summary: "Holiday",
		Start: &calendar.EventDateTime{Date: "2026-11-26"}, End: &calendar.EventDateTime{Date: "2026-11-27"}})
	if err != nil || !allDay.AllDay || !allDay.Start.Equal(time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)) ||
		allDay.Status != model.StatusConfirmed {
		t.Errorf("all-day = %+v, %v", allDay, err)
	}

	// Incremental sync sends deleted instances with almost no fields.
	gone, err := gcal.FromAPI("a", "c", &calendar.Event{Id: "s_20261116T140000Z", Status: "cancelled",
		RecurringEventId: "s", OriginalStartTime: &calendar.EventDateTime{DateTime: "2026-11-16T14:00:00Z"}})
	if err != nil || !gone.Cancelled() || gone.SeriesID != "s" || gone.OriginalStart.IsZero() {
		t.Errorf("cancelled instance = %+v, %v", gone, err)
	}
}

func TestToAPIForcesClearableFields(t *testing.T) {
	e := model.Event{ID: "e1", Title: "x", TimeZone: "America/New_York",
		Start: time.Date(2026, 11, 16, 14, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 16, 15, 0, 0, 0, time.UTC)}

	ev := gcal.ToAPI(e)
	body, err := ev.MarshalJSON()

	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"description":""`) {
		t.Errorf("empty description must be sent so it can be cleared; body = %s", body)
	}
	if !strings.Contains(string(body), `"attendees":[]`) {
		t.Errorf("no guests must be sent too, or the last one can't be removed; body = %s", body)
	}
	if ev.Start.TimeZone != "America/New_York" || ev.Start.DateTime != "2026-11-16T14:00:00Z" {
		t.Errorf("start = %+v", ev.Start)
	}
}

func TestAttendeesToAPISendsOnlyAttendees(t *testing.T) {
	e := model.Event{ID: "e1", Title: "Their meeting", Description: "agenda",
		Attendees: []model.Attendee{{Email: "me@example.com", Self: true, Response: model.ResponseAccepted}}}

	body, err := gcal.AttendeesToAPI(e).MarshalJSON()

	if err != nil {
		t.Fatal(err)
	}
	if want := `{"attendees":[{"email":"me@example.com","responseStatus":"accepted"}]}`; string(body) != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

func TestToAPIAllDayUsesDates(t *testing.T) {
	e := model.Event{ID: "e", Title: "x", AllDay: true,
		Start: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)}

	ev := gcal.ToAPI(e)

	if ev.Start.Date != "2026-11-26" || ev.End.Date != "2026-11-27" || ev.Start.DateTime != "" {
		t.Errorf("start=%+v end=%+v", ev.Start, ev.End)
	}
}

// PATCH merges nested objects: sending start {dateTime} onto a stored start
// {date} keeps the date, so the event stays all-day (and the other way round).
// Switching kinds therefore sends the other kind's fields as explicit nulls.
func TestToAPIClearsTheOtherKindOfStartAndEnd(t *testing.T) {
	timed := model.Event{ID: "e", Title: "x", TimeZone: "America/New_York",
		Start: time.Date(2026, 11, 16, 14, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 16, 15, 0, 0, 0, time.UTC)}
	allDay := model.Event{ID: "e", Title: "x", AllDay: true,
		Start: time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)}

	for _, tt := range []struct {
		name  string
		e     model.Event
		nulls []string
	}{
		{"timed clears date", timed, []string{`"date":null`}},
		{"all-day clears dateTime and timeZone", allDay, []string{`"dateTime":null`, `"timeZone":null`}},
	} {
		ev := gcal.ToAPI(tt.e)
		for _, part := range []struct {
			name string
			dt   *calendar.EventDateTime
		}{{"start", ev.Start}, {"end", ev.End}} {
			body, err := part.dt.MarshalJSON()
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tt.nulls {
				if !strings.Contains(string(body), want) {
					t.Errorf("%s: %s = %s, want it to contain %s", tt.name, part.name, body, want)
				}
			}
		}
	}
}

func TestEventColorRoundTrip(t *testing.T) {
	got, err := gcal.FromAPI("a", "c", &calendar.Event{Id: "e", ColorId: "11",
		Start: &calendar.EventDateTime{Date: "2026-11-26"}, End: &calendar.EventDateTime{Date: "2026-11-27"}})
	if err != nil || got.ColorID != "11" {
		t.Errorf("FromAPI ColorID = %q, %v", got.ColorID, err)
	}
	e := model.Event{ID: "e", Title: "x", AllDay: true,
		Start: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)}
	for colorID, want := range map[string]string{"11": `"colorId":"11"`, "": `"colorId":null`} {
		e.ColorID = colorID
		body, err := gcal.ToAPI(e).MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), want) {
			t.Errorf("ColorID %q: body = %s, want it to contain %s", colorID, body, want)
		}
	}
}

func TestMeetLinkIsRead(t *testing.T) {
	dates := func(ev *calendar.Event) *calendar.Event {
		ev.Start, ev.End = &calendar.EventDateTime{Date: "2026-11-26"}, &calendar.EventDateTime{Date: "2026-11-27"}
		return ev
	}
	hangout, _ := gcal.FromAPI("a", "c", dates(&calendar.Event{Id: "e", HangoutLink: "https://meet.google.com/abc-defg-hij"}))
	if hangout.MeetLink != "https://meet.google.com/abc-defg-hij" {
		t.Errorf("from hangoutLink: %q", hangout.MeetLink)
	}
	conf, _ := gcal.FromAPI("a", "c", dates(&calendar.Event{Id: "e", ConferenceData: &calendar.ConferenceData{
		EntryPoints: []*calendar.EntryPoint{
			{EntryPointType: "phone", Uri: "tel:+1-555-0100"},
			{EntryPointType: "video", Uri: "https://meet.google.com/xyz"},
		}}}))
	if conf.MeetLink != "https://meet.google.com/xyz" {
		t.Errorf("from conferenceData: %q, want the video entry point", conf.MeetLink)
	}
	body, err := gcal.ToAPI(conf).MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "conferenceData") || strings.Contains(string(body), "hangoutLink") {
		t.Errorf("patches must not send the meeting: %s", body)
	}
}
