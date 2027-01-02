package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sgruendel/tuidledo/config"
	"github.com/sgruendel/tuidledo/toodledo"
)

func TestNavigationMovesCursor(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, "j")
	if m.cursor != 1 {
		t.Fatalf("cursor after j = %d, want 1", m.cursor)
	}
	m = updateKey(t, m, "k")
	if m.cursor != 0 {
		t.Fatalf("cursor after k = %d, want 0", m.cursor)
	}
	m = updateKey(t, m, "G")
	if m.cursor != len(m.rows)-1 {
		t.Fatalf("cursor after G = %d, want %d", m.cursor, len(m.rows)-1)
	}
	m = updateKey(t, m, "g")
	if m.cursor != 0 {
		t.Fatalf("cursor after g = %d, want 0", m.cursor)
	}
}

func TestTabJumpsPriorityGroups(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, "tab")
	if m.cursor != 3 {
		t.Fatalf("cursor after tab = %d, want medium header at 3", m.cursor)
	}
	m = updateKey(t, m, "shift+tab")
	if m.cursor != 0 {
		t.Fatalf("cursor after shift+tab = %d, want first high task at 0", m.cursor)
	}
}

func TestDotCommaJumpPriorityGroups(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, ".")
	if m.activePriority != 1 || m.cursor != 3 {
		t.Fatalf("after . priority=%d cursor=%d, want priority 1 cursor 3", m.activePriority, m.cursor)
	}
	m = updateKey(t, m, ",")
	if m.activePriority != 2 || m.cursor != 0 {
		t.Fatalf("after , priority=%d cursor=%d, want priority 2 cursor 0", m.activePriority, m.cursor)
	}
}

func TestHLFoldsActivePriorityGroup(t *testing.T) {
	m := testModel()
	m.activePriority = 2

	m = updateKey(t, m, "h")
	if !m.collapsedPriorities[2] {
		t.Fatal("priority 2 collapsed = false, want true")
	}
	if len(m.visible) != 1 || m.visible[0].Priority != 1 {
		t.Fatalf("visible after collapse = %#v, want only medium priority", m.visible)
	}
	if m.activePriority != 2 {
		t.Fatalf("activePriority after collapse = %d, want 2", m.activePriority)
	}

	m = updateKey(t, m, "l")
	if m.collapsedPriorities[2] {
		t.Fatal("priority 2 collapsed = true, want false")
	}
	if len(m.visible) != 3 {
		t.Fatalf("visible after expand = %d, want 3", len(m.visible))
	}
}

func TestEnterTogglesPriorityHeader(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, "enter")
	if !m.collapsedPriorities[2] {
		t.Fatal("priority 2 collapsed after enter = false, want true")
	}
	m = updateKey(t, m, "enter")
	if m.collapsedPriorities[2] {
		t.Fatal("priority 2 collapsed after second enter = true, want false")
	}
}

func TestTabVisitsCollapsedPriorityGroups(t *testing.T) {
	m := testModel()
	m.activePriority = 2
	m = updateKey(t, m, "h")
	m = updateKey(t, m, "tab")
	if m.activePriority != 1 {
		t.Fatalf("activePriority after tab = %d, want 1", m.activePriority)
	}
	m = updateKey(t, m, "shift+tab")
	if m.activePriority != 2 {
		t.Fatalf("activePriority after shift+tab = %d, want 2", m.activePriority)
	}
}

func TestBracketKeysSwitchContext(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, "]")
	if m.contextIndex != 1 {
		t.Fatalf("contextIndex after ] = %d, want 1", m.contextIndex)
	}
	if len(m.visible) != 2 {
		t.Fatalf("visible after context switch = %d, want 2", len(m.visible))
	}
	m = updateKey(t, m, "[")
	if m.contextIndex != 0 {
		t.Fatalf("contextIndex after [ = %d, want 0", m.contextIndex)
	}
}

func TestTaskViewShowsPriorityWarningForSingleContext(t *testing.T) {
	m := testModel()
	m.config = config.Config{MYN: config.MYNConfig{CriticalNowMaxTasks: 1, OpportunityNowMaxTasks: 20}}
	m.contextIndex = 1
	m.refreshVisible()

	view := m.taskView()
	if !strings.Contains(stripANSI(view), "High (warning: 2/1)") {
		t.Fatalf("taskView() missing single-context warning: %q", view)
	}
	if !strings.Contains(view, errorStyle.Render(" (warning: 2/1)")) {
		t.Fatalf("taskView() missing red warning: %q", view)
	}
}

