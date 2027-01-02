package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sgruendel/tuidledo/config"
	"github.com/sgruendel/tuidledo/myn"
	statepkg "github.com/sgruendel/tuidledo/state"
	"github.com/sgruendel/tuidledo/toodledo"
)

type state int

const (
	stateLoading state = iota
	stateAuthorizing
	stateTasks
	stateDetails
	stateSearch
	stateCreate
	stateEditTask
	stateConfirmDelete
	stateHelp
	stateError
)

// signInError keeps a failed sign-in attempt distinct from an expired session.
type signInError struct{ err error }

func (e signInError) Error() string { return "Sign-in failed: " + e.err.Error() }
func (e signInError) Unwrap() error { return e.err }

type authStartedMsg struct {
	session *toodledo.AuthSession
	err     error
}

type authMsg struct {
	st  statepkg.State
	err error
}

type authCodeWaiter interface {
	Wait(context.Context) (toodledo.AuthResult, error)
}

type syncMsg struct {
	contexts []toodledo.Context
	tasks    []toodledo.Task
	st       statepkg.State
	err      error
}

type completeMsg struct {
	taskID int64
	st     statepkg.State
	err    error
}

type deleteMsg struct {
	taskID int64
	st     statepkg.State
	err    error
}

type createMsg struct {
	task toodledo.Task
	st   statepkg.State
	err  error
}

type editMsg struct {
	task toodledo.Task
	st   statepkg.State
	err  error
}

type editField int

const (
	editFieldTitle editField = iota
	editFieldNote
	editFieldPriority
	editFieldStart
	editFieldDue
	editFieldContext
	editFieldCount
)

type listRow struct {
	priority toodledo.Priority
	task     *toodledo.Task
}

const (
	taskCursorWidth      = 2
	taskListFixedWidth   = taskCursorWidth + 2 + 10 + 2 + 10 + 2 + 18
	defaultTaskListWidth = 92
	maxTaskListWidth     = 140
)

// Model is the Bubble Tea application model.
type Model struct {
	clientID            string
	clientSecret        string
	config              config.Config
	st                  statepkg.State
	client              *toodledo.Client
	state               state
	previous            state
	errorReturn         state
	message             string
	err                 error
	authSession         *toodledo.AuthSession
	authCancel          context.CancelFunc
	contexts            []toodledo.Context
	contextIndex        int
	tasks               []toodledo.Task
	visible             []toodledo.Task
	rows                []listRow
	cursor              int
	activePriority      toodledo.Priority
	collapsedPriorities map[toodledo.Priority]bool
	query               string
	editTaskID          int64
	editField           editField
	titleInput          textinput.Model
	noteInput           textarea.Model
	editPriority        toodledo.Priority
	startPicker         datePicker
	duePicker           datePicker
	editContext         int64
	deleteTaskID        int64
	width               int
	height              int
}

type priorityWarning struct {
	count int
	max   int
}

// New returns an initialized application model.
func New(clientID, clientSecret string) Model {
	appConfig, configErr := config.Load()
	st, err := statepkg.Load()
	if clientID == "" {
		clientID = os.Getenv("TOODLEDO_CLIENT_ID")
	}
	if clientSecret == "" {
		clientSecret = os.Getenv("TOODLEDO_CLIENT_SECRET")
	}
	m := Model{config: appConfig, st: st, state: stateLoading, message: "Starting tuidledo..."}
	if configErr != nil {
		m.state = stateError
		m.err = configErr
		return m
	}
	if err != nil {
		m.state = stateError
		m.err = err
		return m
	}
	m.clientID = clientID
	m.clientSecret = clientSecret
	m.client = toodledo.NewClient(clientID, clientSecret, st.AccessToken)
	return m
}

// Init returns the initial Bubble Tea command.
func (m Model) Init() tea.Cmd {
	return m.startupCmd()
}

// Update handles a Bubble Tea message and returns the updated model and command.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case authStartedMsg:
		if msg.err != nil {
			m.showError(signInError{msg.err}, stateTasks)
			return m, nil
		}
		m.authSession = msg.session
		m.state = stateAuthorizing
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		m.authCancel = cancel
		return m, m.authorizeCmd(ctx, msg.session)
	case authMsg:
		if m.authCancel != nil {
			m.authCancel()
		}
		m.authCancel = nil
		m.authSession = nil
		if msg.err != nil {
			m.showError(signInError{msg.err}, stateTasks)
			return m, nil
		}
		m.applyState(msg.st)
		m.err = nil
		m.state = stateLoading
		m.message = "Signed in. Refreshing tasks..."
		return m, m.syncCmd()
	case syncMsg:
		m.applyState(msg.st)
		if msg.err != nil {
			m.showError(msg.err, stateTasks)
			return m, nil
		}
		m.contexts = msg.contexts
		m.tasks = msg.tasks
		m.restoreContext()
		m.state = stateTasks
		m.message = fmt.Sprintf("Synced %d tasks", len(msg.tasks))
		m.refreshVisible()
		return m, nil
	case completeMsg:
		m.applyState(msg.st)
		if msg.err != nil {
			m.showError(msg.err, m.taskErrorReturn())
			return m, nil
		}
		m.removeTask(msg.taskID)
		m.message = "Completed task"
		m.refreshVisible()
		return m, nil
	case deleteMsg:
		m.applyState(msg.st)
		if msg.err != nil {
			m.showError(msg.err, m.taskErrorReturn())
			return m, nil
		}
		m.removeTask(msg.taskID)
		m.message = "Deleted task"
		m.refreshVisible()
		return m, nil
	case createMsg:
		m.applyState(msg.st)
		if msg.err != nil {
			m.showError(msg.err, stateCreate)
			return m, nil
		}
		m.tasks = append(m.tasks, msg.task)
		m.clearCreateForm()
		m.state = stateTasks
		m.message = "Created task"
		m.refreshVisible()
		m.selectTaskByID(msg.task.ID)
		return m, nil
	case editMsg:
		m.applyState(msg.st)
		if msg.err != nil {
			m.showError(msg.err, stateEditTask)
			return m, nil
		}
		m.updateTask(msg.task)
		m.state = stateDetails
		m.message = "Updated task"
		m.clearEditForm()
		m.refreshVisible()
		m.selectTaskByID(msg.task.ID)
		return m, nil
	case tea.PasteMsg:
		return m.handlePaste(msg)
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// View returns the current Bubble Tea view.
func (m Model) View() tea.View {
	return tea.NewView(m.viewString())
}

