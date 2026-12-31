package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

// The smallest terminal the dashboard fits in.
const (
	minWidth  = 80
	minHeight = 24
)

const (
	sidebarWidth = 18
	headerHeight = 4
	logHeight    = 6

	pollInterval  = 3 * time.Second
	historyLength = 15
)

type section int

const (
	sectionOverview section = iota
	sectionRooms
	sectionMap
	sectionSettings
	sectionDock
	sectionParts
	sectionHistory
	sectionRoutines
	sectionSchedules
	sectionCount
)

var sectionNames = [sectionCount]string{
	"Overview", "Rooms", "Map", "Settings", "Dock", "Maintenance", "History", "Routines", "Schedules",
}

// dashboard shows and controls one vacuum.
type dashboard struct {
	client  *roborocksdk.Client
	session *app.Session
	device  *roborocksdk.Device

	section section
	inMain  bool // whether the keys go to the main pane or the sidebar
	cursors [sectionCount]int
	loading [sectionCount]bool
	loaded  [sectionCount]bool
	errs    [sectionCount]error

	status     *roborocksdk.Status
	statusErr  error
	remembered bool

	rooms     []app.Room
	selected  map[int]bool
	repeat    int
	floor     *floormap.Map
	settings  []app.SettingValue
	parts     []roborocksdk.Consumable
	history   app.History
	routines  []roborocksdk.Routine
	schedules []roborocksdk.Schedule

	// At most one of these is open.
	choices *choices
	typing  *typing
	confirm *confirmation

	log           []string
	width, height int
}

// choices is a list of values to pick from for a setting.
type choices struct {
	setting app.SettingValue
	cursor  int
}

// typing is a text field for the value of a setting.
type typing struct {
	setting app.SettingValue
	input   textinput.Model
}

type confirmation struct {
	question string
	do       tea.Cmd
}

func newDashboard(client *roborocksdk.Client, session *app.Session, device *roborocksdk.Device, width, height int) *dashboard {
	return &dashboard{
		client: client, session: session, device: device, width: width, height: height,
		selected: make(map[int]bool), repeat: 1,
	}
}

func (d *dashboard) close() { d.device.Close() }

type (
	pollMsg   struct{}
	statusMsg struct {
		status *roborocksdk.Status
		err    error
	}
	// doneMsg reports the outcome of a command.
	doneMsg struct {
		what   string
		err    error
		reload section // to load again if it succeeded
	}
	// dataMsg has what is shown in a section.
	dataMsg struct {
		section section
		data    any
		err     error
	}
)

func (d *dashboard) init() tea.Cmd {
	d.logf("Connecting to %s", d.device.Info().Name)
	return d.poll()
}

func (d *dashboard) poll() tea.Cmd {
	return background(func(ctx context.Context) tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		status, err := d.device.Status(ctx)
		return statusMsg{status, err}
	})
}

// run executes a command and logs the outcome.
func (d *dashboard) run(what string, reload section, f func(context.Context) error) tea.Cmd {
	return background(func(ctx context.Context) tea.Msg { return doneMsg{what, f(ctx), reload} })
}

// command is run for the commands without arguments.
func (d *dashboard) command(what string, f func(*roborocksdk.Device, context.Context) error) tea.Cmd {
	return d.run(what, sectionOverview, func(ctx context.Context) error { return f(d.device, ctx) })
}

