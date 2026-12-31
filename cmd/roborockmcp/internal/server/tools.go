package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

func readOnly(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, OpenWorldHint: new(false)}
}

func changes(title string, idempotent, destructive bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, IdempotentHint: idempotent, DestructiveHint: new(destructive), OpenWorldHint: new(false)}
}

// vacuumInput is the input of tools for one vacuum.
type vacuumInput struct {
	Vacuum string `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
}

func (s *Server) addReadTools(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_vacuums", Description: "List the user's vacuums and other Roborock devices.",
		Annotations: readOnly("List vacuums"),
	}, s.listVacuums)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_status",
		Description: "What a vacuum is doing: its state, battery, problems, progress of the cleaning, and suction and mopping levels.",
		Annotations: readOnly("Get status"),
	}, s.getStatus)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_rooms", Description: "List the rooms a vacuum knows, for use with start_cleaning.",
		Annotations: readOnly("List rooms"),
	}, s.listRooms)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_map",
		Description: "Get the map as an image, with the size and position of the rooms and the position of the vacuum (blue) and dock (green). " +
			"Positions are in millimetres, with y pointing up. Needs the internet.",
		Annotations: readOnly("Get map"),
	}, s.getMap)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_settings", Description: "Get a vacuum's settings with their possible values, for use with change_setting.",
		Annotations: readOnly("Get settings"),
	}, s.getSettings)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_consumables", Description: "Get the wear of brushes, filter and other parts that have to be cleaned or replaced.",
		Annotations: readOnly("Get consumables"),
	}, s.getConsumables)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_history", Description: "Get the totals of all cleanings and the details of recent ones.",
		Annotations: readOnly("Get history"),
	}, s.getHistory)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_plans",
		Description: "List the routines made in the Roborock app and the schedules stored on the vacuum.",
		Annotations: readOnly("List routines and schedules"),
	}, s.listPlans)
}

func (s *Server) addWriteTools(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "start_cleaning",
		Description: "Start cleaning the whole floor, or only the given rooms or zones. This makes the vacuum drive around the house. " +
			"To vacuum without mopping, or change the suction, use change_setting first.",
		Annotations: changes("Start cleaning", false, false),
	}, s.startCleaning)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "control_vacuum",
		Description: "Pause, resume or stop the cleaning, return to the dock, or have the vacuum say where it is (locate). " +
			"At the dock: empty the dustbin, wash or dry the mop, or stop doing so.",
		InputSchema: schemaWithEnum[controlInput]("action", actionNames()),
		Annotations: changes("Control vacuum", true, false),
	}, s.controlVacuum)
	var names []string
	for _, setting := range app.Settings() {
		names = append(names, setting.Name)
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "change_setting",
		Description: "Change a setting, such as fan-speed, water-flow, clean-type (vacuum, mop or both), volume or do-not-disturb. See get_settings for the possible values.",
		InputSchema: schemaWithEnum[settingInput]("name", names),
		Annotations: changes("Change setting", true, false),
	}, s.changeSetting)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "run_routine", Description: "Start a routine made in the Roborock app. See list_plans.",
		Annotations: changes("Run routine", false, false),
	}, s.runRoutine)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "enable_schedule", Description: "Turn a schedule stored on the vacuum on or off. See list_plans for the IDs.",
		Annotations: changes("Turn schedule on or off", true, false),
	}, s.enableSchedule)
}

func (s *Server) addDeleteTools(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "delete_schedule", Description: "Delete a schedule stored on the vacuum. This can't be undone; confirm with the user first.",
		Annotations: changes("Delete schedule", true, true),
	}, s.deleteSchedule)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "reset_consumable",
		Description: "Tell the vacuum that a part, as named by get_consumables, was cleaned or replaced. " +
			"This can't be undone; confirm with the user that they did so.",
		Annotations: changes("Reset consumable", true, true),
	}, s.resetConsumable)
}

type vacuumsOutput struct {
	Vacuums []app.Vacuum `json:"vacuums"`
}

func (s *Server) listVacuums(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, vacuumsOutput, error) {
	out := vacuumsOutput{Vacuums: []app.Vacuum{}}
	session, err := s.load(ctx)
	if err != nil {
		return nil, out, err
	}
	var names []string
	for _, d := range session.Home.Devices {
		v := app.NewVacuum(d)
		out.Vacuums = append(out.Vacuums, v)
		name := v.Name + " (" + v.Product + ")"
		if !v.Supported {
			name += ", which is not supported"
		}
		names = append(names, name)
	}
	return text("%d device(s): %s", len(names), strings.Join(names, "; ")), out, nil
}

func (s *Server) getStatus(ctx context.Context, _ *mcp.CallToolRequest, in vacuumInput) (*mcp.CallToolResult, app.Status, error) {
	device, session, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, app.Status{}, err
	}
	status, err := device.Status(ctx)
	if err != nil {
		return nil, app.Status{}, err
	}
	_ = session.RememberAddress(device) // merely makes connecting faster
	out := app.NewStatus(device.Info().Name, status)
	summary := fmt.Sprintf("%s is %s, battery %d%%.", out.Name, out.State, out.Battery)
	if out.Cleaning {
		summary += fmt.Sprintf(" Cleaning %s: %.1f m² in %d minutes so far.", out.Job, out.CleanArea, out.CleanMinutes)
	}
	if out.Error != "none" {
		summary += " Problem: " + out.Error + "."
	}
	if out.DockError != "none" {
		summary += " Problem with the dock: " + out.DockError + "."
	}
	return text("%s", summary), out, nil
}

type roomsOutput struct {
	Rooms []app.Room `json:"rooms"`
}

func (s *Server) listRooms(ctx context.Context, _ *mcp.CallToolRequest, in vacuumInput) (*mcp.CallToolResult, roomsOutput, error) {
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, roomsOutput{}, err
	}
	rooms, err := device.Rooms(ctx)
	if err != nil {
		return nil, roomsOutput{}, err
	}
	names := make([]string, len(rooms))
	for i, r := range rooms {
		names[i] = fmt.Sprintf("%s (%d)", r.Name, r.ID)
	}
	return text("%s", strings.Join(names, ", ")), roomsOutput{app.NewRooms(rooms)}, nil
}

type mapOutput struct {
	Rooms []app.Room      `json:"rooms"`
	Robot *floormap.Point `json:"robot,omitempty"`
	Dock  *floormap.Point `json:"dock,omitempty"`
}

func (s *Server) getMap(ctx context.Context, _ *mcp.CallToolRequest, in vacuumInput) (*mcp.CallToolResult, mapOutput, error) {
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, mapOutput{}, err
	}
	m, err := device.Map(ctx)
	if err != nil {
		return nil, mapOutput{}, err
	}
	return mapResult(m)
}

func mapResult(m *floormap.Map) (*mcp.CallToolResult, mapOutput, error) {
	var image bytes.Buffer
	if err := m.EncodePNG(&image, nil); err != nil {
		return nil, mapOutput{}, err
	}
	out := mapOutput{Rooms: app.NewMapRooms(m)}
	if m.Robot != nil {
		out.Robot = &m.Robot.Point
	}
	if m.Dock != nil {
		out.Dock = &m.Dock.Point
	}
	var b strings.Builder
	for _, r := range out.Rooms {
		fmt.Fprintf(&b, "%s (%d): %.1f m², center %d,%d\n", r.Name, r.ID, r.Area, r.Center.X, r.Center.Y)
	}
	result := text("%s", b.String())
	result.Content = append(result.Content, &mcp.ImageContent{Data: image.Bytes(), MIMEType: "image/png"})
	return result, out, nil
}

type settingsOutput struct {
	Settings []app.SettingValue `json:"settings"`
}

func (s *Server) getSettings(ctx context.Context, _ *mcp.CallToolRequest, in vacuumInput) (*mcp.CallToolResult, settingsOutput, error) {
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, settingsOutput{}, err
	}
	settings, err := app.ReadSettings(ctx, device)
	if err != nil {
		return nil, settingsOutput{}, err
	}
	var b strings.Builder
	for _, v := range settings {
		fmt.Fprintf(&b, "%s: %s (%s; values: %s)\n", v.Name, v.Value, v.Description, strings.Join(v.Values, ", "))
	}
	return text("%s", b.String()), settingsOutput{settings}, nil
}

type consumablesOutput struct {
	Consumables []app.Consumable `json:"consumables"`
}

func (s *Server) getConsumables(ctx context.Context, _ *mcp.CallToolRequest, in vacuumInput) (*mcp.CallToolResult, consumablesOutput, error) {
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, consumablesOutput{}, err
	}
	parts, err := device.Consumables(ctx)
	if err != nil {
		return nil, consumablesOutput{}, err
	}
	out := consumablesOutput{app.NewConsumables(parts)}
	var b strings.Builder
	for _, p := range out.Consumables {
		fmt.Fprintf(&b, "%s: %d%% left (used %s of %s)\n", p.Part, p.Remaining, p.Used, p.Life)
	}
	return text("%s", b.String()), out, nil
}

type historyInput struct {
	Vacuum string `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
	Limit  int    `json:"limit,omitempty" jsonschema:"how many recent cleanings to include, 5 by default and at most 20"`
}

