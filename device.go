package roborocksdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/lan"
)

const (
	protocolV1 = "1.0"

	defaultCallTimeout = 10 * time.Second
	// mapTimeout is longer since large maps take a while to upload.
	mapTimeout = 30 * time.Second
)

// Device controls a vacuum. It connects when needed, and stays connected until
// closed. It is safe for concurrent use.
type Device struct {
	account Account
	info    DeviceInfo
	rooms   map[string]string // names by cloud ID
	logger  *slog.Logger

	// lock guards the fields below. It is a channel so that waiting for it can
	// be cancelled, as it is held while connecting.
	lock    chan struct{}
	address string
	local   *localConn
	cloud   *cloudConn
	closed  bool

	moves atomic.Uint32 // numbers the movements by remote control
}

// DeviceOption configures a [Device].
type DeviceOption func(*Device)

// WithAddress sets the vacuum's IP address, or host name, so that it doesn't
// have to be discovered first. If the vacuum can't be reached there, because
// its address changed for instance, it is discovered after all.
func WithAddress(address string) DeviceOption {
	return func(d *Device) { d.address = address }
}

// WithRooms provides the rooms of the user's [Home], used to name the rooms of maps.
func WithRooms(rooms []Room) DeviceOption {
	return func(d *Device) {
		for _, room := range rooms {
			d.rooms[strconv.FormatInt(room.ID, 10)] = room.Name
		}
	}
}

// WithLogger sets a logger for debugging connection problems.
func WithLogger(logger *slog.Logger) DeviceOption {
	return func(d *Device) { d.logger = logger }
}

// NewDevice returns a Device for one of the devices in the account's [Home]. It
// does not connect yet. It returns [ErrUnsupportedDevice] if the device uses
// another protocol.
func NewDevice(account *Account, info DeviceInfo, opts ...DeviceOption) (*Device, error) {
	if !info.Supported() {
		return nil, fmt.Errorf("%w: %s uses protocol %q", ErrUnsupportedDevice, info, info.Protocol)
	}
	if info.ID == "" || info.LocalKey == "" {
		return nil, errors.New("roborocksdk: device has no ID or local key")
	}
	d := &Device{
		account: *account,
		info:    info,
		rooms:   make(map[string]string),
		logger:  slog.New(slog.DiscardHandler),
		lock:    make(chan struct{}, 1),
	}
	for _, opt := range opts {
		opt(d)
	}
	return d, nil
}

// Info returns the description the Device was created with.
func (d *Device) Info() DeviceInfo { return d.info }

// Status returns what the vacuum is currently doing. It uses the LAN.
func (d *Device) Status(ctx context.Context) (*Status, error) {
	result, err := d.Call(ctx, "get_status", nil)
	if err != nil {
		return nil, err
	}
	return decodeStatus(result)
}

// Call invokes a method of the vacuum over the LAN and returns its result. It
// gives access to commands this package has no method for. Params may be nil.
//
// Calls are not retried: after an error, the vacuum may or may not have
// carried out the command. Without a deadline in ctx, waiting for the response
// is limited to ten seconds.
func (d *Device) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	conn, err := d.connectLocal(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := withDefaultTimeout(ctx, defaultCallTimeout)
	defer cancel()
	return conn.call(ctx, method, params)
}

// Map returns the map of the floor the vacuum is on. It uses Roborock's
// cloud, as vacuums don't provide their map over the LAN.
func (d *Device) Map(ctx context.Context) (*floormap.Map, error) {
	return d.fetchMap(ctx, "get_map_v1", nil)
}

// RawMap returns the map as sent by the vacuum. See [floormap.Parse].
func (d *Device) RawMap(ctx context.Context) ([]byte, error) {
	return d.fetchRawMap(ctx, "get_map_v1", nil)
}

func (d *Device) fetchMap(ctx context.Context, method string, params any) (*floormap.Map, error) {
	raw, err := d.fetchRawMap(ctx, method, params)
	if err != nil {
		return nil, err
	}
	m, err := floormap.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: %w", err)
	}
	if err := d.nameRooms(ctx, m); err != nil {
		d.logger.Warn("cannot name the rooms of the map", "error", err)
	}
	return m, nil
}