// load fetches what is shown in a section.
func (d *dashboard) load(s section) tea.Cmd {
	var fetch func(context.Context) (any, error)
	device := d.device
	switch s {
	case sectionRooms:
		fetch = func(ctx context.Context) (any, error) {
			rooms, err := device.Rooms(ctx)
			return app.NewRooms(rooms), err
		}
	case sectionMap:
		fetch = func(ctx context.Context) (any, error) { return device.Map(ctx) }
	case sectionSettings:
		fetch = func(ctx context.Context) (any, error) { return app.ReadSettings(ctx, device) }
	case sectionParts:
		fetch = func(ctx context.Context) (any, error) { return device.Consumables(ctx) }
	case sectionHistory:
		fetch = func(ctx context.Context) (any, error) {
			history, err := device.History(ctx)
			if err != nil {
				return nil, err
			}
			var recent []app.Cleaning
			for _, id := range history.Records[:min(historyLength, len(history.Records))] {
				record, err := device.CleanRecord(ctx, id)
				if err != nil {
					return nil, err
				}
				recent = append(recent, app.NewCleaning(record))
			}
			return app.NewHistory(history, recent), nil
		}
	case sectionRoutines:
		client, account := d.client, d.session.Account
		fetch = func(ctx context.Context) (any, error) { return client.Routines(ctx, account, device.Info().ID) }
	case sectionSchedules:
		fetch = func(ctx context.Context) (any, error) { return device.Schedules(ctx) }
	default:
		return nil
	}
	if d.loading[s] {
		return nil
	}
	d.loading[s] = true
	return background(func(ctx context.Context) tea.Msg {
		data, err := fetch(ctx)
		return dataMsg{s, data, err}
	})
}

func (d *dashboard) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case pollMsg:
		return d.poll()
	case statusMsg:
		d.receiveStatus(msg)
		return tea.Tick(pollInterval, func(time.Time) tea.Msg { return pollMsg{} })
	case doneMsg:
		if msg.err != nil {
			d.logf("%s", errorStyle.Render(msg.what+" failed: "+explain(msg.err)))
			return nil
		}
		d.logf("%s", msg.what)
		return d.load(msg.reload)
	case dataMsg:
		d.receive(msg)
		return nil
	case tea.KeyPressMsg:
		return d.key(msg)
	}
	if d.typing != nil { // pasted text, or the cursor blinking
		var cmd tea.Cmd
		d.typing.input, cmd = d.typing.input.Update(msg)
		return cmd
	}
	return nil
}

func (d *dashboard) receiveStatus(msg statusMsg) {
	if msg.err != nil {
		if d.statusErr == nil {
			d.logf("%s", errorStyle.Render("No status: "+explain(msg.err)))
		}
		d.statusErr = msg.err
		return
	}
	if d.statusErr != nil {
		d.logf("Connected again")
	}
	if d.status == nil || d.status.State != msg.status.State {
		d.logf("The vacuum is %s", msg.status.State)
	}
	if e := msg.status.Error; e != roborocksdk.ErrorNone && (d.status == nil || d.status.Error != e) {
		d.logf("%s", errorStyle.Render("Problem: "+e.String()))
	}
	d.status, d.statusErr = msg.status, nil
	if !d.remembered {
		d.remembered = true
		_ = d.session.RememberAddress(d.device) // merely makes connecting faster
	}
}

func (d *dashboard) receive(msg dataMsg) {
	s := msg.section
	d.loading[s], d.loaded[s], d.errs[s] = false, true, msg.err
	if msg.err != nil {
		return
	}
	switch data := msg.data.(type) {
	case []app.Room:
		d.rooms = data
	case *floormap.Map:
		d.floor = data
	case []app.SettingValue:
		d.settings = data
	case []roborocksdk.Consumable:
		d.parts = data
	case app.History:
		d.history = data
	case []roborocksdk.Routine:
		d.routines = data
	case []roborocksdk.Schedule:
		d.schedules = data
	}
	d.cursors[s] = min(d.cursors[s], max(d.length(s)-1, 0))
}

// dockActions are the items of the dock section.
var dockActions = []struct {
	name string
	do   func(*roborocksdk.Device, context.Context) error
}{
	{"Return to the dock", (*roborocksdk.Device).Dock},
	{"Empty the dustbin", (*roborocksdk.Device).StartEmptying},
	{"Stop emptying", (*roborocksdk.Device).StopEmptying},
	{"Wash the mop", (*roborocksdk.Device).StartWashing},
	{"Stop washing", (*roborocksdk.Device).StopWashing},
	{"Dry the mop", (*roborocksdk.Device).StartDrying},
	{"Stop drying", (*roborocksdk.Device).StopDrying},
}

