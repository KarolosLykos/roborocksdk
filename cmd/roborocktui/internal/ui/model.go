// Package ui is roborocktui's user interface.
package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

// requestTimeout limits everything that is done in the background.
const requestTimeout = 30 * time.Second

type state int

const (
	stateLoading state = iota // of anything; Model.busy says what
	stateEmail
	stateCode
	statePick
	stateDashboard
	stateFailed
)

// Model is the whole program: logging in, choosing a vacuum, and its dashboard.
type Model struct {
	client *roborocksdk.Client
	wanted string // the name of the vacuum to show, if given

	state     state
	busy      string
	err       error // shown above the input, or as the reason to stop
	spinner   spinner.Model
	input     textinput.Model
	email     string
	challenge *roborocksdk.Challenge
	session   *app.Session
	cursor    int // in the list of vacuums
	dashboard *dashboard

	width, height int
}

// Run shows the user interface until the user quits.
func Run(device string) error {
	darkBackground = lipgloss.HasDarkBackground(os.Stdin, os.Stdout)
	final, err := tea.NewProgram(newModel(device, roborocksdk.NewClient())).Run()
	if m, ok := final.(Model); ok && m.dashboard != nil {
		m.dashboard.close()
	}
	return err
}

func newModel(device string, client *roborocksdk.Client) Model {
	s := spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(titleStyle))
	return Model{
		client: client, wanted: device, busy: "Loading", spinner: s, input: newInput(),
		width: 100, height: 30,
	}
}

func newInput() textinput.Model {
	input := textinput.New()
	input.CharLimit = 100
	input.SetWidth(40)
	input.Focus()
	return input
}

type (
	sessionMsg struct {
		session *app.Session
		err     error
	}
	challengeMsg struct {
		challenge *roborocksdk.Challenge
		err       error
	}
	// loginMsg may have both: the login worked, but not getting the devices.
	loginMsg struct {
		session *app.Session
		err     error
	}
)

// background runs f with a time limit.
func background(f func(context.Context) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return f(ctx)
	}
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, background(func(ctx context.Context) tea.Msg {
		session, err := app.Load()
		if err == nil && session.Home == nil {
			err = session.Refresh(ctx, m.client)
		}
		return sessionMsg{session, err}
	}))
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.dashboard != nil {
			m.dashboard.width, m.dashboard.height = msg.Width, msg.Height
		}
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case sessionMsg:
		switch {
		case errors.Is(msg.err, app.ErrNotLoggedIn), errors.Is(msg.err, roborocksdk.ErrUnauthorized):
			m.state = stateEmail
			return m, textinput.Blink
		case msg.err != nil:
			return m.fail(msg.err), nil
		}
		m.session = msg.session
		return m.choose()
	case challengeMsg:
		m.err = msg.err
		if msg.err != nil {
			m.state = stateEmail
			return m, nil
		}
		m.challenge = msg.challenge
		m.state = stateCode
		m.input.Reset()
		return m, textinput.Blink
	case loginMsg:
		m.err = msg.err
		if msg.session == nil {
			m.state = stateCode
			m.input.Reset()
			return m, nil
		}
		if msg.err != nil {
			return m.fail(msg.err), nil
		}
		m.session = msg.session
		return m.choose()
	}

	switch m.state {
	case stateEmail, stateCode:
		return m.updateLogin(msg)
	case statePick:
		return m.updatePick(msg)
	case stateDashboard:
		return m, m.dashboard.update(msg)
	default:
		if key, ok := msg.(tea.KeyPressMsg); ok && (key.String() == "q" || key.String() == "esc") {
			return m, tea.Quit
		}
		return m, nil
	}
}

func (m Model) fail(err error) Model {
	m.state, m.err = stateFailed, err
	return m
}

