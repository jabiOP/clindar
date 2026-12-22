package service_test

import (
	"strings"
	"testing"

	"github.com/jabiOP/clindar/internal/model"
	"github.com/jabiOP/clindar/internal/testutil"
)

// Writing to a calendar picked at random among those of one name would be
// worse than asking; and an ID always means that calendar.
func TestCalendarsWithTheSameName(t *testing.T) {
	e := newEnv(t)
	for id, name := range map[string]string{"w1": "Work", "w2": "work", "aaa": "w1"} {
		if err := e.store.UpsertCalendar(e.ctx, model.Calendar{AccountID: testutil.Account, ID: id, Name: name, AccessRole: "owner"}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := e.svc.ResolveCalendar(e.ctx, "Work"); err == nil || !strings.Contains(err.Error(), "w1") || !strings.Contains(err.Error(), "w2") {
		t.Errorf("err = %v, want both IDs", err)
	}
	if c, err := e.svc.ResolveCalendar(e.ctx, "w1"); err != nil || c.ID != "w1" {
		t.Errorf("w1 = %+v, %v", c, err)
	}
}