func (m Model) viewString() string {
	if m.state == stateAuthorizing {
		return titleStyle.Render("tuidledo") + "\n\nOpen this URL in your browser and approve access:\n\n" +
			m.authSession.AuthURL + "\n\nWaiting for browser callback...\n\nq quit\n"
	}
	if m.state == stateLoading {
		return titleStyle.Render("tuidledo") + "\n\n" + m.message + "\n"
	}
	if m.state == stateError {
		message := m.err.Error()
		help := "q quit | r retry | a sign in again"
		if requiresSignIn(m.err) {
			message = "Your Toodledo session needs authorization. Sign in again to continue.\n\n" + message
			help = "q quit | r sign in again"
		}
		return titleStyle.Render("tuidledo") + "\n\n" + errorStyle.Render(message) + "\n\n" + help + " | esc back | ? help\n"
	}
	if m.state == stateHelp {
		return m.helpView()
	}
	if m.state == stateDetails {
		return m.detailView()
	}
	if m.state == stateCreate {
		return m.createView()
	}
	if m.state == stateEditTask {
		return m.editView()
	}
	if m.state == stateConfirmDelete {
		return m.confirmDeleteView()
	}
	return m.taskView()
}

func (m Model) handlePaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	if m.state == stateSearch {
		m.query += msg.Content
		m.refreshVisible()
		return m, nil
	}
	if m.state == stateCreate {
		return m.updateFocusedCreateInput(msg)
	}
	if m.state == stateEditTask {
		return m.updateFocusedEditInput(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.state == stateLoading || m.state == stateAuthorizing {
		if key == "q" || key == "ctrl+c" {
			return m, m.quitCmd()
		}
		return m, nil
	}
	if m.state == stateError {
		switch key {
		case "q", "ctrl+c":
			return m, m.quitCmd()
		case "esc":
			switch m.errorReturn {
			case stateCreate, stateEditTask, stateDetails:
				m.state = m.errorReturn
			default:
				m.state = stateTasks
			}
			m.err = nil
			m.message = ""
			return m, nil
		case "?":
			m.previous = stateError
			m.state = stateHelp
			return m, nil
		case "a", "r":
			m.state = stateLoading
			var signInFailure signInError
			if key == "a" || requiresSignIn(m.err) || errors.As(m.err, &signInFailure) {
				m.message = "Starting sign-in..."
				return m, m.startAuthCmd()
			}
			m.message = "Retrying..."
			return m, m.startupCmd()
		}
		return m, nil
	}
	if m.state == stateHelp {
		switch key {
		case "esc", "q", "?":
			m.state = m.previous
		case "ctrl+c":
			return m, m.quitCmd()
		}
		return m, nil
	}
	if m.state == stateSearch {
		switch key {
		case "esc":
			m.query = ""
			m.state = stateTasks
			m.refreshVisible()
			return m, nil
		case "enter":
			m.state = stateTasks
			m.refreshVisible()
			return m, nil
		case "backspace", "ctrl+h":
			if len(m.query) > 0 {
				m.query = trimLastRune(m.query)
				m.refreshVisible()
			}
			return m, nil
		case "ctrl+c":
			return m, m.quitCmd()
		default:
			if text := msg.Key().Text; text != "" {
				m.query += text
				m.refreshVisible()
			}
			return m, nil
		}
	}
	if m.state == stateCreate {
		switch key {
		case "esc":
			m.message = ""
			m.clearCreateForm()
			m.state = stateTasks
			return m, nil
		case "ctrl+c":
			return m, m.quitCmd()
		case "tab":
			m.focusCreateField(m.nextCreateField(1))
			return m, nil
		case "shift+tab":
			m.focusCreateField(m.nextCreateField(-1))
			return m, nil
		case "enter":
			if m.editField == editFieldNote {
				return m.updateFocusedCreateInput(msg)
			}
			if m.editField == editFieldStart || m.editField == editFieldDue {
				m.selectFocusedDate()
				return m, nil
			}
			title, note, err := m.createdTaskValues()
			if err != nil {
				m.message = err.Error()
				return m, nil
			}
			m.message = "Creating task..."
			return m, m.createCmd(title, note)
		case "ctrl+s":
			title, note, err := m.createdTaskValues()
			if err != nil {
				m.message = err.Error()
				return m, nil
			}
			m.message = "Creating task..."
			return m, m.createCmd(title, note)
		case "h", "left", "l", "right", "j", "down", "k", "up", "H", "L", "x":
			if m.editField == editFieldStart || m.editField == editFieldDue {
				m.updateFocusedDatePicker(key)
				return m, nil
			}
		}
		return m.updateFocusedCreateInput(msg)
	}
	if m.state == stateEditTask {
		switch key {
		case "esc":
			m.message = ""
			m.clearEditForm()
			m.state = stateDetails
			return m, nil
		case "ctrl+c":
			return m, m.quitCmd()
		case "tab":
			m.focusEditField((m.editField + 1) % editFieldCount)
			return m, nil
		case "shift+tab":
			m.focusEditField((m.editField + editFieldCount - 1) % editFieldCount)
			return m, nil
		case "enter":
			if m.editField == editFieldPriority {
				m.nextEditPriority()
				return m, nil
			}
			if m.editField == editFieldStart || m.editField == editFieldDue {
				m.selectFocusedDate()
				return m, nil
			}
			if m.editField == editFieldContext {
				m.nextEditContext()
				return m, nil
			}
		case "[":
			if m.editField == editFieldPriority {
				m.prevEditPriority()
				return m, nil
			}
			if m.editField == editFieldContext {
				m.prevEditContext()
				return m, nil
			}
		case "]":
			if m.editField == editFieldPriority {
				m.nextEditPriority()
				return m, nil
			}
			if m.editField == editFieldContext {
				m.nextEditContext()
				return m, nil
			}
		case "ctrl+s":
			if _, err := m.editedTask(time.Now()); err != nil {
				m.message = err.Error()
				return m, nil
			}
			m.message = "Updating task..."
			return m, m.editCmd()
		case "h", "left", "l", "right", "j", "down", "k", "up", "H", "L", "x":
			if m.editField == editFieldStart || m.editField == editFieldDue {
				m.updateFocusedDatePicker(key)
				return m, nil
			}
		}
		return m.updateFocusedEditInput(msg)
	}
	if m.state == stateConfirmDelete {
		switch key {
		case "y", "Y":
			if m.deleteTaskID == 0 {
				m.state = stateTasks
				return m, nil
			}
			taskID := m.deleteTaskID
			m.deleteTaskID = 0
			m.state = stateTasks
			m.message = "Deleting task..."
			return m, m.deleteCmd(taskID)
		case "n", "N", "esc", "q":
			m.deleteTaskID = 0
			m.state = stateTasks
			m.message = "Delete cancelled"
			return m, nil
		case "ctrl+c":
			return m, m.quitCmd()
		}
		return m, nil
	}

	switch key {
	case "ctrl+c":
		return m, m.quitCmd()
	case "q":
		if m.state == stateTasks || m.state == stateError {
			return m, m.quitCmd()
		}
		m.state = stateTasks
		return m, nil
	case "esc":
		m.state = stateTasks
		if m.query != "" {
			m.query = ""
			m.refreshVisible()
		}
		return m, nil
	case "?":
		m.previous = m.state
		m.state = stateHelp
		return m, nil
	case "r":
		m.state = stateLoading
		m.message = "Refreshing tasks..."
		return m, m.syncCmd()
	case "j", "down":
		if m.cursor < len(m.rows)-1 {
			m.cursor++
			m.updateActivePriorityFromCursor()
		}
	case "k", "up":
		if m.cursor > 0 {
			m.cursor--
			m.updateActivePriorityFromCursor()
		}
	case "g", "home":
		m.cursor = 0
		m.updateActivePriorityFromCursor()
	case "G", "end":
		if len(m.rows) > 0 {
			m.cursor = len(m.rows) - 1
			m.updateActivePriorityFromCursor()
		}
	case "tab", ".":
		m.nextPriority()
	case "shift+tab", ",":
		m.prevPriority()
	case "h", "left":
		m.setActivePriorityCollapsed(true)
	case "l", "right":
		m.setActivePriorityCollapsed(false)
	case "]":
		m.nextContext()
	case "[":
		m.prevContext()
	case "/":
		m.state = stateSearch
	case "n":
		m.startCreateForm()
		return m, m.titleInput.Focus()
	case "enter":
		if m.currentTask() != nil {
			m.state = stateDetails
		} else if len(m.rows) > 0 {
			m.toggleActivePriority()
		}
	case "e":
		if m.state == stateDetails {
			task := m.currentTask()
			if task == nil {
				return m, nil
			}
			m.startEditForm(*task)
			return m, m.titleInput.Focus()
		}
	case "d":
		if task := m.currentTask(); task != nil {
			m.message = "Completing task..."
			return m, m.completeCmd(task.ID)
		}
	case "D":
		if task := m.currentTask(); task != nil {
			m.deleteTaskID = task.ID
			m.state = stateConfirmDelete
		}
	}
	return m, nil
}

func (m Model) startupCmd() tea.Cmd {
	return func() tea.Msg {
		if m.clientID == "" || m.clientSecret == "" {
			return syncMsg{err: fmt.Errorf("set TOODLEDO_CLIENT_ID and TOODLEDO_CLIENT_SECRET, then register redirect URI http://127.0.0.1:8765/callback")}
		}
		if m.st.AccessToken == "" && m.st.RefreshToken == "" {
			return m.startAuthCmd()()
		}
		return m.syncCmd()()
	}
}

func requiresSignIn(err error) bool {
	var signInFailure signInError
	if errors.As(err, &signInFailure) {
		return false
	}
	var unauthorized toodledo.UnauthorizedError
	return errors.Is(err, toodledo.ErrInvalidRefreshToken) || errors.As(err, &unauthorized)
}

func (m *Model) showError(err error, returnTo state) {
	m.err = err
	m.errorReturn = returnTo
	m.state = stateError
}

func (m Model) taskErrorReturn() state {
	if m.state == stateDetails {
		return stateDetails
	}
	return stateTasks
}

func (m Model) startAuthCmd() tea.Cmd {
	return func() tea.Msg {
		if m.clientID == "" || m.clientSecret == "" {
			return authStartedMsg{err: errors.New("set TOODLEDO_CLIENT_ID and TOODLEDO_CLIENT_SECRET, then restart tuidledo before signing in")}
		}
		session, err := toodledo.StartAuthCode(m.clientID)
		return authStartedMsg{session: session, err: err}
	}
}

func (m Model) authorizeCmd(ctx context.Context, session authCodeWaiter) tea.Cmd {
	return func() tea.Msg {
		result, err := session.Wait(ctx)
		if err != nil {
			return authMsg{err: fmt.Errorf("waiting for browser authorization: %w", err)}
		}
		client := toodledo.NewClient(m.clientID, m.clientSecret, "")
		token, err := client.ExchangeCode(ctx, result.Code)
		if err != nil {
			var apiErr toodledo.APIError
			var unauthorized toodledo.UnauthorizedError
			if errors.As(err, &unauthorized) || (errors.As(err, &apiErr) && apiErr.ErrorCode == 102) {
				return authMsg{err: fmt.Errorf("authorization code exchange rejected; check TOODLEDO_CLIENT_ID, TOODLEDO_CLIENT_SECRET and the registered redirect URI, then restart tuidledo: %w", err)}
			}
			return authMsg{err: fmt.Errorf("exchange authorization code: %w", err)}
		}
		st, err := saveToken(m.st, token)
		if err != nil {
			return authMsg{err: fmt.Errorf("save sign-in credentials: %w", err)}
		}
		return authMsg{st: st}
	}
}

func (m Model) syncCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var contexts []toodledo.Context
		var tasks []toodledo.Task
		st, _, err := m.refreshAndRetry(ctx, func(client *toodledo.Client) error {
			var err error
			contexts, tasks, err = fetchAll(ctx, client)
			return err
		})
		return syncMsg{contexts: contexts, tasks: tasks, st: st, err: err}
	}
}

