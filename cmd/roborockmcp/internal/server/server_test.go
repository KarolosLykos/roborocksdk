package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/app"
	"github.com/karoloslykos/roborocksdk/internal/fakevacuum"
)

type fixture struct {
	t       *testing.T
	vacuum  *fakevacuum.Vacuum
	client  *mcp.ClientSession
	session app.Session
}

func setup(t *testing.T, opts Options) *fixture {
	t.Helper()
	t.Setenv("ROBOROCK_STATE", filepath.Join(t.TempDir(), "state.json"))
	f := &fixture{t: t, vacuum: fakevacuum.New(t)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /user/scene/device/d1", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"result":[{"id":5,"name":"After dinner","enabled":true}]}`)
	})
	mux.HandleFunc("POST /user/scene/5/execute", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"success":true}`) })
	cloud := httptest.NewServer(mux)
	t.Cleanup(cloud.Close)
	f.session = app.Session{
		Account: &roborocksdk.Account{Token: "secret-token", RRIOT: roborocksdk.RRIOT{Endpoints: roborocksdk.Endpoints{API: cloud.URL}}},
		Home: &roborocksdk.Home{
			Devices: []roborocksdk.DeviceInfo{{ID: "d1", Name: "Robbie", Product: "Qrevo", LocalKey: fakevacuum.LocalKey, Protocol: "1.0"}},
			Rooms:   []roborocksdk.Room{{ID: 1001, Name: "Kitchen"}, {ID: 1002, Name: "Hall"}},
		},
		Addresses: map[string]string{"d1": f.vacuum.Address()},
	}
	if err := f.session.Save(); err != nil {
		t.Fatal(err)
	}

	s := New(roborocksdk.NewClient(), opts)
	t.Cleanup(s.Close)
	serverSide, clientSide := mcp.NewInMemoryTransports()
	ss, err := s.MCP().Connect(t.Context(), serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	f.client, err = mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.client.Close() })
	return f
}

// call returns the text of the result, and whether it is an error.
func (f *fixture) call(tool, args string) (string, bool) {
	f.t.Helper()
	result, err := f.client.CallTool(f.t.Context(), &mcp.CallToolParams{Name: tool, Arguments: json.RawMessage(args)})
	if err != nil {
		return err.Error(), true
	}
	var b strings.Builder
	for _, c := range result.Content {
		if c, ok := c.(*mcp.TextContent); ok {
			b.WriteString(c.Text)
		}
	}
	if !result.IsError && result.StructuredContent == nil {
		f.t.Errorf("%s has no structured output", tool)
	}
	structured, _ := json.Marshal(result.StructuredContent)
	if all := b.String() + string(structured); strings.Contains(all, fakevacuum.LocalKey) || strings.Contains(all, "secret-token") {
		f.t.Errorf("%s returns a secret: %s", tool, all)
	}
	return b.String(), result.IsError
}

func (f *fixture) tools() []string {
	f.t.Helper()
	list, err := f.client.ListTools(f.t.Context(), nil)
	if err != nil {
		f.t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

func TestToolsOffered(t *testing.T) {
	read := []string{"get_consumables", "get_history", "get_map", "get_settings", "get_status", "list_plans", "list_rooms", "list_vacuums"}
	write := []string{"change_setting", "control_vacuum", "enable_schedule", "run_routine", "start_cleaning"}
	remove := []string{"delete_schedule", "reset_consumable"}
	for _, test := range []struct {
		opts Options
		want []string
	}{
		{Options{}, slices.Concat(read, write)},
		{Options{ReadOnly: true}, read},
		{Options{AllowDelete: true}, slices.Concat(read, write, remove)},
		{Options{ReadOnly: true, AllowDelete: true}, read},
	} {
		slices.Sort(test.want)
		if got := setup(t, test.opts).tools(); !slices.Equal(got, test.want) {
			t.Errorf("%+v: tools = %q", test.opts, got)
		}
	}
}

func TestReadTools(t *testing.T) {
	f := setup(t, Options{})
	for tool, wants := range map[string][]string{
		"list_vacuums":    {"Robbie (Qrevo)"},
		"get_status":      {"Robbie is cleaning, battery 87%", "whole floor: 12.3 m² in 13 minutes"},
		"list_rooms":      {"Kitchen (16)", "Hall (17)"},
		"get_settings":    {"fan-speed: balanced", "turbo"},
		"get_consumables": {"main brush: 94% left (used 20h1m of 300h)"},
		"get_history":     {"78 cleanings", "68.2 m² in 74 minutes, completed"},
		"list_plans":      {"After dinner", "30 9 * * 1, on, ID 1700000000000"},
	} {
		text, isError := f.call(tool, `{}`)
		for _, want := range wants {
			if isError || !strings.Contains(text, want) {
				t.Errorf("%s: no %q in %q", tool, want, text)
			}
		}
	}
	if got := f.vacuum.TakeCommands(); len(got) > 0 {
		t.Errorf("reading sent %q", got)
	}
	if text, isError := f.call("get_status", `{"vacuum":"Other"}`); !isError || !strings.Contains(text, "there is: Robbie") {
		t.Errorf("unknown vacuum: %q", text)
	}
}

func TestWriteTools(t *testing.T) {
	f := setup(t, Options{AllowDelete: true})
	for call, want := range map[string]string{
		`start_cleaning {}`: `app_start []`,
		`start_cleaning {"rooms":["kitchen","17"],"repeat":2}`:     `app_segment_clean [{"segments":[16,17],"repeat":2}]`,
		`start_cleaning {"zones":[{"x1":1,"y1":2,"x2":3,"y2":4}]}`: `app_zoned_clean [[1,2,3,4,1]]`,
		`control_vacuum {"action":"pause"}`:                        `app_pause []`,
		`control_vacuum {"action":"dock","vacuum":"robbie"}`:       `app_charge []`,
		`control_vacuum {"action":"empty_dustbin"}`:                `app_start_collect_dust []`,
		`change_setting {"name":"fan-speed","value":"max"}`:        `set_custom_mode [104]`,
		`enable_schedule {"id":"17","enabled":false}`:              `upd_timer ["17","off"]`,
		`delete_schedule {"id":"17"}`:                              `del_timer ["17"]`,
		`reset_consumable {"part":"side brush"}`:                   `reset_consumable ["side_brush_work_time"]`,
	} {
		tool, args, _ := strings.Cut(call, " ")
		text, isError := f.call(tool, args)
		if got := f.vacuum.TakeCommands(); isError || !slices.Equal(got, []string{want}) {
			t.Errorf("%s sent %q, want %q (%s)", call, got, want, text)
		}
	}
	if text, isError := f.call("run_routine", `{"routine":"after dinner"}`); isError {
		t.Errorf("run_routine: %s", text)
	}
	f.vacuum.TakeCommands()

	for _, call := range []string{
		`start_cleaning {"rooms":["attic"]}`,
		`start_cleaning {"rooms":["kitchen"],"zones":[{"x1":1,"y1":2,"x2":3,"y2":4}]}`,
		`start_cleaning {"repeat":2}`,
		`start_cleaning {"rooms":["kitchen"],"repeat":9}`,
		`control_vacuum {"action":"explode"}`,
		`change_setting {"name":"colour","value":"red"}`,
		`change_setting {"name":"fan-speed","value":"loud"}`,
		`reset_consumable {"part":"wheel"}`,
		`run_routine {"routine":"other"}`,
	} {
		tool, args, _ := strings.Cut(call, " ")
		if text, isError := f.call(tool, args); !isError {
			t.Errorf("%s: no error, %s", call, text)
		}
	}
	if got := f.vacuum.TakeCommands(); len(got) > 0 {
		t.Errorf("invalid calls sent %q", got)
	}
}

func TestLoginWhileRunning(t *testing.T) {
	f := setup(t, Options{})
	if err := app.Clear(); err != nil {
		t.Fatal(err)
	}
	if text, isError := f.call("get_status", `{}`); !isError || !strings.Contains(text, "roborockmcp login") {
		t.Errorf("without a login: %q", text)
	}
	if err := f.session.Save(); err != nil {
		t.Fatal(err)
	}
	if text, isError := f.call("get_status", `{}`); isError {
		t.Errorf("after logging in: %q", text)
	}
}

func TestMapResult(t *testing.T) {
	const kitchen = 16<<3 | 7
	result, out, err := mapResult(&floormap.Map{
		Grid:  floormap.Grid{Width: 2, Height: 1, Cells: []floormap.Cell{kitchen, kitchen}},
		Rooms: []floormap.Room{{ID: 16, Name: "Kitchen", Area: 5, Center: floormap.Point{X: 50, Y: 25}}},
		Dock:  &floormap.Pose{Point: floormap.Point{X: 1, Y: 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Dock == nil || out.Robot != nil || len(out.Rooms) != 1 {
		t.Errorf("output = %+v", out)
	}
	image, ok := result.Content[1].(*mcp.ImageContent)
	if !ok || image.MIMEType != "image/png" {
		t.Fatalf("content = %+v", result.Content)
	}
	if _, err := png.Decode(bytes.NewReader(image.Data)); err != nil {
		t.Error(err)
	}
}
