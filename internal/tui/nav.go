package tui

import (
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/quickadd"
	"github.com/jabiOP/clindar/internal/service"
)

func (m Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	// dd deletes, as in vim: the first d only waits for the second.
	onEvent := m.mode == modeDetail || (m.mode == modeNormal && (m.view == viewList || m.dayMode))
	if key.Matches(k, keys.Delete) && onEvent && !m.pendingD {
		m.pendingD, m.message = true, "d… (d again deletes)"
		return m, nil
	}
	if m.pendingD {
		m.pendingD, m.message = false, ""
		if !key.Matches(k, keys.Delete) {
			return m, nil // like vim: d followed by another key does nothing
		}
	}
	switch m.mode {
	case modeForm:
		return m.formKey(k)
	case modeGoto:
		return m.gotoKey(k)
	case modeScope:
		return m.scopeKey(k)
	case modeConfirm:
		m.mode = modeNormal
		if k.String() == "y" {
			return m, m.afterScope(service.ScopeNone)
		}
		m.message = "not deleted" // any other key cancels: say so
		return m, nil
	case modeRSVP:
		return m.rsvpKey(k)
	case modeDetail:
		return m.detailKey(k)
	case modeLog:
		m.mode = modeNormal
		return m, nil
	case modeHelp:
		m.mode = m.helpFrom // back where help was opened (the details box, or normal)
		return m, nil
	case modeCalendars:
		return m.calMenuKey(k)
	case modeColor:
		np, ev, _ := m.colorPick.Update(k)
		m.colorPick = np
		return m.colorEvent(ev)
	case modeQuick:
		return m.quickKey(k)
	}
	if (m.drag.active || m.span.active) && key.Matches(k, keys.Back) {
		m.drag, m.span, m.message = dragState{}, spanDrag{}, "drag cancelled"
		return m, nil
	}
	if m.view == viewGrid && m.dayMode {
		return m.dayKey(k)
	}
	m.message = ""
	switch {
	case key.Matches(k, keys.Quit):
		return m, tea.Quit
	case key.Matches(k, keys.Help):
		m.mode, m.helpFrom = modeHelp, modeNormal
	case key.Matches(k, keys.Log):
		return m, m.showLog()
	case key.Matches(k, keys.Calendars):
		m.calMenu = picker{title: "Calendars", checklist: true, open: true}
		for _, c := range m.calList {
			m.calMenu.options = append(m.calMenu.options, option{label: c.Name, value: c.ID, swatch: c.Color, checked: c.Visible})
		}
		m.mode = modeCalendars
	case key.Matches(k, keys.Toggle):
		if m.view == viewGrid {
			m = m.openList(m.selected)
		} else {
			m.view, m.cursor = viewGrid, 0
		}
	case key.Matches(k, keys.Today):
		m.selected, m.gridStart, m.cursor = m.today, weekStart(m.today, m.deps.WeekStart), 0
		if m.view == viewList {
			m = m.openList(m.selected)
		}
	case key.Matches(k, keys.Goto):
		m.mode = modeGoto
		m.gotoInput.SetValue("")
		return m, m.gotoInput.Focus()
	case key.Matches(k, keys.Sync):
		cmd := m.startSync()
		return m, cmd
	case key.Matches(k, keys.Add):
		return m.openQuick(quickadd.Defaults{From: m.selected, To: m.selected})
	case key.Matches(k, keys.ScrollDown, keys.ScrollUp) && m.view == viewList:
		dir := 1
		if key.Matches(k, keys.ScrollUp) {
			dir = -1
		}
		page := max(1, m.height-3)
		m.cursor = min(max(m.cursor+dir*page, 0), max(len(m.entries())-1, 0))
		return m.extendListIfNeeded()
	case key.Matches(k, keys.ScrollDown):
		m = m.moveDays(gridDays, true) // a whole screen, like Google's 4-week view
	case key.Matches(k, keys.ScrollUp):
		m = m.moveDays(-gridDays, true)
	default:
		if m.view == viewGrid {
			return m.gridKey(k)
		}
		return m.listKey(k)
	}
	return m, m.reloadIfNeeded()
}

