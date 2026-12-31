package ui

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/app"
	"github.com/karoloslykos/roborocksdk/internal/fakevacuum"
)

// program runs a Model like Bubble Tea does, but without a terminal.
type program struct {
	t     *testing.T
	model Model
	quit  bool
}

func start(t *testing.T, device string, client *roborocksdk.Client) *program {
	t.Helper()
	p := &program{t: t, model: newModel(device, client)}
	p.send(tea.WindowSizeMsg{Width: 110, Height: 34})
	p.exec(p.model.Init())
	t.Cleanup(func() {
		if p.model.dashboard != nil {
			p.model.dashboard.close()
		}
	})
	return p
}

func (p *program) send(msg tea.Msg) {
	model, cmd := p.model.Update(msg)
	p.model = model.(Model)
	p.exec(cmd)
}

// exec runs a command and handles its message. It gives up on commands that
// wait, such as for the next poll.
func (p *program) exec(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	select {
	case msg := <-result:
		switch msg := msg.(type) {
		case tea.BatchMsg:
			for _, cmd := range msg {
				p.exec(cmd)
			}
		case tea.QuitMsg:
			p.quit = true
		default:
			if strings.HasPrefix(fmt.Sprintf("%T", msg), "ui.") {
				p.send(msg)
			}
		}
	case <-time.After(300 * time.Millisecond):
	}
}

func (p *program) press(keys ...string) {
	for _, key := range keys {
		var msg tea.KeyPressMsg
		switch key {
		case "enter":
			msg.Code = tea.KeyEnter
		case "esc":
			msg.Code = tea.KeyEscape
		case "up":
			msg.Code = tea.KeyUp
		case "down":
			msg.Code = tea.KeyDown
		case "tab":
			msg.Code = tea.KeyTab
		case "space":
			msg.Code, msg.Text = tea.KeySpace, " "
		default:
			msg.Code, msg.Text = []rune(key)[0], key
		}
		p.send(msg)
	}
}

func (p *program) screen() string { return ansi.Strip(p.model.render()) }

func (p *program) expect(texts ...string) {
	p.t.Helper()
	for _, text := range texts {
		if !strings.Contains(p.screen(), text) {
			p.t.Errorf("no %q on screen:\n%s", text, p.screen())
		}
	}
}