func (m Model) updateLogin(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, _ := msg.(tea.KeyPressMsg)
	switch key.String() {
	case "esc":
		if m.state == stateEmail {
			return m, tea.Quit
		}
		m.state, m.err = stateEmail, nil
		m.input.SetValue(m.email)
		return m, nil
	case "enter":
		value := strings.TrimSpace(m.input.Value())
		if value == "" {
			return m, nil
		}
		client := m.client
		if m.state == stateEmail {
			m.email = value
			m.state, m.busy = stateLoading, "Requesting a code"
			return m, background(func(ctx context.Context) tea.Msg {
				challenge, err := client.RequestCode(ctx, value)
				return challengeMsg{challenge, err}
			})
		}
		challenge := m.challenge
		m.state, m.busy = stateLoading, "Logging in"
		return m, background(func(ctx context.Context) tea.Msg {
			session, err := app.Login(ctx, client, challenge, value)
			return loginMsg{session, err}
		})
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// choose opens the vacuum the user wants, asking for it if there are several.
func (m Model) choose() (tea.Model, tea.Cmd) {
	info, err := m.session.Find(m.wanted)
	if err != nil {
		if m.wanted == "" && len(m.session.Vacuums()) > 1 {
			m.state = statePick
			return m, nil
		}
		return m.fail(err), nil
	}
	return m.open(info)
}

func (m Model) updatePick(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, _ := msg.(tea.KeyPressMsg)
	vacuums := m.session.Vacuums()
	switch key.String() {
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, len(vacuums)-1)
	case "enter":
		return m.open(vacuums[m.cursor])
	case "q", "esc":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) open(info roborocksdk.DeviceInfo) (tea.Model, tea.Cmd) {
	device, err := m.session.Open(info)
	if err != nil {
		return m.fail(err), nil
	}
	m.state = stateDashboard
	m.dashboard = newDashboard(m.client, m.session, device, m.width, m.height)
	return m, m.dashboard.init()
}

// View implements tea.Model.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "roborocktui"
	return v
}

func (m Model) render() string {
	if m.state == stateDashboard {
		return m.dashboard.view()
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("● roborocktui") + "\n\n")
	if m.err != nil && m.state != stateLoading {
		b.WriteString(errorStyle.Render(explain(m.err)) + "\n\n")
	}
	switch m.state {
	case stateLoading:
		fmt.Fprintf(&b, "%s %s…", m.spinner.View(), m.busy)
	case stateEmail:
		b.WriteString("Log in with the email address of your Roborock account.\n" +
			mutedStyle.Render("You will get a code by email. Logging in accepts Roborock's current user agreement.") + "\n\n" +
			m.input.View() + "\n\n" + mutedStyle.Render("enter continue · esc quit"))
	case stateCode:
		fmt.Fprintf(&b, "Enter the code sent to %s.\n\n%s\n\n%s", m.email, m.input.View(), mutedStyle.Render("enter log in · esc back"))
	case statePick:
		b.WriteString("Which vacuum?\n\n")
		for i, d := range m.session.Vacuums() {
			b.WriteString(line(i == m.cursor, d.Name+mutedStyle.Render("  "+d.Product)) + "\n")
		}
		b.WriteString("\n" + mutedStyle.Render("↑↓ choose · enter open · q quit"))
	case stateFailed:
		b.WriteString(mutedStyle.Render("q quit"))
	}
	return lipgloss.NewStyle().Padding(1, 2).Width(m.width).Render(b.String())
}

// line renders an item of a list.
func line(selected bool, text string) string {
	if selected {
		return selectedStyle.Render("▸ " + text)
	}
	return "  " + text
}

// explain describes an error to the user.
func explain(err error) string {
	switch {
	case errors.Is(err, roborocksdk.ErrInvalidCode):
		return "That code is wrong or has expired."
	case errors.Is(err, roborocksdk.ErrAccountNotFound):
		return "There is no Roborock account with that address. Mi Home accounts don't work."
	case errors.Is(err, roborocksdk.ErrRateLimited):
		return "Too many requests. Wait an hour and try again."
	case errors.Is(err, roborocksdk.ErrUnauthorized):
		return `The login has expired. Run "roborockctl logout" and start again.`
	case errors.Is(err, roborocksdk.ErrUnsupportedMethod):
		return "The vacuum doesn't support this."
	case errors.Is(err, context.DeadlineExceeded):
		return "The vacuum didn't answer in time."
	}
	return strings.TrimPrefix(err.Error(), "roborocksdk: ")
}
