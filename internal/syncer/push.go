package syncer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jabiOP/clindar/internal/gcal"
	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/store"
)

// Push sends pending ops in order. It stops at the first transient error,
// because later ops may depend on earlier ones (e.g. a series split).
func (e *Engine) Push(ctx context.Context) error {
	for last := int64(0); ; {
		// Read again each time: a push can change or drop the ops behind it, and so can the user.
		ops, err := e.Store.PendingOps(ctx, e.AccountID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(ops, func(o store.Op) bool { return o.Seq > last })
		if i < 0 {
			return nil
		}
		if err := e.pushOne(ctx, ops[i]); err != nil {
			if ferr := e.Store.FailOp(context.WithoutCancel(ctx), ops[i].Seq, err.Error()); ferr != nil {
				return errors.Join(err, ferr)
			}
			return err
		}
		last = ops[i].Seq
	}
}

// pushOne returns an error only for transient failures. Permanent outcomes
// (conflict, gone, rejected) are resolved here and return nil.
func (e *Engine) pushOne(ctx context.Context, op store.Op) error {
	var got model.Event
	var err error
	switch op.Kind {
	case store.OpInsert:
		got, err = e.Remote.InsertEvent(ctx, op.CalendarID, op.Payload, op.SendUpdates)
		if errors.Is(err, gcal.ErrAlreadyExists) { // an earlier push landed but we never heard back
			got, err = e.Remote.GetEvent(ctx, op.CalendarID, op.EventID)
			if err == nil && op.Version > 1 && !got.Cancelled() { // edited here since: Google has what was sent first
				got, err = e.Remote.PatchEvent(ctx, op.CalendarID, op.Payload, got.ETag, op.SendUpdates)
			}
		}
	case store.OpPatch:
		got, err = e.Remote.PatchEvent(ctx, op.CalendarID, op.Payload, op.IfMatch, op.SendUpdates)
		if errors.Is(err, gcal.ErrConflict) { // an earlier push may have landed without our hearing back
			if there, gerr := e.Remote.GetEvent(ctx, op.CalendarID, op.EventID); gerr == nil && sameContent(there, op.Payload) {
				got, err = there, nil
			}
		}
	case store.OpRSVP:
		got, err = e.Remote.RespondEvent(ctx, op.CalendarID, op.Payload, op.SendUpdates)
	case store.OpDelete:
		err = e.Remote.DeleteEvent(ctx, op.CalendarID, op.EventID, op.IfMatch, op.SendUpdates)
		if errors.Is(err, gcal.ErrNotFound) {
			err = nil // already gone: that's what we wanted
		}
	case store.OpMove:
		got, err = e.Remote.MoveEvent(ctx, op.CalendarID, op.EventID, op.Destination, op.SendUpdates)
		if errors.Is(err, gcal.ErrNotFound) { // an earlier push may have landed without our hearing back
			if there, gerr := e.Remote.GetEvent(ctx, op.Destination, op.EventID); gerr == nil && !there.Cancelled() {
				got, err = there, nil
			}
		}
	}
	switch {
	case err == nil:
		return e.complete(ctx, op, got)
	case op.Kind == store.OpMove && (errors.Is(err, gcal.ErrPermanent) || errors.Is(err, gcal.ErrNotFound)):
		return e.discard(ctx, op, store.LogError,
			fmt.Sprintf("%q: couldn't move it to another calendar; it stays where it was", title(op)), err)
	case errors.Is(err, gcal.ErrConflict):
		return e.discard(ctx, op, store.LogDiscardedEdit,
			fmt.Sprintf("%q: your edit was discarded because the event changed on Google first", title(op)), err)
	case errors.Is(err, gcal.ErrNotFound):
		return e.discard(ctx, op, store.LogError,
			fmt.Sprintf("%q: no longer exists on Google; your edit was dropped", title(op)), err)
	case errors.Is(err, gcal.ErrPermanent):
		return e.discard(ctx, op, store.LogError,
			fmt.Sprintf("%q: Google rejected the change", title(op)), err)
	default:
		return err
	}
}

// complete records that Google has the change, even if ctx has run out since
// it answered: else the next sync would send it again.
func (e *Engine) complete(ctx context.Context, op store.Op, got model.Event) error {
	ctx = context.WithoutCancel(ctx)
	return e.Store.InTx(ctx, func(tx *store.Store) error {
		superseded, err := tx.CompleteOp(ctx, op, got.ETag)
		if err != nil || superseded || op.Kind == store.OpDelete {
			return err // a newer local edit (or a delete) owns the local row
		}
		if op.Kind == store.OpMove { // edits queued behind the move now need its etag
			if err := tx.RetargetETag(ctx, op.AccountID, op.Destination, op.EventID, got.ETag); err != nil {
				return err
			}
		}
		if owned, err := tx.HasPending(ctx, got.AccountID, got.CalendarID, got.ID); err != nil || owned {
			return err // a later op (e.g. a move after this patch) owns the local row
		}
		return put(ctx, tx, got) // Google's normalized copy, with the new etag
	})
}

// discard drops an op that can never succeed, logs why, and restores the
// event from Google ("Google wins").
func (e *Engine) discard(ctx context.Context, op store.Op, kind, msg string, cause error) error {
	remote, err := e.Remote.GetEvent(ctx, op.CalendarID, op.EventID)
	gone := errors.Is(err, gcal.ErrNotFound)
	// If Google refuses even to show us the event (e.g. 403: access to the
	// calendar was lost), give up on restoring it: drop the op anyway so the
	// queue keeps moving. The next pull fixes local state (a lost calendar
	// disappears from the calendar list, taking its events with it).
	unreadable := errors.Is(err, gcal.ErrPermanent)
	if err != nil && !gone && !unreadable {
		return err // transient: retry the whole op later
	}
	return e.Store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.DropOp(ctx, op.Seq); err != nil {
			return err
		}
		ops, err := tx.PendingOps(ctx, op.AccountID)
		if err != nil {
			return err
		}
		orphans := slices.DeleteFunc(ops, func(o store.Op) bool {
			return o.Kind != store.OpInsert || o.Payload.SplitFrom != op.EventID
		})
		if op.Kind == store.OpMove { // the rows moved locally: put them back where Google has them
			if err := tx.MoveSeries(ctx, op.AccountID, op.Destination, op.CalendarID, op.EventID); err != nil {
				return err
			}
		}
		for _, next := range orphans { // half a split is wrong: the old series goes on, and so would the new one
			if err := errors.Join(tx.DropOp(ctx, next.Seq), tx.DeleteSeries(ctx, next.AccountID, next.CalendarID, next.EventID)); err != nil {
				return err
			}
			msg += " (with the new series for the following events)"
		}
		if err := tx.AddLog(ctx, store.LogEntry{Time: e.Now(), Kind: kind, AccountID: op.AccountID,
			CalendarID: op.CalendarID, EventID: op.EventID, Message: msg, Detail: cause.Error()}); err != nil {
			return err
		}
		switch {
		case gone:
			return tx.DeleteSeries(ctx, op.AccountID, op.CalendarID, op.EventID)
		case unreadable:
			return nil
		}
		if owned, err := tx.HasPending(ctx, op.AccountID, op.CalendarID, op.EventID); err != nil || owned {
			return err // a later op (e.g. a move after this edit) owns the local row
		}
		if remote.IsMaster() { // the edit may have removed its changed occurrences here: have the pull list them again
			if err := tx.SetCalendarSyncToken(ctx, op.AccountID, op.CalendarID, ""); err != nil {
				return err
			}
		}
		return put(ctx, tx, remote)
	})
}

// sameContent reports whether Google's copy already says what an edit sends.
func sameContent(there, edit model.Event) bool {
	emails := func(e model.Event) []string {
		var out []string
		for _, a := range e.Attendees {
			out = append(out, strings.ToLower(a.Email)+" "+string(a.Response))
		}
		slices.Sort(out)
		return out
	}
	return !there.Cancelled() && there.Title == edit.Title && there.Description == edit.Description &&
		there.Location == edit.Location && there.AllDay == edit.AllDay && there.Start.Equal(edit.Start) &&
		there.End.Equal(edit.End) && slices.Equal(there.Recurrence, edit.Recurrence) &&
		there.LabelID == edit.LabelID && (edit.LabelID != "" || there.ColorID == edit.ColorID) &&
		slices.Equal(emails(there), emails(edit))
}

func title(op store.Op) string {
	if op.Payload.Title != "" {
		return op.Payload.Title
	}
	return op.EventID
}