func (s *Server) getHistory(ctx context.Context, _ *mcp.CallToolRequest, in historyInput) (*mcp.CallToolResult, app.History, error) {
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, app.History{}, err
	}
	history, err := device.History(ctx)
	if err != nil {
		return nil, app.History{}, err
	}
	limit := 5
	if in.Limit > 0 {
		limit = min(in.Limit, 20)
	}
	recent := []app.Cleaning{}
	for _, id := range history.Records[:min(limit, len(history.Records))] {
		record, err := device.CleanRecord(ctx, id)
		if err != nil {
			return nil, app.History{}, err
		}
		recent = append(recent, app.NewCleaning(record))
	}
	out := app.NewHistory(history, recent)
	var b strings.Builder
	fmt.Fprintf(&b, "%d cleanings in total, %.1f hours, %.1f m². Recent ones:\n", out.Cleanings, out.Hours, out.Area)
	for _, r := range recent {
		result := "completed"
		if r.Error != "none" {
			result = r.Error
		} else if !r.Completed {
			result = "interrupted"
		}
		fmt.Fprintf(&b, "%s: %s, %.1f m² in %d minutes, %s\n", r.Begin.Local().Format("Mon 2 Jan 2006 15:04"), r.Job, r.Area, r.Minutes, result)
	}
	return text("%s", b.String()), out, nil
}

