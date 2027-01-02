package tui

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sgruendel/tuidledo/config"
	statepkg "github.com/sgruendel/tuidledo/state"
	"github.com/sgruendel/tuidledo/toodledo"
)

var (
	ctrlC     = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	ctrlS     = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	backspace = tea.KeyPressMsg{Code: tea.KeyBackspace}
)

func TestCreateFormSubmitsTask(t *testing.T) {
	for name, submit := range map[string]tea.KeyPressMsg{"ctrl+s": ctrlS, "enter in title": keyPress("enter")} {
		t.Run(name, func(t *testing.T) {
			m := apiTestModel(t)
			m = updateKey(t, m, "]") // Work
			m = updateKey(t, m, "n")
			m = updateRunes(t, m, "  new task ")
			m = updateKey(t, m, "tab")
			m = updateRunes(t, m, "new note")
			m = updateKey(t, m, "shift+tab")

			sent := mockTaskAPI(t, "/3/tasks/add.php", `[{"id":4,"title":"new task","note":"new note","priority":2,"context":10}]`)
			m = runCommand(t, m, submit)

			want := toodledo.Task{
				Title: "new task", Note: "new note", Priority: toodledo.PriorityHigh, Context: 10,
				StartDate: toodledo.NoonUnix(time.Now()),
			}
			assertSentTask(t, *sent, want)
			if m.state != stateTasks || m.message != "Created task" || m.titleInput.Value() != "" {
				t.Fatalf("after create state = %v, message = %q, title = %q", m.state, m.message, m.titleInput.Value())
			}
			if task := m.currentTask(); task == nil || task.ID != 4 {
				t.Fatalf("selected task = %+v, want created task", task)
			}
		})
	}
}

func TestCreateFormRejectsBlankTitle(t *testing.T) {
	for name, submit := range map[string]tea.KeyPressMsg{"ctrl+s": ctrlS, "enter": keyPress("enter")} {
		t.Run(name, func(t *testing.T) {
			m := updateKey(t, testModel(), "n")
			m = updateRunes(t, m, "   ")
			model, cmd := m.Update(submit)
			m = model.(Model)
			if cmd != nil || m.state != stateCreate || !strings.Contains(m.viewString(), "task title cannot be empty") {
				t.Fatalf("blank title was not rejected: %s", m.viewString())
			}
		})
	}
}

func TestEditFormSubmitsChanges(t *testing.T) {
	m := apiTestModel(t)
	m.tasks[0].Note = "old note"
	m.tasks[0].DueDate = toodledo.NoonUnix(time.Date(2026, 6, 23, 0, 0, 0, 0, time.UTC))
	m.tasks[0].StartDate = toodledo.NoonUnix(time.Date(2026, 6, 22, 0, 0, 0, 0, time.UTC))
	m.refreshVisible()
	m = selectFirstTask(t, m)
	m = updateKey(t, m, "enter")
	m = updateKey(t, m, "e")

	m = updateKey(t, m, "!")
	m = updateKey(t, m, "tab")
	m = updateRunes(t, m, " extended")
	m = updateKey(t, m, "tab")
	m = updateKey(t, m, "enter") // High to Top
	m = updateKey(t, m, "tab")
	m = updateKey(t, m, "j") // One week later
	m = updateKey(t, m, "tab")
	m = updateKey(t, m, "x")
	m = updateKey(t, m, "tab")
	m = updateKey(t, m, "enter") // Work to Private

	sent := mockTaskAPI(t, "/3/tasks/edit.php", `[{"id":1,"title":"from server","priority":3,"context":20}]`)
	m = runCommand(t, m, ctrlS)

	assertSentTask(t, *sent, toodledo.Task{
		ID: 1, Title: "first high!", Note: "old note extended", Priority: toodledo.PriorityTop, Context: 20,
		StartDate: toodledo.NoonUnix(time.Date(2026, 6, 29, 0, 0, 0, 0, time.UTC)),
	})
	if m.state != stateDetails || m.message != "Updated task" || m.editTaskID != 0 {
		t.Fatalf("after edit state = %v, message = %q, editTaskID = %d", m.state, m.message, m.editTaskID)
	}
	if view := m.viewString(); !strings.Contains(view, "from server") || !strings.Contains(view, "Context: Private") {
		t.Fatalf("details do not show the updated task: %s", view)
	}
}