// length returns the number of items in a section's list.
func (d *dashboard) length(s section) int {
	switch s {
	case sectionRooms:
		return len(d.rooms)
	case sectionSettings:
		return len(d.settings)
	case sectionDock:
		return len(dockActions)
	case sectionParts:
		return len(d.parts)
	case sectionHistory:
		return len(d.history.Recent)
	case sectionRoutines:
		return len(d.routines)
	case sectionSchedules:
		return len(d.schedules)
	default:
		return 0
	}
}

func (d *dashboard) key(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	switch {
	case d.confirm != nil:
		do := d.confirm.do
		d.confirm = nil
		if key == "y" {
			return do
		}
		d.logf("Cancelled")
		return nil
	case d.typing != nil:
		return d.typingKey(msg)
	case d.choices != nil:
		return d.choicesKey(key)
	}

	switch key {
	case "q":
		return tea.Quit
	case "S":
		return d.command("Cleaning the whole floor", (*roborocksdk.Device).Start)
	case "P":
		if d.status != nil && d.status.State == roborocksdk.StatePaused {
			return d.command("Resumed", (*roborocksdk.Device).Resume)
		}
		return d.command("Paused", (*roborocksdk.Device).Pause)
	case "X":
		return d.command("Stopped", (*roborocksdk.Device).Stop)
	case "D":
		return d.command("Returning to the dock", (*roborocksdk.Device).Dock)
	case "L":
		return d.command("Asked the vacuum to say where it is", (*roborocksdk.Device).Locate)
	case "r":
		return d.load(d.section)
	case "tab":
		d.inMain = !d.inMain
		return nil
	case "esc", "left":
		d.inMain = false
		return nil
	}
	if !d.inMain {
		switch key {
		case "up", "k":
			return d.show(max(d.section-1, 0))
		case "down", "j":
			return d.show(min(d.section+1, sectionCount-1))
		case "enter", "right":
			d.inMain = true
		}
		return nil
	}

	cursor := &d.cursors[d.section]
	switch key {
	case "up", "k":
		*cursor = max(*cursor-1, 0)
		return nil
	case "down", "j":
		*cursor = min(*cursor+1, max(d.length(d.section)-1, 0))
		return nil
	}
	if d.length(d.section) == 0 {
		return nil
	}
	return d.sectionKey(key, *cursor)
}

// show switches to a section, loading it the first time.
func (d *dashboard) show(s section) tea.Cmd {
	d.section = s
	if d.loaded[s] && d.errs[s] == nil {
		return nil
	}
	return d.load(s)
}

// sectionKey handles a key for the item at the cursor.
func (d *dashboard) sectionKey(key string, cursor int) tea.Cmd {
	switch d.section {
	case sectionRooms:
		return d.roomsKey(key, cursor)
	case sectionSettings:
		if key == "enter" {
			return d.edit(d.settings[cursor])
		}
	case sectionDock:
		if key == "enter" {
			return d.command(dockActions[cursor].name, dockActions[cursor].do)
		}
	case sectionParts:
		if key == "enter" {
			part := d.parts[cursor].Part
			d.confirm = &confirmation{
				fmt.Sprintf("Reset the counter of the %s? This can't be undone.", part),
				d.run(fmt.Sprintf("Reset the %s", part), sectionParts, func(ctx context.Context) error {
					return d.device.ResetConsumable(ctx, part)
				}),
			}
		}
	case sectionRoutines:
		if key == "enter" {
			routine := d.routines[cursor]
			return d.run("Started "+routine.Name, sectionOverview, func(ctx context.Context) error {
				return d.client.RunRoutine(ctx, d.session.Account, routine.ID)
			})
		}
	case sectionSchedules:
		s := d.schedules[cursor]
		switch key {
		case "enter", "space":
			return d.run("Turned schedule "+app.OnOff(!s.Enabled), sectionSchedules, func(ctx context.Context) error {
				return d.device.EnableSchedule(ctx, s.ID, !s.Enabled)
			})
		case "d", "delete":
			d.confirm = &confirmation{
				"Delete the schedule " + s.Cron + "?",
				d.run("Deleted schedule", sectionSchedules, func(ctx context.Context) error {
					return d.device.DeleteSchedule(ctx, s.ID)
				}),
			}
		}
	}
	return nil
}

