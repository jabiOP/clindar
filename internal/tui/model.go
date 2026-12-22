// Package tui is the Bubble Tea interface: a 4-week grid and an agenda list.
// Update never blocks: anything touching the service runs in a tea.Cmd and
// reports back with a message.
package tui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jabiOP/clindar/internal/auth"
	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/output"
	"github.com/jabiOP/clindar/internal/quickadd"
	"github.com/jabiOP/clindar/internal/service"
	"github.com/jabiOP/clindar/internal/store"
	"github.com/jabiOP/clindar/internal/timeparse"
)

// Deps are the TUI's connections to the rest of the app.
type Deps struct {
	Service         *service.Service
	Sync            func(context.Context) error // nil disables syncing (tests)
	Now             func() time.Time
	WeekStart       time.Weekday
	DefaultCalendar string                       // config default_calendar: pre-fills the add form
	Dates           timeparse.Parser             // config date_order: how typed dates are read
	OpenURL         func(string) error           // opens a link in the browser (Task 14.21); nil in most tests
	Copy            func(string) (string, error) // copies text; or returns the OSC 52 sequence to send instead; nil in most tests
	Mouse           bool                         // config mouse: clicks, drag-and-drop, hover (Phase 12; the wheel is off)
	SyncInterval    time.Duration                // 0 disables periodic sync (tests)
}

type view int

const (
	viewGrid view = iota
	viewList
)

type mode int

const (
	modeNormal mode = iota
	modeDetail
	modeForm
	modeConfirm // y/n delete of a one-off event
	modeScope   // this/following/all for a recurring event
	modeRSVP    // y/n/m
	modeGoto
	modeHelp
	modeCalendars // the calendar menu (Task 14.13)
	modeQuick     // quick add: one line with a live preview (Task 14.16)
	modeColor     // the quick color palette for one event (right-click, or C)
	modeLog       // recent discarded edits and sync errors (L)
)

type Model struct {
	deps          Deps
	ctx           context.Context
	width, height int
	view          view
	mode          mode

	today, selected, gridStart time.Time // local midnights
	cursor                     int       // list view: index into listEntries

	loads                *atomic.Int64 // numbers the loads as they start
	lastLoad             int64         // the number of the one shown
	loadedFrom, loadedTo time.Time
	events               []model.Event
	calendars            map[string]model.Calendar
	status               service.Status
	started              time.Time
	syncing              bool
	syncAgain            bool   // something changed while a sync ran: run another after it
	checkPending         bool   // after a sync: retry soon if changes are still pending
	retrying             bool   // a pushRetryMsg is on its way
	message              string // last error or info, shown in the status bar

	saving    bool // a form or quick add is being saved: it stays open until that worked
	form      form
	gotoInput textinput.Model
	detail    model.Event // the event shown in modeDetail
	target    model.Event // the event an RSVP (modeRSVP) applies to
	drag      dragState   // mouse drag in the grid (Phase 12)
	span      spanDrag    // mouse drag across empty days (Task 14.18)
	hover     edgeRef     // the handle under the pointer (Phase 12.7)
	popTop    int         // the first line shown of a pop-up too tall for the screen
	copySeq   string      // an OSC 52 sequence sent with the next frames (Task 15.8)

	dayMode   bool // event mode: j/k pick an event on the selected grid day (Task 14.8)
	dayCursor int  // event mode: index into dayEvents()

	quick    textinput.Model   // quick add's line (Task 14.16)
	quickErr string            // why saving the line failed
	quickDef quickadd.Defaults // quick add: the day(s) used when the line names none
	calMenu  picker            // the calendar menu (Task 14.13)
	calList  []model.Calendar  // calendars in the store's order (primary first)
	palette  map[string]string // Google's event colors (Task 14.20)

	listFrom   time.Time // first day of the list
	listSpan   int       // days loaded in the list
	listAnchor *entryRef // after prepending: the entry the cursor must land just before
	// afterScope runs the pending action once the user picks a scope.
	afterScope    func(service.Scope) tea.Cmd
	allowedScopes string           // e.g. "tfa" or "ta"
	scopeNote     string           // why the scope choices are limited, if they are
	scopeFromForm bool             // the scope picker came from the form: cancelling returns to it
	colorPick     picker           // the quick color palette (modeColor)
	logEntries    []store.LogEntry // shown in modeLog
	syncError     string           // the status-bar message of the last failed sync; cleared when one succeeds
	colorTarget   model.Event      // the event it colors
	pendingD      bool             // the first d of dd
	helpFrom      mode             // where closing help returns to
	lastClick     clickRef         // the last click on a day (double click adds)
}

