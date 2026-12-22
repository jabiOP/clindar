package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/service"
	"github.com/jabiOP/clindar/internal/testutil"
)

// Tests for what happens when things go wrong or overlap: a save that fails,
// answers that come late, keys and clicks at an awkward moment.

func (f *fixture) at(day, hour int) time.Time {
	return time.Date(2026, 11, day, hour, 0, 0, 0, f.ny)
}

var (
	ctrlU = tea.KeyMsg{Type: tea.KeyCtrlU}
	enter = tea.KeyMsg{Type: tea.KeyEnter}
)

// readOnly takes away write access to the calendar, so that saving fails.
func (f *fixture) readOnly(on bool) {
	role := "owner"
	if on {
		role = "reader"
	}
	f.st.UpsertCalendar(context.Background(), model.Calendar{AccountID: testutil.Account, ID: testutil.Calendar, Name: "Me",
		Primary: true, Selected: true, AccessRole: role, TimeZone: "America/New_York"})
}

func TestFailedSaveKeepsWhatWasTyped(t *testing.T) {
	f := newFixture(t)
	f.keys("a", "Dentist 15:30")
	f.readOnly(true)
	f.keys("enter")
	if m := f.model(); m.mode != modeQuick || m.quick.Value() != "Dentist 15:30" || m.quickErr == "" || !strings.Contains(f.m.View(), m.quickErr[:12]) {
		t.Fatalf("quick add: mode %v, line %q, error %q", m.mode, m.quick.Value(), m.quickErr)
	}

	f.keys("tab", "enter")
	if m := f.model(); m.mode != modeForm || m.form.value(fTitle) != "Dentist" || m.form.err == "" {
		t.Fatalf("form: mode %v, title %q, error %q", m.mode, m.form.value(fTitle), m.form.err)
	}

	f.readOnly(false)
	f.keys("enter")
	if m := f.model(); m.mode != modeNormal || !slices.Contains(f.titlesOn(12), "Dentist") {
		t.Errorf("saving again: mode %v, Nov 12 = %v", m.mode, f.titlesOn(12))
	}
}

// A failed save after the scope question also comes back to the form.
func TestFailedSaveAfterTheScopeReturnsToTheForm(t *testing.T) {
	f := newFixture(t)
	f.keys("tab", "e")
	f.send(ctrlU)
	f.keys("Daily", "enter")
	f.readOnly(true)
	f.keys("a")
	if m := f.model(); m.mode != modeForm || m.form.value(fTitle) != "Daily" || m.form.err == "" {
		t.Errorf("mode %v, title %q, error %q", m.mode, m.form.value(fTitle), m.form.err)
	}
}

func TestDoubleEnterCreatesOneEvent(t *testing.T) {
	f := newFixture(t)
	f.keys("a", "Dentist")
	m, first := f.m.Update(enter)
	m, second := m.Update(enter) // before the first has saved
	f.m = f.drain(f.drain(m, first), second)

	if got := f.titlesOn(12); len(got) != 3 {
		t.Errorf("Nov 12 = %v, want Dentist once", got)
	}
}

// An action that ends after something else was opened leaves that alone.
func TestALateAnswerDoesNotCloseTheForm(t *testing.T) {
	f := newFixture(t)
	f.keys("tab", "j", "d")
	m, deleting := f.m.Update(runes("d"))
	log := m.(Model).showLog()
	f.m = m
	f.keys("a", "Dentist")

	f.m = f.drain(f.m, deleting)
	f.m = f.drain(f.m, log)

	if m := f.model(); m.mode != modeQuick || m.quick.Value() != "Dentist" {
		t.Errorf("mode %v, line %q; want quick add as it was", m.mode, m.quick.Value())
	}
}

// Loads can finish in any order: the newest one wins.
func TestAnOlderLoadIsIgnored(t *testing.T) {
	f := newFixture(t)
	old := f.model().load()() // read before the event below exists
	f.put(testutil.Timed("new", "New", f.at(12, 15), time.Hour))
	f.send(old)
	if i := slices.IndexFunc(f.model().events, func(e model.Event) bool { return e.ID == "new" }); i < 0 {
		t.Error("the late, older load replaced the newer one")
	}
}