func TestTaskViewUsesConfiguredPriorityLabels(t *testing.T) {
	m := testModel()
	m.config = config.Default()
	m.config.MYN.HighLabel = "Critical Now"
	m.config.MYN.MedLabel = "Opportunity Now"

	view := m.taskView()
	if !strings.Contains(view, "Critical Now") {
		t.Fatalf("taskView() missing configured high label: %q", view)
	}
	if !strings.Contains(view, "Opportunity Now") {
		t.Fatalf("taskView() missing configured med label: %q", view)
	}
}

func TestTaskViewFitsLongTitlesToWindowWidth(t *testing.T) {
	m := testModel()
	m.tasks[0].Title = strings.Repeat("long title ", 20)
	m.refreshVisible()

	model, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = model.(Model)
	line := taskLineContaining(t, m.taskView(), "long title")

	if got := lipgloss.Width(line); got != 80 {
		t.Fatalf("task line width = %d, want 80: %q", got, line)
	}
	if !strings.Contains(line, "...") {
		t.Fatalf("task line does not contain truncation marker: %q", line)
	}
}

func TestTaskViewCapsWidthAt140Columns(t *testing.T) {
	m := testModel()
	m.tasks[0].Title = strings.Repeat("wide title ", 20)
	m.width = 200
	m.refreshVisible()

	line := taskLineContaining(t, m.taskView(), "wide title")
	if got := lipgloss.Width(line); got != 140 {
		t.Fatalf("task line width = %d, want 140: %q", got, line)
	}
}

func TestDetailViewUsesConfiguredUrgencyLabel(t *testing.T) {
	m := testModel()
	m.config = config.Default()
	m.config.MYN.HighLabel = "Critical Now"
	m = selectFirstTask(t, m)
	m.state = stateDetails

	view := m.detailView()
	if !strings.Contains(view, "Urgency: Critical Now") {
		t.Fatalf("detailView() missing configured urgency label: %q", view)
	}
}

func TestDueDateStyleMarksPastDatesRed(t *testing.T) {
	base := lipgloss.NewStyle().Foreground(mochaText)
	past := toodledo.NoonUnix(time.Now().AddDate(0, 0, -1))
	today := toodledo.NoonUnix(time.Now())

	if got, want := dueDateStyle(past, base).GetForeground(), mochaRed; got != want {
		t.Fatalf("past due foreground = %v, want %v", got, want)
	}
	if got, want := dueDateStyle(today, base).GetForeground(), mochaText; got != want {
		t.Fatalf("today due foreground = %v, want %v", got, want)
	}
	if got, want := dueDateStyle(0, base).GetForeground(), mochaText; got != want {
		t.Fatalf("empty due foreground = %v, want %v", got, want)
	}
}

func TestTaskViewDoesNotShowPriorityWarningForAllContexts(t *testing.T) {
	m := testModel()
	m.config = config.Config{MYN: config.MYNConfig{CriticalNowMaxTasks: 1, OpportunityNowMaxTasks: 1}}
	m.contextIndex = 0
	m.refreshVisible()

	view := m.taskView()
	if strings.Contains(view, "warning:") {
		t.Fatalf("taskView() unexpectedly contained warning: %q", view)
	}
}

func TestSearchInputFiltersVisibleTasks(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, "/")
	m = updateRunes(t, m, "third")
	if len(m.visible) != 1 || m.visible[0].Title != "third medium" {
		t.Fatalf("visible after search = %#v", m.visible)
	}
	m = updateKey(t, m, "esc")
	if m.query != "" {
		t.Fatalf("query after esc = %q, want empty", m.query)
	}
}

func TestCreateInputAcceptsPastedRunesAndCancels(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, "n")
	m = updateRunes(t, m, "Pasted title")
	if m.titleInput.Value() != "Pasted title" {
		t.Fatalf("titleInput = %q, want pasted text", m.titleInput.Value())
	}
	m = updateKey(t, m, "esc")
	if m.state != stateTasks || m.titleInput.Value() != "" || m.noteInput.Value() != "" {
		t.Fatalf("after esc state=%v title=%q note=%q, want task state and empty create form", m.state, m.titleInput.Value(), m.noteInput.Value())
	}
}