func (m Model) completeCmd(taskID int64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, _, err := m.refreshAndRetry(ctx, func(client *toodledo.Client) error {
			return client.CompleteTask(ctx, taskID, time.Now())
		})
		return completeMsg{taskID: taskID, st: st, err: err}
	}
}

func (m Model) deleteCmd(taskID int64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, _, err := m.refreshAndRetry(ctx, func(client *toodledo.Client) error {
			return client.DeleteTask(ctx, taskID)
		})
		return deleteMsg{taskID: taskID, st: st, err: err}
	}
}

func (m Model) createCmd(title, note string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		task := m.newTask(title, note, time.Now())
		task.StartDate = datePickerUnix(m.startPicker)
		task.DueDate = datePickerUnix(m.duePicker)
		var created toodledo.Task
		st, _, err := m.refreshAndRetry(ctx, func(client *toodledo.Client) error {
			var err error
			created, err = client.AddTask(ctx, task)
			return err
		})
		return createMsg{task: created, st: st, err: err}
	}
}

func (m Model) newTask(title, note string, now time.Time) toodledo.Task {
	return toodledo.Task{
		Title:     title,
		Note:      note,
		Priority:  m.createPriority(),
		StartDate: toodledo.NoonUnix(now),
		Context:   m.currentContextID(),
	}
}

