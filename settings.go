package roborocksdk

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Volume returns the volume of the vacuum's voice in percent.
func (d *Device) Volume(ctx context.Context) (int, error) {
	return query[int](ctx, d, "get_sound_volume", nil)
}

// SetVolume sets the volume of the vacuum's voice in percent.
func (d *Device) SetVolume(ctx context.Context, percent int) error {
	if percent < 0 || percent > 100 {
		return fmt.Errorf("roborocksdk: volume of %d%% is out of range", percent)
	}
	return d.command(ctx, "change_sound_volume", []int{percent})
}

// TestVolume makes the vacuum play a sound.
func (d *Device) TestVolume(ctx context.Context) error {
	return d.command(ctx, "test_sound_volume", nil)
}

type lockParam struct {
	Status int `json:"lock_status"`
}

// ChildLock reports whether the vacuum's buttons are disabled.
func (d *Device) ChildLock(ctx context.Context) (bool, error) {
	p, err := query[lockParam](ctx, d, "get_child_lock_status", nil)
	return p.Status != 0, err
}

// SetChildLock disables or enables the vacuum's buttons.
func (d *Device) SetChildLock(ctx context.Context, on bool) error {
	return d.command(ctx, "set_child_lock_status", lockParam{onOff(on)})
}

// StatusLight reports whether the vacuum's indicator light is enabled.
func (d *Device) StatusLight(ctx context.Context) (bool, error) {
	on, err := query[int](ctx, d, "get_led_status", nil)
	return on != 0, err
}

// SetStatusLight enables or disables the vacuum's indicator light.
func (d *Device) SetStatusLight(ctx context.Context, on bool) error {
	return d.command(ctx, "set_led_status", []int{onOff(on)})
}

// ObstacleAvoidance reports whether the vacuum tries not to touch obstacles.
func (d *Device) ObstacleAvoidance(ctx context.Context) (bool, error) {
	p, err := query[statusParam](ctx, d, "get_collision_avoid_status", nil)
	return p.Status != 0, err
}

// SetObstacleAvoidance sets whether the vacuum tries not to touch obstacles.
func (d *Device) SetObstacleAvoidance(ctx context.Context, on bool) error {
	return d.command(ctx, "set_collision_avoid_status", statusParam{onOff(on)})
}

// TimeOfDay is a time in the vacuum's time zone.
type TimeOfDay struct{ Hour, Minute int }

// ParseTimeOfDay parses a time such as "22:30".
func ParseTimeOfDay(s string) (TimeOfDay, error) {
	hour, minute, ok := strings.Cut(s, ":")
	h, hourErr := strconv.Atoi(hour)
	m, minuteErr := strconv.Atoi(minute)
	t := TimeOfDay{h, m}
	if !ok || hourErr != nil || minuteErr != nil || len(minute) != 2 || !t.valid() {
		return TimeOfDay{}, fmt.Errorf("roborocksdk: invalid time %q, want for instance 22:30", s)
	}
	return t, nil
}

func (t TimeOfDay) valid() bool {
	return t.Hour >= 0 && t.Hour < 24 && t.Minute >= 0 && t.Minute < 60
}

func (t TimeOfDay) String() string { return fmt.Sprintf("%02d:%02d", t.Hour, t.Minute) }

// Hours is a daily period, which may include midnight.
type Hours struct {
	Enabled  bool
	From, To TimeOfDay
}

func (h Hours) String() string {
	if !h.Enabled {
		return "off"
	}
	return h.From.String() + "–" + h.To.String()
}

// DoNotDisturb returns the hours in which the vacuum keeps quiet.
func (d *Device) DoNotDisturb(ctx context.Context) (Hours, error) {
	return d.hours(ctx, "get_dnd_timer")
}

// SetDoNotDisturb sets the hours in which the vacuum keeps quiet. Which things
// it refrains from can be chosen in the Roborock app.
func (d *Device) SetDoNotDisturb(ctx context.Context, h Hours) error {
	return d.setHours(ctx, "set_dnd_timer", "close_dnd_timer", h)
}

// OffPeakCharging returns the hours to which charging is limited.
func (d *Device) OffPeakCharging(ctx context.Context) (Hours, error) {
	return d.hours(ctx, "get_valley_electricity_timer")
}

// SetOffPeakCharging sets the hours to which charging is limited.
func (d *Device) SetOffPeakCharging(ctx context.Context, h Hours) error {
	return d.setHours(ctx, "set_valley_electricity_timer", "close_valley_electricity_timer", h)
}

func (d *Device) hours(ctx context.Context, method string) (Hours, error) {
	p, err := query[struct {
		StartHour   int `json:"start_hour"`
		StartMinute int `json:"start_minute"`
		EndHour     int `json:"end_hour"`
		EndMinute   int `json:"end_minute"`
		Enabled     int `json:"enabled"`
	}](ctx, d, method, nil)
	return Hours{p.Enabled != 0, TimeOfDay{p.StartHour, p.StartMinute}, TimeOfDay{p.EndHour, p.EndMinute}}, err
}

func (d *Device) setHours(ctx context.Context, set, disable string, h Hours) error {
	if !h.Enabled {
		return d.command(ctx, disable, nil)
	}
	if !h.From.valid() || !h.To.valid() || h.From == h.To {
		return fmt.Errorf("roborocksdk: invalid hours %s", h)
	}
	return d.command(ctx, set, [4]int{h.From.Hour, h.From.Minute, h.To.Hour, h.To.Minute})
}

// NetworkInfo describes the vacuum's Wi-Fi connection.
type NetworkInfo struct {
	SSID  string `json:"ssid"`
	IP    string `json:"ip"`
	MAC   string `json:"mac"`
	BSSID string `json:"bssid"`
	// RSSI is the signal strength in dBm.
	RSSI int `json:"rssi"`
}

// NetworkInfo returns the vacuum's Wi-Fi connection.
func (d *Device) NetworkInfo(ctx context.Context) (NetworkInfo, error) {
	return query[NetworkInfo](ctx, d, "get_network_info", nil)
}

// SerialNumber returns the vacuum's serial number.
func (d *Device) SerialNumber(ctx context.Context) (string, error) {
	p, err := query[struct {
		Number string `json:"serial_number"`
	}](ctx, d, "get_serial_number", nil)
	return p.Number, err
}

// TimeZone returns the vacuum's time zone, such as "Europe/Athens".
func (d *Device) TimeZone(ctx context.Context) (string, error) {
	return query[string](ctx, d, "get_timezone", nil)
}
