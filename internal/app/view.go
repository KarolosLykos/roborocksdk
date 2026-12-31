package app

import (
	"math"
	"strconv"
	"time"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/floormap"
)

// The types below are what the tools output as JSON.

// Vacuum describes a device of the account.
type Vacuum struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Product   string `json:"product"`
	Model     string `json:"model"`
	Protocol  string `json:"protocol"`
	Firmware  string `json:"firmware"`
	Supported bool   `json:"supported"`
}

// NewVacuum leaves out the device's key.
func NewVacuum(d roborocksdk.DeviceInfo) Vacuum {
	return Vacuum{d.ID, d.Name, d.Product, d.Model, d.Protocol, d.Firmware, d.Supported()}
}

// Status is what a vacuum is doing.
type Status struct {
	Name         string  `json:"name"`
	State        string  `json:"state"`
	Battery      int     `json:"battery" jsonschema:"charge in percent"`
	Charging     bool    `json:"charging"`
	Error        string  `json:"error" jsonschema:"problem with the vacuum, or none"`
	DockError    string  `json:"dock_error" jsonschema:"problem with the dock, or none"`
	Cleaning     bool    `json:"cleaning" jsonschema:"whether a cleaning is in progress or paused"`
	Job          string  `json:"job" jsonschema:"what is being cleaned"`
	Progress     int     `json:"progress" jsonschema:"percentage done, 0 if unknown"`
	CleanMinutes int     `json:"clean_minutes" jsonschema:"duration of the current or last cleaning"`
	CleanArea    float64 `json:"clean_area" jsonschema:"square metres cleaned in the current or last cleaning"`
	FanSpeed     string  `json:"fan_speed"`
	WaterFlow    string  `json:"water_flow,omitempty"`
	MopRoute     string  `json:"mop_route,omitempty"`
	DryingMop    bool    `json:"drying_mop"`
	MapID        *int    `json:"map_id,omitempty"`
}

// NewStatus converts a status of the vacuum called name.
func NewStatus(name string, s *roborocksdk.Status) Status {
	v := Status{
		Name: name, State: s.State.String(), Battery: s.Battery, Charging: s.Charging,
		Error: s.Error.String(), DockError: s.DockError.String(), Cleaning: s.Cleaning, Job: s.Job.String(),
		Progress: s.Progress, CleanMinutes: minutes(s.CleanTime), CleanArea: round(s.CleanArea),
		FanSpeed: s.FanSpeed.String(), DryingMop: s.DryingMop, MapID: s.MapID,
	}
	if s.WaterFlow != 0 {
		v.WaterFlow = s.WaterFlow.String()
	}
	if s.MopRoute != 0 {
		v.MopRoute = s.MopRoute.String()
	}
	return v
}

// Room is a room of the current map.
type Room struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Area is only known from the map.
	Area   float64         `json:"area,omitempty" jsonschema:"square metres"`
	Center *floormap.Point `json:"center,omitempty" jsonschema:"position on the map in millimetres"`
}

// NewRooms converts the rooms of a vacuum.
func NewRooms(rooms []roborocksdk.FloorRoom) []Room {
	views := make([]Room, len(rooms))
	for i, r := range rooms {
		views[i] = Room{ID: r.ID, Name: r.Name}
	}
	return views
}

// NewMapRooms converts the rooms of a map.
func NewMapRooms(m *floormap.Map) []Room {
	views := make([]Room, len(m.Rooms))
	for i, r := range m.Rooms {
		views[i] = Room{ID: r.ID, Name: r.Name, Area: round(r.Area), Center: &r.Center}
	}
	return views
}

// Consumable is the wear of a part.
type Consumable struct {
	Part      string `json:"part"`
	Remaining int    `json:"remaining" jsonschema:"percentage left"`
	Used      string `json:"used"`
	Life      string `json:"life"`
}

// NewConsumables converts the wear of parts.
func NewConsumables(consumables []roborocksdk.Consumable) []Consumable {
	views := make([]Consumable, len(consumables))
	for i, c := range consumables {
		views[i] = Consumable{Part: c.Part.String(), Remaining: c.Remaining}
		if c.Life > 0 {
			views[i].Used, views[i].Life = FormatDuration(c.Used), FormatDuration(c.Life)
		} else {
			views[i].Used, views[i].Life = uses(c.Uses), uses(c.MaxUses)
		}
	}
	return views
}

// Cleaning is a past cleaning.
type Cleaning struct {
	ID        int64     `json:"id"`
	Begin     time.Time `json:"begin"`
	End       time.Time `json:"end"`
	Minutes   int       `json:"minutes"`
	Area      float64   `json:"area" jsonschema:"square metres"`
	Job       string    `json:"job" jsonschema:"what was cleaned"`
	Completed bool      `json:"completed"`
	Error     string    `json:"error"`
}

// NewCleaning converts a past cleaning.
func NewCleaning(r *roborocksdk.CleanRecord) Cleaning {
	return Cleaning{r.ID, r.Begin, r.End, minutes(r.Duration), round(r.Area), r.Job.String(), r.Completed, r.Error.String()}
}

// History sums up all cleanings, and has the details of recent ones.
type History struct {
	Cleanings int        `json:"cleanings"`
	Hours     float64    `json:"hours"`
	Area      float64    `json:"area" jsonschema:"square metres"`
	Recent    []Cleaning `json:"recent"`
}

// NewHistory converts a history with the given recent cleanings.
func NewHistory(h *roborocksdk.History, recent []Cleaning) History {
	return History{h.Cleanings, round(h.Time.Hours()), round(h.Area), recent}
}

// Floor is a saved map.
type Floor struct {
	ID    int       `json:"id"`
	Name  string    `json:"name"`
	Saved time.Time `json:"saved"`
	InUse bool      `json:"in_use"`
}

// NewFloors converts the saved maps. The map in use may be nil.
func NewFloors(maps []roborocksdk.SavedMap, inUse *int) []Floor {
	views := make([]Floor, len(maps))
	for i, m := range maps {
		views[i] = Floor{m.ID, m.Name, m.Saved, inUse != nil && *inUse == m.ID}
	}
	return views
}

// Schedule is a planned cleaning.
type Schedule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Cron    string `json:"cron" jsonschema:"minute, hour, day of month, month and day of week"`
}

// NewSchedules converts planned cleanings.
func NewSchedules(schedules []roborocksdk.Schedule) []Schedule {
	views := make([]Schedule, len(schedules))
	for i, s := range schedules {
		views[i] = Schedule{s.ID, s.Enabled, s.Cron}
	}
	return views
}

func minutes(d time.Duration) int { return int(d.Round(time.Minute).Minutes()) }

func round(v float64) float64 { return math.Round(v*10) / 10 }

func uses(n int) string {
	if n == 1 {
		return "1 use"
	}
	return strconv.Itoa(n) + " uses"
}