func (m Model) createPriority() toodledo.Priority {
	if priorityIn(m.activePriority, m.priorityGroups()) {
		return m.activePriority
	}
	return toodledo.PriorityMedium
}

func (m Model) createdTaskValues() (string, string, error) {
	title := strings.TrimSpace(m.titleInput.Value())
	if title == "" {
		return "", "", fmt.Errorf("task title cannot be empty")
	}
	return title, m.noteInput.Value(), nil
}

func (m Model) editCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		task, err := m.editedTask(time.Now())
		if err != nil {
			return editMsg{err: err}
		}

		var edited toodledo.Task
		st, _, err := m.refreshAndRetry(ctx, func(client *toodledo.Client) error {
			var err error
			edited, err = client.EditTask(ctx, task)
			return err
		})
		return editMsg{task: edited, st: st, err: err}
	}
}

func (m Model) editedTask(now time.Time) (toodledo.Task, error) {
	current := m.taskByID(m.editTaskID)
	if current == nil {
		return toodledo.Task{}, fmt.Errorf("task %d not found", m.editTaskID)
	}
	title := strings.TrimSpace(m.titleInput.Value())
	if title == "" {
		return toodledo.Task{}, fmt.Errorf("task title cannot be empty")
	}
	startDate := datePickerUnix(m.startPicker)
	dueDate := datePickerUnix(m.duePicker)

	task := *current
	task.Title = title
	task.Note = m.noteInput.Value()
	task.Priority = m.editPriority
	task.StartDate = startDate
	task.DueDate = dueDate
	task.Context = m.editContext
	return task, nil
}

func (m Model) refreshAndRetry(ctx context.Context, operation func(*toodledo.Client) error) (statepkg.State, *toodledo.Client, error) {
	st := m.st
	client := toodledo.NewClient(m.clientID, m.clientSecret, st.AccessToken)
	var err error
	st, client, err = refreshTokenIfNeeded(ctx, st, client)
	if err != nil {
		return st, client, err
	}
	if err := operation(client); err != nil {
		var unauthorized toodledo.UnauthorizedError
		if !errors.As(err, &unauthorized) || st.RefreshToken == "" {
			return st, client, err
		}

		token, refreshErr := client.RefreshToken(ctx, st.RefreshToken)
		if refreshErr != nil {
			return st, client, refreshErr
		}
		st, err = saveToken(st, token)
		if err != nil {
			return st, client, err
		}
		client.AccessToken = st.AccessToken
		if retryErr := operation(client); retryErr != nil {
			return st, client, retryErr
		}
	}
	return st, client, nil
}

func refreshTokenIfNeeded(ctx context.Context, st statepkg.State, client *toodledo.Client) (statepkg.State, *toodledo.Client, error) {
	if st.RefreshToken == "" || (st.AccessToken != "" && time.Now().Before(st.TokenExpiry.Add(-5*time.Minute))) {
		return st, client, nil
	}
	token, err := client.RefreshToken(ctx, st.RefreshToken)
	if err != nil {
		return st, client, err
	}
	st, err = saveToken(st, token)
	if err != nil {
		return st, client, err
	}
	client.AccessToken = st.AccessToken
	return st, client, nil
}

// saveToken returns the updated state even if persistence fails, since refresh
// tokens can only be used once and callers must retain the replacement.
func saveToken(st statepkg.State, token toodledo.Token) (statepkg.State, error) {
	st.AccessToken = token.AccessToken
	st.RefreshToken = token.RefreshToken
	st.TokenExpiry = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	return st, statepkg.Save(st)
}

func (m *Model) applyState(st statepkg.State) {
	if st.AccessToken == "" {
		return
	}
	m.st = st
	m.client = toodledo.NewClient(m.clientID, m.clientSecret, st.AccessToken)
}

func (m Model) quitCmd() tea.Cmd {
	if m.authCancel != nil {
		m.authCancel()
	}
	if m.authSession != nil {
		m.authSession.Close()
	}
	if len(m.contexts) > 0 {
		m.st.LastContextID = m.currentContextID()
	}
	return func() tea.Msg {
		_ = statepkg.Save(m.st)
		return tea.Quit()
	}
}

func fetchAll(ctx context.Context, client *toodledo.Client) ([]toodledo.Context, []toodledo.Task, error) {
	contexts, err := client.Contexts(ctx)
	if err != nil {
		return nil, nil, err
	}
	tasks, err := client.Tasks(ctx)
	if err != nil {
		return nil, nil, err
	}
	return contexts, tasks, nil
}