func (d *dashboard) roomsKey(key string, cursor int) tea.Cmd {
	switch key {
	case "space":
		id := d.rooms[cursor].ID
		d.selected[id] = !d.selected[id]
	case "x":
		d.repeat = d.repeat%3 + 1
	case "enter":
		var ids []int
		var names []string
		for i, room := range d.rooms {
			if d.selected[room.ID] {
				ids, names = append(ids, room.ID), append(names, roomName(d.rooms[i]))
			}
		}
		if len(ids) == 0 {
			ids, names = []int{d.rooms[cursor].ID}, []string{roomName(d.rooms[cursor])}
		}
		repeat := d.repeat
		clear(d.selected)
		return d.run("Cleaning "+strings.Join(names, ", "), sectionOverview, func(ctx context.Context) error {
			return d.device.CleanRooms(ctx, ids, repeat)
		})
	}
	return nil
}

func roomName(r app.Room) string {
	if r.Name == "" {
		return "room " + strconv.Itoa(r.ID)
	}
	return r.Name
}

// edit opens the list of values, or the text field, of a setting.
func (d *dashboard) edit(value app.SettingValue) tea.Cmd {
	setting, err := app.FindSetting(value.Name)
	if err != nil {
		return nil
	}
	if setting.Free {
		input := newInput()
		input.SetValue(value.Value)
		d.typing = &typing{value, input}
		return textinput.Blink
	}
	d.choices = &choices{setting: value}
	for i, v := range value.Values {
		if v == value.Value {
			d.choices.cursor = i
		}
	}
	return nil
}

func (d *dashboard) set(name, value string) tea.Cmd {
	return d.run(fmt.Sprintf("Set %s to %s", name, value), sectionSettings, func(ctx context.Context) error {
		setting, err := app.FindSetting(name)
		if err != nil {
			return err
		}
		return setting.Set(ctx, d.device, value)
	})
}

func (d *dashboard) choicesKey(key string) tea.Cmd {
	c := d.choices
	switch key {
	case "up", "k":
		c.cursor = max(c.cursor-1, 0)
	case "down", "j":
		c.cursor = min(c.cursor+1, len(c.setting.Values)-1)
	case "esc", "left", "q":
		d.choices = nil
	case "enter":
		d.choices = nil
		return d.set(c.setting.Name, c.setting.Values[c.cursor])
	}
	return nil
}

func (d *dashboard) typingKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		d.typing = nil
		return nil
	case "enter":
		name, value := d.typing.setting.Name, strings.TrimSpace(d.typing.input.Value())
		d.typing = nil
		return d.set(name, value)
	}
	var cmd tea.Cmd
	d.typing.input, cmd = d.typing.input.Update(msg)
	return cmd
}

func (d *dashboard) logf(format string, args ...any) {
	entry := mutedStyle.Render(time.Now().Format("15:04:05")) + "  " + fmt.Sprintf(format, args...)
	d.log = append(d.log, entry)
	if len(d.log) > 100 {
		d.log = d.log[1:]
	}
}

func (d *dashboard) view() string {
	if d.width < minWidth || d.height < minHeight {
		return fmt.Sprintf("The terminal is too small: %d×%d, needs %d×%d.\nq quit", d.width, d.height, minWidth, minHeight)
	}
	middle := d.height - headerHeight - logHeight - 2
	var sidebar strings.Builder
	for s := range sectionCount {
		sidebar.WriteString(line(s == d.section, sectionNames[s]) + "\n")
	}
	entries := d.log[max(len(d.log)-(logHeight-2), 0):]
	return lipgloss.JoinVertical(lipgloss.Left,
		box(d.headerView(), d.width, headerHeight, false),
		lipgloss.JoinHorizontal(lipgloss.Top,
			box(sidebar.String(), sidebarWidth, middle, !d.inMain),
			box(d.mainView(d.width-sidebarWidth-4, middle-2), d.width-sidebarWidth, middle, d.inMain)),
		box(strings.Join(entries, "\n"), d.width, logHeight, false),
		mutedStyle.Render(d.help()))
}