type plansOutput struct {
	Routines  []roborocksdk.Routine `json:"routines"`
	Schedules []app.Schedule        `json:"schedules"`
}

func (s *Server) listPlans(ctx context.Context, _ *mcp.CallToolRequest, in vacuumInput) (*mcp.CallToolResult, plansOutput, error) {
	device, session, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, plansOutput{}, err
	}
	routines, err := s.client.Routines(ctx, session.Account, device.Info().ID)
	if err != nil {
		return nil, plansOutput{}, err
	}
	if routines == nil {
		routines = []roborocksdk.Routine{}
	}
	schedules, err := device.Schedules(ctx)
	if err != nil && !errors.Is(err, roborocksdk.ErrUnsupportedMethod) {
		return nil, plansOutput{}, err
	}
	out := plansOutput{routines, app.NewSchedules(schedules)}
	var b strings.Builder
	b.WriteString("Routines:\n")
	for _, r := range out.Routines {
		fmt.Fprintf(&b, "- %s\n", r.Name)
	}
	b.WriteString("Schedules (minute hour day month weekday):\n")
	for _, p := range out.Schedules {
		fmt.Fprintf(&b, "- %s, %s, ID %s\n", p.Cron, app.OnOff(p.Enabled), p.ID)
	}
	return text("%s", b.String()), out, nil
}