func (d *Device) fetchRawMap(ctx context.Context, method string, params any) ([]byte, error) {
	conn, err := d.connectCloud(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := withDefaultTimeout(ctx, mapTimeout)
	defer cancel()
	return conn.call(ctx, method, params, true)
}

func (d *Device) nameRooms(ctx context.Context, m *floormap.Map) error {
	if len(d.rooms) == 0 || len(m.Rooms) == 0 {
		return nil
	}
	conn, err := d.connectCloud(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := withDefaultTimeout(ctx, defaultCallTimeout)
	defer cancel()
	result, err := conn.call(ctx, "get_room_mapping", nil, false)
	if err != nil {
		return err
	}
	mapping, err := decodeRoomMapping(result)
	if err != nil {
		return err
	}
	for i := range m.Rooms {
		for _, room := range mapping {
			if room.id == m.Rooms[i].ID {
				m.Rooms[i].Name = d.rooms[room.cloudID]
			}
		}
	}
	return nil
}

// roomMapping links a vacuum's ID of a room to the cloud's.
type roomMapping struct {
	id      int
	cloudID string
}

// decodeRoomMapping decodes a list of [vacuum ID, cloud ID, ...] lists, or a
// single such list.
func decodeRoomMapping(data []byte) ([]roomMapping, error) {
	var entries []json.RawMessage
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("roborocksdk: decode room mapping: %w", err)
	}
	if len(entries) > 0 && entries[0][0] != '[' {
		entries = []json.RawMessage{data}
	}
	var mapping []roomMapping
	for _, entry := range entries {
		var fields []flexStr
		if err := json.Unmarshal(entry, &fields); err != nil {
			return nil, fmt.Errorf("roborocksdk: decode room mapping: %w", err)
		}
		if len(fields) < 2 {
			continue
		}
		if id, err := strconv.Atoi(string(fields[0])); err == nil {
			mapping = append(mapping, roomMapping{id, string(fields[1])})
		}
	}
	return mapping, nil
}

// Address returns the vacuum's address on the LAN, discovering it if needed.
// Storing it for use with [WithAddress] makes connecting faster.
func (d *Device) Address(ctx context.Context) (string, error) {
	if _, err := d.connectLocal(ctx); err != nil {
		return "", err
	}
	if err := d.acquire(ctx); err != nil {
		return "", err
	}
	defer d.release()
	return d.address, nil
}

// Close disconnects from the vacuum. Calls in progress fail.
func (d *Device) Close() error {
	d.lock <- struct{}{}
	defer d.release()
	d.closed = true
	if d.local != nil {
		d.local.conn.Close()
	}
	if d.cloud != nil {
		d.cloud.client.Close()
	}
	return nil
}

func (d *Device) acquire(ctx context.Context) error {
	select {
	case d.lock <- struct{}{}:
		if d.closed {
			d.release()
			return ErrClosed
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *Device) release() { <-d.lock }

func (d *Device) connectCloud(ctx context.Context) (*cloudConn, error) {
	if err := d.acquire(ctx); err != nil {
		return nil, err
	}
	defer d.release()
	return d.cloudLocked(ctx)
}

func (d *Device) cloudLocked(ctx context.Context) (*cloudConn, error) {
	if d.cloud != nil && isOpen(d.cloud.client) {
		return d.cloud, nil
	}
	conn, err := dialCloud(ctx, &d.account, d.info, d.logger)
	if err != nil {
		return nil, err
	}
	d.cloud = conn
	return conn, nil
}

func (d *Device) connectLocal(ctx context.Context) (*localConn, error) {
	if err := d.acquire(ctx); err != nil {
		return nil, err
	}
	defer d.release()
	if d.local != nil && isOpen(d.local.conn) {
		return d.local, nil
	}

	if d.address != "" {
		conn, err := dialLocal(ctx, d.address, d.info.LocalKey)
		if err == nil {
			d.local = conn
			return conn, nil
		}
		if !errors.Is(err, lan.ErrUnreachable) || ctx.Err() != nil {
			return nil, err
		}
		d.logger.Info("vacuum is not at its last known address", "address", d.address, "error", err)
	}
	address, err := d.findAddress(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := dialLocal(ctx, address, d.info.LocalKey)
	if err != nil {
		return nil, err
	}
	d.local, d.address = conn, address
	return conn, nil
}

// findAddress looks for the vacuum on the LAN, and otherwise asks the vacuum
// for its address through the cloud.
func (d *Device) findAddress(ctx context.Context) (string, error) {
	addr, discoverErr := discoverDevice(ctx, d.info.ID)
	if discoverErr == nil {
		return addr.String(), nil
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("roborocksdk: find vacuum: %w", ctx.Err())
	}
	d.logger.Info("vacuum not discovered on the LAN, asking the cloud", "error", discoverErr)

	address, err := d.addressFromCloud(ctx)
	if err != nil {
		return "", fmt.Errorf("roborocksdk: find vacuum: %w", errors.Join(discoverErr, err))
	}
	return address, nil
}

func (d *Device) addressFromCloud(ctx context.Context) (string, error) {
	conn, err := d.cloudLocked(ctx)
	if err != nil {
		return "", err
	}
	ctx, cancel := withDefaultTimeout(ctx, defaultCallTimeout)
	defer cancel()
	result, err := conn.call(ctx, "get_network_info", nil, false)
	if err != nil {
		return "", err
	}
	var network struct {
		IP string `json:"ip"`
	}
	if err := json.Unmarshal(result, &network); err != nil {
		return "", fmt.Errorf("decode network info: %w", err)
	}
	if network.IP == "" {
		return "", errors.New("vacuum did not report its address")
	}
	return network.IP, nil
}

// localConn reaches a vacuum over the LAN.
type localConn struct {
	*calls
	conn *lan.Conn
}

func dialLocal(ctx context.Context, address, localKey string) (*localConn, error) {
	c := &localConn{calls: newCalls()}
	conn, err := lan.Dial(ctx, address, localKey, c.handleResponse)
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: connect to vacuum: %w", err)
	}
	c.conn = conn
	return c, nil
}

func (c *localConn) call(ctx context.Context, method string, params any) ([]byte, error) {
	call := c.start(method, false)
	defer c.abandon(call)
	payload, err := encodeRequest(call.id, method, params, nil)
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: %s: %w", method, err)
	}
	if err := c.conn.Send(payload); err != nil {
		return nil, fmt.Errorf("roborocksdk: %s: %w", method, err)
	}
	return await(ctx, call, c.conn)
}

func isOpen(conn connection) bool {
	select {
	case <-conn.Done():
		return false
	default:
		return true
	}
}

func withDefaultTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}