func (d *dashboard) headerView() string {
	title := titleStyle.Render("● "+d.device.Info().Name) + mutedStyle.Render("  "+d.device.Info().Product)
	switch {
	case d.status == nil && d.statusErr != nil:
		return title + "\n" + errorStyle.Render(explain(d.statusErr)) + mutedStyle.Render("  trying again…")
	case d.status == nil:
		return title + "\n" + mutedStyle.Render("connecting…")
	}
	s := d.status
	state := headingStyle.Render(s.State.String())
	if s.Error != roborocksdk.ErrorNone {
		state = errorStyle.Render(s.Error.String())
	}
	info := fmt.Sprintf("%s   %s %d%%", state, bar(s.Battery, 10), s.Battery)
	if s.Cleaning {
		info += fmt.Sprintf("   %s: %.1f m² in %s", s.Job, s.CleanArea, app.FormatDuration(s.CleanTime))
	}
	if d.statusErr != nil {
		info += errorStyle.Render("   no connection")
	}
	return title + "\n" + info
}

// help returns two lines: the keys for what is focused, and those that always work.
func (d *dashboard) help() string {
	const always = " S start · P pause/resume · X stop · D dock · L locate · r refresh · q quit"
	switch {
	case d.confirm != nil:
		return " y yes · any other key no\n"
	case d.typing != nil:
		return " enter set · esc cancel\n"
	case d.choices != nil:
		return " ↑↓ choose · enter set · esc cancel\n"
	case !d.inMain:
		return " ↑↓ section · enter open\n" + always
	}
	specific := map[section]string{
		sectionRooms:     "space select · x repeat · enter clean · ",
		sectionSettings:  "enter change · ",
		sectionDock:      "enter do · ",
		sectionParts:     "enter reset · ",
		sectionRoutines:  "enter run · ",
		sectionSchedules: "enter on/off · d delete · ",
	}[d.section]
	return " " + specific + "esc back\n" + always
}

func (d *dashboard) mainView(width, height int) string {
	s := d.section
	title := headingStyle.Render(sectionNames[s])
	if d.loading[s] {
		title += mutedStyle.Render("  loading…")
	}
	title += "\n\n"
	switch {
	case d.confirm != nil:
		return title + warnStyle.Render(d.confirm.question)
	case d.typing != nil:
		t := d.typing
		return title + t.setting.Name + mutedStyle.Render("  "+t.setting.Description) + "\n\n" + t.input.View() + "\n\n" +
			mutedStyle.Render("for instance "+strings.Join(t.setting.Values, ", "))
	case d.choices != nil:
		c := d.choices
		body := title + c.setting.Name + mutedStyle.Render("  "+c.setting.Description) + "\n\n"
		for i, v := range c.setting.Values {
			if v == c.setting.Value {
				v += mutedStyle.Render("  current")
			}
			body += line(i == c.cursor, v) + "\n"
		}
		return body
	case d.errs[s] != nil:
		return title + errorStyle.Render(explain(d.errs[s])) + "\n\n" + mutedStyle.Render("r try again")
	case s == sectionOverview:
		return title + d.overview()
	case s == sectionMap:
		return title + d.mapSection(width, height-2)
	case !d.loaded[s] && s != sectionDock:
		return title
	}

	header, rows := d.rows()
	body := title
	if header != "" {
		body += header + "\n"
	}
	if len(rows) == 0 {
		return body + mutedStyle.Render("There is nothing here.")
	}
	// Scroll to keep the cursor visible.
	space := max(height-strings.Count(body, "\n"), 1)
	first := min(max(d.cursors[s]-space/2, 0), max(len(rows)-space, 0))
	for i := first; i < min(first+space, len(rows)); i++ {
		body += line(d.inMain && i == d.cursors[s], rows[i]) + "\n"
	}
	return strings.TrimSuffix(body, "\n")
}