// done is the output of tools that only do something.
type done struct {
	Done string `json:"done"`
}

func success(format string, args ...any) (*mcp.CallToolResult, done, error) {
	message := fmt.Sprintf(format, args...)
	return text("%s", message), done{message}, nil
}

type zone struct {
	X1 int `json:"x1"`
	Y1 int `json:"y1"`
	X2 int `json:"x2"`
	Y2 int `json:"y2"`
}

type cleaningInput struct {
	Vacuum string   `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
	Rooms  []string `json:"rooms,omitempty" jsonschema:"names or IDs of the rooms to clean"`
	Zones  []zone   `json:"zones,omitempty" jsonschema:"rectangles to clean, between two opposite corners in millimetres on the map; not together with rooms"`
	Repeat int      `json:"repeat,omitempty" jsonschema:"how many times to clean the rooms or zones, 1 to 3"`
}

func (s *Server) startCleaning(ctx context.Context, _ *mcp.CallToolRequest, in cleaningInput) (*mcp.CallToolResult, done, error) {
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, done{}, err
	}
	repeat := in.Repeat
	if repeat == 0 {
		repeat = 1
	}
	switch {
	case len(in.Rooms) > 0 && len(in.Zones) > 0:
		return nil, done{}, errors.New("give either rooms or zones, not both")
	case len(in.Rooms) > 0:
		rooms, err := device.Rooms(ctx)
		if err != nil {
			return nil, done{}, err
		}
		ids, err := app.MatchRooms(rooms, in.Rooms)
		if err != nil {
			return nil, done{}, err
		}
		if err := device.CleanRooms(ctx, ids, repeat); err != nil {
			return nil, done{}, err
		}
		return success("Cleaning %s", strings.Join(in.Rooms, ", "))
	case len(in.Zones) > 0:
		areas := make([]roborocksdk.Area, len(in.Zones))
		for i, z := range in.Zones {
			areas[i] = roborocksdk.Area{From: floormap.Point{X: z.X1, Y: z.Y1}, To: floormap.Point{X: z.X2, Y: z.Y2}}
		}
		if err := device.CleanZones(ctx, areas, repeat); err != nil {
			return nil, done{}, err
		}
		return success("Cleaning %d zone(s)", len(areas))
	case repeat != 1:
		return nil, done{}, errors.New("repeat only works with rooms or zones")
	}
	if err := device.Start(ctx); err != nil {
		return nil, done{}, err
	}
	return success("Cleaning the whole floor")
}

var actions = []struct {
	name, done string
	do         func(*roborocksdk.Device, context.Context) error
}{
	{"pause", "Paused", (*roborocksdk.Device).Pause},
	{"resume", "Resumed", (*roborocksdk.Device).Resume},
	{"stop", "Stopped", (*roborocksdk.Device).Stop},
	{"dock", "Returning to the dock", (*roborocksdk.Device).Dock},
	{"locate", "The vacuum is saying where it is", (*roborocksdk.Device).Locate},
	{"empty_dustbin", "Emptying the dustbin", (*roborocksdk.Device).StartEmptying},
	{"stop_emptying", "Stopped emptying", (*roborocksdk.Device).StopEmptying},
	{"wash_mop", "Washing the mop", (*roborocksdk.Device).StartWashing},
	{"stop_washing", "Stopped washing", (*roborocksdk.Device).StopWashing},
	{"dry_mop", "Drying the mop", (*roborocksdk.Device).StartDrying},
	{"stop_drying", "Stopped drying", (*roborocksdk.Device).StopDrying},
}

func actionNames() []string {
	names := make([]string, len(actions))
	for i, a := range actions {
		names[i] = a.name
	}
	return names
}

type controlInput struct {
	Vacuum string `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
	Action string `json:"action"`
}

