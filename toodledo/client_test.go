package toodledo

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// wantTaskFields repeats the fields the application needs rather than using
// taskFields, so that dropping one there fails the tests.
const wantTaskFields = "priority,startdate,duedate,repeat,context,note,attachment"

func TestDoReturnsUnauthorizedError(t *testing.T) {
	server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorCode":2,"errorDesc":"Unauthorized"}`))
	}))

	client := NewClient("", "", "")
	client.HTTPClient = server.Client()

	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.do(req)
	if _, ok := errors.AsType[UnauthorizedError](err); !ok {
		t.Fatalf("error = %T %v, want UnauthorizedError", err, err)
	}
}

func TestRefreshTokenErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		wantSignIn bool
	}{
		{"invalid refresh HTTP 400", http.StatusBadRequest, `{"errorCode":102,"errorDesc":"Invalid refresh token"}`, true},
		{"invalid refresh HTTP 200", http.StatusOK, `{"errorCode":102,"errorDesc":"Invalid refresh token"}`, true},
		{"invalid client", http.StatusBadRequest, `{"errorCode":102,"errorDesc":"Invalid client credentials"}`, false},
		{"rate limited", http.StatusTooManyRequests, `{"errorCode":103,"errorDesc":"Too many token requests"}`, false},
		{"server error", http.StatusInternalServerError, "server unavailable", false},
		{"incomplete token", http.StatusOK, `{"access_token":"new"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "old-refresh" {
					t.Errorf("unexpected token request: %v", r.Form)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			client := NewClient("client-id", "client-secret", "")
			client.HTTPClient = server.Client()
			_, err := client.RefreshToken(t.Context(), "old-refresh")
			if err == nil {
				t.Fatal("RefreshToken() error = nil")
			}
			if got := errors.Is(err, ErrInvalidRefreshToken); got != tc.wantSignIn {
				t.Fatalf("requires sign-in = %v, want %v; error = %v", got, tc.wantSignIn, err)
			}
		})
	}
}

func TestAPIResponseErrorsRemainInspectable(t *testing.T) {
	const errorBody = `{"errorCode":999,"errorDesc":"Request rejected","ref":"task-ref"}`
	for _, tc := range []struct {
		name string
		body string
		call func(*Client) error
	}{
		{"toodledo contexts", "[" + errorBody + "]", func(c *Client) error {
			_, err := c.Contexts(t.Context())
			return err
		}},
		{"toodledo tasks", "[" + errorBody + "]", func(c *Client) error {
			_, err := c.Tasks(t.Context())
			return err
		}},
		{"toodledo tasks", `[{"num":1},` + errorBody + "]", func(c *Client) error {
			_, err := c.Tasks(t.Context())
			return err
		}},
		{"add task", "[" + errorBody + "]", func(c *Client) error {
			_, err := c.AddTask(t.Context(), Task{Title: "task"})
			return err
		}},
		{"edit task", "[" + errorBody + "]", func(c *Client) error {
			_, err := c.EditTask(t.Context(), Task{ID: 1, Title: "task"})
			return err
		}},
		{"complete task", "[" + errorBody + "]", func(c *Client) error {
			return c.CompleteTask(t.Context(), 1, time.Now())
		}},
		{"delete task", "[" + errorBody + "]", func(c *Client) error {
			return c.DeleteTask(t.Context(), 1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			client := NewClient("", "", "token")
			client.HTTPClient = server.Client()
			err := tc.call(client)
			var apiErr APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want wrapped APIError", err)
			}
			if want := (APIError{ErrorCode: 999, ErrorDesc: "Request rejected", Ref: "task-ref"}); apiErr != want {
				t.Fatalf("APIError = %+v, want %+v", apiErr, want)
			}
			if !strings.HasPrefix(err.Error(), tc.name+": ") {
				t.Fatalf("error lost operation context: %v", err)
			}
		})
	}
}

func TestAddTaskSendsFormFields(t *testing.T) {
	startDate := NoonUnix(time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC))
	dueDate := NoonUnix(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC))
	server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if got := r.FormValue("fields"); got != wantTaskFields {
			t.Errorf("fields = %q, want %q", got, wantTaskFields)
		}
		payload := r.FormValue("tasks")
		var tasks []map[string]any
		if err := json.Unmarshal([]byte(payload), &tasks); err != nil {
			t.Fatal(err)
		}
		if len(tasks) != 1 {
			t.Fatalf("tasks len = %d, want 1", len(tasks))
		}
		want := map[string]any{
			"title":     "new task",
			"note":      "new note",
			"priority":  float64(PriorityHigh),
			"startdate": float64(startDate),
			"duedate":   float64(dueDate),
			"context":   float64(20),
		}
		for field, value := range want {
			if tasks[0][field] != value {
				t.Fatalf("%s payload = %#v, want %#v", field, tasks[0][field], value)
			}
		}
		_, _ = io.WriteString(w, `[{"id":1,"title":"new task","note":"new note","priority":2,"startdate":0,"context":20}]`)
	}))

	client := NewClient("", "", "token")
	client.HTTPClient = server.Client()

	oldBaseURL := apiBaseURL
	apiBaseURL = server.URL
	defer func() { apiBaseURL = oldBaseURL }()

	_, err := client.AddTask(t.Context(), Task{
		Title: "new task", Note: "new note", Priority: PriorityHigh,
		StartDate: startDate, DueDate: dueDate, Context: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTasksSkipsSummaryAndDecodesFields(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != "/3/tasks/get.php" || query.Get("access_token") != "token" || query.Get("comp") != "0" || query.Get("fields") != wantTaskFields {
			t.Errorf("unexpected request: %s", r.URL)
		}
		_, _ = io.WriteString(w, `[{"num":2,"total":2},
			{"id":1,"title":"first","priority":3,"context":20,"repeat":"FREQ=DAILY","attachment":[{"kind":"note","name":"Plan"}]},
			{"id":2,"title":"second","priority":-1,"attachment":0}]`)
	})
	tasks, err := client.Tasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []Task{
		{ID: 1, Title: "first", Priority: PriorityTop, Context: 20, Repeat: "FREQ=DAILY", Attachment: []Attachment{{Kind: "note", Name: "Plan"}}},
		{ID: 2, Title: "second", Priority: PriorityNegative},
	}
	if !reflect.DeepEqual(tasks, want) {
		t.Fatalf("Tasks() = %+v, want %+v", tasks, want)
	}
}

func TestContextsDecodesResponse(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"id":10,"name":"Work"},{"id":20,"name":"Private"}]`)
	})
	contexts, err := client.Contexts(t.Context())
	if want := []Context{{ID: 10, Name: "Work"}, {ID: 20, Name: "Private"}}; err != nil || !slices.Equal(contexts, want) {
		t.Fatalf("Contexts() = %+v, %v, want %+v", contexts, err, want)
	}
}

