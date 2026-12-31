// Package fakevacuum is a vacuum for tests. It answers over TCP like a real
// one, and keeps the commands it gets.
package fakevacuum

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/karoloslykos/roborocksdk/internal/wire"
)

// LocalKey is the key to connect with.
const LocalKey = "0123456789abcdef"

// Status is the answer to get_status, unless set otherwise.
const Status = `[{"msg_ver":2,"state":5,"battery":87,"clean_time":750,"clean_area":12345000,"error_code":0,
	"in_cleaning":1,"fan_power":102,"dnd_enabled":1,"map_status":3,"water_box_mode":203}]`

// defaults are results as given by a Qrevo.
var defaults = map[string]string{
	"get_status":                        Status,
	"get_consumable":                    `[{"main_brush_work_time":72081,"side_brush_work_time":174509,"filter_work_time":72081,"sensor_dirty_time":52581,"strainer_work_times":176}]`,
	"get_clean_summary":                 `{"clean_time":174199,"clean_area":2775115000,"clean_count":78,"dust_collection_count":63,"records":[1797685973,1795555453]}`,
	"get_clean_record":                  `[{"begin":1797685973,"end":1797690806,"duration":4452,"area":34535000,"error":0,"complete":1,"clean_type":3,"wash_count":3,"cleaned_area":68155000}]`,
	"get_dnd_timer":                     `[{"start_hour":22,"start_minute":0,"end_hour":8,"end_minute":0,"enabled":1}]`,
	"get_valley_electricity_timer":      `[{"start_hour":0,"start_minute":0,"end_hour":0,"end_minute":0,"enabled":0}]`,
	"get_sound_volume":                  `[90]`,
	"get_child_lock_status":             `{"lock_status":0}`,
	"get_led_status":                    `[1]`,
	"get_collision_avoid_status":        `{"status":1}`,
	"get_dust_collection_mode":          `{"mode":0}`,
	"get_dust_collection_switch_status": `{"status":1}`,
	"get_wash_towel_mode":               `{"wash_mode":1}`,
	"get_smart_wash_params":             `{"smart_wash":0,"wash_interval":1500}`,
	"app_get_dryer_setting":             `{"status":1,"on":{"dry_time":7200},"off":{"count":10}}`,
	"get_multi_maps_list":               `[{"max_multi_map":1,"map_info":[{"mapFlag":0,"add_time":1797691111,"length":4,"name":"Home"}]}]`,
	"get_room_mapping":                  `[[16,"1001",8],[17,"1002",14]]`,
	"get_timer":                         `[["1700000000000","on",["30 9 * * 1",["start_clean",{"repeat":1}]]]]`,
	"get_timezone":                      `["Europe/Athens"]`,
}

// commands are answered with "ok".
var commands = []string{
	"app_", "set_", "reset_", "resume_", "find_", "change_", "test_", "close_", "load_", "upd_", "del_",
}

// Vacuum is a fake vacuum. It uses one version of the protocol, and hangs up
// on clients that try another.
type Vacuum struct {
	t        testing.TB
	version  wire.Version
	listener net.Listener

	mu       sync.Mutex
	conns    []net.Conn
	replies  map[string][]string
	requests []string
}

// New starts a vacuum that runs until the end of the test.
func New(t testing.TB) *Vacuum { return NewVersion(t, wire.V1) }

// NewVersion is like [New], for a version of the protocol.
func NewVersion(t testing.TB, version wire.Version) *Vacuum {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	v := &Vacuum{t: t, version: version, listener: listener, replies: make(map[string][]string)}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			v.mu.Lock()
			v.conns = append(v.conns, conn)
			v.mu.Unlock()
			go v.serve(conn)
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		v.DropConnections()
	})
	return v
}

// Address returns the address to connect to.
func (v *Vacuum) Address() string { return v.listener.Addr().String() }

// DropConnections hangs up on all clients.
func (v *Vacuum) DropConnections() {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, conn := range v.conns {
		conn.Close()
	}
	v.conns = nil
}