func (s *Server) controlVacuum(ctx context.Context, _ *mcp.CallToolRequest, in controlInput) (*mcp.CallToolResult, done, error) {
	for _, a := range actions {
		if a.name != in.Action {
			continue
		}
		device, _, err := s.device(ctx, in.Vacuum)
		if err != nil {
			return nil, done{}, err
		}
		if err := a.do(device, ctx); err != nil {
			return nil, done{}, err
		}
		return success("%s", a.done)
	}
	return nil, done{}, fmt.Errorf("unknown action %q; use one of %s", in.Action, strings.Join(actionNames(), ", "))
}

type settingInput struct {
	Vacuum string `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
	Name   string `json:"name"`
	Value  string `json:"value" jsonschema:"new value, for instance turbo, on, 40 or 22:00-08:00"`
}

func (s *Server) changeSetting(ctx context.Context, _ *mcp.CallToolRequest, in settingInput) (*mcp.CallToolResult, done, error) {
	setting, err := app.FindSetting(in.Name)
	if err != nil {
		return nil, done{}, err
	}
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, done{}, err
	}
	if err := setting.Set(ctx, device, in.Value); err != nil {
		return nil, done{}, err
	}
	value, err := setting.Get(ctx, device)
	if err != nil {
		return nil, done{}, fmt.Errorf("the setting was sent, but reading it back failed: %w", err)
	}
	return success("%s is now %s", setting.Name, value)
}

type routineInput struct {
	Vacuum  string `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
	Routine string `json:"routine" jsonschema:"name or ID of the routine"`
}

func (s *Server) runRoutine(ctx context.Context, _ *mcp.CallToolRequest, in routineInput) (*mcp.CallToolResult, done, error) {
	device, session, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, done{}, err
	}
	routines, err := s.client.Routines(ctx, session.Account, device.Info().ID)
	if err != nil {
		return nil, done{}, err
	}
	routine, err := app.FindRoutine(routines, in.Routine)
	if err != nil {
		return nil, done{}, err
	}
	if err := s.client.RunRoutine(ctx, session.Account, routine.ID); err != nil {
		return nil, done{}, err
	}
	return success("Started %s", routine.Name)
}

type scheduleInput struct {
	Vacuum  string `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
	ID      string `json:"id" jsonschema:"ID of the schedule"`
	Enabled bool   `json:"enabled"`
}

func (s *Server) enableSchedule(ctx context.Context, _ *mcp.CallToolRequest, in scheduleInput) (*mcp.CallToolResult, done, error) {
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, done{}, err
	}
	if err := device.EnableSchedule(ctx, in.ID, in.Enabled); err != nil {
		return nil, done{}, err
	}
	return success("Turned the schedule %s", app.OnOff(in.Enabled))
}

type deleteScheduleInput struct {
	Vacuum string `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
	ID     string `json:"id" jsonschema:"ID of the schedule"`
}

func (s *Server) deleteSchedule(ctx context.Context, _ *mcp.CallToolRequest, in deleteScheduleInput) (*mcp.CallToolResult, done, error) {
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, done{}, err
	}
	if err := device.DeleteSchedule(ctx, in.ID); err != nil {
		return nil, done{}, err
	}
	return success("Deleted the schedule")
}

type partInput struct {
	Vacuum string `json:"vacuum,omitempty" jsonschema:"name or ID of the vacuum; not needed if there is only one"`
	Part   string `json:"part" jsonschema:"the part, for instance filter"`
}

func (s *Server) resetConsumable(ctx context.Context, _ *mcp.CallToolRequest, in partInput) (*mcp.CallToolResult, done, error) {
	part, err := roborocksdk.ParsePart(in.Part)
	if err != nil {
		return nil, done{}, err
	}
	device, _, err := s.device(ctx, in.Vacuum)
	if err != nil {
		return nil, done{}, err
	}
	if err := device.ResetConsumable(ctx, part); err != nil {
		return nil, done{}, err
	}
	return success("Reset the counter of the %s", part)
}
