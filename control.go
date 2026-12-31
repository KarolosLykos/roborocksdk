package roborocksdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/karoloslykos/roborocksdk/floormap"
)

const (
	// maxRepeat is how many times a room or zone can be cleaned in one go.
	maxRepeat = 3

	// codeActionLocked is returned while the vacuum is still busy stopping.
	codeActionLocked = -10003
)

// dockRetryDelay is how long to wait for the vacuum to have stopped. It is a
// variable for the tests.
var dockRetryDelay = 2 * time.Second

// Start cleans the whole floor, or resumes doing so.
func (d *Device) Start(ctx context.Context) error { return d.command(ctx, "app_start", nil) }

// Pause interrupts what the vacuum is doing. Use [Device.Resume] to continue.
func (d *Device) Pause(ctx context.Context) error { return d.command(ctx, "app_pause", nil) }

// Stop ends the cleaning. The vacuum stays where it is.
func (d *Device) Stop(ctx context.Context) error { return d.command(ctx, "app_stop", nil) }

// Resume continues a paused cleaning, whether of the whole floor, of rooms or
// of zones. It returns [ErrNothingToResume] if there is none.
func (d *Device) Resume(ctx context.Context) error {
	status, err := d.Status(ctx)
	if err != nil {
		return err
	}
	switch status.Job {
	case JobNone:
		return ErrNothingToResume
	case JobZones:
		return d.command(ctx, "resume_zoned_clean", nil)
	case JobRooms:
		return d.command(ctx, "resume_segment_clean", nil)
	default:
		return d.command(ctx, "app_start", nil)
	}
}

// Dock sends the vacuum back to its dock. Vacuums refuse this for a few seconds
// after being paused, in which case it is tried again until ctx is done, for at
// most ten seconds.
func (d *Device) Dock(ctx context.Context) error {
	for attempt := 1; ; attempt++ {
		err := d.command(ctx, "app_charge", nil)
		e, ok := errors.AsType[*DeviceError](err)
		if !ok || e.Code != codeActionLocked || attempt == 5 {
			return err
		}
		select {
		case <-time.After(dockRetryDelay):
		case <-ctx.Done():
			return err
		}
	}
}

// Locate makes the vacuum say where it is.
func (d *Device) Locate(ctx context.Context) error { return d.command(ctx, "find_me", nil) }

// CleanSpot cleans the area around the vacuum.
func (d *Device) CleanSpot(ctx context.Context) error { return d.command(ctx, "app_spot", nil) }

// CleanRooms cleans the rooms with the given IDs, each of them repeat times (1
// to 3). See [Device.Rooms] for the IDs.
func (d *Device) CleanRooms(ctx context.Context, rooms []int, repeat int) error {
	if len(rooms) == 0 {
		return errors.New("roborocksdk: no rooms to clean")
	}
	if err := checkRepeat(repeat); err != nil {
		return err
	}
	type segments struct {
		Segments []int `json:"segments"`
		Repeat   int   `json:"repeat"`
	}
	return d.command(ctx, "app_segment_clean", []segments{{rooms, repeat}})
}

// Area is a rectangle on the map, between two opposite corners.
type Area struct{ From, To floormap.Point }

// CleanZones cleans the given areas, each of them repeat times (1 to 3).
// Positions are those of the current map.
func (d *Device) CleanZones(ctx context.Context, zones []Area, repeat int) error {
	if len(zones) == 0 {
		return errors.New("roborocksdk: no zones to clean")
	}
	if err := checkRepeat(repeat); err != nil {
		return err
	}
	params := make([][5]int, len(zones))
	for i, z := range zones {
		params[i] = [5]int{
			min(z.From.X, z.To.X), min(z.From.Y, z.To.Y),
			max(z.From.X, z.To.X), max(z.From.Y, z.To.Y), repeat,
		}
		if params[i][0] == params[i][2] || params[i][1] == params[i][3] {
			return fmt.Errorf("roborocksdk: zone %d has no surface", i+1)
		}
	}
	return d.command(ctx, "app_zoned_clean", params)
}

func checkRepeat(repeat int) error {
	if repeat < 1 || repeat > maxRepeat {
		return fmt.Errorf("roborocksdk: cannot clean %d times, only 1 to %d", repeat, maxRepeat)
	}
	return nil
}

// GoTo sends the vacuum to a position on the current map, without cleaning.
func (d *Device) GoTo(ctx context.Context, target floormap.Point) error {
	return d.command(ctx, "app_goto_target", [2]int{target.X, target.Y})
}

// Limits of [Move].
const (
	MaxVelocity = 0.3
	MaxTurn     = math.Pi / 2
	MaxMoveTime = 5 * time.Second
)

// Move is a movement by remote control.
type Move struct {
	// Velocity is in metres per second, negative to go backwards.
	Velocity float64
	// Turn is in radians per second, positive to turn left.
	Turn float64
	// Duration is how long the movement lasts, if no other follows.
	Duration time.Duration
}

// StartRemoteControl lets the vacuum be driven with [Device.Move]. It takes the
// vacuum a few seconds to be ready.
func (d *Device) StartRemoteControl(ctx context.Context) error {
	return d.command(ctx, "app_rc_start", nil)
}

// StopRemoteControl ends driving the vacuum.
func (d *Device) StopRemoteControl(ctx context.Context) error {
	return d.command(ctx, "app_rc_end", nil)
}

// Move drives the vacuum. Call [Device.StartRemoteControl] first.
func (d *Device) Move(ctx context.Context, m Move) error {
	if !(math.Abs(m.Velocity) <= MaxVelocity) || !(math.Abs(m.Turn) <= MaxTurn) ||
		m.Duration <= 0 || m.Duration > MaxMoveTime {
		return errors.New("roborocksdk: movement out of range")
	}
	type move struct {
		Velocity float64 `json:"velocity"`
		Omega    float64 `json:"omega"`
		Duration int64   `json:"duration"` // milliseconds
		Sequence uint32  `json:"seqnum"`
	}
	return d.command(ctx, "app_rc_move", []move{{m.Velocity, m.Turn, m.Duration.Milliseconds(), d.moves.Add(1)}})
}

// command calls a method that only returns an acknowledgement.
func (d *Device) command(ctx context.Context, method string, params any) error {
	result, err := d.Call(ctx, method, params)
	if err != nil {
		return err
	}
	var answer string
	if json.Unmarshal(first(result), &answer) == nil && answer != "" && answer != "ok" {
		return &DeviceError{Method: method, Message: answer}
	}
	return nil
}

// query calls a method and decodes its result, which vacuums may or may not
// wrap in a list.
func query[T any](ctx context.Context, d *Device, method string, params any) (T, error) {
	var value T
	result, err := d.Call(ctx, method, params)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(first(result), &value); err != nil {
		return value, fmt.Errorf("roborocksdk: %s: decode result: %w", method, err)
	}
	return value, nil
}

// first returns the first element of a list, and anything else as it is.
func first(result json.RawMessage) json.RawMessage {
	var list []json.RawMessage
	if json.Unmarshal(result, &list) == nil && len(list) > 0 {
		return list[0]
	}
	return result
}