// topIfOpened shows a pop-up that just opened from its top.
func (m Model) topIfOpened(before mode) Model {
	if m.mode != before {
		m.popTop = 0
	}
	return m
}

// scrollPopup is where a movement key scrolls the open details, help or log
// to, when they don't fit the screen; when they do, those keys close them.
func (m Model) scrollPopup(k tea.KeyMsg) (top int, ok bool) {
	if m.pendingD || (m.mode != modeDetail && m.mode != modeHelp && m.mode != modeLog) { // d, j, d is no dd
		return 0, false
	}
	by := 0
	switch page := max(m.height/2, 1); {
	case key.Matches(k, keys.Down):
		by = 1
	case key.Matches(k, keys.Up):
		by = -1
	case key.Matches(k, keys.ScrollDown):
		by = page
	case key.Matches(k, keys.ScrollUp):
		by = -page
	default:
		return 0, false
	}
	md, _ := m.popup()
	_, top, last := md.scrolled(m.height-1, m.popTop)
	return min(max(top+by, 0), last), last > 0
}

func (m Model) gridKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(k, keys.Left):
		m = m.moveDays(-1, false)
	case key.Matches(k, keys.Right):
		m = m.moveDays(1, false)
	case key.Matches(k, keys.Up):
		m = m.moveDays(-7, false)
	case key.Matches(k, keys.Down):
		m = m.moveDays(7, false)
	case key.Matches(k, keys.Open):
		return m.startDayMode(), nil
	case key.Matches(k, keys.Edit, keys.Delete, keys.RSVP):
		m.message = "press enter to pick an event"
	}
	return m, m.reloadIfNeeded()
}

func (m Model) listKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	entries := m.entries()
	var current *model.Event
	if m.cursor < len(entries) {
		current = &entries[m.cursor]
	}
	switch {
	case key.Matches(k, keys.Down):
		m.cursor = min(m.cursor+1, max(len(entries)-1, 0))
		return m.extendListIfNeeded()
	case key.Matches(k, keys.Up) && m.cursor == 0:
		return m.prependList()
	case key.Matches(k, keys.Up):
		m.cursor--
	case key.Matches(k, keys.Left):
		m = m.moveDays(-1, false)
		m = m.openList(m.selected)
	case key.Matches(k, keys.Right):
		m = m.moveDays(1, false)
		m = m.openList(m.selected)
	case key.Matches(k, keys.Back):
		m.view = viewGrid
	case current == nil:
		return m, nil
	case key.Matches(k, keys.Open):
		m.detail, m.mode = *current, modeDetail
	case key.Matches(k, keys.Edit, keys.Delete, keys.RSVP):
		return m.eventAction(k, *current)
	case key.Matches(k, keys.Color):
		return m.startColor(*current), nil
	}
	return m, m.reloadIfNeeded()
}

// moveDays moves the selection; scroll also moves the grid window.
func (m Model) moveDays(n int, scroll bool) Model {
	m.selected = model.AddDays(m.selected, n)
	if scroll {
		m.gridStart = model.AddDays(m.gridStart, n)
	}
	switch end := model.AddDays(m.gridStart, gridDays); {
	case m.selected.Before(m.gridStart):
		m.gridStart = weekStart(m.selected, m.deps.WeekStart)
	case !m.selected.Before(end):
		m.gridStart = model.AddDays(weekStart(m.selected, m.deps.WeekStart), -21)
	}
	return m
}

func (m Model) reloadIfNeeded() tea.Cmd {
	from, to := m.window()
	if from.Before(m.loadedFrom) || to.After(m.loadedTo) || m.loadedFrom.IsZero() {
		return m.load()
	}
	return nil
}

