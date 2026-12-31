package roborocksdk

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Part is something that has to be cleaned or replaced now and then.
type Part string

// The parts. Their values are the names used by the vacuum.
const (
	PartMainBrush Part = "main_brush_work_time"
	PartSideBrush Part = "side_brush_work_time"
	PartFilter    Part = "filter_work_time"
	PartSensors   Part = "sensor_dirty_time"
	// PartStrainer and PartCleaningBrush are in docks that wash the mop.
	PartStrainer      Part = "strainer_work_times"
	PartCleaningBrush Part = "cleaning_brush_work_times"
)

// partInfo has the names of the parts, and how long they last according to the
// Roborock app: either in hours or in number of uses.
var partInfo = []struct {
	part  Part
	name  string
	hours int64
	uses  int64
}{
	{PartMainBrush, "main brush", 300, 0},
	{PartSideBrush, "side brush", 200, 0},
	{PartFilter, "filter", 150, 0},
	{PartSensors, "sensors", 30, 0},
	{PartStrainer, "strainer", 0, 150},
	{PartCleaningBrush, "cleaning brush", 0, 300},
}

func (p Part) String() string {
	for _, info := range partInfo {
		if info.part == p {
			return info.name
		}
	}
	return string(p)
}

// ParsePart returns the part with the given name, as returned by its String
// method. Dashes may be used instead of spaces.
func ParsePart(name string) (Part, error) {
	var names []string
	for _, info := range partInfo {
		if strings.EqualFold(strings.ReplaceAll(name, "-", " "), info.name) {
			return info.part, nil
		}
		names = append(names, info.name)
	}
	return "", fmt.Errorf("roborocksdk: unknown part %q; known are %s", name, strings.Join(names, ", "))
}

// Consumable is the wear of a part.
type Consumable struct {
	Part Part
	// Used and Life are set for parts that wear out with time, and Uses and
	// MaxUses for the others.
	Used, Life    time.Duration
	Uses, MaxUses int
	// Remaining is how much is left in percent.
	Remaining int
}

// Consumables returns the wear of the vacuum's parts.
func (d *Device) Consumables(ctx context.Context) ([]Consumable, error) {
	values, err := query[map[Part]int64](ctx, d, "get_consumable", nil)
	if err != nil {
		return nil, err
	}
	var consumables []Consumable
	for _, info := range partInfo {
		used, ok := values[info.part]
		if !ok {
			continue
		}
		c := Consumable{Part: info.part}
		life := info.uses
		if info.hours > 0 {
			life = info.hours * 3600
			c.Used, c.Life = time.Duration(used)*time.Second, time.Duration(life)*time.Second
		} else {
			c.Uses, c.MaxUses = int(used), int(life)
		}
		c.Remaining = int(max(0, 100-used*100/life))
		consumables = append(consumables, c)
	}
	return consumables, nil
}

// ResetConsumable tells the vacuum that a part was cleaned or replaced. This
// can't be undone.
func (d *Device) ResetConsumable(ctx context.Context, part Part) error {
	if part.String() == string(part) {
		return fmt.Errorf("roborocksdk: unknown part %q", string(part))
	}
	return d.command(ctx, "reset_consumable", []Part{part})
}
