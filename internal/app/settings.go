package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/karoloslykos/roborocksdk"
)

// Setting is something that can be read and changed by name.
type Setting struct {
	Name        string
	Description string
	// Values are the possible values, or examples if Free is set.
	Values []string
	Free   bool
	Get    func(context.Context, *roborocksdk.Device) (string, error)
	Set    func(context.Context, *roborocksdk.Device, string) error
}

// Settings returns all settings, in the order to show them.
func Settings() []Setting {
	type device = roborocksdk.Device
	type status = roborocksdk.Status
	return []Setting{
		{
			Name: "clean-type", Description: "vacuum, mop or both; sets fan-speed, water-flow and mop-route to average values",
			Values: stringsOf(roborocksdk.CleanTypes()),
			Get: fromStatus(func(s *status) string {
				switch {
				case s.WaterFlow == roborocksdk.WaterOff || s.WaterFlow == 0:
					return roborocksdk.VacuumOnly.String()
				case s.FanSpeed == roborocksdk.FanOff:
					return roborocksdk.MopOnly.String()
				default:
					return roborocksdk.VacuumAndMop.String()
				}
			}),
			Set: setter(roborocksdk.ParseCleanType, func(d *device, ctx context.Context, t roborocksdk.CleanType) error {
				return d.SetCleanMode(ctx, t.Mode())
			}),
		},
		{
			Name: "fan-speed", Description: "suction", Values: stringsOf(roborocksdk.FanSpeeds()),
			Get: fromStatus(func(s *status) string { return s.FanSpeed.String() }),
			Set: setter(roborocksdk.ParseFanSpeed, (*device).SetFanSpeed),
		},
		{
			Name: "water-flow", Description: "how wet to mop", Values: stringsOf(roborocksdk.WaterFlows()),
			Get: fromStatus(func(s *status) string {
				if s.WaterFlow == 0 {
					return "none"
				}
				return s.WaterFlow.String()
			}),
			Set: setter(roborocksdk.ParseWaterFlow, (*device).SetWaterFlow),
		},
		{
			Name: "mop-route", Description: "how closely to mop", Values: stringsOf(roborocksdk.MopRoutes()),
			Get: fromStatus(func(s *status) string {
				if s.MopRoute == 0 {
					return "none"
				}
				return s.MopRoute.String()
			}),
			Set: setter(roborocksdk.ParseMopRoute, (*device).SetMopRoute),
		},
		{
			Name: "volume", Description: "volume of the voice in percent",
			Values: []string{"0", "20", "40", "60", "80", "100"}, Free: true,
			Get: func(ctx context.Context, d *device) (string, error) {
				v, err := d.Volume(ctx)
				return strconv.Itoa(v), err
			},
			Set: setter(func(s string) (int, error) {
				v, err := strconv.Atoi(strings.TrimSuffix(s, "%"))
				if err != nil {
					return 0, fmt.Errorf("volume %q is not a number", s)
				}
				return v, nil
			}, (*device).SetVolume),
		},
		toggle("child-lock", "disables the buttons on the vacuum", (*device).ChildLock, (*device).SetChildLock),
		toggle("status-light", "indicator light on the vacuum", (*device).StatusLight, (*device).SetStatusLight),
		toggle("obstacle-avoidance", "stays clear of obstacles", (*device).ObstacleAvoidance, (*device).SetObstacleAvoidance),
		hours("do-not-disturb", "hours in which the vacuum keeps quiet", (*device).DoNotDisturb, (*device).SetDoNotDisturb),
		hours("off-peak-charging", "hours to which charging is limited", (*device).OffPeakCharging, (*device).SetOffPeakCharging),
		{
			Name: "auto-empty", Description: "how often the dock empties the dustbin", Values: stringsOf(roborocksdk.AutoEmpties()),
			Get: getter((*device).AutoEmpty), Set: setter(roborocksdk.ParseAutoEmpty, (*device).SetAutoEmpty),
		},
		{
			Name: "empty-power", Description: "how strongly the dock empties the dustbin", Values: stringsOf(roborocksdk.EmptyPowers()),
			Get: getter((*device).EmptyPower), Set: setter(roborocksdk.ParseEmptyPower, (*device).SetEmptyPower),
		},
		{
			Name: "wash-mode", Description: "how thoroughly the dock washes the mop", Values: stringsOf(roborocksdk.WashModes()),
			Get: getter((*device).WashMode), Set: setter(roborocksdk.ParseWashMode, (*device).SetWashMode),
		},
		{
			Name: "wash-interval", Description: "how often to wash the mop during a cleaning; smart lets the vacuum decide",
			Values: []string{"smart", "10m", "15m", "20m", "25m", "30m"}, Free: true,
			Get: func(ctx context.Context, d *device) (string, error) {
				s, err := d.WashSchedule(ctx)
				if s.Smart {
					return "smart", err
				}
				return FormatDuration(s.Interval), err
			},
			Set: func(ctx context.Context, d *device, value string) error {
				s, err := d.WashSchedule(ctx)
				if err != nil {
					return err
				}
				if s.Smart = strings.EqualFold(value, "smart"); !s.Smart {
					if s.Interval, err = parseDuration(value); err != nil {
						return err
					}
				}
				return d.SetWashSchedule(ctx, s)
			},
		},
		{
			Name: "auto-dry", Description: "how long the dock dries the mop after washing it",
			Values: []string{"off", "2h", "3h", "4h"}, Free: true,
			Get: func(ctx context.Context, d *device) (string, error) {
				dry, err := d.AutoDry(ctx)
				switch {
				case !dry.Enabled:
					return "off", err
				case dry.Duration == 0:
					return "on", err
				default:
					return FormatDuration(dry.Duration), err
				}
			},
			Set: func(ctx context.Context, d *device, value string) error {
				var dry roborocksdk.AutoDry
				if on, err := parseSwitch(value); err == nil {
					dry.Enabled = on
				} else if dry.Duration, err = parseDuration(value); err != nil {
					return err
				} else {
					dry.Enabled = true
				}
				return d.SetAutoDry(ctx, dry)
			},
		},
	}
}