func (m Model) gotoKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		return m, nil
	case tea.KeyEnter:
		m.mode = modeNormal
		t, err := m.deps.Dates.ParseDay(m.gotoInput.Value(), m.deps.Now())
		if err != nil {
			m.message = err.Error()
			return m, nil
		}
		m = m.moveDays(int(model.StartOfDay(t).Sub(m.selected).Round(24*time.Hour)/(24*time.Hour)), false)
		m.cursor = 0 // like h/l/t: a new day starts at its first event
		if m.view == viewList {
			m = m.openList(m.selected) // the list follows the new day
		}
		return m, m.reloadIfNeeded()
	}
	var cmd tea.Cmd
	m.gotoInput, cmd = m.gotoInput.Update(k)
	return m, cmd
}

// extendListIfNeeded loads 2 more weeks when the cursor is near the end.
func (m Model) extendListIfNeeded() (tea.Model, tea.Cmd) {
	if m.cursor >= len(m.entries())-3 && m.listSpan < listMax {
		m.listSpan += listStep
		return m, m.reloadIfNeeded()
	}
	return m, nil
}

// prependList loads the 2 weeks before the list; after the load, the cursor
// lands on the entry just before the current first one.
func (m Model) prependList() (tea.Model, tea.Cmd) {
	if refs := m.entryRefs(); len(refs) > 0 {
		m.listAnchor = &refs[0]
	}
	m.listFrom, m.listSpan = model.AddDays(m.listFrom, -listStep), m.listSpan+listStep
	cmd := m.reloadIfNeeded()
	if cmd == nil { // those weeks are loaded already
		m = m.landOnAnchor()
	}
	return m, cmd
}

// startDayMode enters event mode on the selected day: its events become
// selectable in the grid. A day with no events says so instead.
func (m Model) startDayMode() Model {
	if len(m.dayEvents()) == 0 {
		m.message = "no events on this day · a to add"
		return m
	}
	m.dayMode, m.dayCursor = true, 0
	m.message = "j/k pick · enter open · e edit · dd delete · r RSVP · esc back"
	return m
}

// dayKey handles keys in event mode.
func (m Model) dayKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	events := m.dayEvents()
	if len(events) == 0 {
		m.dayMode = false
		return m.handleKey(k)
	}
	m.dayCursor = min(m.dayCursor, len(events)-1)
	switch {
	case key.Matches(k, keys.Back):
		m.dayMode, m.message = false, ""
	case key.Matches(k, keys.Down):
		m.dayCursor = min(m.dayCursor+1, len(events)-1)
	case key.Matches(k, keys.Up):
		m.dayCursor = max(m.dayCursor-1, 0)
	case key.Matches(k, keys.Open):
		m.detail, m.mode = events[m.dayCursor], modeDetail
	case key.Matches(k, keys.Help): // help, then back to event mode
		m.mode, m.helpFrom = modeHelp, modeNormal
	case key.Matches(k, keys.Edit, keys.Delete, keys.RSVP):
		return m.eventAction(k, events[m.dayCursor])
	case key.Matches(k, keys.Color):
		return m.startColor(events[m.dayCursor]), nil
	default: // any other key leaves event mode and does its usual job
		m.dayMode = false
		return m.handleKey(k)
	}
	return m, nil
}

func (m Model) calMenuKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	var ev pickEvent
	var i int
	m.calMenu, ev, i = m.calMenu.Update(k)
	return m.calMenuEvent(ev, i)
}

// calMenuEvent saves a toggle at once, or closes the menu.
func (m Model) calMenuEvent(ev pickEvent, i int) (tea.Model, tea.Cmd) {
	switch ev {
	case pickClosed:
		m.mode = modeNormal
	case pickToggled:
		o := m.calMenu.options[i]
		svc, ctx := m.deps.Service, m.ctx
		return m, func() tea.Msg { return calShownMsg{svc.SetCalendarShown(ctx, o.value, o.checked)} }
	}
	return m, nil
}