// The view moved while a load ran: what it shows now must be loaded too.
func TestALoadForAnotherWindowLoadsAgain(t *testing.T) {
	f := newFixture(t)
	_, cmd := f.m.Update(loadedMsg{seq: f.model().loads.Add(1), from: f.at(1, 0), to: f.at(2, 0)})
	if cmd == nil {
		t.Error("nothing loads the days on screen")
	}
}

// A sync that brings in an earlier event must not move the cursor to another
// one: the next dd would delete the wrong event.
func TestTheCursorStaysOnItsEvent(t *testing.T) {
	f := newFixture(t)
	f.keys("enter", "j") // event mode, on Lunch
	early := testutil.Timed("early", "Early", f.at(12, 8), time.Hour)
	f.put(early)
	if m := f.model(); m.dayEvents()[m.dayCursor].ID != "lunch" {
		t.Errorf("event mode is on %q, want Lunch", m.dayEvents()[m.dayCursor].Title)
	}

	f.keys("esc", "tab", "j", "j")
	early.ID = "earlier"
	f.put(early)
	if m := f.model(); m.entries()[m.cursor].ID != "lunch" {
		t.Errorf("the list is on %q, want Lunch", m.entries()[m.cursor].Title)
	}
}

// Going back into weeks that are already loaded lands on the event before, and
// leaves nothing behind to move the cursor later.
func TestListScrollsBackIntoLoadedDays(t *testing.T) {
	f := newFixture(t)
	f.keys("j", "j", "tab", "k") // Thu 26: the grid has the two weeks before
	m := f.model()
	if got := m.entries()[m.cursor]; !got.Start.Equal(f.at(23, 9)) || m.listAnchor != nil {
		t.Errorf("cursor on %q at %v, anchor %v; want Mon 23's standup", got.Title, got.Start, m.listAnchor)
	}
}

// One sync at a time; a change made during one is sent right after it.
func TestSyncsDoNotOverlap(t *testing.T) {
	calls := 0
	f := newFixtureWith(t, Deps{Sync: func(context.Context) error { calls++; return nil }})
	calls = 0
	m, running := f.m.Update(runes("s"))
	m, _ = m.Update(tickMsg{})
	m, _ = m.Update(actionDoneMsg{info: "saved"})
	if m.(Model).syncCmd() == nil || calls != 0 || !m.(Model).syncAgain {
		t.Fatalf("calls = %d, syncAgain = %v", calls, m.(Model).syncAgain)
	}
	f.m = f.drain(m, running)
	if m := f.model(); calls != 2 || m.syncing || m.syncAgain {
		t.Errorf("%d syncs, syncing %v; want the running one and one after it", calls, m.syncing)
	}
}

func TestListRefusesWhatIsNotAllowed(t *testing.T) {
	f := newFixture(t)
	f.readOnly(true)
	f.send(f.model().load()())
	f.keys("tab", "j")
	for _, k := range [][]string{{"e"}, {"d", "d"}} {
		f.keys(k...)
		if m := f.model(); m.mode != modeNormal || !strings.Contains(m.message, "read-only") {
			t.Errorf("%v: mode %v, message %q", k, m.mode, m.message)
		}
	}
	if !slices.Contains(f.titlesOn(12), "Lunch with Sam") {
		t.Error("deleted from a read-only calendar")
	}
}

func TestEditingTheDateOfALongEventMovesItsEnd(t *testing.T) {
	f := newFixture(t)
	f.put(testutil.Timed("sail", "Sail", f.at(12, 7), 51*time.Hour)) // to Sat 14, 10:00
	f.keys("enter", "e")
	f.focus(fDate)
	f.send(ctrlU)
	f.keys("17/11/2026", "enter")

	e, err := f.svc.Get(context.Background(), "sail")
	if err != nil || !e.Start.Equal(f.at(17, 7)) || !e.End.Equal(f.at(19, 10)) {
		t.Errorf("%v → %v, %v; want Nov 17 07:00 → Nov 19 10:00 (mode %v)", e.Start, e.End, err, f.model().mode)
	}

	m := f.model()
	m.form, m.mode = editEventForm(e, f.ny, m.calList, m.deps.Dates), modeForm
	f.m = m
	f.focus(fEnd)
	f.send(ctrlU)
	f.keys("16/11/2026 10:00", "enter")
	if m := f.model(); m.mode != modeForm || m.form.errs[fEnd] == "" {
		t.Errorf("an end before the start: mode %v, errors %v", m.mode, m.form.errs)
	}
}