// --- messages ---

type loadedMsg struct {
	seq       int64 // loads can finish out of order: an older one must not replace a newer one
	from, to  time.Time
	events    []model.Event
	calendars []model.Calendar
	palette   map[string]string // event colorId → "#rrggbb"
	status    service.Status
	err       error
}
type syncDoneMsg struct{ err error }
type tickMsg struct{}

// logMsg carries the log entries L shows.
type logMsg struct {
	entries []store.LogEntry
	err     error
}

// showLog loads the recent log entries for the L pop-up.
func (m Model) showLog() tea.Cmd {
	svc, ctx := m.deps.Service, m.ctx
	return func() tea.Msg {
		entries, err := svc.Logs(ctx, 10)
		return logMsg{entries, err}
	}
}

// syncErrorText says why a sync failed, briefly: an expired login says to log
// in again, a network failure is just "offline" (the changes wait), anything
// else is shown as it is. The login check comes first because the HTTP client
// wraps a refused refresh token in a *url.Error too.
func syncErrorText(err error) string {
	if auth.LoginExpired(err) {
		return "login expired: run `clindar auth login`; changes wait and sync after"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) || errors.Is(err, context.DeadlineExceeded) {
		return "offline: can't reach Google; changes wait and sync later"
	}
	return "sync failed: " + err.Error()
}

// pushRetryMsg retries a sync while local changes are still pending.
type pushRetryMsg struct{}

// pushRetry is how soon a sync is retried when it ran (or was skipped because
// the daemon was syncing) and changes are still pending. Tests lower it.
var pushRetry = 3 * time.Second

type calShownMsg struct{ err error }
type infoMsg struct{ text string } // a one-off result shown in the status bar

// copyMsg is the result of a copy: done, or a sequence to draw with the frame.
type copyMsg struct {
	sequence string
	err      error
}

// copiedMsg ends a copy: by then the frame carrying the sequence has been drawn.
type copiedMsg struct{}

// copyFrameTime keeps the copy sequence in the frame long enough for the
// renderer (60 fps) to write it once.
const copyFrameTime = 150 * time.Millisecond

type actionDoneMsg struct {
	info   string
	err    error
	saving bool // it saves the open form or quick add line
}

// save runs an action that saves the open form or quick add line, which stays
// open, ignoring keys, until the action worked.
func (m *Model) save(action tea.Cmd) tea.Cmd {
	m.saving = true
	return func() tea.Msg {
		msg := action().(actionDoneMsg)
		msg.saving = true
		return msg
	}
}

func New(ctx context.Context, d Deps) Model {
	now := d.Now()
	today := model.StartOfDay(now)
	gi := textinput.New()
	gi.Placeholder = "fri, +2w, 20/12, dec, 15"
	gi.Cursor.SetMode(cursor.CursorStatic)
	return Model{
		deps: d, ctx: ctx, width: 80, height: 24,
		today: today, selected: today, gridStart: weekStart(today, d.WeekStart),
		started: now, calendars: map[string]model.Calendar{}, gotoInput: gi,
		loads: new(atomic.Int64), syncing: d.Sync != nil, // Init syncs
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.load(), m.syncCmd(), m.tick())
}

// --- commands (run off the UI goroutine) ---

// window is the range the views need: the grid plus the list's two weeks.
func (m Model) window() (time.Time, time.Time) {
	from := m.gridStart
	if m.selected.Before(from) {
		from = m.selected
	}
	to := model.AddDays(m.gridStart, gridDays)
	if m.view == viewList { // only while it shows: the list may span up to 2 years
		if m.listFrom.Before(from) {
			from = m.listFrom
		}
		if end := model.AddDays(m.listFrom, m.listSpan); end.After(to) {
			to = end
		}
	}
	return from, to
}

func (m Model) load() tea.Cmd {
	from, to := m.window()
	svc, ctx, started := m.deps.Service, m.ctx, m.started
	seq := m.loads.Add(1)
	return func() tea.Msg {
		msg := loadedMsg{seq: seq, from: from, to: to}
		if msg.events, msg.err = svc.Agenda(ctx, from, to, service.Filter{}); msg.err != nil {
			return msg
		}
		if msg.calendars, msg.err = svc.Calendars(ctx); msg.err != nil {
			return msg
		}
		if msg.palette, msg.err = svc.EventColors(ctx); msg.err != nil {
			return msg
		}
		// Other people write these: nothing in them may control the terminal.
		for i, e := range msg.events {
			msg.events[i] = output.CleanEvent(e)
		}
		for i := range msg.calendars {
			msg.calendars[i].Name = output.OneLine(msg.calendars[i].Name)
		}
		msg.status, msg.err = svc.Status(ctx, started)
		return msg
	}
}