// FindSetting returns the setting with the given name.
func FindSetting(name string) (Setting, error) {
	var names []string
	for _, s := range Settings() {
		if strings.EqualFold(s.Name, name) {
			return s, nil
		}
		names = append(names, s.Name)
	}
	return Setting{}, fmt.Errorf("no setting %q; there is: %s", name, strings.Join(names, ", "))
}

// SettingValue is the current value of a setting.
type SettingValue struct {
	Name        string   `json:"name"`
	Value       string   `json:"value"`
	Description string   `json:"description"`
	Values      []string `json:"values" jsonschema:"possible values, or examples of them"`
}

// ReadSettings returns the values of the settings the vacuum has.
func ReadSettings(ctx context.Context, d *roborocksdk.Device) ([]SettingValue, error) {
	var values []SettingValue
	for _, s := range Settings() {
		value, err := s.Get(ctx, d)
		_, refused := errors.AsType[*roborocksdk.DeviceError](err)
		if refused || errors.Is(err, roborocksdk.ErrUnsupportedMethod) || value == "none" {
			continue
		}
		if err != nil {
			return nil, err
		}
		values = append(values, SettingValue{s.Name, value, s.Description, s.Values})
	}
	return values, nil
}

func stringsOf[T fmt.Stringer](values []T) []string {
	names := make([]string, len(values))
	for i, v := range values {
		names[i] = v.String()
	}
	return names
}

func fromStatus(f func(*roborocksdk.Status) string) func(context.Context, *roborocksdk.Device) (string, error) {
	return func(ctx context.Context, d *roborocksdk.Device) (string, error) {
		s, err := d.Status(ctx)
		if err != nil {
			return "", err
		}
		return f(s), nil
	}
}

func getter[T fmt.Stringer](get func(*roborocksdk.Device, context.Context) (T, error)) func(context.Context, *roborocksdk.Device) (string, error) {
	return func(ctx context.Context, d *roborocksdk.Device) (string, error) {
		v, err := get(d, ctx)
		return v.String(), err
	}
}

func setter[T any](parse func(string) (T, error), set func(*roborocksdk.Device, context.Context, T) error) func(context.Context, *roborocksdk.Device, string) error {
	return func(ctx context.Context, d *roborocksdk.Device, value string) error {
		v, err := parse(value)
		if err != nil {
			return err
		}
		return set(d, ctx, v)
	}
}

func toggle(name, description string, get func(*roborocksdk.Device, context.Context) (bool, error), set func(*roborocksdk.Device, context.Context, bool) error) Setting {
	return Setting{
		Name: name, Description: description, Values: []string{"on", "off"},
		Get: func(ctx context.Context, d *roborocksdk.Device) (string, error) {
			on, err := get(d, ctx)
			return OnOff(on), err
		},
		Set: setter(parseSwitch, set),
	}
}

func hours(name, description string, get func(*roborocksdk.Device, context.Context) (roborocksdk.Hours, error), set func(*roborocksdk.Device, context.Context, roborocksdk.Hours) error) Setting {
	return Setting{
		Name: name, Description: description, Values: []string{"off", "22:00-08:00"}, Free: true,
		Get: func(ctx context.Context, d *roborocksdk.Device) (string, error) {
			h, err := get(d, ctx)
			return strings.ReplaceAll(h.String(), "–", "-"), err
		},
		Set: setter(parseHours, set),
	}
}

func parseHours(value string) (roborocksdk.Hours, error) {
	if strings.EqualFold(value, "off") {
		return roborocksdk.Hours{}, nil
	}
	from, to, ok := strings.Cut(value, "-")
	if !ok {
		return roborocksdk.Hours{}, fmt.Errorf("invalid hours %q, want for instance 22:00-08:00, or off", value)
	}
	f, err := roborocksdk.ParseTimeOfDay(strings.TrimSpace(from))
	if err != nil {
		return roborocksdk.Hours{}, err
	}
	t, err := roborocksdk.ParseTimeOfDay(strings.TrimSpace(to))
	return roborocksdk.Hours{Enabled: true, From: f, To: t}, err
}

func parseSwitch(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "on", "true", "yes":
		return true, nil
	case "off", "false", "no":
		return false, nil
	}
	return false, fmt.Errorf("invalid value %q, want on or off", value)
}

func parseDuration(value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid duration %q, want for instance 25m or 3h", value)
	}
	return d, nil
}

// OnOff returns "on" or "off".
func OnOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// FormatDuration formats a duration to the minute, such as "1h14m".
func FormatDuration(d time.Duration) string {
	d = d.Round(time.Minute)
	h, m := int(d.Hours()), int(d.Minutes())%60
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	default:
		return fmt.Sprintf("%dh%dm", h, m)
	}
}