func TestQuickAddOfSeveralDaysOpensTheFormWithItsEnd(t *testing.T) {
	f := newFixture(t)
	f.keys("a", "Sail 9:00 3d", "tab", "enter")
	events, _ := f.svc.Agenda(context.Background(), f.at(12, 0), f.at(13, 0), service.Filter{})
	i := slices.IndexFunc(events, func(e model.Event) bool { return e.Title == "Sail" })
	if i < 0 || !events[i].End.Equal(f.at(15, 9)) {
		t.Errorf("events = %+v, want Sail until Nov 15 09:00", events)
	}
}

func TestPickerFilterTakesAnyText(t *testing.T) {
	p := picker{open: true, options: []option{{label: "Año nuevo"}, {label: "Work"}}}
	for _, k := range []tea.KeyMsg{runes("/"), runes("a"), runes("ñ"), runes("é"), {Type: tea.KeyBackspace}, runes("o"), {Type: tea.KeySpace, Runes: []rune(" ")}} {
		p, _, _ = p.Update(k)
	}
	if p.filter != "año " || len(p.visible()) != 1 {
		t.Errorf("filter = %q, %d options match", p.filter, len(p.visible()))
	}
}

func TestMouseAtAwkwardMoments(t *testing.T) {
	f := newMouseFixture(t)
	press := func(x, y int, a tea.MouseAction) tea.MouseMsg {
		return tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: a}
	}

	// A click between two d's: not a dd.
	f.keys("enter", "j", "d")
	f.click(f.eventAt("Lunch with Sam", 12, partBody))
	f.keys("d")
	if !slices.Contains(f.titlesOn(12), "Lunch with Sam") {
		t.Fatal("d, click, d deleted the event")
	}
	f.keys("x", "esc")

	// Quick add opened while dragging: letting go must not move the event.
	x, y := f.eventAt("Lunch with Sam", 12, partBody)
	f.send(press(x, y, tea.MouseActionPress))
	toX, toY := f.dayAt(17)
	f.send(press(toX, toY, tea.MouseActionMotion))
	f.keys("a", "Dentist")
	f.send(press(toX, toY, tea.MouseActionRelease))
	if m := f.model(); m.mode != modeQuick || m.drag.active || !slices.Contains(f.titlesOn(12), "Lunch with Sam") {
		t.Errorf("mode %v, drag %v, Nov 12 = %v", m.mode, m.drag.active, f.titlesOn(12))
	}

	// [Save] while "Discard changes?" is asked saves.
	f.keys("tab", "esc")
	if !f.model().form.confirmDiscard && f.model().mode == modeForm {
		f.focus(fWhere)
		f.keys("Main St", "esc")
	}
	f.click(f.button("ctrl+s"))
	if f.model().mode != modeNormal {
		t.Errorf("[Save] didn't save: mode %v", f.model().mode)
	}
}

// Invitations are written by others: nothing in them may control the terminal.
func TestNothingFromAnEventControlsTheTerminal(t *testing.T) {
	f := newFixture(t)
	f.put(testutil.Timed("inv", "Hi\x1b]52;c;ZXZpbA==\x07\nthere", f.at(12, 8), time.Hour))
	for _, keys := range [][]string{{"enter"}, {"enter"}, {"esc", "d", "x"}, {"tab"}} {
		f.keys(keys...)
		if out := f.m.View(); strings.ContainsAny(out, "\x1b\x07") || strings.Count(out, "\n") != 19 {
			t.Errorf("after %v (%d lines): %q", keys, strings.Count(out, "\n")+1, out)
		}
	}
}