func (m *Model) refreshVisible() {
	previousActive := m.activePriority
	base := m.baseVisibleTasks()
	m.visible = make([]toodledo.Task, 0, len(base))
	m.rows = make([]listRow, 0, len(base)+4)
	for _, task := range base {
		if len(m.rows) == 0 || m.rows[len(m.rows)-1].priority != task.Priority {
			m.rows = append(m.rows, listRow{priority: task.Priority})
		}
		if m.collapsedPriorities[task.Priority] {
			continue
		}
		taskCopy := task
		m.rows = append(m.rows, listRow{priority: task.Priority, task: &taskCopy})
		m.visible = append(m.visible, task)
	}
	if m.cursor >= len(m.rows) {
		m.cursor = len(m.rows) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	groups := m.priorityGroups()
	if len(groups) > 0 && !priorityIn(m.activePriority, groups) {
		m.activePriority = groups[0]
	}
	if len(groups) > 0 && priorityIn(previousActive, groups) {
		m.activePriority = previousActive
	}
}

func (m Model) baseVisibleTasks() []toodledo.Task {
	contextID := int64(0)
	if m.contextIndex > 0 && m.contextIndex-1 < len(m.contexts) {
		contextID = m.contexts[m.contextIndex-1].ID
	}
	return myn.VisibleTasks(m.tasks, contextID, m.query, time.Now())
}

func (m *Model) removeTask(taskID int64) {
	for i := range m.tasks {
		if m.tasks[i].ID == taskID {
			m.tasks = append(m.tasks[:i], m.tasks[i+1:]...)
			return
		}
	}
}

func (m *Model) updateTask(updated toodledo.Task) {
	for i := range m.tasks {
		if m.tasks[i].ID == updated.ID {
			m.tasks[i] = updated
			return
		}
	}
	m.tasks = append(m.tasks, updated)
}

func (m *Model) startEditForm(task toodledo.Task) {
	m.message = ""
	m.editTaskID = task.ID
	m.editContext = task.Context
	m.editPriority = task.Priority
	m.titleInput = newTitleInput(task.Title, m.width)
	m.noteInput = newNoteInput(task.Note, m.width)
	m.startPicker = newDatePicker(task.StartDate, m.weekStart())
	m.duePicker = newDatePicker(task.DueDate, m.weekStart())
	m.state = stateEditTask
	m.focusEditField(editFieldTitle)
}

func (m *Model) startCreateForm() {
	m.message = ""
	m.titleInput = newTitleInput("", m.width)
	m.noteInput = newNoteInput("", m.width)
	m.startPicker = newDatePicker(toodledo.NoonUnix(time.Now()), m.weekStart())
	m.duePicker = newDatePicker(0, m.weekStart())
	m.state = stateCreate
	m.focusCreateField(editFieldTitle)
}

func (m *Model) clearCreateForm() {
	m.editField = editFieldTitle
	m.titleInput = textinput.Model{}
	m.noteInput = textarea.Model{}
	m.startPicker = datePicker{}
	m.duePicker = datePicker{}
}

func (m *Model) clearEditForm() {
	m.editTaskID = 0
	m.editField = editFieldTitle
	m.editContext = 0
	m.editPriority = toodledo.PriorityLow
	m.titleInput = textinput.Model{}
	m.noteInput = textarea.Model{}
	m.startPicker = datePicker{}
	m.duePicker = datePicker{}
}

func (m *Model) focusEditField(field editField) {
	m.editField = field
	m.titleInput.Blur()
	m.noteInput.Blur()
	m.startPicker.Blur()
	m.duePicker.Blur()
	switch field {
	case editFieldTitle:
		m.titleInput.Focus()
	case editFieldNote:
		m.noteInput.Focus()
	case editFieldStart:
		m.startPicker.Focus()
	case editFieldDue:
		m.duePicker.Focus()
	}
}

func (m *Model) focusCreateField(field editField) {
	m.editField = field
	m.titleInput.Blur()
	m.noteInput.Blur()
	m.startPicker.Blur()
	m.duePicker.Blur()
	switch field {
	case editFieldNote:
		m.noteInput.Focus()
	case editFieldStart:
		m.startPicker.Focus()
	case editFieldDue:
		m.duePicker.Focus()
	default:
		m.titleInput.Focus()
	}
}

func (m Model) nextCreateField(direction int) editField {
	fields := []editField{editFieldTitle, editFieldNote, editFieldStart, editFieldDue}
	for i, field := range fields {
		if m.editField == field {
			return fields[(i+direction+len(fields))%len(fields)]
		}
	}
	return editFieldTitle
}

func (m Model) updateFocusedCreateInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if m.editField == editFieldNote {
		m.noteInput, cmd = m.noteInput.Update(msg)
		return m, cmd
	}
	cmd = m.updateTitleInput(msg)
	return m, cmd
}

// updateTitleInput passes msg to the title input of the create or edit form
// and clears the empty title error once it no longer applies.
func (m *Model) updateTitleInput(msg tea.Msg) tea.Cmd {
	wasBlank := strings.TrimSpace(m.titleInput.Value()) == ""
	var cmd tea.Cmd
	m.titleInput, cmd = m.titleInput.Update(msg)
	if wasBlank && strings.TrimSpace(m.titleInput.Value()) != "" {
		m.message = ""
	}
	return cmd
}

func (m Model) updateFocusedEditInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch m.editField {
	case editFieldTitle:
		cmd = m.updateTitleInput(msg)
	case editFieldNote:
		m.noteInput, cmd = m.noteInput.Update(msg)
	}
	return m, cmd
}

func (m *Model) nextEditContext() {
	ids := m.contextIDsForEdit()
	for i, id := range ids {
		if id == m.editContext {
			m.editContext = ids[(i+1)%len(ids)]
			return
		}
	}
	m.editContext = ids[0]
}

func (m *Model) prevEditContext() {
	ids := m.contextIDsForEdit()
	for i, id := range ids {
		if id == m.editContext {
			m.editContext = ids[(i+len(ids)-1)%len(ids)]
			return
		}
	}
	m.editContext = ids[0]
}

func (m *Model) nextEditPriority() {
	m.editPriority = m.editPriority.Next()
}

func (m *Model) prevEditPriority() {
	m.editPriority = m.editPriority.Prev()
}

func (m *Model) selectFocusedDate() {
	if m.editField == editFieldStart {
		m.startPicker.SelectDate()
		return
	}
	if m.editField == editFieldDue {
		m.duePicker.SelectDate()
	}
}

func (m *Model) updateFocusedDatePicker(key string) {
	picker := &m.startPicker
	if m.editField == editFieldDue {
		picker = &m.duePicker
	}
	switch key {
	case "h", "left":
		picker.Move(0, -1)
	case "l", "right":
		picker.Move(0, 1)
	case "j", "down":
		picker.Move(0, 7)
	case "k", "up":
		picker.Move(0, -7)
	case "H":
		picker.Move(-1, 0)
	case "L":
		picker.Move(1, 0)
	case "x":
		picker.UnselectDate()
		return
	}
	picker.SelectDate()
}

