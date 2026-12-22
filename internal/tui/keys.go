package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
)

// keys is the single source of truth for bindings: Update matches on them
// and the help screen renders them.
var keys = struct {
	Left, Right, Up, Down, ScrollUp, ScrollDown, Today, Goto, Toggle, Open,
	Add, Edit, Delete, RSVP, Color, Sync, Log, Calendars, Help, Quit, Back key.Binding
}{
	Left:       key.NewBinding(key.WithKeys("h", "left"), key.WithHelp("h/←", "previous day")),
	Right:      key.NewBinding(key.WithKeys("l", "right"), key.WithHelp("l/→", "next day")),
	Up:         key.NewBinding(key.WithKeys("k", "up"), key.WithHelp("k/↑", "up (week / event)")),
	Down:       key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/↓", "down (week / event)")),
	ScrollUp:   key.NewBinding(key.WithKeys("K", "pgup"), key.WithHelp("K", "scroll 4 weeks back")),
	ScrollDown: key.NewBinding(key.WithKeys("J", "pgdown"), key.WithHelp("J", "scroll 4 weeks forward")),
	Today:      key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "today")),
	Goto:       key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "go to date")),
	Toggle:     key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "grid ⇄ list")),
	Open:       key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open day / event")),
	Add:        key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add event")),
	Edit:       key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit event (list)")),
	Delete:     key.NewBinding(key.WithKeys("d"), key.WithHelp("dd", "delete event (list, event mode, details)")),
	RSVP:       key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "RSVP (list)")),
	Color:      key.NewBinding(key.WithKeys("C"), key.WithHelp("C", "color (list, event mode, details)")),
	Sync:       key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sync now")),
	Log:        key.NewBinding(key.WithKeys("L"), key.WithHelp("L", "log: discarded edits and sync errors")),
	Calendars:  key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "choose calendars")),
	Help:       key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
	Quit:       key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	Back:       key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back / cancel")),
}

func helpText(mouse bool) string {
	s := "Keys\n\n"
	for _, b := range []key.Binding{keys.Left, keys.Right, keys.Up, keys.Down, keys.ScrollUp, keys.ScrollDown,
		keys.Today, keys.Goto, keys.Toggle, keys.Open, keys.Add, keys.Edit, keys.Delete, keys.RSVP,
		keys.Color, keys.Sync, keys.Log, keys.Calendars, keys.Back, keys.Quit} {
		s += "  " + fit(b.Help().Key, 8) + b.Help().Desc + "\n"
	}
	if mouse {
		s += "\nMouse\n\n" +
			"  click a day to select it; click it again to pick its events\n" +
			"  double-click a day to add an event; drag across days to add one spanning them\n" +
			"  click an event to see it (the wheel does nothing: use the keys to move)\n" +
			"  drag an event to another day; drag ◂ or ▸ to change its first or last day\n" +
			"  change an event's color: right-click it, press and hold it, or [Color] in its details\n" +
			"  select text: Option-drag in iTerm2, fn-drag in macOS Terminal, Shift-drag elsewhere\n"
	}
	return strings.TrimSuffix(s, "\n")
}
