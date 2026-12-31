package roborocksdk

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	want := &History{Cleanings: 78, Time: 174199 * time.Second, Area: 2775.115, Records: []int64{30, 20, 10}}
	for _, reply := range []string{
		`{"clean_time":174199,"clean_area":2775115000,"clean_count":78,"records":[30,20,10]}`,
		`[{"clean_time":174199,"clean_area":2775115000,"clean_count":78,"records":[10,20,30]}]`,
		`[174199,2775115000,78,[30,10,20]]`,
	} {
		v.SetReplies("get_clean_summary", reply)
		if got, err := d.History(testContext(t)); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, %v", reply, got, err)
		}
	}
	for _, reply := range []string{`"ok"`, `[1,2,3,"x"]`} {
		v.SetReplies("get_clean_summary", reply)
		if got, err := d.History(testContext(t)); err == nil {
			t.Errorf("%s = %+v", reply, got)
		}
	}
}

func TestCleanRecord(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	for reply, want := range map[string]CleanRecord{
		`[{"begin":1000,"end":6000,"duration":4452,"area":34535000,"error":0,"complete":1,"start_type":2,"clean_type":3,"finish_reason":56,"wash_count":3,"cleaned_area":68155000}]`: {
			Begin: time.Unix(1000, 0), End: time.Unix(6000, 0), Duration: 4452 * time.Second,
			Area: 68.155, Completed: true, Job: JobRooms, Washed: 3,
		},
		`[{"begin":1000,"end":2000,"duration":500,"area":1000000,"complete":0},{"begin":3000,"end":4000,"duration":600,"area":2000000,"complete":1,"clean_type":1}]`: {
			Begin: time.Unix(1000, 0), End: time.Unix(4000, 0), Duration: 1100 * time.Second,
			Area: 3, Completed: true, Job: JobFloor,
		},
		`[[1000,2000,500,1000000,5,0]]`: {
			Begin: time.Unix(1000, 0), End: time.Unix(2000, 0), Duration: 500 * time.Second, Area: 1, Error: 5,
		},
		`[1000,2000,500,1000000,0,1]`: {
			Begin: time.Unix(1000, 0), End: time.Unix(2000, 0), Duration: 500 * time.Second, Area: 1, Completed: true,
		},
	} {
		v.SetReplies("get_clean_record", reply)
		got, err := d.CleanRecord(testContext(t), 1000)
		if err != nil {
			t.Errorf("%s: %v", reply, err)
			continue
		}
		want.ID = 1000
		if math.Abs(got.Area-want.Area) < 1e-9 {
			got.Area = want.Area
		}
		if *got != want {
			t.Errorf("%s =\n%+v, want\n%+v", reply, *got, want)
		}
		if requests := v.TakeRequests(); requests[0] != "get_clean_record [1000]" {
			t.Errorf("sent %q", requests)
		}
	}
	for _, reply := range []string{`[]`, `[[1,2]]`, `"ok"`, `[{}]`} {
		v.SetReplies("get_clean_record", reply)
		if got, err := d.CleanRecord(testContext(t), 1000); err == nil {
			t.Errorf("%s = %+v", reply, got)
		}
	}
}