// SetReplies sets the results of successive calls to a method. The last one is
// repeated. A result starting with `"error":` is returned as an error, and an
// empty one means not to answer.
func (v *Vacuum) SetReplies(method string, results ...string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.replies[method] = results
}

// TakeRequests returns the calls received since the last time, as "method params".
func (v *Vacuum) TakeRequests() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	requests := v.requests
	v.requests = nil
	return requests
}

// TakeCommands is like TakeRequests, without the calls that only read something.
func (v *Vacuum) TakeCommands() []string {
	var taken []string
	for _, request := range v.TakeRequests() {
		if isCommand(request) {
			taken = append(taken, request)
		}
	}
	return taken
}

func isCommand(request string) bool {
	if strings.HasPrefix(request, "app_get_") {
		return false
	}
	for _, prefix := range commands {
		if strings.HasPrefix(request, prefix) {
			return true
		}
	}
	return false
}

func (v *Vacuum) reply(method string, params json.RawMessage) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.requests = append(v.requests, method+" "+string(params))
	result, ok := defaults[method]
	if replies := v.replies[method]; len(replies) > 0 {
		result, ok = replies[0], true
		if len(replies) > 1 {
			v.replies[method] = replies[1:]
		}
	}
	switch {
	case !ok && isCommand(method):
		return `"result":["ok"]`
	case !ok:
		return `"result":"unknown_method"`
	case result == "" || strings.HasPrefix(result, `"error":`):
		return result
	default:
		return `"result":` + result
	}
}

func (v *Vacuum) serve(conn net.Conn) {
	defer conn.Close()
	codec := wire.Codec{LocalKey: LocalKey}
	var lastSeq uint32
	for {
		var size [4]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			return
		}
		frame := make([]byte, binary.BigEndian.Uint32(size[:]))
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		m, _, err := codec.Decode(frame)
		if err != nil {
			v.t.Errorf("vacuum: %v", err)
			return
		}
		if m.Version != v.version {
			return
		}
		if m.Seq <= lastSeq {
			v.t.Errorf("vacuum: sequence number went from %d to %d", lastSeq, m.Seq)
		}
		lastSeq = m.Seq

		reply := wire.Message{Version: v.version, Seq: m.Seq, Random: 777, Timestamp: 1753606905}
		switch m.Protocol {
		case wire.HelloRequest:
			reply.Protocol = wire.HelloResponse
			frame, _ = codec.Encode(reply)
			codec.ConnectNonce, codec.AckNonce = m.Random, reply.Random
		case wire.GeneralRequest:
			request, err := DecodeRequest(m.Payload)
			if err != nil {
				v.t.Errorf("vacuum: decode request: %v", err)
				return
			}
			body := v.reply(request.Method, request.Params)
			if body == "" {
				continue
			}
			reply.Protocol = wire.GeneralResponse
			reply.Payload = EncodeResponse(request.ID, body)
			frame, _ = codec.Encode(reply)
		default:
			continue
		}
		_, _ = conn.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(frame))), frame...))
	}
}

// Request is a call to a vacuum.
type Request struct {
	ID       int             `json:"id"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
	Security struct {
		Endpoint string `json:"endpoint"`
		Nonce    string `json:"nonce"`
	} `json:"security"`
}

// DecodeRequest decodes the payload of a message with a request.
func DecodeRequest(payload []byte) (Request, error) {
	var message struct {
		DPS map[string]string `json:"dps"`
	}
	var request Request
	if err := json.Unmarshal(payload, &message); err != nil {
		return request, err
	}
	err := json.Unmarshal([]byte(message.DPS["101"]), &request)
	return request, err
}

// EncodeResponse encodes the payload of a message with a response. The body
// is the result or error, with its JSON key.
func EncodeResponse(id int, body string) []byte {
	inner := `{"id":` + strconv.Itoa(id) + `,` + body + `}`
	data, _ := json.Marshal(map[string]any{"dps": map[string]string{"102": inner}, "t": 1})
	return data
}