func TestCreateFormTabSwitchesToNoteField(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, "n")
	if m.editField != editFieldTitle {
		t.Fatalf("editField after n = %v, want title", m.editField)
	}
	m = updateKey(t, m, "tab")
	if m.editField != editFieldNote {
		t.Fatalf("editField after tab = %v, want note", m.editField)
	}
	m = updateRunes(t, m, "task note")
	if m.noteInput.Value() != "task note" {
		t.Fatalf("noteInput = %q, want task note", m.noteInput.Value())
	}
	m = updateKey(t, m, "shift+tab")
	if m.editField != editFieldTitle {
		t.Fatalf("editField after shift+tab = %v, want title", m.editField)
	}
}

func TestCreateFormEnterOnNoteAddsNewline(t *testing.T) {
	m := testModel()

	m = updateKey(t, m, "n")
	m = updateKey(t, m, "tab")
	m = updateRunes(t, m, "line one")
	m = updateKey(t, m, "enter")
	m = updateRunes(t, m, "line two")
	if m.noteInput.Value() != "line one\nline two" {
		t.Fatalf("noteInput = %q, want multiline note", m.noteInput.Value())
	}
	if m.state != stateCreate {
		t.Fatalf("state after enter in note = %v, want stateCreate", m.state)
	}
}

func TestCreateViewUsesSelectedUrgencyLabel(t *testing.T) {
	m := testModel()
	m.config = config.Default()
	m.config.MYN.HighLabel = "Critical Now"
	m.startCreateForm()

	view := m.createView()
	if !strings.Contains(view, "Urgency: Critical Now") {
		t.Fatalf("createView() missing configured urgency label: %q", view)
	}
}

func TestNewTaskUsesSelectedUrgency(t *testing.T) {
	m := testModel()
	m.activePriority = 2

	task := m.newTask("new task", "new note", time.Date(2026, 6, 22, 9, 0, 0, 0, time.UTC))
	if task.Priority != 2 {
		t.Fatalf("new task priority = %d, want selected priority 2", task.Priority)
	}
}

func TestNewTaskDefaultsToMediumUrgencyWithoutSelection(t *testing.T) {
	m := testModel()
	m.tasks = nil
	m.refreshVisible()

	task := m.newTask("new task", "", time.Date(2026, 6, 22, 9, 0, 0, 0, time.UTC))
	if task.Priority != 1 {
		t.Fatalf("new task priority = %d, want default priority 1", task.Priority)
	}
}

func TestCreatedTaskValuesIncludeNote(t *testing.T) {
	m := testModel()
	m.startCreateForm()
	m.titleInput.SetValue("new task")
	m.noteInput.SetValue("new note")

	title, note, err := m.createdTaskValues()
	if err != nil {
		t.Fatal(err)
	}
	if title != "new task" || note != "new note" {
		t.Fatalf("createdTaskValues() = (%q, %q)", title, note)
	}
}

func TestCreateFormDefaultsStartDateToToday(t *testing.T) {
	m := testModel()
	m.startCreateForm()

	if !m.startPicker.Selected {
		t.Fatal("startPicker.Selected = false, want true")
	}
	if got, want := datePickerUnix(m.startPicker), toodledo.NoonUnix(time.Now()); got != want {
		t.Fatalf("start date = %d, want today %d", got, want)
	}
	if m.duePicker.Selected {
		t.Fatal("duePicker.Selected = true, want false")
	}
	if got := datePickerUnix(m.duePicker); got != 0 {
		t.Fatalf("due date = %d, want none", got)
	}
}

func TestCreateFormAllowsChangingStartDate(t *testing.T) {
	m := testModel()
	m.startCreateForm()
	m = updateKey(t, m, "shift+tab")
	m = updateKey(t, m, "shift+tab")
	if m.editField != editFieldStart {
		t.Fatalf("editField = %v, want start", m.editField)
	}

	before := datePickerUnix(m.startPicker)
	m = updateKey(t, m, "l")
	if got := datePickerUnix(m.startPicker); got <= before {
		t.Fatalf("start date after right = %d, want after %d", got, before)
	}
}