func TestEditTaskSendsFormFieldsAndReturnsServerTask(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3/tasks/edit.php" || r.FormValue("fields") != wantTaskFields {
			t.Errorf("unexpected request: %s %v", r.URL.Path, r.Form)
		}
		var tasks []map[string]any
		if err := json.Unmarshal([]byte(r.FormValue("tasks")), &tasks); err != nil {
			t.Error(err)
		}
		// Cleared fields have to be sent too, or Toodledo keeps the old values.
		want := []map[string]any{{
			"id": float64(7), "title": "renamed", "note": "", "priority": float64(0),
			"startdate": float64(0), "duedate": float64(0), "context": float64(0),
		}}
		if !reflect.DeepEqual(tasks, want) {
			t.Errorf("tasks payload = %v, want %v", tasks, want)
		}
		_, _ = io.WriteString(w, `[{"id":7,"title":"renamed","modified":123}]`)
	})
	edited, err := client.EditTask(t.Context(), Task{ID: 7, Title: "renamed"})
	if err != nil || edited.ID != 7 || edited.Modified != 123 {
		t.Fatalf("EditTask() = %+v, %v", edited, err)
	}
}

func TestCompleteTaskReschedulesRepeatingTasks(t *testing.T) {
	completedAt := time.Date(2026, 11, 16, 23, 30, 0, 0, time.UTC)
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		var got []map[string]int64
		if err := json.Unmarshal([]byte(r.FormValue("tasks")), &got); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/3/tasks/edit.php" || r.FormValue("reschedule") != "1" ||
			len(got) != 1 || got[0]["id"] != 7 || got[0]["completed"] != NoonUnix(completedAt) {
			t.Errorf("request = %s %v, want task 7 completed at %d with reschedule", r.URL.Path, r.Form, NoonUnix(completedAt))
		}
		_, _ = io.WriteString(w, `[{"id":7}]`)
	})
	if err := client.CompleteTask(t.Context(), 7, completedAt); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteTaskSendsTaskID(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3/tasks/delete.php" || r.FormValue("tasks") != "[7]" {
			t.Errorf("unexpected request: %s %v", r.URL.Path, r.Form)
		}
		_, _ = io.WriteString(w, `[{"id":7}]`)
	})
	if err := client.DeleteTask(t.Context(), 7); err != nil {
		t.Fatal(err)
	}
}

