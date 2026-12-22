package tui

import (
	"context"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/service"
)

// startDelete deletes e: at once for a one-off (dd), or after "Delete this
// event? (y/n)" when confirm is set (the mouse's [Delete]). A recurring
// instance asks for a scope either way.
func (m Model) startDelete(e model.Event, confirm bool) (Model, tea.Cmd) {
	id, title := service.Ref(e.CalendarID, e.ID), e.Title
	m.afterScope = func(sc service.Scope) tea.Cmd {
		return m.act("deleted "+title, func(ctx context.Context, s *service.Service) error {
			return s.Delete(ctx, id, sc)
		})
	}
	switch {
	case e.IsInstance():
		m.mode, m.allowedScopes, m.scopeNote, m.scopeFromForm = modeScope, "tfa", "", false
	case confirm:
		m.mode = modeConfirm
	default:
		m.mode = modeNormal
		return m, m.afterScope(service.ScopeNone)
	}
	return m, nil
}

func (m Model) rsvpKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	answers := map[string]model.ResponseStatus{"y": model.ResponseAccepted, "n": model.ResponseDeclined, "m": model.ResponseTentative}
	resp, ok := answers[k.String()]
	if !ok {
		m.mode = modeNormal
		return m, nil
	}
	e := m.target
	id := service.Ref(e.CalendarID, e.ID)
	m.afterScope = func(sc service.Scope) tea.Cmd {
		return m.act("replied "+string(resp), func(ctx context.Context, s *service.Service) error {
			return s.RSVP(ctx, id, resp, sc)
		})
	}
	if e.IsInstance() {
		m.mode, m.allowedScopes, m.scopeNote, m.scopeFromForm = modeScope, "ta", "", false
		return m, nil
	}
	m.mode = modeNormal
	return m, m.afterScope(service.ScopeNone)
}

func (m Model) scopeKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	scopes := map[string]service.Scope{"t": service.ScopeThis, "f": service.ScopeFollowing, "a": service.ScopeAll}
	sc, ok := scopes[k.String()]
	m.mode = modeNormal
	if !ok || !strings.Contains(m.allowedScopes, k.String()) {
		if m.scopeFromForm { // cancelling the scope goes back to the form, not past it
			m.mode = modeForm
		}
		return m, nil
	}
	if m.scopeFromForm { // back to the form until it's saved
		m.mode = modeForm
		cmd := m.save(m.afterScope(sc))
		return m, cmd
	}
	return m, m.afterScope(sc)
}

func (m Model) formKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.saving {
		return m, nil
	}
	if m.form.confirmDiscard { // Esc asked: Enter discards; anything else keeps editing
		m.form.confirmDiscard = false
		if k.Type == tea.KeyEnter {
			m.mode = modeNormal
		}
		return m, nil
	}
	switch {
	case k.Type == tea.KeyEsc && !m.form.pickerOpen(): // an open list closes first
		if m.form.dirty() {
			m.form.confirmDiscard = true
			return m, nil
		}
		m.mode = modeNormal
		return m, nil
	case k.Type == tea.KeyCtrlS: // save from anywhere; an open list's highlighted option is chosen first
		m.form = m.form.chooseHighlighted()
		return m.submitForm()
	case k.Type == tea.KeyEnter && !m.form.pickerOpen(): // inside an open list, Enter chooses instead
		return m.submitForm()
	}
	var cmd tea.Cmd
	m.form, cmd = m.form.Update(k)
	return m, cmd
}

func (m Model) submitForm() (tea.Model, tea.Cmd) {
	now := m.deps.Now()
	if m.form.editing == nil {
		d, err := m.form.draft(now)
		if err != nil {
			m.form = m.form.showError(err)
			return m, nil
		}
		cmd := m.save(m.act("created "+d.Title, func(ctx context.Context, s *service.Service) error {
			_, err := s.Create(ctx, d)
			return err
		}))
		return m, cmd
	}
	ch, err := m.form.changes(now)
	if err != nil {
		m.form = m.form.showError(err)
		return m, nil
	}
	next, cmd := m.applyChanges(*m.form.editing, ch)
	nm := next.(Model)
	if nm.scopeFromForm = nm.mode == modeScope; !nm.scopeFromForm {
		cmd = nm.save(cmd)
	}
	return nm, cmd
}