func TestEditCommandReportsMissingTask(t *testing.T) {
	m := selectFirstTask(t, testModel())
	m.startEditForm(*m.currentTask())
	m.tasks = nil
	msg, ok := m.editCmd()().(editMsg)
	if !ok || msg.err == nil || !strings.Contains(msg.err.Error(), "task 1 not found") {
		t.Fatalf("edit of a missing task = %+v, want not found error", msg)
	}
}

func TestCompleteAndDeleteRemoveTaskAfterAPICall(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare string
		confirm string
		path    string
		message string
		check   func(t *testing.T, payload string)
	}{
		{"complete", "", "d", "/3/tasks/edit.php", "Completed task", func(t *testing.T, payload string) {
			assertSentTask(t, payload, toodledo.Task{ID: 1, Completed: toodledo.NoonUnix(time.Now())})
		}},
		{"delete", "D", "y", "/3/tasks/delete.php", "Deleted task", func(t *testing.T, payload string) {
			if payload != "[1]" {
				t.Fatalf("sent task IDs = %s, want [1]", payload)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := selectFirstTask(t, apiTestModel(t))
			if tc.prepare != "" {
				m = updateKey(t, m, tc.prepare)
				if view := m.viewString(); !strings.Contains(view, "Delete this task permanently?") || !strings.Contains(view, "first high") {
					t.Fatalf("confirmation does not name the task: %s", view)
				}
			}
			sent := mockTaskAPI(t, tc.path, `[{"id":1}]`)
			m = runCommand(t, m, keyPress(tc.confirm))
			tc.check(t, *sent)
			if m.message != tc.message || len(m.tasks) != 2 || m.taskByID(1) != nil {
				t.Fatalf("message = %q, tasks = %+v", m.message, m.tasks)
			}
		})
	}
}

func TestRefreshKeySyncsTasks(t *testing.T) {
	m := apiTestModel(t)
	mockAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/contexts/get.php") {
			_, _ = io.WriteString(w, `[{"id":20,"name":"Private"}]`)
			return
		}
		_, _ = io.WriteString(w, `[{"num":1},{"id":9,"title":"synced","priority":1,"context":20}]`)
	})
	m = runCommand(t, m, keyPress("r"))
	if m.message != "Synced 1 tasks" || !strings.Contains(m.viewString(), "synced") || m.contextName() != "Private" {
		t.Fatalf("refresh did not show synced tasks in the saved context: %s", m.viewString())
	}
}

func TestQuitKeysSaveContext(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state state
		key   tea.KeyPressMsg
	}{
		{"q from tasks", stateTasks, keyPress("q")},
		{"q while loading", stateLoading, keyPress("q")},
		{"q from error", stateError, keyPress("q")},
		{"ctrl+c from tasks", stateTasks, ctrlC},
		{"ctrl+c from details", stateDetails, ctrlC},
		{"ctrl+c from search", stateSearch, ctrlC},
		{"ctrl+c from create", stateCreate, ctrlC},
		{"ctrl+c from edit", stateEditTask, ctrlC},
		{"ctrl+c from delete", stateConfirmDelete, ctrlC},
		{"ctrl+c from help", stateHelp, ctrlC},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := apiTestModel(t)
			m.contextIndex = 1
			m.state = tc.state
			_, cmd := m.Update(tc.key)
			if cmd == nil {
				t.Fatal("key did not return a command")
			}
			if _, ok := cmd().(tea.QuitMsg); !ok {
				t.Fatal("key did not quit")
			}
			saved, err := statepkg.Load()
			if err != nil || saved.LastContextID != 10 || saved.RefreshToken != "old-refresh" {
				t.Fatalf("saved state = %+v, %v", saved, err)
			}
		})
	}
}