// startSync starts a sync, or, if one is running, has another follow it.
func (m *Model) startSync() tea.Cmd {
	if m.syncing {
		m.syncAgain = true
		return nil
	}
	m.syncing = m.deps.Sync != nil
	return m.syncCmd()
}

func (m Model) syncCmd() tea.Cmd {
	if m.deps.Sync == nil {
		return nil
	}
	sync, ctx := m.deps.Sync, m.ctx
	return func() tea.Msg { return syncDoneMsg{err: sync(ctx)} }
}

func (m Model) tick() tea.Cmd {
	if m.deps.SyncInterval <= 0 {
		return nil
	}
	return tea.Tick(m.deps.SyncInterval, func(time.Time) tea.Msg { return tickMsg{} })
}

// act runs a service call, then reloads and pushes.
func (m Model) act(info string, fn func(context.Context, *service.Service) error) tea.Cmd {
	svc, ctx := m.deps.Service, m.ctx
	return func() tea.Msg { return actionDoneMsg{info: info, err: fn(ctx, svc)} }
}

// --- update ---

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case loadedMsg:
		if msg.err != nil {
			m.message = "load failed: " + msg.err.Error()
			return m, nil
		}
		if msg.seq < m.lastLoad {
			return m, nil
		}
		m.lastLoad = msg.seq
		entry, picked := m.cursorRefs()
		m.loadedFrom, m.loadedTo, m.events, m.status = msg.from, msg.to, msg.events, msg.status
		var retry tea.Cmd
		if m.checkPending && m.status.Pending > 0 && !m.retrying { // e.g. the daemon held the sync lock
			m.retrying = true
			retry = tea.Tick(pushRetry, func(time.Time) tea.Msg { return pushRetryMsg{} })
		}
		m.checkPending = false
		m.palette = msg.palette
		m.calendars, m.calList = map[string]model.Calendar{}, msg.calendars
		for _, c := range msg.calendars {
			m.calendars[c.ID] = c
		}
		if m.view == viewList {
			if i := slices.Index(m.entryRefs(), entry); i >= 0 && m.listAnchor == nil {
				m.cursor = i
			}
			m = m.landOnAnchor()
			if m.listRows() < 2*(m.height-1) && m.listSpan < listMax { // a screenful, plus one ahead for J
				m.listSpan += listStep
				return m, tea.Batch(m.load(), retry)
			}
		}
		m.cursor = min(m.cursor, max(len(m.entries())-1, 0))
		if i := slices.IndexFunc(m.dayEvents(), func(e model.Event) bool { return refOf(e, m.selected) == picked }); i >= 0 {
			m.dayCursor = i
		}
		return m, tea.Batch(retry, m.reloadIfNeeded()) // the view may have moved on while this loaded
	case syncDoneMsg:
		m.syncing = false
		switch {
		case msg.err != nil:
			m.syncError = syncErrorText(msg.err)
			m.message = m.syncError
		case m.message == m.syncError: // synced again: the old failure no longer applies
			m.message, m.syncError = "", ""
		}
		m.checkPending = msg.err == nil // offline: wait for the next tick instead
		if m.syncAgain {
			m.syncAgain = false
			again := m.startSync()
			return m, tea.Batch(m.load(), again)
		}
		return m, m.load()
	case pushRetryMsg:
		m.retrying = false
		cmd := m.startSync()
		return m, cmd
	case tickMsg:
		m.today = model.StartOfDay(m.deps.Now()) // the TUI may stay open past midnight
		if m.syncing {                           // a long one: no need for another after it
			return m, m.tick()
		}
		cmd := m.startSync()
		return m, tea.Batch(cmd, m.tick())
	case logMsg:
		if msg.err != nil {
			m.message = msg.err.Error()
			return m, nil
		}
		if m.mode != modeNormal { // something else was opened meanwhile
			return m, nil
		}
		m.logEntries, m.mode, m.popTop = msg.entries, modeLog, 0
		m.started = m.deps.Now() // seen: the status bar stops counting them
		return m, m.load()
	case copyMsg:
		switch {
		case msg.err != nil:
			m.message = "couldn't copy: " + msg.err.Error()
		case msg.sequence == "":
			m.message = "Meet link copied"
		default: // through the terminal: drawn with the frame, not written beside it (they'd interleave)
			m.copySeq = msg.sequence
			return m, tea.Tick(copyFrameTime, func(time.Time) tea.Msg { return copiedMsg{} })
		}
		return m, nil
	case copiedMsg:
		m.copySeq, m.message = "", "Meet link copied"
		return m, nil
	case infoMsg:
		m.message = msg.text
		return m, nil
	case calShownMsg: // a calendar menu toggle was saved; the menu stays open
		if msg.err != nil {
			m.message = msg.err.Error()
		}
		return m, m.load()
	case actionDoneMsg:
		if msg.saving {
			m.saving = false
		}
		switch {
		case msg.err != nil && msg.saving && m.mode == modeQuick:
			m.quickErr = msg.err.Error()
			return m, m.load()
		case msg.err != nil && msg.saving: // what was typed isn't lost
			m.form = m.form.showError(msg.err)
			return m, m.load()
		case msg.err != nil:
			m.message = msg.err.Error()
			return m, m.load()
		case msg.saving:
			m.mode = modeNormal
		}
		m.message = msg.info
		cmd := m.startSync()
		return m, tea.Batch(m.load(), cmd)
	case tea.KeyMsg:
		if top, ok := m.scrollPopup(msg); ok {
			m.popTop = top
			return m, nil
		}
		before := m.mode
		next, cmd := m.handleKey(msg)
		return next.(Model).topIfOpened(before), cmd
	case tea.MouseMsg:
		before := m.mode
		next, cmd := m.handleMouse(msg)
		return next.(Model).topIfOpened(before), cmd
	}
	return m, nil
}