func (m Model) weekStart() time.Weekday {
	return time.Weekday(m.config.UI.WeekStart)
}

func (m Model) contextIDsForEdit() []int64 {
	ids := make([]int64, 0, len(m.contexts)+1)
	ids = append(ids, 0)
	for _, contextItem := range m.contexts {
		ids = append(ids, contextItem.ID)
	}
	return ids
}

func (m *Model) nextContext() {
	m.contextIndex++
	if m.contextIndex > len(m.contexts) {
		m.contextIndex = 0
	}
	m.cursor = 0
	m.refreshVisible()
}

func (m *Model) prevContext() {
	m.contextIndex--
	if m.contextIndex < 0 {
		m.contextIndex = len(m.contexts)
	}
	m.cursor = 0
	m.refreshVisible()
}

func (m *Model) restoreContext() {
	m.contextIndex = 0
	if m.st.LastContextID == 0 {
		return
	}
	for i, contextItem := range m.contexts {
		if contextItem.ID == m.st.LastContextID {
			m.contextIndex = i + 1
			return
		}
	}
}

func (m *Model) nextPriority() {
	priorities := m.priorityGroups()
	if len(priorities) == 0 {
		return
	}
	current := m.activePriority
	for i, priority := range priorities {
		if priority == current {
			m.setActivePriority(priorities[(i+1)%len(priorities)])
			return
		}
	}
	m.setActivePriority(priorities[0])
}

func (m *Model) prevPriority() {
	priorities := m.priorityGroups()
	if len(priorities) == 0 {
		return
	}
	current := m.activePriority
	for i, priority := range priorities {
		if priority == current {
			m.setActivePriority(priorities[(i+len(priorities)-1)%len(priorities)])
			return
		}
	}
	m.setActivePriority(priorities[len(priorities)-1])
}

func (m *Model) setActivePriority(priority toodledo.Priority) {
	m.activePriority = priority
	for i, row := range m.rows {
		if row.priority == priority {
			m.cursor = i
			return
		}
	}
}

func (m *Model) updateActivePriorityFromCursor() {
	if len(m.rows) == 0 || m.cursor < 0 || m.cursor >= len(m.rows) {
		return
	}
	m.activePriority = m.rows[m.cursor].priority
}

func (m Model) currentTask() *toodledo.Task {
	if len(m.rows) == 0 || m.cursor < 0 || m.cursor >= len(m.rows) {
		return nil
	}
	return m.rows[m.cursor].task
}

func (m *Model) selectTaskByID(taskID int64) {
	for i, row := range m.rows {
		if row.task != nil && row.task.ID == taskID {
			m.cursor = i
			m.updateActivePriorityFromCursor()
			return
		}
	}
}

func (m *Model) toggleActivePriority() {
	priorities := m.priorityGroups()
	if len(priorities) == 0 {
		return
	}
	if !priorityIn(m.activePriority, priorities) {
		m.activePriority = priorities[0]
	}
	if m.collapsedPriorities == nil {
		m.collapsedPriorities = make(map[toodledo.Priority]bool)
	}
	m.collapsedPriorities[m.activePriority] = !m.collapsedPriorities[m.activePriority]
	m.refreshVisible()
	m.setActivePriority(m.activePriority)
}

func (m *Model) setActivePriorityCollapsed(collapsed bool) {
	priorities := m.priorityGroups()
	if len(priorities) == 0 {
		return
	}
	if !priorityIn(m.activePriority, priorities) {
		m.activePriority = priorities[0]
	}
	if m.collapsedPriorities == nil {
		m.collapsedPriorities = make(map[toodledo.Priority]bool)
	}
	if m.collapsedPriorities[m.activePriority] == collapsed {
		return
	}
	m.collapsedPriorities[m.activePriority] = collapsed
	m.refreshVisible()
	m.setActivePriority(m.activePriority)
}

func (m Model) priorityGroups() []toodledo.Priority {
	base := m.baseVisibleTasks()
	priorities := make([]toodledo.Priority, 0, 4)
	seen := make(map[toodledo.Priority]bool)
	for _, task := range base {
		if !seen[task.Priority] {
			seen[task.Priority] = true
			priorities = append(priorities, task.Priority)
		}
	}
	return priorities
}

func (m Model) priorityWarning(priority toodledo.Priority, visible []toodledo.Task) (priorityWarning, bool) {
	if m.contextIndex == 0 {
		return priorityWarning{}, false
	}

	max := m.priorityMaxTasks(priority)
	if max == 0 {
		return priorityWarning{}, false
	}

	count := 0
	for _, task := range visible {
		if task.Priority == priority {
			count++
		}
	}
	if count <= max {
		return priorityWarning{}, false
	}

	return priorityWarning{count: count, max: max}, true
}

func (m Model) priorityMaxTasks(priority toodledo.Priority) int {
	switch priority {
	case toodledo.PriorityHigh:
		return m.config.MYN.CriticalNowMaxTasks
	case toodledo.PriorityMedium:
		return m.config.MYN.OpportunityNowMaxTasks
	default:
		return 0
	}
}

func (m Model) priorityLabel(priority toodledo.Priority) string {
	switch priority {
	case toodledo.PriorityTop:
		if m.config.MYN.TopLabel != "" {
			return m.config.MYN.TopLabel
		}
	case toodledo.PriorityHigh:
		if m.config.MYN.HighLabel != "" {
			return m.config.MYN.HighLabel
		}
	case toodledo.PriorityMedium:
		if m.config.MYN.MedLabel != "" {
			return m.config.MYN.MedLabel
		}
	case toodledo.PriorityLow:
		if m.config.MYN.LowLabel != "" {
			return m.config.MYN.LowLabel
		}
	}
	return priority.String()
}

func priorityIn(priority toodledo.Priority, priorities []toodledo.Priority) bool {
	return slices.Contains(priorities, priority)
}

func (m Model) contextName() string {
	if m.contextIndex == 0 {
		return "All"
	}
	if m.contextIndex-1 < len(m.contexts) {
		return m.contexts[m.contextIndex-1].Name
	}
	return "All"
}

