package roborocksdk

import (
	"encoding/json"
	"fmt"
	"time"
)

// Status is what a vacuum reports about itself.
type Status struct {
	State State
	// Battery is the charge in percent.
	Battery int
	// Error is ErrorNone when there is no problem.
	Error ErrorCode
	// CleanTime and CleanArea, in square metres, are those of the current or
	// last cleaning.
	CleanTime time.Duration
	CleanArea float64
	// Cleaning reports whether a cleaning is in progress, including when it is
	// paused or interrupted for charging. Job is what is being cleaned.
	Cleaning bool
	Job      Job
	// Progress is how much of the cleaning is done in percent, or 0 if the
	// vacuum doesn't tell.
	Progress int
	// Charging reports whether the vacuum is on its dock and charging or full.
	Charging bool
	// DryingMop reports whether the dock is drying the mop.
	DryingMop bool
	// DockError is DockErrorNone when there is no problem with the dock.
	DockError DockError
	// FanPower is the suction level. Its meaning depends on the model.
	FanPower int
	// WaterLevel and MopMode are nil on models without them. Their meaning
	// depends on the model.
	WaterLevel *int
	MopMode    *int
	// DoNotDisturb reports whether do-not-disturb hours are enabled.
	DoNotDisturb bool
	// MapID is the saved map in use, or nil if there is none.
	MapID *int
	// Raw is the vacuum's full response, which has more model-specific fields.
	Raw json.RawMessage
}

