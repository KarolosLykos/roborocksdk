package roborocksdk

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/wire"
)

const testLocalKey = "0123456789abcdef"

const testStatus = `[{"msg_ver":2,"state":5,"battery":87,"clean_time":750,"clean_area":12345000,"error_code":0,
	"in_cleaning":1,"fan_power":102,"dnd_enabled":1,"map_status":3,"water_box_mode":203}]`

type testRequest struct {
	ID       int             `json:"id"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
	Security security        `json:"security"`
}

func decodeTestRequest(t *testing.T, payload []byte) testRequest {
	t.Helper()
	var message struct {
		DPS map[string]string `json:"dps"`
	}
	var request testRequest
	if err := json.Unmarshal(payload, &message); err != nil {
		t.Errorf("decode request: %v", err)
	} else if err := json.Unmarshal([]byte(message.DPS["101"]), &request); err != nil {
		t.Errorf("decode request: %v", err)
	}
	return request
}

func encodeTestResponse(id int, body string) []byte {
	inner := `{"id":` + strconv.Itoa(id) + `,` + body + `}`
	data, _ := json.Marshal(map[string]any{"dps": map[string]string{"102": inner}, "t": 1})
	return data
}

func listen4(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener
}

// fakeVacuum accepts connections using one protocol version, and hangs up on
// clients that try the other.
type fakeVacuum struct {
	t        *testing.T
	version  wire.Version
	listener net.Listener
	mu       sync.Mutex
	conns    []net.Conn
	replies  map[string][]string // results by method; the last one is repeated
	requests []string            // the calls received, as "method params"
}

func newFakeVacuum(t *testing.T, version wire.Version) *fakeVacuum {
	v := &fakeVacuum{t: t, version: version, listener: listen4(t)}
	go func() {
		for {
			conn, err := v.listener.Accept()
			if err != nil {
				return
			}
			v.mu.Lock()
			v.conns = append(v.conns, conn)
			v.mu.Unlock()
			go v.serve(conn)
		}
	}()
	t.Cleanup(v.dropConnections)
	return v
}

func (v *fakeVacuum) dropConnections() {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, conn := range v.conns {
		conn.Close()
	}
	v.conns = nil
}

// reply records a request and returns the body of its response.
func (v *fakeVacuum) reply(request testRequest) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.requests = append(v.requests, request.Method+" "+string(request.Params))
	if replies := v.replies[request.Method]; len(replies) > 0 {
		if len(replies) > 1 {
			v.replies[request.Method] = replies[1:]
		}
		if strings.HasPrefix(replies[0], `"error":`) {
			return replies[0]
		}
		return `"result":` + replies[0]
	}
	return map[string]string{
		"get_status": `"result":` + testStatus,
		"app_start":  `"result":["ok"]`,
		"fail":       `"error":{"code":-10007,"message":"invalid status"}`,
	}[request.Method]
}

// setReplies makes the vacuum answer calls to method, successively, with results.
func (v *fakeVacuum) setReplies(method string, results ...string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.replies == nil {
		v.replies = make(map[string][]string)
	}
	v.replies[method] = results
}

// takeRequests returns the calls received since the last time.
func (v *fakeVacuum) takeRequests() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	requests := v.requests
	v.requests = nil
	return requests
}

func (v *fakeVacuum) serve(conn net.Conn) {
	defer conn.Close()
	codec := wire.Codec{LocalKey: testLocalKey}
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
			request := decodeTestRequest(v.t, m.Payload)
			body := v.reply(request)
			if request.Method == "ignore" {
				continue
			}
			if body == "" {
				body = `"result":"unknown_method"`
			}
			reply.Protocol = wire.GeneralResponse
			reply.Payload = encodeTestResponse(request.ID, body)
			frame, _ = codec.Encode(reply)
		default:
			continue
		}
		conn.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(frame))), frame...))
	}
}

// fakeBroker is an MQTT broker with a vacuum behind it.
type fakeBroker struct {
	t        *testing.T
	listener net.Listener
	account  Account
	mapData  []byte
	address  string
}

func newFakeBroker(t *testing.T) *fakeBroker {
	b := &fakeBroker{t: t, listener: listen4(t), account: Account{RRIOT: testRRIOT}}
	b.account.RRIOT.Endpoints.MQTT = "tcp://" + b.listener.Addr().String()
	go func() {
		for {
			conn, err := b.listener.Accept()
			if err != nil {
				return
			}
			go b.serve(conn)
		}
	}()
	return b
}

func (b *fakeBroker) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	codec := wire.Codec{LocalKey: testLocalKey}
	rriot := testRRIOT
	suffix := rriot.User + "/" + rriot.mqttUsername() + "/d1"
	send := func(m wire.Message) {
		m.Version = wire.V1
		frame, err := codec.Encode(m)
		if err != nil {
			b.t.Error(err)
		}
		topic := "rr/m/o/" + suffix
		body := append(binary.BigEndian.AppendUint16(nil, uint16(len(topic))), topic...)
		body = append(body, frame...)
		conn.Write(append(binary.AppendUvarint([]byte{3 << 4}, uint64(len(body))), body...))
	}
	for {
		kind, err := r.ReadByte()
		if err != nil {
			return
		}
		size, _ := binary.ReadUvarint(r)
		body := make([]byte, size)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		switch kind >> 4 {
		case 1:
			if !bytes.HasPrefix(body, []byte("\x00\x04MQTT\x04\xc2")) {
				b.t.Errorf("broker: CONNECT %q", body)
			}
			code := byte(0)
			if !bytes.HasSuffix(body, []byte(rriot.mqttUsername()+"\x00\x10"+rriot.mqttPassword())) {
				code = 5
			}
			conn.Write([]byte{2 << 4, 2, 0, code})
		case 8:
			if string(body[4:len(body)-1]) != "rr/m/o/"+suffix {
				b.t.Errorf("broker: subscribe to %q", body[4:])
			}
			conn.Write([]byte{9 << 4, 3, body[0], body[1], 0})
		case 3:
			topic := body[2 : 2+binary.BigEndian.Uint16(body)]
			if string(topic) != "rr/m/i/"+suffix {
				b.t.Errorf("broker: publish to %q", topic)
			}
			m, _, err := codec.Decode(body[2+len(topic):])
			if err != nil || m.Protocol != wire.RPCRequest {
				b.t.Errorf("broker: message %+v, %v", m, err)
				continue
			}
			request := decodeTestRequest(b.t, m.Payload)
			respond := func(body string) {
				send(wire.Message{Protocol: wire.RPCResponse, Seq: 1, Payload: encodeTestResponse(request.ID, body)})
			}
			switch request.Method {
			case "get_network_info":
				respond(`"result":{"ip":"` + b.address + `","ssid":"wifi"}`)
			case "get_room_mapping":
				respond(`"result":[[16,"1001",12],[17,"1002",6]]`)
			case "get_map_v1", "get_clean_record_map":
				if request.Method == "get_clean_record_map" && string(request.Params) != "[1700000000]" {
					b.t.Errorf("broker: record %s", request.Params)
				}
				respond(`"result":["ok"]`)
				envelope := b.sealMap(request)
				// Send it in two parts, in the wrong order.
				half := len(envelope) / 2
				send(wire.Message{Protocol: wire.MapResponse, Seq: 51, Random: 9, Timestamp: 1753606905, Payload: envelope[half:]})
				send(wire.Message{Protocol: wire.MapPart, Seq: 50, Random: 9, Timestamp: 1753606905, Payload: envelope[:half]})
			}
		}
	}
}

func (b *fakeBroker) sealMap(request testRequest) []byte {
	key, err := hex.DecodeString(request.Security.Nonce)
	if err != nil || request.Security.Endpoint != testRRIOT.mapEndpoint() {
		b.t.Errorf("broker: security = %+v", request.Security)
	}
	var zipped bytes.Buffer
	w := gzip.NewWriter(&zipped)
	w.Write(b.mapData)
	w.Close()
	n := aes.BlockSize - zipped.Len()%aes.BlockSize
	sealed := append(zipped.Bytes(), bytes.Repeat([]byte{byte(n)}, n)...)
	block, err := aes.NewCipher(key)
	if err != nil {
		b.t.Error(err)
		return nil
	}
	cipher.NewCBCEncrypter(block, make([]byte, aes.BlockSize)).CryptBlocks(sealed, sealed)

	envelope := make([]byte, 24)
	copy(envelope, request.Security.Endpoint)
	binary.LittleEndian.PutUint16(envelope[16:], uint16(request.ID))
	return append(envelope, sealed...)
}

func newTestDevice(t *testing.T, account Account, opts ...DeviceOption) *Device {
	t.Helper()
	d, err := NewDevice(&account, DeviceInfo{ID: "d1", LocalKey: testLocalKey, Protocol: "1.0"}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestStatus(t *testing.T) {
	for _, version := range []wire.Version{wire.V1, wire.L01} {
		t.Run(string(version), func(t *testing.T) {
			vacuum := newFakeVacuum(t, version)
			d := newTestDevice(t, Account{}, WithAddress(vacuum.listener.Addr().String()))
			s, err := d.Status(testContext(t))
			if err != nil {
				t.Fatal(err)
			}
			if s.State != StateCleaning || s.Battery != 87 || s.Error != ErrorNone || s.CleanTime != 750*time.Second ||
				s.CleanArea != 12.345 || !s.Cleaning || s.FanSpeed != FanBalanced || s.Job != JobFloor || !s.DoNotDisturb {
				t.Errorf("status = %+v", s)
			}
			if s.MapID == nil || *s.MapID != 0 || s.WaterFlow != WaterHigh || s.MopRoute != 0 {
				t.Errorf("optional fields = %v, %v, %v", s.MapID, s.WaterFlow, s.MopRoute)
			}
		})
	}
}

func TestCall(t *testing.T) {
	ctx := testContext(t)
	vacuum := newFakeVacuum(t, wire.V1)
	d := newTestDevice(t, Account{}, WithAddress(vacuum.listener.Addr().String()))

	if result, err := d.Call(ctx, "app_start", nil); err != nil || string(result) != `["ok"]` {
		t.Errorf("app_start = %s, %v", result, err)
	}
	if _, err := d.Call(ctx, "nonsense", nil); !errors.Is(err, ErrUnsupportedMethod) {
		t.Errorf("unknown method: err = %v", err)
	}
	_, err := d.Call(ctx, "fail", nil)
	if e, ok := errors.AsType[*DeviceError](err); !ok || e.Code != -10007 || e.Message != "invalid status" {
		t.Errorf("failure: err = %v", err)
	}

	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := d.Call(short, "ignore", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("no response: err = %v", err)
	}

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := d.Status(ctx); err != nil {
				t.Errorf("concurrent call: %v", err)
			}
		})
	}
	wg.Wait()
}

func TestReconnect(t *testing.T) {
	ctx := testContext(t)
	vacuum := newFakeVacuum(t, wire.V1)
	d := newTestDevice(t, Account{}, WithAddress(vacuum.listener.Addr().String()))
	if _, err := d.Status(ctx); err != nil {
		t.Fatal(err)
	}
	conn := d.local.conn
	vacuum.dropConnections()
	<-conn.Done()
	if _, err := d.Status(ctx); err != nil {
		t.Errorf("after losing the connection: %v", err)
	}
	d.Close()
	if _, err := d.Status(ctx); !errors.Is(err, ErrClosed) {
		t.Errorf("after Close: err = %v", err)
	}
}

func TestMap(t *testing.T) {
	broker := newFakeBroker(t)
	// A header, and a floor plan of one row with rooms 16 and 17.
	broker.mapData = slices.Concat(
		[]byte{'r', 'r', 4, 0},
		[]byte{2, 0, 24, 0, 2, 0, 0, 0},
		[]byte{0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0},
		[]byte{16<<3 | 7, 17<<3 | 7},
	)
	d := newTestDevice(t, broker.account, WithRooms([]Room{{ID: 1001, Name: "Kitchen"}}))
	for i := range 3 { // all over the same connection
		get := d.Map
		if i == 2 {
			get = func(ctx context.Context) (*floormap.Map, error) { return d.CleanRecordMap(ctx, 1700000000) }
		}
		m, err := get(testContext(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Rooms) != 2 || m.Rooms[0].ID != 16 || m.Rooms[0].Name != "Kitchen" || m.Rooms[1].Name != "" {
			t.Errorf("rooms = %+v", m.Rooms)
		}
	}
}

func TestFindAddressThroughCloud(t *testing.T) {
	broker := newFakeBroker(t)
	broker.address = "192.0.2.7"
	d := newTestDevice(t, broker.account)
	if address, err := d.addressFromCloud(testContext(t)); err != nil || address != "192.0.2.7" {
		t.Errorf("address = %q, %v", address, err)
	}
}

func TestCloudRejectsCredentials(t *testing.T) {
	account := newFakeBroker(t).account
	account.RRIOT.Secret = "wrong"
	if _, err := newTestDevice(t, account).Map(testContext(t)); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("err = %v, want ErrUnauthorized", err)
	}
}

func TestDecodeRoomMapping(t *testing.T) {
	for data, want := range map[string]map[int]string{
		`[]`:                        {},
		`[[16,"1001"],[17,1002,3]]`: {16: "1001", 17: "1002"},
		`[16,"1001"]`:               {16: "1001"},
	} {
		got, err := decodeRoomMapping([]byte(data))
		if err != nil || len(got) != len(want) {
			t.Errorf("%s = %v, %v", data, got, err)
		}
		for id, name := range want {
			if got[id] != name {
				t.Errorf("%s = %v", data, got)
			}
		}
	}
}

func TestDecodeStatusRejectsGarbage(t *testing.T) {
	for _, data := range []string{`[]`, `[{}]`, `["ok"]`, `"ok"`, `null`} {
		if s, err := decodeStatus([]byte(data)); err == nil || !strings.HasPrefix(err.Error(), "roborocksdk: ") {
			t.Errorf("%s = %+v, %v", data, s, err)
		}
	}
}
