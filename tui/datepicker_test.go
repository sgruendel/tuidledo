package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sgruendel/tuidledo/config"
	"github.com/sgruendel/tuidledo/toodledo"
)

func TestDatePickerViewLaysOutMonth(t *testing.T) {
	picker := datePicker{Time: time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)}
	view := ansi.Strip(picker.View())

	if !strings.Contains(view, "April 2026") {
		t.Fatalf("view missing month header:\n%s", view)
	}
	// April 2026 starts on a Wednesday, so three blank Sunday-first cells lead.
	if !strings.Contains(view, "\n"+strings.Repeat(" ", 3*datePickerCellWidth)+" 01  02  03  04 \n") {
		t.Fatalf("first week not aligned to Wednesday:\n%s", view)
	}
	if !strings.Contains(view, " 26  27  28  29  30 \n") {
		t.Fatalf("view missing last week:\n%s", view)
	}
}

func TestDatePickerViewStartsWeekOnMonday(t *testing.T) {
	picker := datePicker{Time: time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC), weekStart: time.Monday}
	view := ansi.Strip(picker.View())

	if !strings.Contains(view, " Mo  Tu  We  Th  Fr  Sa  Su \n") {
		t.Fatalf("weekday headers do not start on Monday:\n%s", view)
	}
	// March 2026 starts on a Sunday: the last column of the first Monday-first week.
	if !strings.Contains(view, "\n"+strings.Repeat(" ", 6*datePickerCellWidth)+" 01 \n") {
		t.Fatalf("first week not aligned to Sunday:\n%s", view)
	}
	if !strings.Contains(view, " 30  31 \n") {
		t.Fatalf("view missing last week:\n%s", view)
	}
}

func TestDatePickerViewHighlightsSelectedDay(t *testing.T) {
	picker := datePicker{Time: time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC), Selected: true}
	picker.Focus()
	if !strings.Contains(picker.View(), datePickerFocusedStyle.Render(datePickerCell("15"))) {
		t.Fatal("focused picker does not highlight the selected day")
	}
	picker.Blur()
	if !strings.Contains(picker.View(), datePickerSelectedStyle.Render(datePickerCell("15"))) {
		t.Fatal("blurred picker does not mark the selected day")
	}
}

func TestDatePickerMove(t *testing.T) {
	picker := datePicker{Time: time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)}
	picker.Move(0, 7)
	if got := picker.Time.Format(time.DateOnly); got != "2026-02-07" {
		t.Fatalf("after +7 days = %s, want 2026-02-07", got)
	}
	picker.Move(-1, 0)
	if got := picker.Time.Format(time.DateOnly); got != "2026-01-07" {
		t.Fatalf("after -1 month = %s, want 2026-01-07", got)
	}
}

func TestDatePickerMoveClampsToMonthEnd(t *testing.T) {
	for _, tc := range []struct {
		name         string
		from         string
		months, days int
		want         string
	}{
		{"back to shorter month", "2026-03-31", -1, 0, "2026-02-28"},
		{"forward to shorter month", "2026-01-31", 1, 0, "2026-02-28"},
		{"leap year", "2028-01-31", 1, 0, "2028-02-29"},
		{"back to 30-day month", "2026-07-31", -1, 0, "2026-06-30"},
		{"across year end", "2026-12-31", 2, 0, "2027-02-28"},
		{"back across year start", "2026-01-31", -2, 0, "2025-11-30"},
		{"day exists in target month", "2026-01-28", 1, 0, "2026-02-28"},
		{"days still cross months", "2026-01-31", 0, 1, "2026-02-01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, err := time.Parse(time.DateOnly, tc.from)
			if err != nil {
				t.Fatal(err)
			}
			picker := datePicker{Time: from}
			picker.Move(tc.months, tc.days)
			if got := picker.Time.Format(time.DateOnly); got != tc.want {
				t.Fatalf("Move(%d, %d) from %s = %s, want %s", tc.months, tc.days, tc.from, got, tc.want)
			}
		})
	}
}

func TestDatePickerMoveIgnoresDaylightSavingGap(t *testing.T) {
	// Clocks skipped 00:00 to 01:00 on 2023-10-01 in Paraguay, so 00:30 on the
	// first of that month does not exist. Starting mid-month is deliberate: Move
	// must not compute its result by way of the first, which would normalize to
	// September 30 and end a day short. Moves that land on the gap itself are
	// avoided by newDatePicker, which keeps the time at noon UTC.
	location, err := time.LoadLocation("America/Asuncion")
	if err != nil {
		t.Fatal(err)
	}
	picker := datePicker{Time: time.Date(2023, 10, 15, 0, 30, 0, 0, location)}
	picker.Move(0, 1)
	if got := picker.Time.Format(time.DateOnly); got != "2023-10-16" {
		t.Fatalf("after +1 day = %s, want 2023-10-16", got)
	}
}

func TestUnsetDatePickerStartsAtNoonUTCToday(t *testing.T) {
	today := time.Now().Format(time.DateOnly)
	picker := newDatePicker(0, time.Sunday)
	if got, want := picker.Time.Format(time.DateTime+" MST"), today+" 12:00:00 UTC"; got != want {
		t.Fatalf("unset picker time = %s, want %s", got, want)
	}
	if picker.Selected {
		t.Fatal("unset picker is selected")
	}
}

func TestFormsUseConfiguredWeekStart(t *testing.T) {
	m := testModel()
	m.config.UI.WeekStart = config.Weekday(time.Monday)

	m.startCreateForm()
	if m.startPicker.weekStart != time.Monday || m.duePicker.weekStart != time.Monday {
		t.Fatalf("create pickers weekStart = %v/%v, want Monday", m.startPicker.weekStart, m.duePicker.weekStart)
	}

	m.startEditForm(toodledo.Task{ID: 1, Title: "task"})
	if m.startPicker.weekStart != time.Monday || m.duePicker.weekStart != time.Monday {
		t.Fatalf("edit pickers weekStart = %v/%v, want Monday", m.startPicker.weekStart, m.duePicker.weekStart)
	}
}