func decodeStatus(result json.RawMessage) (*Status, error) {
	raw := first(result)
	var s struct {
		State      *State    `json:"state"`
		Battery    int       `json:"battery"`
		Error      ErrorCode `json:"error_code"`
		CleanTime  int64     `json:"clean_time"` // seconds
		CleanArea  int64     `json:"clean_area"` // square millimetres
		Job        Job       `json:"in_cleaning"`
		Progress   int       `json:"clean_percent"`
		Charging   int       `json:"charge_status"`
		DryingMop  int       `json:"dry_status"`
		DockError  DockError `json:"dock_error_status"`
		FanPower   int       `json:"fan_power"`
		WaterLevel *int      `json:"water_box_mode"`
		MopMode    *int      `json:"mop_mode"`
		DND        int       `json:"dnd_enabled"`
		MapStatus  *int      `json:"map_status"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("roborocksdk: decode status: %w", err)
	}
	if s.State == nil {
		return nil, fmt.Errorf("roborocksdk: unexpected status: %.100s", raw)
	}
	status := &Status{
		State: *s.State, Battery: s.Battery, Error: s.Error,
		CleanTime: time.Duration(s.CleanTime) * time.Second,
		CleanArea: float64(s.CleanArea) / 1e6,
		Cleaning:  s.Job != JobNone, Job: s.Job, Progress: s.Progress,
		Charging:  s.Charging == 1 || *s.State == StateCharging || *s.State == StateFullyCharged,
		DryingMop: s.DryingMop != 0, DockError: s.DockError,
		FanPower: s.FanPower, WaterLevel: s.WaterLevel, MopMode: s.MopMode,
		DoNotDisturb: s.DND != 0, Raw: raw,
	}
	const noMap = 63
	if s.MapStatus != nil {
		if id := *s.MapStatus >> 2; id != noMap {
			status.MapID = &id
		}
	}
	return status, nil
}

// Job is what is being cleaned.
type Job int

// The kinds of cleaning.
const (
	JobNone          Job = 0
	JobFloor         Job = 1
	JobZones         Job = 2
	JobRooms         Job = 3
	JobMapping       Job = 4
	JobRoomsAndZones Job = 11
)

var jobNames = map[Job]string{
	JobNone: "none", JobFloor: "whole floor", JobZones: "zones", JobRooms: "rooms",
	JobMapping: "mapping", JobRoomsAndZones: "rooms and zones",
}

func (j Job) String() string { return nameOf(jobNames, j, "job") }

// DockError is a problem reported by a dock.
type DockError int

// DockErrorNone means there is no problem.
const DockErrorNone DockError = 0

var dockErrorNames = map[DockError]string{
	DockErrorNone: "none",
	32:            "no dust bag or filter",
	33:            "dust bag or filter out of place",
	34:            "air duct blocked",
	35:            "auto-empty voltage error",
	38:            "clean water tank empty",
	39:            "dirty water tank full",
	42:            "maintenance brush jammed",
	44:            "dirty water tank latch open or water filter blocked",
	46:            "no dustbin",
	53:            "cleaning tank full or blocked",
}

func (e DockError) String() string { return nameOf(dockErrorNames, e, "dock error") }

// nameOf returns the name of a value, or else its kind and number.
func nameOf[T ~int](names map[T]string, value T, kind string) string {
	if name, ok := names[value]; ok {
		return name
	}
	return fmt.Sprintf("%s %d", kind, int(value))
}

// State is what a vacuum is doing. Newer models may report values that are not
// among the constants.
type State int

// The states vacuums report.
const (
	StateUnknown            State = 0
	StateStarting           State = 1
	StateDisconnected       State = 2
	StateIdle               State = 3
	StateRemoteControl      State = 4
	StateCleaning           State = 5
	StateReturningToDock    State = 6
	StateManualMode         State = 7
	StateCharging           State = 8
	StateChargingProblem    State = 9
	StatePaused             State = 10
	StateSpotCleaning       State = 11
	StateError              State = 12
	StateShuttingDown       State = 13
	StateUpdating           State = 14
	StateDocking            State = 15
	StateGoingToTarget      State = 16
	StateZoneCleaning       State = 17
	StateRoomCleaning       State = 18
	StateEmptyingDustbin    State = 22
	StateWashingMop         State = 23
	StateWashingMop2        State = 25
	StateReturningToWashMop State = 26
	StateInCall             State = 28
	StateMapping            State = 29
	StatePatrolling         State = 32
	StateAttachingMop       State = 33
	StateDetachingMop       State = 34
	StateFullyCharged       State = 100
	StateOffline            State = 101
	StateLocked             State = 103
)

var stateNames = map[State]string{
	StateUnknown:            "unknown",
	StateStarting:           "starting",
	StateDisconnected:       "disconnected from charger",
	StateIdle:               "idle",
	StateRemoteControl:      "remote controlled",
	StateCleaning:           "cleaning",
	StateReturningToDock:    "returning to dock",
	StateManualMode:         "manual mode",
	StateCharging:           "charging",
	StateChargingProblem:    "charging problem",
	StatePaused:             "paused",
	StateSpotCleaning:       "spot cleaning",
	StateError:              "error",
	StateShuttingDown:       "shutting down",
	StateUpdating:           "updating",
	StateDocking:            "docking",
	StateGoingToTarget:      "going to target",
	StateZoneCleaning:       "cleaning zones",
	StateRoomCleaning:       "cleaning rooms",
	StateEmptyingDustbin:    "emptying the dustbin",
	StateWashingMop:         "washing the mop",
	StateWashingMop2:        "washing the mop",
	StateReturningToWashMop: "returning to wash the mop",
	StateInCall:             "in a call",
	StateMapping:            "mapping",
	StatePatrolling:         "patrolling",
	StateAttachingMop:       "attaching the mop",
	StateDetachingMop:       "detaching the mop",
	StateFullyCharged:       "fully charged",
	StateOffline:            "offline",
	StateLocked:             "locked",
}

func (s State) String() string { return nameOf(stateNames, s, "state") }

// ErrorCode is a problem reported by a vacuum. Newer models may report values
// that String does not know.
type ErrorCode int

// ErrorNone means there is no problem.
const ErrorNone ErrorCode = 0

var errorNames = map[ErrorCode]string{
	ErrorNone: "none",
	1:         "lidar blocked",
	2:         "bumper stuck",
	3:         "wheels suspended",
	4:         "cliff sensor error",
	5:         "main brush jammed",
	6:         "side brush jammed",
	7:         "wheels jammed",
	8:         "vacuum trapped",
	9:         "no dustbin",
	10:        "filter wet or blocked",
	11:        "strong magnetic field detected",
	12:        "low battery",
	13:        "charging error",
	14:        "battery error",
	15:        "wall sensor dirty",
	16:        "vacuum tilted",
	17:        "side brush error",
	18:        "fan error",
	19:        "dock not connected to power",
	20:        "optical flow sensor dirty",
	21:        "vertical bumper pressed",
	22:        "dock locator error",
	23:        "failed to return to dock",
	24:        "no-go zone detected",
	25:        "camera error",
	26:        "wall sensor error",
	27:        "mop lift jammed",
	28:        "vacuum on carpet",
	29:        "filter blocked",
	30:        "invisible wall detected",
	31:        "cannot cross carpet",
	32:        "internal error",
	34:        "auto-empty dock needs cleaning",
	35:        "auto-empty dock voltage error",
	36:        "mop wash roller jammed",
	37:        "mop wash roller not lowered properly",
	38:        "check the clean water tank",
	39:        "check the dirty water tank",
	40:        "reinstall the water filter",
	41:        "clean water tank empty",
	42:        "water filter not installed correctly",
	43:        "positioning button error",
	44:        "clean the dock water filter",
	45:        "mop wash roller jammed",
	48:        "water supply error",
	49:        "water drain error",
	51:        "temperature protection",
	52:        "wash carousel error",
	53:        "wash carousel full of water",
	54:        "water carriage dropped",
	55:        "check the wash carousel",
	56:        "audio error",
}

func (c ErrorCode) String() string { return nameOf(errorNames, c, "error") }