func TestCreateFormAllowsSelectingDueDate(t *testing.T) {
	m := testModel()
	m.startCreateForm()
	m = updateKey(t, m, "shift+tab")
	if m.editField != editFieldDue {
		t.Fatalf("editField = %v, want due", m.editField)
	}

	m = updateKey(t, m, "enter")
	if !m.duePicker.Selected {
		t.Fatal("duePicker.Selected = false, want true")
	}
	if got := datePickerUnix(m.duePicker); got == 0 {
		t.Fatal("due date = 0, want selected date")
	}
}

func TestCreateMsgSelectsCreatedTaskRow(t *testing.T) {
	m := testModel()

	model, _ := m.Update(createMsg{task: toodledo.Task{ID: 4, Title: "created medium", Priority: 1, Context: 20}})
	updated := model.(Model)

	if task := updated.currentTask(); task == nil || task.ID != 4 {
		t.Fatalf("currentTask after create = %#v, want created task 4", task)
	}
}

func TestEditFormInitializesFromDetails(t *testing.T) {
	m := testModel()
	m.tasks[0].Note = "old note"
	m.tasks[0].StartDate = toodledo.NoonUnix(time.Date(2026, 6, 22, 0, 0, 0, 0, time.UTC))
	m.tasks[0].DueDate = toodledo.NoonUnix(time.Date(2026, 6, 23, 0, 0, 0, 0, time.UTC))
	m.refreshVisible()
	m = selectFirstTask(t, m)

	m = updateKey(t, m, "enter")
	m = updateKey(t, m, "e")

	if m.state != stateEditTask {
		t.Fatalf("state after e = %v, want stateEditTask", m.state)
	}
	if m.editTaskID != 1 || m.titleInput.Value() != "first high" || m.noteInput.Value() != "old note" {
		t.Fatalf("edit form values: id=%d title=%q note=%q", m.editTaskID, m.titleInput.Value(), m.noteInput.Value())
	}
	if m.editPriority != 2 {
		t.Fatalf("editPriority = %d, want 2", m.editPriority)
	}
	if !m.startPicker.Selected || !m.duePicker.Selected {
		t.Fatalf("date pickers selected = start:%v due:%v, want both selected", m.startPicker.Selected, m.duePicker.Selected)
	}
	if got := datePickerUnix(m.startPicker); got != toodledo.NoonUnix(time.Date(2026, 6, 22, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("start date = %d", got)
	}
	if got := datePickerUnix(m.duePicker); got != toodledo.NoonUnix(time.Date(2026, 6, 23, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("due date = %d", got)
	}
	if m.editContext != 10 {
		t.Fatalf("editContext = %d, want 10", m.editContext)
	}
}

func TestEditFormPrioritySelection(t *testing.T) {
	m := testModel()
	m = selectFirstTask(t, m)
	m = updateKey(t, m, "enter")
	m = updateKey(t, m, "e")
	m.focusEditField(editFieldPriority)

	m = updateKey(t, m, "]")
	if m.editPriority != 3 {
		t.Fatalf("editPriority after ] = %d, want 3", m.editPriority)
	}
	m = updateKey(t, m, "]")
	if m.editPriority != 0 {
		t.Fatalf("editPriority after wrap = %d, want 0", m.editPriority)
	}
	m = updateKey(t, m, "[")
	if m.editPriority != 3 {
		t.Fatalf("editPriority after [ = %d, want 3", m.editPriority)
	}
}

func TestEditFormTabSwitchesFields(t *testing.T) {
	m := testModel()
	m = selectFirstTask(t, m)
	m = updateKey(t, m, "enter")
	m = updateKey(t, m, "e")

	m = updateKey(t, m, "tab")
	if m.editField != editFieldNote {
		t.Fatalf("editField after tab = %v, want note", m.editField)
	}
	m = updateKey(t, m, "shift+tab")
	if m.editField != editFieldTitle {
		t.Fatalf("editField after shift+tab = %v, want title", m.editField)
	}
}

func TestEditFormContextSelection(t *testing.T) {
	m := testModel()
	m = selectFirstTask(t, m)
	m = updateKey(t, m, "enter")
	m = updateKey(t, m, "e")
	m.focusEditField(editFieldContext)

	m = updateKey(t, m, "]")
	if m.editContext != 20 {
		t.Fatalf("editContext after ] = %d, want 20", m.editContext)
	}
	m = updateKey(t, m, "[")
	if m.editContext != 10 {
		t.Fatalf("editContext after [ = %d, want 10", m.editContext)
	}
}

func TestEditFormDatePickerSelection(t *testing.T) {
	m := testModel()
	m = selectFirstTask(t, m)
	m = updateKey(t, m, "enter")
	m = updateKey(t, m, "e")
	m.focusEditField(editFieldStart)

	m = updateKey(t, m, "x")
	if m.startPicker.Selected {
		t.Fatal("startPicker.Selected after x = true, want false")
	}
	m = updateKey(t, m, "enter")
	if !m.startPicker.Selected {
		t.Fatal("startPicker.Selected after enter = false, want true")
	}
	before := m.startPicker.Time
	m = updateKey(t, m, "l")
	if !m.startPicker.Time.After(before) {
		t.Fatalf("startPicker did not move forward: before=%v after=%v", before, m.startPicker.Time)
	}
}

func TestEditMsgUpdatesTask(t *testing.T) {
	m := testModel()

	model, _ := m.Update(editMsg{task: toodledo.Task{ID: 1, Title: "updated", Priority: 3, Context: 20, Note: "new note"}})
	updated := model.(Model)
	if updated.tasks[0].Title != "updated" || updated.tasks[0].Note != "new note" || updated.tasks[0].Context != 20 || updated.tasks[0].Priority != 3 {
		t.Fatalf("updated task = %#v", updated.tasks[0])
	}
}

func TestEditMsgSelectsUpdatedTaskRow(t *testing.T) {
	m := testModel()

	model, _ := m.Update(editMsg{task: toodledo.Task{ID: 3, Title: "updated medium", Priority: 1, Context: 20}})
	updated := model.(Model)

	if updated.state != stateDetails {
		t.Fatalf("state after edit = %v, want stateDetails", updated.state)
	}
	if task := updated.currentTask(); task == nil || task.ID != 3 {
		t.Fatalf("currentTask after edit = %#v, want task 3", task)
	}
}

func TestDatePickerUnix(t *testing.T) {
	date := time.Date(2026, 6, 22, 0, 0, 0, 0, time.UTC)
	picker := newDatePicker(toodledo.NoonUnix(date), time.Sunday)
	if got := datePickerUnix(picker); got != toodledo.NoonUnix(date) {
		t.Fatalf("datePickerUnix(selected) = %d", got)
	}
	picker.UnselectDate()
	if got := datePickerUnix(picker); got != 0 {
		t.Fatalf("datePickerUnix(unselected) = %d, want 0", got)
	}
}

func TestCompleteMsgRemovesTask(t *testing.T) {
	m := testModel()

	model, _ := m.Update(completeMsg{taskID: 1})
	updated := model.(Model)
	if len(updated.tasks) != 2 || updated.tasks[0].ID == 1 {
		t.Fatalf("tasks after complete = %#v", updated.tasks)
	}
	if updated.message != "Completed task" {
		t.Fatalf("message = %q, want Completed task", updated.message)
	}
}

func TestDeleteMsgRemovesTask(t *testing.T) {
	m := testModel()

	model, _ := m.Update(deleteMsg{taskID: 1})
	updated := model.(Model)
	if len(updated.tasks) != 2 || updated.tasks[0].ID == 1 {
		t.Fatalf("tasks after delete = %#v", updated.tasks)
	}
	if updated.message != "Deleted task" {
		t.Fatalf("message = %q, want Deleted task", updated.message)
	}
}

func TestDeleteKeyOpensConfirmation(t *testing.T) {
	m := testModel()
	m = selectFirstTask(t, m)

	m = updateKey(t, m, "D")
	if m.state != stateConfirmDelete {
		t.Fatalf("state after D = %v, want stateConfirmDelete", m.state)
	}
	if m.deleteTaskID != 1 {
		t.Fatalf("deleteTaskID = %d, want 1", m.deleteTaskID)
	}
}

func TestDeleteConfirmationCancel(t *testing.T) {
	m := testModel()
	m = selectFirstTask(t, m)
	m = updateKey(t, m, "D")
	m = updateKey(t, m, "n")

	if m.state != stateTasks {
		t.Fatalf("state after n = %v, want stateTasks", m.state)
	}
	if m.deleteTaskID != 0 {
		t.Fatalf("deleteTaskID = %d, want 0", m.deleteTaskID)
	}
	if len(m.tasks) != 3 {
		t.Fatalf("tasks after cancel = %d, want 3", len(m.tasks))
	}
}

func TestDeleteConfirmationConfirmReturnsCommand(t *testing.T) {
	m := testModel()
	m = selectFirstTask(t, m)
	m = updateKey(t, m, "D")

	msg := keyPress("y")
	model, cmd := m.Update(msg)
	updated := model.(Model)
	if updated.state != stateTasks {
		t.Fatalf("state after y = %v, want stateTasks", updated.state)
	}
	if updated.deleteTaskID != 0 {
		t.Fatalf("deleteTaskID = %d, want 0", updated.deleteTaskID)
	}
	if cmd == nil {
		t.Fatal("cmd after y = nil, want delete command")
	}
}

func TestLinkURLs(t *testing.T) {
	t.Setenv("TMUX", "")
	got := linkURLs("See https://example.com/test.")
	want := "See \x1b]8;;https://example.com/test\x1b\\https://example.com/test\x1b]8;;\x1b\\."
	if got != want {
		t.Fatalf("linkURLs() = %q, want %q", got, want)
	}
}

func TestSearchTreatsShortcutKeysAsText(t *testing.T) {
	m := updateKey(t, testModel(), "/")
	for _, key := range []string{"q", "d", "ü"} {
		m = updateKey(t, m, key)
	}
	if m.state != stateSearch || m.query != "qdü" {
		t.Fatalf("state = %v, query = %q, want search for qdü", m.state, m.query)
	}
	model, _ := m.Update(backspace)
	m = model.(Model)
	if m.query != "qd" {
		t.Fatalf("query after backspace = %q, want qd", m.query)
	}
	if view := m.viewString(); !strings.Contains(view, "/qd") || !strings.Contains(view, "No visible MYN tasks.") {
		t.Fatalf("search view lacks query or empty message: %s", view)
	}
}

func TestSearchEnterKeepsFilterUntilEscape(t *testing.T) {
	m := updateKey(t, testModel(), "/")
	m = updateRunes(t, m, "third")
	m = updateKey(t, m, "enter")
	if m.state != stateTasks || len(m.visible) != 1 {
		t.Fatalf("after enter state = %v, visible = %d, want filtered list", m.state, len(m.visible))
	}
	m = updateKey(t, m, "esc")
	if m.query != "" || len(m.visible) != 3 {
		t.Fatalf("after esc query = %q, visible = %d, want all tasks", m.query, len(m.visible))
	}
}

func TestHelpReturnsToPreviousView(t *testing.T) {
	m := updateKey(t, selectFirstTask(t, testModel()), "enter")
	m = updateKey(t, m, "?")
	if !strings.Contains(m.viewString(), "collapse/expand active urgency zone") {
		t.Fatalf("? did not show help: %s", m.viewString())
	}
	m = updateKey(t, m, "esc")
	if m.state != stateDetails {
		t.Fatalf("state after help = %v, want details", m.state)
	}
	m = updateKey(t, m, "q")
	if m.state != stateTasks {
		t.Fatalf("state after q in details = %v, want tasks", m.state)
	}
}

func TestDetailViewShowsTaskFields(t *testing.T) {
	m := testModel()
	m.tasks[0].Repeat = "FREQ=WEEKLY"
	m.tasks[0].DueDate = toodledo.NoonUnix(time.Now().AddDate(0, 0, 1))
	m.tasks[0].Attachment = []toodledo.Attachment{{Kind: "note", Name: "Plan"}, {Kind: "file"}}
	m.refreshVisible()
	m = updateKey(t, selectFirstTask(t, m), "enter")

	view := stripANSI(m.viewString())
	for _, want := range []string{
		"first high", "Note:\n-\n", "Urgency: High", "Start: -", "Due: tomorrow",
		"Repeat: weekly", "Context: Work", "note: Plan\nfile: -",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("details lack %q: %s", want, view)
		}
	}
}

func TestContextNameByID(t *testing.T) {
	m := testModel()
	for id, want := range map[int64]string{0: "None", 20: "Private", 99: "Unknown"} {
		if got := m.contextNameByID(id); got != want {
			t.Errorf("contextNameByID(%d) = %q, want %q", id, got, want)
		}
	}
}

func TestEditViewMarksFocusedField(t *testing.T) {
	m := updateKey(t, selectFirstTask(t, testModel()), "enter")
	m = updateKey(t, m, "e")
	marked := map[editField]string{
		editFieldPriority: "Urgency\n> High",
		editFieldStart:    "Start\n> (unset)",
		editFieldDue:      "Due\n> (unset)",
		editFieldContext:  "Context\n> Work",
	}
	for focused := range marked {
		m.focusEditField(focused)
		view := stripANSI(m.viewString())
		for field, text := range marked {
			if got, want := strings.Contains(view, text), field == focused; got != want {
				t.Errorf("focus %v: view marks %q = %v, want %v", focused, text, got, want)
			}
		}
	}
}

func TestDatePickerKeysMoveDate(t *testing.T) {
	start := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	for key, want := range map[string]time.Time{
		"h": start.AddDate(0, 0, -1),
		"l": start.AddDate(0, 0, 1),
		"j": start.AddDate(0, 0, 7),
		"k": start.AddDate(0, 0, -7),
		"H": time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC),
		"L": time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC),
	} {
		t.Run(key, func(t *testing.T) {
			m := testModel()
			m.startCreateForm()
			m.duePicker = newDatePicker(toodledo.NoonUnix(start), time.Sunday)
			m.focusCreateField(editFieldDue)
			m = updateKey(t, m, key)
			if got := datePickerUnix(m.duePicker); got != toodledo.NoonUnix(want) {
				t.Fatalf("due date = %v, want %v", time.Unix(got, 0).UTC(), want)
			}
		})
	}
}