func login(t *testing.T, names ...string) (*fakevacuum.Vacuum, *roborocksdk.Client) {
	t.Helper()
	t.Setenv("ROBOROCK_STATE", filepath.Join(t.TempDir(), "state.json"))
	v := fakevacuum.New(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /user/scene/device/{id}", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"result":[{"id":5,"name":"After dinner","enabled":true}]}`)
	})
	mux.HandleFunc("POST /user/scene/5/execute", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"success":true}`) })
	cloud := httptest.NewServer(mux)
	t.Cleanup(cloud.Close)
	s := app.Session{
		Account:   &roborocksdk.Account{RRIOT: roborocksdk.RRIOT{Endpoints: roborocksdk.Endpoints{API: cloud.URL}}},
		Home:      &roborocksdk.Home{Rooms: []roborocksdk.Room{{ID: 1001, Name: "Kitchen"}, {ID: 1002, Name: "Hall"}}},
		Addresses: make(map[string]string),
	}
	for _, name := range names {
		s.Home.Devices = append(s.Home.Devices, roborocksdk.DeviceInfo{ID: name, Name: name, LocalKey: fakevacuum.LocalKey, Protocol: "1.0"})
		s.Addresses[name] = v.Address()
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	return v, roborocksdk.NewClient()
}

// open moves to a section and into it.
func (p *program) open(s section) {
	p.press("esc")
	for p.model.dashboard.section > s {
		p.press("up")
	}
	for p.model.dashboard.section < s {
		p.press("down")
	}
	p.press("enter")
}

func TestDashboard(t *testing.T) {
	v, client := login(t, "Robbie")
	p := start(t, "", client)
	p.expect("Robbie", "cleaning", "87%", "whole floor", "12.3 m²", "The vacuum is cleaning")

	expectSent := func(want ...string) {
		t.Helper()
		if got := v.TakeCommands(); !slices.Equal(got, want) {
			t.Errorf("sent %q, want %q\n%s", got, want, p.screen())
		}
	}
	expectSent()
	for key, want := range map[string]string{
		"S": "app_start []", "P": "app_pause []", "X": "app_stop []", "D": "app_charge []", "L": "find_me []",
	} {
		p.press(key)
		expectSent(want)
	}

	p.open(sectionRooms)
	p.expect("[ ] Kitchen", "[ ] Hall")
	p.press("down", "enter")
	expectSent(`app_segment_clean [{"segments":[17],"repeat":1}]`)
	p.press("space", "up", "space", "x")
	p.expect("[x] Kitchen", "[x] Hall", "2×")
	p.press("enter")
	expectSent(`app_segment_clean [{"segments":[16,17],"repeat":2}]`)
	p.expect("Cleaning Kitchen, Hall", "[ ] Kitchen")

	p.open(sectionSettings)
	p.expect("fan-speed", "balanced", "do-not-disturb")
	p.press("down", "enter")
	p.expect("turbo", "balanced  current")
	p.press("down", "enter")
	expectSent("set_custom_mode [103]")
	p.press("down", "down", "enter") // volume
	p.press("4", "enter")
	p.expect("volume of 904% is out of range")
	expectSent()
	p.press("enter", "esc")
	expectSent()

	p.open(sectionDock)
	p.press("down", "enter")
	expectSent("app_start_collect_dust []")

	p.open(sectionParts)
	p.expect("main brush", "94%", "176 uses of 150 uses")
	p.press("enter")
	p.expect("can't be undone")
	p.press("n")
	expectSent()
	p.press("enter", "y")
	expectSent(`reset_consumable ["main_brush_work_time"]`)

	p.open(sectionHistory)
	p.expect("78 cleanings", "68.2 m²", "completed")
	p.open(sectionRoutines)
	p.press("enter")
	p.expect("Started After dinner")

	p.open(sectionSchedules)
	p.expect("30 9 * * 1")
	p.press("space")
	expectSent(`upd_timer ["1700000000000","off"]`)
	p.press("d", "y")
	expectSent(`del_timer ["1700000000000"]`)

	p.press("q")
	if !p.quit {
		t.Error("q doesn't quit")
	}
	if s, err := app.Load(); err != nil || s.Addresses["Robbie"] != v.Address() {
		t.Errorf("address = %v, %v", s, err)
	}
}

func TestResumeWhenPaused(t *testing.T) {
	v, client := login(t, "Robbie")
	v.SetReplies("get_status", `[{"state":10,"battery":50,"in_cleaning":3}]`)
	p := start(t, "", client)
	p.press("P")
	if got := v.TakeCommands(); !slices.Equal(got, []string{"resume_segment_clean []"}) {
		t.Errorf("sent %q", got)
	}
}

func TestErrors(t *testing.T) {
	v, client := login(t, "Robbie")
	v.SetReplies("get_consumable", `"error":{"code":-1,"message":"broken"}`)
	v.SetReplies("app_stop", `"error":{"code":-1,"message":"cannot stop"}`)
	p := start(t, "", client)
	p.press("X")
	p.expect("Stopped failed", "cannot stop")
	p.open(sectionParts)
	p.expect("broken", "r try again")
	v.SetReplies("get_consumable", `[{"filter_work_time":0}]`)
	p.press("r")
	p.expect("filter", "100%")
	p.send(statusMsg{err: errors.New("gone")})
	p.expect("no connection", "No status: gone")
}

func TestLayoutFits(t *testing.T) {
	_, client := login(t, "Robbie")
	p := start(t, "", client)
	for s := range sectionCount {
		p.model.dashboard.receive(dataMsg{section: sectionMap, data: testMap()})
		p.open(s)
		for _, size := range [][2]int{{minWidth, minHeight}, {110, 34}, {200, 60}} {
			p.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			if w, h := lipgloss.Size(p.model.render()); w > size[0] || h > size[1] {
				t.Errorf("%s at %v is %d×%d:\n%s", sectionNames[s], size, w, h, p.screen())
			}
		}
	}
	p.send(tea.WindowSizeMsg{Width: 40, Height: 10})
	p.expect("too small")
}

func TestPick(t *testing.T) {
	_, client := login(t, "Upstairs", "Downstairs")
	p := start(t, "", client)
	p.expect("Which vacuum?")
	p.press("down", "enter")
	p.expect("● Downstairs")

	p = start(t, "upstairs", client)
	p.expect("● Upstairs")
	p = start(t, "garage", client)
	p.expect(`no vacuum "garage"`)
}

func TestLogin(t *testing.T) {
	t.Setenv("ROBOROCK_STATE", filepath.Join(t.TempDir(), "state.json"))
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	for pattern, reply := range map[string]string{
		"POST /api/v1/getUrlByEmail":       `{"code":200,"data":{"url":"` + server.URL + `","country":"GR","countrycode":30}}`,
		"POST /api/v4/email/code/send":     `{"code":200}`,
		"POST /api/v3/key/sign":            `{"code":200,"data":{"k":"signed"}}`,
		"GET /api/v3/app/agreement/latest": `{"code":200,"data":{"majorVersion":1,"minorVersion":0}}`,
		"GET /api/v1/getHomeDetail":        `{"code":200,"data":{"rrHomeId":42}}`,
		"GET /v3/user/homes/42": `{"success":true,"result":{"devices":[
			{"duid":"a","name":"Upstairs","pv":"1.0","localKey":"k"},{"duid":"b","name":"Downstairs","pv":"1.0","localKey":"k"}]}}`,
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, reply) })
	}
	mux.HandleFunc("POST /api/v4/auth/email/login/code", func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("code") != "123456" {
			fmt.Fprint(w, `{"code":2018}`)
			return
		}
		fmt.Fprint(w, `{"code":200,"data":{"token":"t","rriot":{"u":"u","s":"s","h":"h","k":"k","r":{"a":"`+server.URL+`"}}}}`)
	})
	p := start(t, "", roborocksdk.NewClient(roborocksdk.WithBaseURL(server.URL)))
	p.expect("email address")
	p.send(tea.PasteMsg{Content: "user@example.com"})
	p.press("enter")
	p.expect("code sent to user@example.com")
	p.press("1", "enter")
	p.expect("wrong or has expired")
	p.send(tea.PasteMsg{Content: "123456"})
	p.press("enter")
	p.expect("Which vacuum?", "Upstairs")
	if s, err := app.Load(); err != nil || s.Account.Token != "t" {
		t.Errorf("stored %v, %v", s, err)
	}
}

func testMap() *floormap.Map {
	const room = 16<<3 | 7
	m := &floormap.Map{Grid: floormap.Grid{Width: 4, Height: 4, Cells: []floormap.Cell{
		0, 0, 0, 0,
		0, room, room, 0,
		0, room, room, 0,
		0, 0, 0, 0,
	}}}
	m.Rooms = []floormap.Room{{ID: 16, Name: "Kitchen", Area: 9.5}}
	m.Dock = &floormap.Pose{Point: floormap.Point{X: 75, Y: 75}}
	return m
}

func TestRenderMap(t *testing.T) {
	m := testMap()
	m.Dock = nil
	if got := ansi.Strip(renderMap(m, 10, 10)); got != "▀▀" {
		t.Errorf("map = %q", got)
	}
	m.Robot = &floormap.Pose{Point: floormap.Point{X: -5000, Y: 99999}} // outside
	if got := ansi.Strip(renderMap(m, 1, 1)); got != "▀" {
		t.Errorf("small map = %q", got)
	}
	if got := ansi.Strip(renderMap(&floormap.Map{}, 10, 10)); !strings.Contains(got, "empty") {
		t.Errorf("empty map = %q", got)
	}
}