func TestLongDetailsScroll(t *testing.T) {
	f := newMouseFixture(t)
	f.send(tea.WindowSizeMsg{Width: 100, Height: 16})
	var notes []string
	for i := range 40 {
		notes = append(notes, fmt.Sprintf("note %02d", i))
	}
	e := testutil.Timed("long", "Long", f.at(12, 8), time.Hour)
	e.Description = strings.Join(notes, "\n")
	f.put(e)
	f.keys("enter", "enter")
	if out := f.m.View(); !strings.Contains(out, "[Close]") || !strings.Contains(out, "↓ lines 1–") || strings.Contains(out, "note 39") {
		t.Fatalf("the buttons must stay in view, and say there is more:\n%s", out)
	}

	f.keys("J", "J", "J", "J", "J", "J", "J", "J", "J")
	if out := f.m.View(); f.model().mode != modeDetail || !strings.Contains(out, "note 39") {
		t.Fatalf("scrolled down (mode %v):\n%s", f.model().mode, out)
	}
	top := f.model().popTop
	f.keys("k")
	if got := f.model().popTop; got != top-1 {
		t.Errorf("k: top %d → %d", top, got)
	}
	f.keys("d", "j", "d")
	if f.model().mode != modeDetail || !slices.Contains(f.titlesOn(12), "Long") {
		t.Error("d j d deleted the event")
	}
	f.keys("x")
	f.click(f.button("esc")) // a button is still clicked where it's drawn
	if f.model().mode != modeNormal {
		t.Fatalf("[Close]: mode %v", f.model().mode)
	}
	f.keys("enter")
	if m := f.model(); m.mode != modeDetail || m.popTop != 0 {
		t.Errorf("opened again: mode %v, top %d; want the top", m.mode, m.popTop)
	}
}

func TestHelpScrollsOnAShortScreen(t *testing.T) {
	f := newFixture(t)
	f.keys("?", "J", "J", "J")
	if out := f.m.View(); f.model().mode != modeHelp || !strings.Contains(out, "quit") || !strings.Contains(out, "Press any key") {
		t.Errorf("mode %v:\n%s", f.model().mode, out)
	}
	f.keys("x")
	f.send(tea.WindowSizeMsg{Width: 100, Height: 50})
	f.keys("?", "j")
	if f.model().mode != modeNormal {
		t.Error("when all of it shows, any key closes it")
	}
}

// Every field, its list and the buttons can be reached on a small screen.
func TestFormFollowsItsFieldOnAShortScreen(t *testing.T) {
	f := newMouseFixture(t)
	f.send(tea.WindowSizeMsg{Width: 80, Height: 16})
	f.openFullForm()
	for i := range fieldCount {
		f.focus(i)
		out := f.m.View()
		if !strings.Contains(out, fieldLabels[i]) || !strings.Contains(out, "[Save]") || strings.Count(out, "\n") != 15 {
			t.Errorf("on %s:\n%s", fieldLabels[i], out)
		}
	}
	f.click(f.where(func(t target) bool { return t.kind == targetField && t.field == fWhere }))
	if got := f.model().form.focus; got != fWhere {
		t.Errorf("a click on Where went to %s", fieldLabels[got])
	}
}

func TestNotesKeepTheirLines(t *testing.T) {
	f := newFixture(t)
	e := testutil.Timed("n", "Notes", f.at(12, 8), time.Hour)
	e.Description = "one\r\ntwo"
	f.put(e)
	f.keys("enter", "e")
	f.focus(fNotes)
	f.keys("!")
	f.send(tea.KeyMsg{Type: tea.KeyCtrlO}, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("three\nfour"), Paste: true})
	f.keys("enter")

	got, err := f.svc.Get(context.Background(), "n")
	if want := "one\ntwo!\nthree\nfour"; err != nil || got.Description != want {
		t.Errorf("notes = %q, %v; want %q", got.Description, err, want)
	}
}

// A long text scrolls inside its field instead of pushing the box off screen.
func TestLongTextStaysInItsField(t *testing.T) {
	f := newFixture(t)
	fits := func(what, want string) {
		t.Helper()
		out := f.m.View()
		for _, l := range strings.Split(out, "\n") {
			if width(strings.TrimRight(l, " ")) > 84 {
				t.Fatalf("%s: a line is %d wide:\n%s", what, width(l), out)
			}
		}
		if !strings.Contains(out, want) || !strings.Contains(out, "╮") {
			t.Errorf("%s: no %q, or no corner:\n%s", what, want, out)
		}
	}
	long := "Start " + strings.Repeat("word ", 40) + "end"
	f.keys("a", long)
	fits("quick add", "end")
	f.keys("tab")
	fits("form, at the end", "end")
	f.send(tea.KeyMsg{Type: tea.KeyHome})
	fits("form, at the start", "Start")
}