func TestQuitDuringSignInCancelsIt(t *testing.T) {
	m := apiTestModel(t)
	m.state = stateAuthorizing
	canceled := false
	m.authCancel = func() { canceled = true }
	_, cmd := m.Update(keyPress("q"))
	if cmd == nil || !canceled {
		t.Fatal("quitting left the sign-in running")
	}
}

func TestNewResolvesCredentials(t *testing.T) {
	isolateHome(t)
	t.Setenv("TOODLEDO_CLIENT_ID", "env-id")
	t.Setenv("TOODLEDO_CLIENT_SECRET", "env-secret")
	if m := New("", ""); m.clientID != "env-id" || m.clientSecret != "env-secret" || m.state != stateLoading {
		t.Fatalf("New() without embedded credentials = %q, %q, state %v", m.clientID, m.clientSecret, m.state)
	}
	if m := New("embedded-id", "embedded-secret"); m.clientID != "embedded-id" || m.clientSecret != "embedded-secret" {
		t.Fatalf("New() replaced embedded credentials with %q, %q", m.clientID, m.clientSecret)
	}
}

func TestInitWithoutCredentialsExplainsSetup(t *testing.T) {
	isolateHome(t)
	t.Setenv("TOODLEDO_CLIENT_ID", "")
	t.Setenv("TOODLEDO_CLIENT_SECRET", "")
	m := New("", "")
	if !strings.Contains(m.View().Content, "Starting tuidledo...") {
		t.Fatalf("initial view = %q", m.View().Content)
	}
	model, _ := m.Update(m.Init()())
	if view := model.(Model).viewString(); !strings.Contains(view, "TOODLEDO_CLIENT_ID") {
		t.Fatalf("missing credentials were not explained: %s", view)
	}
}

func TestNewReportsUnreadableFiles(t *testing.T) {
	for name, pathFunc := range map[string]func() (string, error){"config": config.Path, "state": statepkg.Path} {
		t.Run(name, func(t *testing.T) {
			isolateHome(t)
			path, err := pathFunc()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
				t.Fatal(err)
			}
			if m := New("id", "secret"); m.state != stateError || m.err == nil {
				t.Fatalf("state = %v, err = %v, want startup error", m.state, m.err)
			}
		})
	}
}

// apiTestModel combines the signed-in state of authTestModel, which also
// isolates the state file, with the tasks of testModel.
func apiTestModel(t *testing.T) Model {
	t.Helper()
	m, data := authTestModel(t), testModel()
	m.state, m.contexts, m.tasks = stateTasks, data.contexts, data.tasks
	m.refreshVisible()
	return m
}

func isolateHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(name, dir)
	}
}

// runCommand sends key, runs the resulting command and applies its message.
func runCommand(t *testing.T, m Model, key tea.KeyPressMsg) Model {
	t.Helper()
	model, cmd := m.Update(key)
	if cmd == nil {
		t.Fatalf("%s returned no command: %s", key, model.(Model).viewString())
	}
	model, _ = model.Update(cmd())
	m = model.(Model)
	if m.state == stateError {
		t.Fatalf("command failed: %v", m.err)
	}
	return m
}

// mockTaskAPI answers requests to path and records the submitted tasks field.
func mockTaskAPI(t *testing.T, path, response string) *string {
	t.Helper()
	var sent string
	mockAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			t.Errorf("request path = %s, want %s", r.URL.Path, path)
		}
		sent = r.FormValue("tasks")
		_, _ = io.WriteString(w, response)
	})
	return &sent
}

func assertSentTask(t *testing.T, payload string, want toodledo.Task) {
	t.Helper()
	var tasks []toodledo.Task
	if err := json.Unmarshal([]byte(payload), &tasks); err != nil {
		t.Fatalf("decode sent tasks %q: %v", payload, err)
	}
	if len(tasks) != 1 {
		t.Fatalf("sent %d tasks, want 1", len(tasks))
	}
	got := tasks[0]
	if got.ID != want.ID || got.Title != want.Title || got.Note != want.Note || got.Priority != want.Priority ||
		got.StartDate != want.StartDate || got.DueDate != want.DueDate || got.Context != want.Context || got.Completed != want.Completed {
		t.Fatalf("sent task = %+v, want %+v", got, want)
	}
}
