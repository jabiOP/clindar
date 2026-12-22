# Deviations from the plan

One line per deviation: what changed, and why.

- **Task 4.1:** `TestOrphanInstanceIsShownAndEditableAsOneOff` calls `svc.RSVP` and `service.ScopeNone`, which
  only exist after Tasks 4.4 and 4.2, so the 4.1 test file can't compile. The RSVP check moved to Task 4.4 as
  `TestRSVPOnOrphanInstanceNeedsNoScope` in `delete_test.go`; 4.1 keeps "shown, and fetched as a one-off".
- **Task 9.1:** `daemon_test.go` includes `TestUnitsRunTheGivenBinary`, which uses `daemon.Unit`/`SystemdUnit`/
  `LaunchdAgent` from Task 9.2, so the 9.1 test file can't compile and the Loop test can't run. The units test is
  added in Task 9.2 instead (with the `strings` import it needs).
- **Task 10.2 (found in 10.4's terminal walk-through):** on a color terminal the list's selected row lost its
  `● Calendar` label, and the cut could land inside an escape code. `renderList` ran `fit()` on an already-colored
  line, and `runewidth` counts escape codes as width. `listView.line` now builds the selected row from plain text and
  styles it once; it also measures the calendar name with `runewidth.StringWidth` instead of `len()`. Test:
  `TestRenderListSelectedRowKeepsCalendarWithColors`. Golden files are unchanged.
- **Task 12.6 (terminal walk-through, tmux sending real SGR mouse events, local database, no Google):** passed:
  click day / click selected day opens the list; click event opens details with [Edit] [Delete] [RSVP] [Close];
  click outside closes; drag a one-off to another day (clock time kept); drag a trip's `▸` two days later and `◂`
  one day earlier; drag a recurring instance shows the scope picker and `[This event]` moves only that instance;
  Esc mid-drag changes nothing ("drag cancelled"); dragging a read-only calendar's event opens details with
  "Holidays is read-only"; `mouse = false` shows no handles or buttons and ignores clicks. **Not checked here:**
  the web UI after each drag (needs Google), Shift-to-select (a terminal-emulator feature), and adding `mouse` to
  `docs/cli.md` (that file comes with Task 11.2, not written yet). **Readability:** at 80 columns (11 per day)
  one-day titles shrink to `◂09:00 S…▸`, still usable to find and drag events but not to read them; at 112
  columns titles of ~8 characters fit (`◂09:00 Standup▸`). As the plan predicted.
- **Task 12.7 (uncompiled spec):** after rewriting `TestGridHitMap` (edges found by column, not by symbol),
  `grid_test.go` no longer uses `runewidth`; its import had to go, or the package doesn't compile. Everything else
  compiled as written.
- **Task 12.9 (terminal re-check, same tmux setup as 12.6: mouse events injected as SGR sequences, including
  button-less motion for hover):** passed: at 80 columns no `◂`/`▸` shows until the pointer is on an edge, and titles
  use the whole cell (`09:00 Sta…`); hovering a first day's left edge shows `◂`, a last day's right edge shows `▸`,
  moving away hides it, and a middle day's right edge shows nothing; dragging a trip's right edge two days later
  without hovering first works; an invitation's details offer `[Delete] [RSVP] [Close]` and a read-only holiday's
  only `[Close]`, with `e`/`d`/`r` explained in the status bar (also checked with the mouse off: the hint line lists
  only the possible keys). **Not checked:** whether real terminals report hover. Injecting the escape sequences tests
  clindar's handling of all-motion events, not whether macOS Terminal.app, or tmux with `set -g mouse on`, actually
  sends them. That needs a person with a mouse.
- **Tester bug 1 (Task 1.5):** `model.SortEvents` put every all-day event before every timed one across the whole
  list, so `agenda` TSV/JSON listed Nov 17–20 birthdays before a Nov 16 10:00 meeting. (The pretty view hid it by
  grouping by day first.) It now sorts by start day in the given zone first, then all-day before timed within the
  day. Test: `TestSortEventsIsByDayFirst`.
- **Tester bug 2 (Task 3.2):** every occurrence of a series reused the series' web link, which opens the first
  occurrence (Nov 18 opened Nov 4; a yearly birthday opened 2024). `recur.Instance` now rewrites the link: Google's
  link has `eid` = base64("<event id> <calendar>"), so it decodes the series' eid, swaps in the occurrence ID, keeps
  the calendar part exactly as Google wrote it, and re-encodes with the same base64 variant. Links in any other
  shape stay unchanged. Test: `TestInstanceLinksToItsOwnOccurrence`. **Needs a real-Google check (add to Task
  8.7):** open a non-first occurrence's `Link` from `clindar show <occurrence id> --json` and confirm it opens that
  date.
- **Tester bug 3 (Tasks 4.4, 12.8):** an invitation shown through someone else's read-only calendar offered [RSVP],
  and `r` (and the CLI's `rsvp`) queued a reply Google would reject. `service.RSVP` now refuses read-only calendars
  with `ErrReadOnly` before queuing anything, and the TUI's `permissions` requires a writable calendar for RSVP,
  with a reason (`whyNoRSVP`) that `startRSVP` (list `r`) and `detailKey` both show: one rule, as for edit. Tests:
  `TestRSVPOnReadOnlyCalendarIsRefused`, `TestDetailOfInviteOnReadOnlyCalendarHidesRSVP`.
- **Tester bug 4 (Task 5.2):** one `clindar sync` took 49.7s (others ~2s): manual sync and the daemon have no
  deadline, so a stalled connection could hang them for as long as it stalls. `gcal.NewClient` now gives the HTTP
  client a per-request limit, `gcal.RequestTimeout` (30s), unless the caller already set one; it copies the client
  rather than changing it. A timeout is an ordinary transient error: queued edits stay queued and the daemon backs
  off. No overall cap on a whole sync, since a first sync of many calendars can legitimately take long. Test:
  `TestStalledRequestTimesOut` (it took the stalling server's full 5s before the fix). The tester's other message,
  "warning: sync failed … context deadline exceeded" after an edit that did reach Google, is the 5s `sync_timeout`
  of the CLI's after-write sync expiring during the pull, after the push succeeded: expected, though the wording
  could say "push done, refresh timed out".
- **Tester notes (Task 8.1, shown in `clindar show` and the TUI details):** "When" showed only the first day of a
  multi-day event ("Wed 18 Nov 2026 all day" for Nov 18–22); it now shows first and last day (`Wed 18 Nov 2026 – Sun
  22 Nov 2026  all day`, or `Mon 16 Nov 2026 22:00 – Tue 17 Nov 2026 02:00` for timed events crossing midnight).
  "Repeats" said "yes (edit with --scope this|following|all)", a command-line hint that also appeared inside the
  TUI; it now says "yes" (the CLI's "choose a scope" error already explains the flag). Test:
  `TestPrettyDetailShowsWholeSpanAndPlainRepeats`.
- **Tester note (Task 12.5):** with the mouse on, "Delete this event?" showed [Delete] [Cancel] but not its keys,
  and Enter cancelled silently. The question now reads "Delete this event? (y/n)" when the mouse is on (mouse-off
  text unchanged), and any key other than `y` cancels with "not deleted" in the status bar. Enter still cancels: for
  a delete, cancel is the safe default. Test: `TestDeleteConfirmShowsKeysAndSaysWhenCancelled`.
- **Tester note (Task 12.5):** the details box grew wider than the terminal when the Link, Guests or description
  line was long, cutting off its right border. The detail text is now wrapped to the screen width minus the box's
  border and padding when it doesn't fit (wrapped, not truncated, so no link or guest is lost). It uses lipgloss's
  ANSI-aware width and wrap, since the title is already bold. Test: `TestDetailFitsTheTerminal`.
- **Tester note (Task 8.4):** `show` rejected `--offline`, unlike `agenda` and `next`. It also never refreshed a
  stale cache, although design §3 says every CLI read syncs first when the last sync is older than `stale_after`.
  `show` now calls `RefreshIfStale` and takes `--offline`, like the other read commands. Test:
  `TestShowRefreshesWhenStaleUnlessOffline`.
- **Tester note (Tasks 10.1–10.2, 12.2–12.3):** in the grid, the day numbers after "Dec 1" sat one column right of
  their events. Cause: emoji with a variation selector (❤️ ☀️ ✈️) are 1 cell in `go-runewidth` but 2 in lipgloss and
  in terminals; `fit` padded by runewidth while `lipgloss.JoinHorizontal` joined by lipgloss's measure, so that
  day's column came out 1 cell too wide and shifted the row. The TUI now measures everything with one helper,
  `width()` = `lipgloss.Width` (plain text still; it is the measure lipgloss pads with), and `fit` is rewritten on
  top of it. This replaces Phase 12's rule "widths come from plain text (`runewidth`)": same idea, one measure.
  `go-runewidth` is now only an indirect dependency (same version). Test: `TestGridColumnsStayAlignedWithEmoji` (a
  "❤️" title made a 113-column line in a 112-column grid). All golden files unchanged.
- **Tester re-test, Task 13.2 was incomplete:** real series links don't name the bare series: their `eid` decodes to
  the *first occurrence's* ID, `"<series id>_<date> <calendar>"` (e.g. `j87pvipe…_20241117 8j2n…@g`). `instanceLink`
  only accepted `"<series id> <calendar>"`, so it returned every real link unchanged. It now accepts the series ID
  with or without a `_<date>` suffix and replaces the whole ID. My first test passed only because its made-up link
  had no date. Test: `TestInstanceLinkReplacesADatedSeriesLink` (built from the tester's real link shape); the old
  test still passes.
- **Task 8.7 "each occurrence's link opens its own date" (tester, after 3c8897b):** every recurring event in the next
  7 days now carries its own occurrence ID in its link (e.g. `…_20261117` for a yearly birthday that used to name
  2024, `…_20261118T110000Z` for a weekly meeting that used to name Nov 4), and these are the IDs Google itself
  uses (section C matched them exactly). Checked by decoding the links; opening one in a browser is the last step.
- **User bug (Task 5.1): switching an event between all-day and timed reverted.** Google's PATCH merges nested
  objects field by field, so sending `start: {dateTime, timeZone}` onto a stored `start: {date}` kept the date, and
  the event stayed all-day (and the reverse kept a stale `dateTime`); clindar then stored Google's copy, so the edit
  looked undone. Moving the day or hour worked because it doesn't change which fields exist. `ToAPI` now sends the
  other kind's fields as explicit nulls (`NullFields`: `Date` for timed, `DateTime`/`TimeZone` for all-day),
  harmless on insert. The fake replaces start/end wholesale, so it can't model this; the test checks the request
  body instead: `TestToAPIClearsTheOtherKindOfStartAndEnd`. **Needs a real-Google check (add to Task 8.7):** turn an
  all-day event into a timed one and back, `clindar sync` after each, and the web UI keeps the change.
- **Task 14.3:** lipgloss emitted faint as the plain `\x1b[2m` for both the grid label and the list header (not
  combined with bold), so the literal-string tests work. The list test, described but not written out in the plan,
  is `TestPastDayHeadersAreFaint`; `renderList` returns `(string, hitMap)` since Task 12.3. To get the stated red
  step (no faint codes) instead of a compile error, the `today` field was added to `listView` before the test ran.
- **Task 14.7, two gaps in the spec filled:** (1) `window()` includes the list's range only while the list is
  showing (`m.view == viewList`); otherwise a list grown to two years, or one never opened (zero `listFrom`), would
  be loaded behind the grid. (2) Go-to (`g`) inside the list now calls `openList` for the new day, like `t`/`h`/`l`;
  since the list no longer follows `m.selected` by itself, it would otherwise stay where it was. The removed
  `listDays` constant became the `listDays()` method, as specified.
- **Task 14.8, three adjustments:** (1) `gridView` gets `dayMode bool` plus `focus int` instead of `focus int` with
  -1 = none: every test that builds a `gridView` directly leaves `focus` at 0, which would mark the selected day's
  first event and change the golden files. (2) Clicking the already-selected day goes through the same
  `startDayMode()` as Enter, so on a day with no events it says "no events on this day · a to add" instead of
  entering an empty event mode. The rewritten mouse test therefore clicks Mon 16 (a standup) and a new
  `TestClickSelectedEmptyDaySaysSo` covers Tue 17. (3) `TestEventModeMovesAndOpens` and
  `TestEventModeActsLikeTheDetailsBox` already passed before the change, because Enter used to open the list and the
  same keys there reached the same result; the other tests gave the red step.
- **Task 14.9:** compiled as specified apart from imports. Go-to already parses through `m.deps.Dates`, ahead of
  Task 14.10. Step 4's `docs/cli.md` doesn't exist yet (Phase 11, Task 11.2), so `20/11`, `20/11/2027`, `20/11
  15:30` and the `date_order` key must go into its time-format and config tables when it is written.
- **Task 14.10:** compiled and passed as written. The TUI check described in step 1 is
  `TestGotoDayNumberAndRefusedTime`. Like 14.9, the go-to description belongs in `docs/cli.md` (TUI section) when
  Task 11.2 writes it.
- **Task 14.11:** compiled and passed as written. One rendering fix, as the plan anticipated: widths were right, but
  on the cursor row the colored swatch's own reset code (`\x1b[0m` after the `●`) also ended the row's reverse
  video, so the highlight stopped after the dot. The cursor row is now built from plain text (an uncolored `● `) and
  styled once with `selectedStyle`; other rows keep the colored swatch.
- **Task 14.13:** compiled as written. To get the stated red step (`c` does nothing) instead of a compile error, the
  `modeCalendars` constant was added before the tests ran. The mouse test described in step 1 is
  `TestCalendarsButtonOpensMenuAndRowClickToggles`. `grid_mouse.golden` changed only in its status bar, which gained
  `[Calendars]`.
- **Task 14.14:** compiled and passed as written (after `gofmt`). New package `internal/quickadd` (→ `timeparse`,
  `recur`): the README's "Final package map" and its dependency-direction list should gain it.
- **Task 14.15:** compiled and passed as written. Worth noting in `docs/cli.md` and `docs/scripting.md`: a title
  read from stdin (`clindar add -`) with no `--at` also goes through quick add, so a task line ending in a token
  word (`… daily`, `… fri`) gets parsed. The GTD recipes pass `--at`, which keeps the title literal; the docs should
  say so.
- **Task 14.16:** compiled after adding `quick.go`'s imports (the plan showed `package tui` without them).
  `formFromQuick` is written from the description: for all-day events the End field gets the inclusive last day only
  when the event spans more than one day. Since `a` opens quick add now, `newEventForm` is used only by
  `TestAddFormUsesDefaultCalendar`; quick add's Enter and `formFromQuick` both use `Deps.DefaultCalendar`.
- **Task 14.17, adjustments:** (1) `form.pickers` is `map[int]picker` (values), not `map[int]*picker`, and every
  change copies the map first (`withPicker`): Bubble Tea models are values, and with pointers every copy of a form
  would share and mutate the same pickers. (2) On edit, a changed Duration with an unchanged (pre-filled) End drops
  the End, as the old form did, so changing the duration doesn't fail with "an end or a duration, not both". (3) The
  edit form's End is a bare time when the event ends the same day, or the next day at or before its start time (span
  reads a bare time that way); longer spans get the full date. (4) `draft`/`changes` read the parser from the form
  (`f.dates`) instead of a parameter. (5) The open dropdown's rows come from a new `picker.rows`, shared with the
  pop-up view. (6) The hint is two lines: as one line (~86 cells) it pushed the box past an 80-column terminal, seen
  in the step-9 look. (7) `formKey`: Esc closes an open list before the form. (8) Updated two older tests to the new
  form: `TestFormShowsParseErrors` now expects the Date field's error, and `TestAddFormUsesDefaultCalendar` uses the
  new `newEventForm` signature. Step 9 checked in tmux at 80 columns: quick add → tab → walk the fields → open
  Repeat → choose weekly → save, and `agenda` shows the weekly series. `Ctrl-J`/`Ctrl-K` worked there (a Task 14.23
  item).
- **Task 14.18:** compiled as written after adding `spanDrag` (in `mouse.go`, next to `dragState`) and the imports.
  To get a behavioral red step, the `targetEmpty` constant was added before the tests ran. One older test changed by
  design: `TestGridHitMap` (Task 12.3) asserted that a blank line under a day's events is `targetDay`; it is now
  `targetEmpty`, and the test also checks that the day number is still `targetDay`. Checked in tmux: dragging blank
  space from Tue 17 to Thu 19 opens quick add with "Tue 17 Nov – Thu 19 Nov, all day".
- **Task 14.19:** compiled as specified. The per-layer tests, described but not written out in the plan, are
  `TestEffectiveColor` (model), `TestEventColorRoundTrip` (convert), `TestEventColorsReadsThePalette` (client),
  `TestFakeColors`, `TestEventColorsRoundTripAndReset` (store), `TestPaletteIsFetchedOnce` (syncer) and
  `TestJSONHasTheEffectiveColor` (output). `pullPalette` runs first in `Pull`, so offline the pull fails at
  "colors:" rather than "calendars:"; it is the same transient error either way. **Needs a real-Google check (Task
  14.23):** setting a color, then "Calendar default", clears `colorId`.
- **Task 14.20:** two adjustments. (1) The grid color test can't hard-code `38;2;220;33;39` / `38;2;66;133;244`:
  lipgloss rounds when converting hex (#4285f4 → `38;2;65;133;243`), so `TestEventsDrawInTheirOwnColor` compares
  against the escape code lipgloss itself emits for each hex; drawing in the calendar color makes it fail, as
  required. (2) The form gets the palette through a `withPalette` method at its three call sites, rather than
  through yet another constructor parameter. The form and service tests described in the plan are
  `TestColorPickerSetsAndClearsTheColor` and `TestUpdateColor`.
- **Task 14.21:** compiled as written apart from imports. `o` also requires `Deps.OpenURL` to be set (most tests
  build the TUI without it); opening runs through a small `openURL` helper that Task 14.22's [Join] reuses. The
  output test described in the plan is `TestOmitInternalsDropsIDAndLink`.
- **Task 14.22:** compiled as written; go-osc52 v2.0.1's API (`New`, `Tmux`, `Screen`, `WriteTo`) matches, and it
  moved from indirect to direct at the same version. `m`/`y` also require `Deps.OpenURL`/`Deps.Copy` to be set, like
  `o`. The convert and output tests described in the plan are `TestMeetLinkIsRead` (which also checks that patches
  send no `conferenceData` or `hangoutLink`) and `TestMeetLinkInDetailAndJSON`.
- **Task 14.23 (terminal checks, tmux 3.4, 100×32, local database; no real Google, mouse or trackpad):** passed:
  quick add's six brief examples (live preview, e.g. "Mon 16 Nov, 09:00–09:15, every weekday"; each saved as
  intended: 9–10, Fri 13:00, Fri 15:30–16:15, Fri 20–Mon 23 all-day, a weekday series, all-day today); `J` moves 4
  weeks; past days faint (`\e[2m`), today and future not; event mode marks the focused event and shows its key hint;
  go-to `dec` → Dec 1, `15` → the next 15th, `14:00` refused with "isn't a day"; `Ctrl-J`/`Ctrl-K` move between
  fields and **Ctrl-J doesn't save** (nothing created after three presses); the calendar menu hides and shows the
  grid's events at once, and `clindar agenda` (no `-c`) follows it; the Color picker saves `color_id` (11 on a
  recurring occurrence, via "this event"), drawn in tmux as red (`38;5;160`, tmux's 256-color version) next to
  calendar-blue events, and JSON reports `#dc2127` (the palette was inserted by hand: offline databases have none
  until a real sync); details show Meet with [Open in Google] [Join] [Copy] and no ID or Link; `y` reports "Meet
  link copied"; `o`/`m` report "couldn't open the browser" (no browser in this container). **Left for a person:**
  Option-drag on macOS; a real trackpad swipe and wheel notch; whether [Copy] reaches the clipboard in
  iTerm2/kitty/WezTerm, tmux (`set-clipboard on`) and not Terminal.app; [Open in Google]/[Join] in a real browser;
  "+N more" scrolling in event mode on a small terminal (covered by `TestEventModeScrollsThroughHiddenEvents`); and
  the four real-Google rows (hiding a calendar leaves Google's checkbox alone; color set and cleared shows in the
  web UI; a Meet event keeps its link after a title edit; a quick-add series matches the web UI).
- **User report after Phase 14: Meet links and event colors don't show.** Most likely cause: the user's events were
  cached before Tasks 14.19/14.22 taught `FromAPI` to read `colorId` and Meet links, and incremental sync only
  resends events that changed, so unchanged events never got the new fields. Migration 4 resets the sync tokens
  once, so the next sync is a full one. Rule for the plan: whenever `FromAPI` starts reading a new field, append
  such a migration. Test: `TestUpgradeForcesAFullResync` (white-box: it rewinds `user_version` to 3). A daemon still
  running an old binary keeps syncing with old code, so it must be restarted. Pending the user's confirmation after
  upgrading.
- **User report: Enter in the form did two jobs (Task 14.17).** On a picker field, Enter opened the list instead of
  saving, and the [Save] button sent Enter, so with a list open it chose an option instead of saving. Now: Enter
  always saves, except inside an open list, where it chooses; Space opens a list; Ctrl-S saves from anywhere, and
  with a list open it first takes the highlighted option; [Save] sends Ctrl-S. The hint lines change with the state
  (list open or not). `TestRepeatPickerMakesASeries` now opens the list with Space. Tests:
  `TestEnterOnAPickerSaves`, `TestSaveButtonWithAListOpen`. (The user's other point, that Esc discards the form,
  which isn't vim-like, is a design question for the architect.)
- **User decision: the mouse wheel is off (reverts Task 14.4).** Even throttled to one day per 100 ms, trackpad
  swipes made it unusable. Wheel events are ignored in the grid and the list; `wheel()` and `Model.lastWheel` are
  gone. Test: `TestWheelDoesNothing`, which replaces `TestWheelMovesOneDayAndIsThrottled`. Design §6b and §6c still
  describe the wheel and need updating.
- **User decision: Esc in the form confirms before discarding.** (Of the options: vim-style normal/insert modes,
  confirm-discard, or Esc-saves, the user chose confirm-discard.) Esc on an untouched form closes it; with any
  change it shows "Discard changes? (y/n)" in the hint area: `y` closes without saving, any other key keeps editing
  (and isn't typed into a field). An open list still closes first. [Cancel] behaves like Esc. A form opened from
  quick add (Tab) counts as changed. Tests: `TestEscOnAnUntouchedFormCloses`,
  `TestEscWithChangesAsksBeforeDiscarding`.

- **Task 15.8:** cause 2 (the OSC 52 write raced the renderer). `Deps.Copy` now returns the sequence
  (`clipboard.Sequence`); the model prefixes it to the frame for 150 ms (`copyFrameTime`), long enough for the 60 fps
  renderer to write it once. Checked in tmux: the whole link reached tmux's clipboard.
- **Task 15.7:** the fake gained `FailPull` (list calls fail, writes don't) for the test.
- **Task 15.11:** `Push` reads the outbox once, so ops queued behind a move kept the old etag in memory and got a 412.
  It now re-reads the pending ops after each move. Also: a move refused with 404 is discarded like a permanent
  refusal (rows put back, "couldn't move it" logged). The fake gained `AddCalendar` and `MoveFail` for the tests.
- **Task 15.14:** the scope note is a `Model.scopeNote` field shown above "Recurring event. Apply to:"; it's cleared
  wherever the scope picker opens for other reasons. Checked in tmux: moving via the form, and Esc / Esc Esc / Esc Enter.
- **Task 15.15, moving events (real Google, 2026-11-16, `5bf05d6`, tmux 160×45).** Account me@example.com
  (the user's own, not a dedicated test account). There is no calendar named "Other", so by the user's choice
  events were created on **primary** and moved **into clindar-test**. `send_updates` is the default `"all"` (no
  config.toml). `go test ./...` passes. Results:
  - **One-off: pass.** `clindar add "clindar move test 1 one-off" --at "2026-11-18 10:00" -c me@example.com`
    → `76ojh4mllsju79igeijkjlb1rs`; `show --json` before: that ID, `me@example.com`. `clindar edit ID -c
    clindar-test` + `sync`: same ID, `calendar_id` = clindar-test's ID. Two more syncs: `agenda` shows exactly one
    copy. Web UI (user): only in clindar-test.
  - **Series: pass.** Daily ×4 from 2026-11-19 08:00 on primary (`7hprl7hblvda7i2kdukaboeg84`). The occurrence on
    the 20th was moved to 09:15 with `clindar edit <occurrence> --at … --scope this` rather than in the web UI
    (same kind of exception on Google). `clindar edit <series id> -c clindar-test --scope all` + `sync`: all four
    rows in clindar-test, the 20th still at 09:15. Web UI (user): the series and the changed occurrence are in
    clindar-test, nothing left on primary.
  - **Meet link: pass.** Created in the web UI on primary ("clindar move test 4 meet", `26s66cmngqav7m46r0bvvirkj7`)
    with Meet `https://meet.google.com/abc-defg-hij`. After `clindar edit ID -c clindar-test` and two syncs,
    `show --json` gives the same ID and the same `meet_link`, one copy in `agenda`. Web UI comparison: pending.
  - **Single occurrence, CLI: pass.** `clindar edit 7hprl7hblvda7i2kdukaboeg84_20261121T070000Z -c clindar-test
    --scope this` → `clindar: one occurrence can't move to another calendar: move the whole series (scope all)`,
    exit 1; after `sync` all four rows were still on primary.
  - **Single occurrence, TUI: pass.** Edit form on an occurrence: Calendar picker unlocked; changing it and pressing
    Enter shows "One occurrence can't move to another calendar. Move the whole series?" above "Recurring event.
    Apply to:" with only [All events] [Cancel]. Cancelled; outbox empty, nothing changed. Seen in passing: Esc on
    that pop-up closed the whole form (back to the grid), not back to the form; and the help screen still said
    "scroll to move a week" though the wheel is off (Task 15.3). Both fixed in `84323bd`; re-checked 2026-11-17 in
    tmux: Esc on the pop-up returns to the form with the new calendar kept, and help says "the wheel does nothing".
  - **Guests: failed on 2026-11-16 (blocked before reaching Google); passed on re-run after `84323bd`.** `clindar add "clindar move test 3 guest" --at "2026-11-18
    16:00" -c me@example.com --invite work@example.com` → `nbfnk19ir4mvurg9pebhabun4k`; the guest accepted
    (details: "Guests: work@example.com (accepted)"). work@example.com's calendar is also in this account's list
    (writer), so the same ID is stored twice (`agenda` shows it under me@example.com and work@example.com).
    `clindar show ID` → `clindar: event nbfnk19ir4mvurg9pebhabun4k: ambiguous: matches more than one event`; so
    `clindar edit ID -c clindar-test` can't be run. The TUI too: opening the copy on me@example.com, setting
    Calendar to clindar-test and pressing Enter shows in the status bar `event nbfnk19ir4mvurg9pebhabun4k:
    ambiguous: matches more than one event`; after sync both copies are where they were. Cause: `Service.Update`
    takes only an ID and resolves it with `Service.Get` → `store.FindEvent` (by ID across all calendars), which
    returns `ErrAmbiguous`; the TUI knows the calendar but doesn't pass it. Not new in Phase 15, but it means no
    event shared between two calendars you can see can be edited, moved, or deleted from clindar. Fixed in
    `84323bd` (see "Task 15.15 results" below).
    **Re-run, 2026-11-17 (`84323bd`):** a new event on primary inviting work@example.com, stored twice again (primary
    and work@example.com's calendar); `clindar show ID` with the bare ID now picks the primary copy. The guest
    accepted; `clindar edit ID -c clindar-test` + `sync`: same ID, now in clindar-test, the guest still `accepted`,
    the guest's copy still under the same ID, nothing in `clindar log`. Then the user moved it back to primary in the
    Google web UI. **User, as the guest, for both moves: no new email at all (not even an "updated" one), the answer
    stayed "accepted", the event still opened; only its calendar changed.** clindar and the web UI behave the same.
  - **Event Google won't move: not run.** The user's primary calendar has no birthday or working-location events
    (the user confirmed; clindar doesn't record `eventType`).

## Decisions after the Phase 15 review (user, recorded by the architect)
- Plan and code work happen on `main` from now on.
- Moving an event tells guests like any other edit (`send_updates`), as Google Calendar's own question does (Task 15.12).
- Accepted: an edit to one occurrence queued during a pending series move can be discarded as a conflict.
- Accepted: moving a birthday/working-location event is tried, refused by Google, reverted and logged (no `eventType`).
- `clindar calendars show|hide` stays out of scope.
- Stdin titles are literal and need `--at` (Task 15.6). The after-write warning says whether the change reached
  Google (Task 15.7).
- Confirmed by the user after upgrading: Meet links and colors now show (Task 15.1).
- Esc then Enter discards a changed form; Esc Esc keeps editing (Task 15.5, replaces "(y/n)").
- [Copy] in iTerm2 copied only part of the link: Task 15.8.

## Task 15.15 results (agent, real Google)
- Passed: one-off move keeps its ID (one copy after two syncs); a series moves with its edited occurrence; the Meet
  link survives (`clindar show`; web UI not looked at); one occurrence is refused in the CLI and offered only "all"
  in the TUI. Not run: birthday/working-location (none on the primary calendar).
- **Failed, fixed after:** the guest check never reached Google. The work calendar is shared with the main account, so
  the invited event was stored twice under one ID, and every lookup by bare ID was ambiguous (show, edit, rm, rsvp,
  and the TUI form, which knew the calendar but didn't pass it). Older than the move work. Fix: `service.Ref`
  (`CALENDAR/ID`) everywhere an ID is taken; the TUI always passes one; a bare ID picks the copy that fits the action
  (design §2), and a real tie names the refs to use. Guest check re-run 2026-11-17: passed (no email to the guest
  for a move by clindar or by the web UI, answer kept; details in the Task 15.15 entry above).
- Fixed: Esc on the scope picker opened from the form now returns to the form (`Model.scopeFromForm`); the help no
  longer says the wheel scrolls.

## UX round 2 (user, after Phase 15; built directly, design §6e)
- Colors: a remap of the API's colors to the web UI's was tried and reverted (the user preferred the old colors).
  What the user wanted was the web's variety: Google's June 2026 event labels, now supported (migration 6 forces one
  full resync so cached events get their `eventLabelId` and calendars their labels). Confirmed by the user on real
  Google (2026-11-17): the picker lists the web's colors, and setting, changing and clearing one shows in the web UI.
  Then: default colors named as in the web UI (the API gives them no name), the Color list as a grid by color family,
  and a quick palette per event (right-click, press-and-hold, [Color] in details, or `C`; iTerm2 keeps the right
  button for its own menu).
- `dd` deletes without a confirmation; the mouse's [Delete] keeps "(y/n)". Selected event highlighted in its color.
  Double-click adds (one click selects). `?` from the details box or event mode returns there.
- "Pending for a while": a sync after an edit was skipped while the daemon held the sync lock, so the change waited
  for the next 45s cycle. Now the TUI retries every 3s while changes are pending, a CLI write waits for the lock
  (within `sync_timeout`), and `sync_interval` defaults to 20s. Restart the daemon to pick up the new default.
  Confirmed by the user: the daemon syncs quicker.
- Confirmed by the user (2026-11-17): a read-only calendar's events (holidays) can't be moved or edited.

## Phase 11 (docs and release)
- **11.1** `docs/setup-google-cloud.md` is written from the plan and Google's current screen names, **not followed in
  a fresh Google Cloud project** (no Google Cloud access from the build environment). The first person to follow it
  should note any screen that differs.
- **11.2** `docs/cli.md`: every example was run (local account, `--offline`). Found while checking: `--end` with a
  bare time before the start is refused in the CLI (by design: a typo guard), while quick add and the TUI form read
  `22:00`→`01:00` as the next day; the doc says so and shows `--end "sat 01:00"`. Stale help text fixed: `daemon
  --interval` said 45s, `agenda -c` said "shown in Google".
- **11.3** `docs/scripting.md`: every recipe's clindar part was run; `fzf` and `notify-send` aren't installed in
  the build environment, so those two were run with `head -1` and `echo` in their place.
- **11.4** README rewritten; the release loop builds all four targets and `--version` prints the version.
- **11.5** `go test -race -count=1 ./...`, `go vet` and `gofmt` clean. **The rest of the checklist needs the user**
  (a real account, a fresh config and data folder, the network unplugged); then commit `chore: v0.1.0` and tag it.
- **11.5, the user's run (2026-11-17, macOS, iTerm2):** fresh folders via `CLINDAR_CONFIG_DIR`/`CLINDAR_DATA_DIR`;
  RSVP from a second account works (an invitation only appears once accepted in the email, as on the web: Google's
  "add invitations" setting); offline edits sync on reconnect; the conflict test discarded the local edit and logged
  it. Daemon: offline then back online, the log shows `sync failed … retry_in=40s`, `1m20s`, then `sync recovered`,
  and the offline edit reached the web. Found and fixed along the way: the status bar kept a raw push error after
  syncing worked again (now a short "offline" message that clears); the "discarded" count could only be read with
  `clindar log` (now `L` in the TUI, which also clears it); the daemon logged nothing on recovery (now `sync
  recovered`); a daemon started while not logged in exited and was restarted by launchd every few seconds (now it
  waits with backoff and names its folder), and its service file now pins the folders it was installed from;
  updating took several manual steps (now `make install`, which runs `clindar daemon restart`).
  Also confirmed: add, edit and delete of one-off events; a weekly series edited and deleted with each scope; TSV,
  JSON and the recipes. The setup guide was followed when clindar was first set up (the fresh run reused that
  client file). **Checklist complete: v0.1.0.**

## After v0.1.0
- **[Copy] did nothing in iTerm2** (user). OSC 52 depends on the terminal allowing it and fails silently; the earlier
  "only the middle of the link" was most likely an older selection being pasted. `y` now uses the system clipboard
  (`pbcopy`, `wl-copy`, `xclip`, `xsel`) when clindar runs locally, OSC 52 only over SSH or without those tools.
  Confirmed working by the user on macOS.
- Selecting text with the mouse on: the help said "Option-drag on macOS", which is iTerm2's key; macOS Terminal uses
  fn-drag (confirmed by the user). Help, config comment and docs now name both.

- **Bug hunt (2026-12)**: the whole code was read, and each bug fixed has a test that failed before. Checked with the
  fake Google, a real terminal (tmux) and a throwaway home folder on Linux; **not with a real Google account, nor on
  macOS**. What changed from the design:
  - "This and following" and "all" move the days a rule names along with the occurrence (`recur.Shift`). A rule that
    can't follow is refused with a message: e.g. the second Monday of a month moved to the Tuesday after it, which
    isn't always the second Tuesday.
  - A series starts on the first day its rule names. How Google treats a start that's off its rule wasn't checked.
  - A refused split drops its new half too (`Event.SplitFrom`), and the calendar is then listed again in full.
  - The daemon reads the account and its login each round, and `daemon uninstall` stops it.
  - A form or quick add stays open, with the error, until its save worked.
  - Notes shows line breaks as `↵` (`ctrl+o` adds one); details, help, log and the form scroll when they don't fit.
  - A calendar name that several calendars share is refused, with their IDs; an ID wins over a name.
