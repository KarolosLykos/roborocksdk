package roborocksdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Schedule is a cleaning planned on the vacuum.
type Schedule struct {
	ID      string
	Enabled bool
	// Cron is when the cleaning starts, in the vacuum's time zone: the minute,
	// hour, day of the month, month and day of the week.
	Cron string
	// Action is what is to be done, in the vacuum's own format.
	Action json.RawMessage
}

// Schedules returns the cleanings planned on the vacuum. Those that are kept
// in Roborock's cloud are not included.
func (d *Device) Schedules(ctx context.Context) ([]Schedule, error) {
	result, err := d.Call(ctx, "get_timer", nil)
	if err != nil {
		return nil, err
	}
	schedules, err := decodeSchedules(result)
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: get_timer: decode result: %w", err)
	}
	return schedules, nil
}

// decodeSchedules decodes a list of [ID, "on" or "off", [cron, action]] lists.
func decodeSchedules(result json.RawMessage) ([]Schedule, error) {
	var timers [][]json.RawMessage
	if err := json.Unmarshal(result, &timers); err != nil {
		return nil, err
	}
	schedules := make([]Schedule, len(timers))
	for i, timer := range timers {
		if len(timer) < 3 {
			return nil, errors.New("schedule is incomplete")
		}
		var id flexStr
		var state string
		var plan []json.RawMessage
		err := errors.Join(json.Unmarshal(timer[0], &id), json.Unmarshal(timer[1], &state), json.Unmarshal(timer[2], &plan))
		if err != nil {
			return nil, err
		}
		s := Schedule{ID: string(id), Enabled: state == "on"}
		if len(plan) > 0 {
			if err := json.Unmarshal(plan[0], &s.Cron); err != nil {
				return nil, err
			}
		}
		if len(plan) > 1 {
			s.Action = plan[1]
		}
		schedules[i] = s
	}
	return schedules, nil
}

// EnableSchedule turns a schedule on or off.
func (d *Device) EnableSchedule(ctx context.Context, id string, on bool) error {
	state := "off"
	if on {
		state = "on"
	}
	return d.command(ctx, "upd_timer", []string{id, state})
}

// DeleteSchedule removes a schedule.
func (d *Device) DeleteSchedule(ctx context.Context, id string) error {
	return d.command(ctx, "del_timer", []string{id})
}
