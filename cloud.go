package roborocksdk

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	mathrand "math/rand/v2"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/karoloslykos/roborocksdk/internal/mqtt"
	"github.com/karoloslykos/roborocksdk/internal/wire"
)

// maxMapSize limits how far a map may decompress. Real ones are below 1 MiB.
const maxMapSize = 32 << 20

// cloudConn reaches a vacuum through Roborock's MQTT broker.
type cloudConn struct {
	*calls
	client *mqtt.Client
	codec  wire.Codec
	topic  string
	seq    atomic.Uint32
	maps   mapDecoder
	logger *slog.Logger
}

func dialCloud(ctx context.Context, account *Account, info DeviceInfo, logger *slog.Logger) (*cloudConn, error) {
	broker, err := url.Parse(account.RRIOT.Endpoints.MQTT)
	if err != nil || broker.Port() == "" {
		return nil, errors.New("roborocksdk: account has no valid MQTT endpoint")
	}
	var tlsConfig *tls.Config
	switch broker.Scheme {
	case "ssl":
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	case "tcp":
	default:
		return nil, fmt.Errorf("roborocksdk: unsupported MQTT scheme %q", broker.Scheme)
	}

	c := &cloudConn{
		calls:  newCalls(),
		codec:  wire.Codec{LocalKey: info.LocalKey},
		maps:   mapDecoder{endpoint: []byte(account.RRIOT.mapEndpoint()), key: make([]byte, 16)},
		logger: logger,
	}
	rand.Read(c.maps.key)
	c.seq.Store(100000 + mathrand.Uint32N(900000))
	username := account.RRIOT.mqttUsername()
	path := account.RRIOT.User + "/" + username + "/" + info.ID
	c.topic = "rr/m/i/" + path

	client, err := mqtt.Dial(ctx, mqtt.Options{
		Addr:      broker.Host,
		TLS:       tlsConfig,
		Username:  username,
		Password:  account.RRIOT.mqttPassword(),
		OnMessage: c.handle,
	})
	if err == nil {
		c.client = client
		if err = client.Subscribe(ctx, "rr/m/o/"+path); err != nil {
			client.Close()
		}
	}
	if errors.Is(err, mqtt.ErrNotAuthorized) {
		return nil, fmt.Errorf("%w: %w", ErrUnauthorized, err)
	}
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: connect to cloud: %w", err)
	}
	return c, nil
}

func (c *cloudConn) call(ctx context.Context, method string, params any, isMap bool) ([]byte, error) {
	var sec *security
	if isMap {
		sec = &security{Endpoint: string(c.maps.endpoint), Nonce: hex.EncodeToString(c.maps.key)}
	}
	call := c.start(method, isMap)
	defer c.abandon(call)
	payload, err := encodeRequest(call.id, method, params, sec)
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: %s: %w", method, err)
	}
	frame, err := c.codec.Encode(wire.Message{
		Version:   wire.V1,
		Seq:       c.seq.Add(1),
		Random:    10000 + mathrand.Uint32N(90000),
		Timestamp: uint32(time.Now().Unix()),
		Protocol:  wire.RPCRequest,
		Payload:   payload,
	})
	if err != nil {
		return nil, fmt.Errorf("roborocksdk: %s: %w", method, err)
	}
	if err := c.client.Publish(c.topic, frame); err != nil {
		return nil, fmt.Errorf("roborocksdk: %s: %w", method, err)
	}
	return await(ctx, call, c.client)
}

func (c *cloudConn) handle(_ string, data []byte) {
	for len(data) > 0 {
		m, rest, err := c.codec.Decode(data)
		if err != nil {
			c.logger.Debug("ignoring undecodable cloud message", "error", err)
			return
		}
		data = rest
		switch m.Protocol {
		case wire.RPCResponse:
			c.handleResponse(m.Payload)
		case wire.MapPart, wire.MapResponse:
			if id, body, err, ok := c.maps.add(m); ok {
				c.handleMap(id, body, err)
			}
		}
	}
}

// connection is the part of the transports needed to wait for a response.
type connection interface {
	Done() <-chan struct{}
	Err() error
}

func await(ctx context.Context, call *call, conn connection) ([]byte, error) {
	select {
	case r := <-call.result:
		return r.data, r.err
	case <-conn.Done():
		return nil, fmt.Errorf("roborocksdk: %s: connection lost: %w", call.method, conn.Err())
	case <-ctx.Done():
		return nil, fmt.Errorf("roborocksdk: %s: no response from vacuum: %w", call.method, ctx.Err())
	}
}

// mapDecoder reassembles and decrypts maps. It is not safe for concurrent use.
//
// A map consists of an endpoint(8), unknown(8), request ID(2, little-endian),
// unknown(6), and the encrypted, gzipped data. Large ones are split over
// messages that share their random number and timestamp and are numbered by
// sequence. The parts may arrive in any order.
type mapDecoder struct {
	endpoint []byte
	key      []byte
	pending  []*partialMap // oldest first
}

type partialMap struct {
	random, timestamp uint32
	parts             map[uint32][]byte
	first, last       uint32
	hasFirst, hasLast bool
}

const (
	mapEnvelopeSize = 24
	maxPartialMaps  = 4
	maxMapParts     = 256
)

// add returns ok when m completes a map, or fails to.
func (d *mapDecoder) add(m wire.Message) (id int, data []byte, err error, ok bool) {
	var p *partialMap
	index := -1
	for i, candidate := range d.pending {
		if candidate.random == m.Random && candidate.timestamp == m.Timestamp {
			p, index = candidate, i
		}
	}
	if p == nil {
		p = &partialMap{random: m.Random, timestamp: m.Timestamp, parts: make(map[uint32][]byte)}
		d.pending = append(d.pending, p)
		index = len(d.pending) - 1
	}
	p.parts[m.Seq] = m.Payload
	if bytes.HasPrefix(m.Payload, d.endpoint) {
		p.first, p.hasFirst = m.Seq, true
	}
	if m.Protocol == wire.MapResponse {
		p.last, p.hasLast = m.Seq, true
	}

	complete := p.hasFirst && p.hasLast && p.last >= p.first && uint32(len(p.parts)) == p.last-p.first+1
	if !complete {
		if len(p.parts) >= maxMapParts {
			d.pending = append(d.pending[:index], d.pending[index+1:]...)
		} else if len(d.pending) > maxPartialMaps {
			d.pending = d.pending[1:]
		}
		return 0, nil, nil, false
	}
	d.pending = append(d.pending[:index], d.pending[index+1:]...)

	var whole []byte
	for i := range uint32(len(p.parts)) {
		whole = append(whole, p.parts[p.first+i]...)
	}
	if len(whole) < mapEnvelopeSize {
		return 0, nil, nil, false
	}
	id = int(binary.LittleEndian.Uint16(whole[16:]))
	data, err = d.open(whole[mapEnvelopeSize:])
	if err != nil {
		err = fmt.Errorf("roborocksdk: decode map: %w", err)
	}
	return id, data, err, true
}

func (d *mapDecoder) open(sealed []byte) ([]byte, error) {
	zipped, err := wire.DecryptCBC(d.key, sealed)
	if err != nil {
		return nil, err
	}
	r, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(r, maxMapSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxMapSize {
		return nil, errors.New("map is too large")
	}
	return data, nil
}