func (m Model) contextNameByID(contextID int64) string {
	if contextID == 0 {
		return "None"
	}
	for _, contextItem := range m.contexts {
		if contextItem.ID == contextID {
			return contextItem.Name
		}
	}
	return "Unknown"
}

func (m Model) currentContextID() int64 {
	if m.contextIndex > 0 && m.contextIndex-1 < len(m.contexts) {
		return m.contexts[m.contextIndex-1].ID
	}
	return 0
}

func (m Model) taskView() string {
	var b strings.Builder
	titleWidth := m.taskTitleWidth()
	b.WriteString(titleStyle.Render("tuidledo"))
	b.WriteString("  ")
	b.WriteString(subtleStyle.Render("context: " + m.contextName()))
	if m.query != "" || m.state == stateSearch {
		b.WriteString("  ")
		b.WriteString(subtleStyle.Render("/" + m.query))
	}
	b.WriteString("\n\n")

	base := m.baseVisibleTasks()
	if len(base) == 0 {
		b.WriteString("No visible MYN tasks.\n")
	} else {
		row := 0
		for rowIndex, listRow := range m.rows {
			if listRow.task == nil {
				// Each priority group has exactly one header row, so every header
				// after the first starts a new group.
				if rowIndex > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(m.priorityHeaderView(listRow.priority, base, rowIndex == m.cursor))
				b.WriteByte('\n')
				continue
			}

			task := *listRow.task
			cursor := "  "
			style := taskRowStyle(row)
			if rowIndex == m.cursor {
				cursor = "> "
				style = selectedStyle
			}
			titleStyle := style
			if myn.IsToday(task.StartDate, time.Now()) {
				titleStyle = titleStyle.Underline(true)
			}
			b.WriteString(style.Render(cursor))
			title := ansi.Truncate(task.Title, titleWidth, "...")
			b.WriteString(titleStyle.Width(titleWidth).Render(title))
			b.WriteString(style.Render(fmt.Sprintf("  %-10s  ", myn.DateLabel(task.StartDate))))
			b.WriteString(dueDateStyle(task.DueDate, style).Render(fmt.Sprintf("%-10s", myn.DateLabel(task.DueDate))))
			b.WriteString(style.Render(fmt.Sprintf("  %-18s", myn.RepeatLabel(task.Repeat))))
			b.WriteByte('\n')
			row++
		}
	}

	b.WriteString("\n")
	if m.message != "" {
		b.WriteString(subtleStyle.Render(m.message))
		b.WriteString("\n")
	}
	b.WriteString(helpStyle.Render("j/k move | n new | d done | D delete | h/l fold | ,/. urgency | [ ] context | / search | enter details | r refresh | ? help | q quit"))
	b.WriteByte('\n')
	return b.String()
}

func (m Model) detailView() string {
	task := m.currentTask()
	if task == nil {
		return m.taskView()
	}
	return fmt.Sprintf("%s\n\n%s\n\nNote:\n%s\n\nUrgency: %s\nStart: %s\nDue: %s\nRepeat: %s\nContext: %s\n\nAttachments:\n%s\n\n%s\n",
		titleStyle.Render("Task"), task.Title, linkURLs(emptyDash(task.Note)), m.priorityLabel(task.Priority), myn.DateLabel(task.StartDate), dueDateText(task.DueDate), myn.RepeatLabel(task.Repeat), m.contextNameByID(task.Context), attachmentList(task.Attachment), helpStyle.Render("e edit | d complete | D delete | esc/q back"))
}

func (m Model) editView() string {
	priorityMarker := " "
	if m.editField == editFieldPriority {
		priorityMarker = ">"
	}
	contextMarker := " "
	if m.editField == editFieldContext {
		contextMarker = ">"
	}
	// The message takes the place of the blank line above the help, so showing
	// it does not push the title off the top of a small terminal.
	return fmt.Sprintf("%s\n\nTitle\n%s\n\nNote\n%s\n\nUrgency\n%s %s\n\nStart\n%s\n\nDue\n%s\n\nContext\n%s %s\n%s\n%s\n",
		titleStyle.Render("Edit Task"),
		m.titleInput.View(),
		m.noteInput.View(),
		priorityMarker,
		m.priorityLabel(m.editPriority),
		m.dateFieldView(editFieldStart, m.startPicker),
		m.dateFieldView(editFieldDue, m.duePicker),
		contextMarker,
		m.contextNameByID(m.editContext),
		subtleStyle.Render(m.message),
		helpStyle.Render("tab next field | shift+tab previous | ctrl+s save | esc cancel | dates: h/j/k/l move, H/L month, enter select, x clear"))
}

func (m Model) dateFieldView(field editField, picker datePicker) string {
	marker := " "
	if m.editField == field {
		marker = ">"
	}
	label := selectedDateText(picker)
	if m.editField != field {
		return fmt.Sprintf("%s %s", marker, label)
	}
	return fmt.Sprintf("%s %s\n%s", marker, label, picker.View())
}

func (m Model) priorityHeaderView(priority toodledo.Priority, base []toodledo.Task, selected bool) string {
	header := m.priorityLabel(priority)
	if selected {
		header = "> " + header
	} else {
		header = "  " + header
	}

	warningText := ""
	if warning, ok := m.priorityWarning(priority, base); ok {
		warningText = fmt.Sprintf(" (warning: %d/%d)", warning.count, warning.max)
	}

	collapsedText := ""
	if m.collapsedPriorities[priority] {
		collapsedText = " (collapsed)"
	}

	headerWidth := lipgloss.Width(header) + lipgloss.Width(warningText) + lipgloss.Width(collapsedText)
	firstColumnWidth := m.taskTitleWidth() + taskCursorWidth
	padding := ""
	if headerWidth < firstColumnWidth {
		padding = strings.Repeat(" ", firstColumnWidth-headerWidth)
	}

	return priorityHeaderStyle.Render(header) +
		errorStyle.Render(warningText) +
		priorityHeaderStyle.Render(collapsedText+padding) +
		priorityHeaderStyle.Render(fmt.Sprintf("  %-10s  %-10s  %-18s", "Start", "Due", "Repeat"))
}

func (m Model) taskTitleWidth() int {
	width := m.width
	if width <= 0 {
		width = defaultTaskListWidth
	}
	return max(1, min(width, maxTaskListWidth)-taskListFixedWidth)
}