func (m Model) loc() *time.Location { return m.deps.Now().Location() }

// entries is the list view's selectable events.
func (m Model) entries() []model.Event { return listEntries(m.listDays()) }

// dayEvents are the selected day's events, in display order.
func (m Model) dayEvents() []model.Event { return model.GroupByDay(m.events, m.selected, 1)[0].Events }

const (
	listInitial = 28      // days the list starts with
	listStep    = 14      // days added when scrolling past either end
	listMax     = 2 * 366 // never load more than this
)

// entryRef identifies a list entry across reloads (multi-day events appear once per day).
type entryRef struct {
	calendarID, eventID string
	day                 time.Time
}

func (m Model) listDays() []model.Day { return model.GroupByDay(m.events, m.listFrom, m.listSpan) }

func refOf(e model.Event, day time.Time) entryRef { return entryRef{e.CalendarID, e.ID, day} }

// cursorRefs are the entries under the list's cursor and event mode's, so a
// reload that adds or removes others leaves them where they are. The list's is
// empty while its first days aren't loaded: what the cursor is on isn't known.
func (m Model) cursorRefs() (list, day entryRef) {
	if m.view == viewList && !m.listFrom.Before(m.loadedFrom) {
		if refs := m.entryRefs(); m.cursor < len(refs) {
			list = refs[m.cursor]
		}
	}
	if events := m.dayEvents(); m.dayMode && m.dayCursor < len(events) {
		day = refOf(events[m.dayCursor], m.selected)
	}
	return list, day
}

// landOnAnchor puts the cursor just before the entry that was first when the
// list was prepended to.
func (m Model) landOnAnchor() Model {
	if m.listAnchor != nil {
		if i := slices.Index(m.entryRefs(), *m.listAnchor); i > 0 {
			m.cursor = i - 1
		}
		m.listAnchor = nil
	}
	return m
}

func (m Model) entryRefs() []entryRef {
	var out []entryRef
	for _, d := range m.listDays() {
		for _, e := range d.Events {
			out = append(out, refOf(e, d.Date))
		}
	}
	return out
}

// listRows is how many lines the list draws (day headers + entries).
func (m Model) listRows() int {
	rows := 0
	for _, d := range m.listDays() {
		if len(d.Events) > 0 {
			rows += 1 + len(d.Events)
		}
	}
	return rows
}

// openList shows the list starting at day.
func (m Model) openList(day time.Time) Model {
	m.view, m.listFrom, m.listSpan, m.cursor = viewList, day, listInitial, 0
	m.listAnchor = nil
	return m
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
}

// Run starts the TUI full-screen and blocks until the user quits.
func Run(ctx context.Context, d Deps) error {
	opts := []tea.ProgramOption{tea.WithAltScreen(), tea.WithContext(ctx)}
	if d.Mouse {
		// All motion: clicks, dragging, and hover (reveals resize handles).
		opts = append(opts, tea.WithMouseAllMotion())
	}
	_, err := tea.NewProgram(New(ctx, d), opts...).Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil // Ctrl-C via the context
	}
	return err
}