// applyChanges saves an edit, asking for a scope first if e is part of a
// series. Both the edit form and a mouse drop end here.
func (m Model) applyChanges(e model.Event, ch service.Changes) (tea.Model, tea.Cmd) {
	m.afterScope = func(sc service.Scope) tea.Cmd {
		return m.act("saved "+e.Title, func(ctx context.Context, s *service.Service) error {
			_, err := s.Update(ctx, service.Ref(e.CalendarID, e.ID), ch, sc)
			return err
		})
	}
	if e.IsInstance() {
		m.mode, m.allowedScopes, m.scopeNote, m.scopeFromForm = modeScope, "tfa", "", false
		if ch.CalendarID != nil { // Google can't move one occurrence
			m.allowedScopes = "a"
			m.scopeNote = "One occurrence can't move to another calendar. Move the whole series?"
		}
		return m, nil
	}
	return m, m.afterScope(service.ScopeNone)
}

// startRSVP asks how to answer an invitation to e.
func (m Model) startRSVP(e model.Event) Model {
	if can := permissions(e, m.calendars[e.CalendarID]); !can.rsvp {
		m.mode, m.message = modeNormal, can.whyNoRSVP
		return m
	}
	m.target, m.mode = e, modeRSVP
	return m
}

// detailKey: e/d/r act on the event shown; any other key closes the pop-up.
func (m Model) detailKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(k, keys.Edit, keys.Delete, keys.RSVP) {
		return m.eventAction(k, m.detail)
	}
	switch link := m.detail.MeetLink; {
	case key.Matches(k, keys.Color):
		return m.startColor(m.detail), nil
	case key.Matches(k, keys.Help): // help, then back to these details
		m.mode, m.helpFrom = modeHelp, modeDetail
		return m, nil
	case k.String() == "o" && m.detail.Link != "" && m.deps.OpenURL != nil:
		return m, m.openURL(m.detail.Link)
	case k.String() == "m" && link != "" && m.deps.OpenURL != nil: // join the Meet call
		return m, m.openURL(link)
	case k.String() == "y" && link != "" && m.deps.Copy != nil: // yank the Meet link
		cp := m.deps.Copy
		return m, func() tea.Msg { seq, err := cp(link); return copyMsg{seq, err} }
	}
	m.mode = modeNormal
	return m, nil
}

// startColor opens the quick color palette for e (right-click, or C), with the
// same permission rule as editing.
func (m Model) startColor(e model.Event) Model {
	cal := m.calendars[e.CalendarID]
	if ok, why := canDrag(e, cal); !ok {
		m.mode, m.message = modeNormal, "can't change the color: "+why
		return m
	}
	p := picker{title: "Color · " + e.Title, options: colorOptions(cal, m.palette), grid: true, dots: true, open: true}
	p.chosen = max(slices.IndexFunc(p.options, func(o option) bool { return o.value == colorValue(e) }), 0)
	p.cursor = max(indexOf(p.visible(), p.chosen), 0)
	m.colorPick, m.colorTarget, m.mode = p, e, modeColor
	return m
}

// colorEvent applies the quick palette's choice (or closes it).
func (m Model) colorEvent(ev pickEvent) (tea.Model, tea.Cmd) {
	switch ev {
	case pickClosed:
		m.mode = modeNormal
	case pickChanged:
		m.mode = modeNormal
		v := m.colorPick.current().value
		if v == colorValue(m.colorTarget) {
			return m, nil
		}
		colorID, labelID := splitColor(v)
		return m.applyChanges(m.colorTarget, service.Changes{ColorID: &colorID, LabelID: &labelID})
	}
	return m, nil
}

// openURL opens link in the browser off the UI goroutine and reports in the status bar.
func (m Model) openURL(link string) tea.Cmd {
	open := m.deps.OpenURL
	return func() tea.Msg {
		if err := open(link); err != nil {
			return infoMsg{"couldn't open the browser: " + err.Error()}
		}
		return infoMsg{"opened in your browser"}
	}
}

// eventAction applies e/d/r to e with the same permission rules everywhere
// (details box, event mode); refusals are explained in the status bar.
func (m Model) eventAction(k tea.KeyMsg, e model.Event) (tea.Model, tea.Cmd) {
	can := permissions(e, m.calendars[e.CalendarID])
	switch {
	case key.Matches(k, keys.Edit) && !can.edit:
		m.message = "can't edit: " + can.whyNoEdit
	case key.Matches(k, keys.Delete) && !can.delete:
		m.message = "can't delete: the calendar is read-only"
	case key.Matches(k, keys.RSVP) && !can.rsvp:
		m.message = can.whyNoRSVP
	case key.Matches(k, keys.Edit):
		m.form, m.mode = editEventForm(e, m.loc(), m.calList, m.deps.Dates).withPalette(m.palette), modeForm
	case key.Matches(k, keys.Delete):
		return m.startDelete(e, false)
	case key.Matches(k, keys.RSVP):
		m = m.startRSVP(e)
	}
	return m, nil
}

// --- view ---