func (d *dashboard) overview() string {
	if d.status == nil {
		return ""
	}
	s := app.NewStatus("", d.status)
	var b strings.Builder
	field := func(name, value string) { b.WriteString(mutedStyle.Render(column(name, 16)) + value + "\n") }
	field("State", s.State)
	field("Battery", bar(s.Battery, 20)+fmt.Sprintf(" %d%%", s.Battery))
	if s.Error == "none" {
		field("Vacuum", goodStyle.Render("no problems"))
	} else {
		field("Vacuum", errorStyle.Render(s.Error))
	}
	if s.DockError == "none" {
		field("Dock", goodStyle.Render("no problems"))
	} else {
		field("Dock", errorStyle.Render(s.DockError))
	}
	if s.Cleaning {
		field("Cleaning", s.Job)
	}
	if s.Cleaning && s.Progress > 0 {
		field("Progress", bar(s.Progress, 20)+fmt.Sprintf(" %d%%", s.Progress))
	}
	label := "Last cleaning"
	if s.Cleaning {
		label = "So far"
	}
	field(label, fmt.Sprintf("%.1f m² in %s", s.CleanArea, app.FormatDuration(d.status.CleanTime)))
	field("Fan speed", s.FanSpeed)
	if s.WaterFlow != "" {
		field("Water flow", s.WaterFlow)
	}
	if s.MopRoute != "" {
		field("Mop route", s.MopRoute)
	}
	if s.DryingMop {
		field("Mop", "drying")
	}
	return b.String()
}

func (d *dashboard) mapSection(width, height int) string {
	if d.floor == nil {
		return ""
	}
	const legendWidth = 24
	var legend strings.Builder
	for _, room := range app.NewMapRooms(d.floor) {
		legend.WriteString(lipgloss.NewStyle().Foreground(roomColor(room.ID)).Render("■") + " " +
			column(roomName(room), legendWidth-11) + mutedStyle.Render(fmt.Sprintf("%.1f m²", room.Area)) + "\n")
	}
	legend.WriteString(lipgloss.NewStyle().Foreground(robotColor).Render("■") + " vacuum\n")
	legend.WriteString(lipgloss.NewStyle().Foreground(dockColor).Render("■") + " dock")
	return lipgloss.JoinHorizontal(lipgloss.Top, renderMap(d.floor, width-legendWidth-2, height), "  ", legend.String())
}

// rows returns the list shown in the current section.
func (d *dashboard) rows() (header string, rows []string) {
	switch d.section {
	case sectionRooms:
		header = mutedStyle.Render(fmt.Sprintf("Clean each room %d×", d.repeat)) + "\n"
		for _, r := range d.rooms {
			mark := "[ ] "
			if d.selected[r.ID] {
				mark = "[x] "
			}
			rows = append(rows, mark+roomName(r))
		}
	case sectionSettings:
		for _, s := range d.settings {
			rows = append(rows, column(s.Name, 21)+column(s.Value, 17)+mutedStyle.Render(s.Description))
		}
	case sectionDock:
		for _, a := range dockActions {
			rows = append(rows, a.name)
		}
	case sectionParts:
		for i, p := range app.NewConsumables(d.parts) {
			rows = append(rows, column(p.Part, 17)+bar(d.parts[i].Remaining, 20)+fmt.Sprintf(" %3d%%  ", p.Remaining)+
				mutedStyle.Render(p.Used+" of "+p.Life))
		}
	case sectionHistory:
		header = fmt.Sprintf("%d cleanings, %.1f hours, %.1f m²\n", d.history.Cleanings, d.history.Hours, d.history.Area)
		for _, r := range d.history.Recent {
			result := goodStyle.Render("completed")
			if r.Error != "none" {
				result = errorStyle.Render(r.Error)
			} else if !r.Completed {
				result = warnStyle.Render("interrupted")
			}
			rows = append(rows, column(r.Begin.Local().Format("Mon 2 Jan 15:04"), 18)+
				column(app.FormatDuration(time.Duration(r.Minutes)*time.Minute), 8)+
				column(fmt.Sprintf("%.1f m²", r.Area), 11)+column(r.Job, 14)+result)
		}
	case sectionRoutines:
		for _, r := range d.routines {
			rows = append(rows, r.Name)
		}
	case sectionSchedules:
		header = mutedStyle.Render("  " + column("", 5) + "minute hour day month weekday")
		for _, s := range d.schedules {
			rows = append(rows, column(app.OnOff(s.Enabled), 5)+s.Cron)
		}
	}
	return header, rows
}
