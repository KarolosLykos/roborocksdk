// Package mqtt is a minimal MQTT 3.1.1 client. It supports only what is needed
// to talk to Roborock's broker: subscribing and publishing at QoS 0.
package mqtt

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"sync"
	"time"
)

// Control packet types, shifted into the high bits of a packet's first byte.
const (
	typeConnect    = 1 << 4
	typeConnAck    = 2 << 4
	typePublish    = 3 << 4
	typePubAck     = 4 << 4
	typeSubscribe  = 8<<4 | 2 // the low bits are fixed by the specification
	typeSubAck     = 9 << 4
	typePingReq    = 12 << 4
	typeDisconnect = 14 << 4
)

const (
	keepAlive        = 45 * time.Second
	handshakeTimeout = 10 * time.Second
	writeTimeout     = 10 * time.Second
	maxPacket        = 16 << 20
)

// ErrNotAuthorized reports that the broker rejected the credentials.
var ErrNotAuthorized = errors.New("mqtt: not authorized")

var errMalformed = errors.New("mqtt: malformed packet")

// Options configures a connection.
type Options struct {
	Addr     string      // host:port
	TLS      *tls.Config // nil for plaintext
	Username string
	Password string
	// OnMessage is called with each message received, from a single goroutine.
	OnMessage func(topic string, payload []byte)
}

// Client is a connection to a broker. It is safe for concurrent use.
type Client struct {
	conn      net.Conn
	r         *bufio.Reader
	onMessage func(string, []byte)

	writeMu sync.Mutex

	mu     sync.Mutex // guards the fields below
	nextID uint16
	acks   map[uint16]chan byte

	closeOnce sync.Once
	done      chan struct{}
	err       error // set before done is closed
}

// Dial connects and authenticates to a broker.
func Dial(ctx context.Context, opts Options) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()

	var conn net.Conn
	var err error
	if opts.TLS != nil {
		conn, err = (&tls.Dialer{Config: opts.TLS}).DialContext(ctx, "tcp", opts.Addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", opts.Addr)
	}
	if err != nil {
		return nil, fmt.Errorf("mqtt: %w", err)
	}
	c := &Client{
		conn:      conn,
		r:         bufio.NewReader(conn),
		onMessage: opts.OnMessage,
		acks:      make(map[uint16]chan byte),
		done:      make(chan struct{}),
	}
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	if err := c.handshake(opts); err != nil {
		conn.Close()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, fmt.Errorf("mqtt: connect: %w", err)
	}
	if !stop() {
		conn.Close()
		return nil, fmt.Errorf("mqtt: connect: %w", ctx.Err())
	}
	go c.readLoop()
	go c.pingLoop()
	return c, nil
}

func (c *Client) handshake(opts Options) error {
	const cleanSession, hasPassword, hasUsername = 1 << 1, 1 << 6, 1 << 7
	body := appendString(nil, "MQTT")
	body = append(body, 4, cleanSession|hasPassword|hasUsername)
	body = binary.BigEndian.AppendUint16(body, uint16(keepAlive/time.Second))
	body = appendString(body, rand.Text()[:23]) // the longest ID every broker must accept
	body = appendString(body, opts.Username)
	body = appendString(body, opts.Password)
	if err := c.write(typeConnect, body); err != nil {
		return err
	}
	kind, ack, err := c.read()
	if err != nil {
		return err
	}
	if kind != typeConnAck || len(ack) != 2 {
		return errMalformed
	}
	switch code := ack[1]; code {
	case 0:
		return nil
	case 4, 5:
		return ErrNotAuthorized
	default:
		return fmt.Errorf("broker refused the connection with code %d", code)
	}
}

// Subscribe subscribes to topic and waits for the broker to confirm it.
func (c *Client) Subscribe(ctx context.Context, topic string) error {
	ack := make(chan byte, 1)
	c.mu.Lock()
	c.nextID++
	if c.nextID == 0 {
		c.nextID = 1
	}
	id := c.nextID
	c.acks[id] = ack
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.acks, id)
		c.mu.Unlock()
	}()

	body := binary.BigEndian.AppendUint16(nil, id)
	body = appendString(body, topic)
	body = append(body, 0) // QoS 0
	if err := c.write(typeSubscribe, body); err != nil {
		return fmt.Errorf("mqtt: subscribe: %w", err)
	}
	select {
	case code := <-ack:
		if code >= 0x80 {
			return fmt.Errorf("mqtt: subscribe: %w", ErrNotAuthorized)
		}
		return nil
	case <-c.done:
		return fmt.Errorf("mqtt: subscribe: %w", c.err)
	case <-ctx.Done():
		return fmt.Errorf("mqtt: subscribe: %w", ctx.Err())
	}
}