func testModel() Model {
	m := Model{
		state: stateTasks,
		contexts: []toodledo.Context{
			{ID: 10, Name: "Work"},
			{ID: 20, Name: "Private"},
		},
		tasks: []toodledo.Task{
			{ID: 1, Title: "first high", Priority: 2, Context: 10},
			{ID: 2, Title: "second high", Priority: 2, Context: 10},
			{ID: 3, Title: "third medium", Priority: 1, Context: 20},
		},
	}
	m.refreshVisible()
	return m
}

func selectFirstTask(t *testing.T, m Model) Model {
	t.Helper()
	if task := m.currentTask(); task != nil {
		return m
	}
	return updateKey(t, m, "j")
}

func updateKey(t *testing.T, m Model, key string) Model {
	t.Helper()
	model, _ := m.Update(keyPress(key))
	updatedModel, ok := model.(Model)
	if !ok {
		t.Fatalf("updated model type = %T, want app.Model", model)
	}
	return updatedModel
}

func updateRunes(t *testing.T, m Model, value string) Model {
	t.Helper()
	model, _ := m.Update(tea.PasteMsg{Content: value})
	updatedModel, ok := model.(Model)
	if !ok {
		t.Fatalf("updated model type = %T, want app.Model", model)
	}
	return updatedModel
}

func keyPress(key string) tea.KeyPressMsg {
	switch key {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	default:
		runes := []rune(key)
		if len(runes) == 0 {
			return tea.KeyPressMsg{}
		}
		code := runes[0]
		if len(runes) == 1 && code >= 'A' && code <= 'Z' {
			return tea.KeyPressMsg{Code: code + ('a' - 'A'), ShiftedCode: code, Text: key, Mod: tea.ModShift}
		}
		return tea.KeyPressMsg{Code: code, Text: key}
	}
}

func stripANSI(value string) string {
	return ansiRE.ReplaceAllString(value, "")
}

func taskLineContaining(t *testing.T, view, value string) string {
	t.Helper()
	for line := range strings.SplitSeq(view, "\n") {
		if strings.Contains(line, value) {
			return line
		}
	}
	t.Fatalf("taskView() has no line containing %q: %q", value, view)
	return ""
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)