func (m Model) createView() string {
	// As in editView, the message takes the place of a blank line.
	return fmt.Sprintf("%s\n\nContext: %s\nUrgency: %s\n\nTitle\n%s\n\nNote\n%s\n\nStart\n%s\n\nDue\n%s\n%s\n%s\n",
		titleStyle.Render("New Task"),
		m.contextName(),
		m.priorityLabel(m.createPriority()),
		m.titleInput.View(),
		m.noteInput.View(),
		m.dateFieldView(editFieldStart, m.startPicker),
		m.dateFieldView(editFieldDue, m.duePicker),
		subtleStyle.Render(m.message),
		helpStyle.Render("tab next field | shift+tab previous | arrows/hjkl change date | ctrl+s create | esc cancel"))
}

func (m Model) confirmDeleteView() string {
	task := m.taskByID(m.deleteTaskID)
	title := "selected task"
	if task != nil {
		title = task.Title
	}
	return fmt.Sprintf("%s\n\nDelete this task permanently?\n\n%s\n\n%s\n",
		errorStyle.Render("Confirm Delete"), title, helpStyle.Render("y delete | n/esc cancel"))
}

func (m Model) taskByID(taskID int64) *toodledo.Task {
	for i := range m.tasks {
		if m.tasks[i].ID == taskID {
			return &m.tasks[i]
		}
	}
	return nil
}

func (m Model) helpView() string {
	return titleStyle.Render("Help") + `

j/k, arrows       move selection
g/G               jump to top/bottom
tab/shift+tab     jump between urgency zones
./,               jump between urgency zones
h/l               collapse/expand active urgency zone
[ / ]             switch context
/                 search visible task titles
n                 create new task in current context
d                 mark selected task done
D                 ask to delete selected task
e                 edit task from details
enter             show details or toggle urgency header
r                 refresh from Toodledo
esc               back or clear search
q                 back, or quit from task list
ctrl+c            quit

Create form: tab/shift+tab switches fields, enter creates from title, ctrl+s creates, esc cancels.
Enter in the note field inserts a newline.

Edit form: tab/shift+tab switches fields, ctrl+s saves, esc cancels.
Urgency and context fields cycle with [ ], or enter.
Date fields use h/j/k/l, H/L for months, enter to select, x to clear.

Register redirect URI: http://127.0.0.1:8765/callback
` + "\n"
}

func emptyDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func attachmentList(attachments []toodledo.Attachment) string {
	if len(attachments) == 0 {
		return "-"
	}
	var b strings.Builder
	for i, attachment := range attachments {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(emptyDash(attachment.Kind))
		b.WriteString(": ")
		b.WriteString(emptyDash(attachment.Name))
	}
	return b.String()
}

func trimLastRune(value string) string {
	runes := []rune(value)
	if len(runes) == 0 {
		return value
	}
	return string(runes[:len(runes)-1])
}

func newTitleInput(value string, width int) textinput.Model {
	input := textinput.New()
	input.Placeholder = "Task title"
	input.CharLimit = 255
	input.SetWidth(max(40, min(100, width-4)))
	input.SetValue(value)
	input.CursorEnd()
	return input
}

func newNoteInput(value string, width int) textarea.Model {
	input := textarea.New()
	input.Placeholder = "Task note"
	input.ShowLineNumbers = false
	input.SetWidth(max(40, min(100, width-4)))
	input.SetHeight(10)
	input.SetValue(value)
	return input
}

func selectedDateText(picker datePicker) string {
	if !picker.Selected {
		return "(unset)"
	}
	return myn.DateLabel(datePickerUnix(picker))
}

func linkURLs(value string) string {
	return urlPattern.ReplaceAllStringFunc(value, func(match string) string {
		trimmed := strings.TrimRight(match, ".,;:!?)]")
		trailing := strings.TrimPrefix(match, trimmed)
		return terminalLink(trimmed, trimmed) + trailing
	})
}

func terminalLink(url, label string) string {
	return "\x1b]8;;" + url + "\x1b\\" + label + "\x1b]8;;\x1b\\"
}

var urlPattern = regexp.MustCompile(`https?://[^\s<]+`)

func taskRowStyle(row int) lipgloss.Style {
	if row%2 == 1 {
		return zebraStyle
	}
	return lipgloss.NewStyle()
}

func dueDateStyle(unix int64, base lipgloss.Style) lipgloss.Style {
	if myn.IsPastDate(unix, time.Now()) {
		return base.Foreground(mochaRed)
	}
	return base
}

func dueDateText(unix int64) string {
	return dueDateStyle(unix, lipgloss.NewStyle()).Render(myn.DateLabel(unix))
}

var (
	mochaMauve    = lipgloss.Color("#cba6f7")
	mochaRed      = lipgloss.Color("#f38ba8")
	mochaBlue     = lipgloss.Color("#89b4fa")
	mochaText     = lipgloss.Color("#cdd6f4")
	mochaOverlay1 = lipgloss.Color("#7f849c")
	mochaOverlay0 = lipgloss.Color("#6c7086")
	mochaSurface2 = lipgloss.Color("#585b70")
	mochaSurface0 = lipgloss.Color("#313244")

	titleStyle          = lipgloss.NewStyle().Bold(true).Foreground(mochaMauve)
	subtleStyle         = lipgloss.NewStyle().Foreground(mochaOverlay1)
	helpStyle           = lipgloss.NewStyle().Foreground(mochaOverlay0)
	errorStyle          = lipgloss.NewStyle().Foreground(mochaRed)
	priorityHeaderStyle = lipgloss.NewStyle().Bold(true).Foreground(mochaBlue)
	zebraStyle          = lipgloss.NewStyle().Background(mochaSurface0)
	selectedStyle       = lipgloss.NewStyle().Foreground(mochaText).Background(mochaSurface2)

	datePickerHeaderStyle   = lipgloss.NewStyle().Bold(true)
	datePickerDayStyle      = lipgloss.NewStyle().Foreground(mochaOverlay1)
	datePickerSelectedStyle = lipgloss.NewStyle().Bold(true).Foreground(mochaText)
	datePickerFocusedStyle  = lipgloss.NewStyle().Bold(true).Foreground(mochaMauve)
)