// Publish sends a message without waiting for delivery.
func (c *Client) Publish(topic string, payload []byte) error {
	if err := c.write(typePublish, append(appendString(nil, topic), payload...)); err != nil {
		return fmt.Errorf("mqtt: publish: %w", err)
	}
	return nil
}

func (c *Client) readLoop() {
	for {
		// The broker answers every ping, so silence means a dead connection.
		c.conn.SetReadDeadline(time.Now().Add(2 * keepAlive))
		kind, body, err := c.read()
		if err == nil {
			err = c.dispatch(kind, body)
		}
		if err != nil {
			c.shutdown(err)
			return
		}
	}
}

func (c *Client) dispatch(kind byte, body []byte) error {
	switch kind & 0xf0 {
	case typePublish:
		topic, rest, ok := cutString(body)
		if !ok {
			return errMalformed
		}
		if qos := kind >> 1 & 3; qos > 0 {
			if qos > 1 || len(rest) < 2 {
				return errMalformed // more than the QoS that was subscribed to
			}
			if err := c.write(typePubAck, rest[:2]); err != nil {
				return err
			}
			rest = rest[2:]
		}
		c.onMessage(topic, rest)
	case typeSubAck:
		if len(body) != 3 {
			return errMalformed
		}
		c.mu.Lock()
		ack := c.acks[binary.BigEndian.Uint16(body)]
		delete(c.acks, binary.BigEndian.Uint16(body))
		c.mu.Unlock()
		if ack != nil {
			ack <- body[2]
		}
	}
	return nil
}

func (c *Client) pingLoop() {
	ticker := time.NewTicker(keepAlive * 2 / 3)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			if c.write(typePingReq, nil) != nil {
				return
			}
		}
	}
}

func (c *Client) shutdown(err error) {
	c.closeOnce.Do(func() {
		c.err = err
		c.conn.Close()
		close(c.done)
	})
}

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err returns why the connection ended. It must only be called after Done is closed.
func (c *Client) Err() error { return c.err }

// Close disconnects from the broker.
func (c *Client) Close() {
	_ = c.write(typeDisconnect, nil) // a courtesy; the connection closes regardless
	c.shutdown(net.ErrClosed)
}

func (c *Client) write(kind byte, body []byte) error {
	if len(body) > maxPacket {
		return fmt.Errorf("packet of %d bytes is too large", len(body))
	}
	packet := make([]byte, 0, 5+len(body))
	packet = append(packet, kind)
	packet = binary.AppendUvarint(packet, uint64(len(body))) // the same encoding MQTT uses
	packet = append(packet, body...)

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := c.conn.Write(packet); err != nil {
		c.shutdown(err) // a partial write leaves the stream unusable
		return err
	}
	return nil
}

func (c *Client) read() (kind byte, body []byte, err error) {
	kind, err = c.r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	size, err := binary.ReadUvarint(c.r)
	if err != nil {
		return 0, nil, err
	}
	if size > maxPacket {
		return 0, nil, fmt.Errorf("%w: %d bytes", errMalformed, size)
	}
	body = make([]byte, size)
	_, err = io.ReadFull(c.r, body)
	return kind, body, err
}

func appendString(b []byte, s string) []byte {
	s = s[:min(len(s), math.MaxUint16)]
	return append(binary.BigEndian.AppendUint16(b, uint16(len(s))), s...)
}

func cutString(b []byte) (s string, rest []byte, ok bool) {
	if len(b) < 2 {
		return "", nil, false
	}
	n := 2 + int(binary.BigEndian.Uint16(b))
	if len(b) < n {
		return "", nil, false
	}
	return string(b[2:n]), b[n:], true
}
