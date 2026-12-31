package roborocksdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/karoloslykos/roborocksdk/floormap"
)

// History sums up all cleanings.
type History struct {
	Cleanings int
	Time      time.Duration
	// Area is in square metres.
	Area float64
	// Emptied is how many times the dock emptied the dustbin.
	Emptied int
	// Records identifies the most recent cleanings, newest first. See [Device.CleanRecord].
	Records []int64
}

// History returns a summary of all cleanings.
func (d *Device) History(ctx context.Context) (*History, error) {
	result, err := d.Call(ctx, "get_clean_summary", nil)
	if err != nil {
		return nil, err
	}
	history, err := decodeHistory(result)
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: get_clean_summary: decode result: %w", err)
	}
	return history, nil
}

func decodeHistory(result json.RawMessage) (*History, error) {
	var s struct {
		Time    int64   `json:"clean_time"`
		Area    int64   `json:"clean_area"`
		Count   int     `json:"clean_count"`
		Emptied int     `json:"dust_collection_count"`
		Records []int64 `json:"records"`
	}
	// Older vacuums return a list of the time, area, count and records.
	var list []json.RawMessage
	if json.Unmarshal(result, &list) == nil && len(list) >= 4 {
		err := errors.Join(json.Unmarshal(list[0], &s.Time), json.Unmarshal(list[1], &s.Area),
			json.Unmarshal(list[2], &s.Count), json.Unmarshal(list[3], &s.Records))
		if err != nil {
			return nil, err
		}
	} else if err := json.Unmarshal(first(result), &s); err != nil {
		return nil, err
	}
	slices.Sort(s.Records)
	slices.Reverse(s.Records)
	return &History{
		Cleanings: s.Count, Time: time.Duration(s.Time) * time.Second, Area: float64(s.Area) / 1e6,
		Emptied: s.Emptied, Records: s.Records,
	}, nil
}

// CleanRecord is a past cleaning.
type CleanRecord struct {
	ID         int64
	Begin, End time.Time
	// Duration excludes interruptions, such as for charging.
	Duration time.Duration
	// Area is the surface cleaned in square metres, counting repeated
	// cleanings of the same floor.
	Area float64
	// Completed is false if the cleaning was interrupted.
	Completed bool
	Error     ErrorCode
	Job       Job
	// Washed is how many times the mop was washed.
	Washed int
}

// CleanRecord returns a past cleaning. The IDs are in [History].
func (d *Device) CleanRecord(ctx context.Context, id int64) (*CleanRecord, error) {
	result, err := d.Call(ctx, "get_clean_record", []int64{id})
	if err != nil {
		return nil, err
	}
	record, err := decodeCleanRecord(result)
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: get_clean_record: decode result: %w", err)
	}
	record.ID = id
	return record, nil
}

type cleanRecordPart struct {
	Begin       int64     `json:"begin"`
	End         int64     `json:"end"`
	Duration    int64     `json:"duration"`
	Area        int64     `json:"area"`
	CleanedArea int64     `json:"cleaned_area"`
	Error       ErrorCode `json:"error"`
	Complete    int       `json:"complete"`
	Job         Job       `json:"clean_type"`
	Washed      int       `json:"wash_count"`
}

func decodeCleanRecord(result json.RawMessage) (*CleanRecord, error) {
	// A cleaning in several stages has several parts.
	var parts []cleanRecordPart
	if err := json.Unmarshal(result, &parts); err != nil || len(parts) == 0 {
		// Older vacuums return one or more lists of numbers.
		var fields []int64
		var part cleanRecordPart
		if json.Unmarshal(result, &fields) != nil && json.Unmarshal(first(result), &fields) != nil {
			if err := json.Unmarshal(result, &part); err != nil {
				return nil, err
			}
		} else if len(fields) < 6 {
			return nil, errors.New("record is incomplete")
		} else {
			part = cleanRecordPart{
				Begin: fields[0], End: fields[1], Duration: fields[2], Area: fields[3],
				Error: ErrorCode(fields[4]), Complete: int(fields[5]),
			}
		}
		parts = []cleanRecordPart{part}
	}
	last := parts[len(parts)-1]
	if last.Begin == 0 {
		return nil, errors.New("record has no begin")
	}
	r := &CleanRecord{
		Begin: time.Unix(parts[0].Begin, 0), End: time.Unix(last.End, 0),
		Completed: last.Complete != 0, Error: last.Error, Job: last.Job,
	}
	for _, p := range parts {
		r.Duration += time.Duration(p.Duration) * time.Second
		r.Area += float64(max(p.Area, p.CleanedArea)) / 1e6
		r.Washed += p.Washed
	}
	return r, nil
}

// CleanRecordMap returns the map of a past cleaning. Like [Device.Map], it uses
// Roborock's cloud.
func (d *Device) CleanRecordMap(ctx context.Context, id int64) (*floormap.Map, error) {
	return d.fetchMap(ctx, "get_clean_record_map", map[string]int64{"start_time": id})
}