func TestExchangeCodeAuthenticatesClient(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		if id != "client-id" || secret != "client-secret" || r.FormValue("grant_type") != "authorization_code" || r.FormValue("code") != "code" {
			t.Errorf("unexpected token request: %q %q %v", id, secret, r.Form)
		}
		_, _ = io.WriteString(w, `{"access_token":"access","refresh_token":"refresh","expires_in":7200}`)
	})
	token, err := client.ExchangeCode(t.Context(), "code")
	if want := (Token{AccessToken: "access", RefreshToken: "refresh", ExpiresIn: 7200}); err != nil || token != want {
		t.Fatalf("ExchangeCode() = %+v, %v, want %+v", token, err, want)
	}
}

func TestUnexpectedResponsesReturnErrors(t *testing.T) {
	calls := map[string]func(*Client) error{
		"contexts": func(c *Client) error { _, err := c.Contexts(t.Context()); return err },
		"tasks":    func(c *Client) error { _, err := c.Tasks(t.Context()); return err },
		"add":      func(c *Client) error { _, err := c.AddTask(t.Context(), Task{}); return err },
		"edit":     func(c *Client) error { _, err := c.EditTask(t.Context(), Task{}); return err },
		"complete": func(c *Client) error { return c.CompleteTask(t.Context(), 1, time.Now()) },
		"delete":   func(c *Client) error { return c.DeleteTask(t.Context(), 1) },
		"token":    func(c *Client) error { _, err := c.ExchangeCode(t.Context(), "code"); return err },
	}
	for _, tc := range []struct {
		name  string
		body  string
		calls []string
	}{
		{"not JSON", "<html>maintenance</html>", []string{"contexts", "tasks", "add", "edit", "complete", "delete", "token"}},
		{"wrong item type", `[{"num":1},"text"]`, []string{"contexts", "tasks"}},
		{"wrong task type", `["text"]`, []string{"add", "edit"}},
		{"empty", "[]", []string{"add", "edit"}},
	} {
		for _, name := range tc.calls {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				client := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
					_, _ = io.WriteString(w, tc.body)
				})
				if err := calls[name](client); err == nil {
					t.Fatalf("error = nil for response %q", tc.body)
				}
			})
		}
	}
}

// testClient returns a client whose API requests are all served by handler.
func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	client := NewClient("client-id", "client-secret", "token")
	client.HTTPClient = httptest.NewTestServer(t, handler).Client()
	return client
}
