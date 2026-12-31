// Package lan talks to a vacuum directly over the local network.
package lan

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"time"

	"github.com/karoloslykos/roborocksdk/internal/wire"
)

const (
	// Port is the TCP port vacuums accept commands on.
	Port = "58867"

	dialTimeout  = 5 * time.Second
	helloTimeout = 3 * time.Second
	writeTimeout = 5 * time.Second
	pingInterval = 10 * time.Second
	// idleTimeout allows for a few lost pings before giving up on a connection.
	idleTimeout = 35 * time.Second

	maxFrame = 1 << 20
)

// ErrUnreachable reports that no TCP connection could be made, as opposed to
// a vacuum that answered and then failed the handshake.
var ErrUnreachable = errors.New("vacuum is unreachable")

// Conn is a live connection to a vacuum. It is safe for concurrent use.
type Conn struct {
	conn    net.Conn
	codec   wire.Codec
	version wire.Version
	handle  func(payload []byte)

	writeMu sync.Mutex // guards writes and seq
	seq     uint32

	closeOnce sync.Once
	done      chan struct{}
	err       error // set before done is closed
}

// Dial connects to the vacuum at addr, a host with an optional port. handle is
// called with the plaintext of each incoming message, from a single goroutine.
func Dial(ctx context.Context, addr, localKey string, handle func(payload []byte)) (*Conn, error) {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, Port)
	}
	// Firmware speaks one of two versions and ignores or hangs up on the
	// other, so each attempt gets a fresh connection.
	var errs []error
	for _, version := range []wire.Version{wire.V1, wire.L01} {
		c, err := dialVersion(ctx, addr, localKey, version, handle)
		if err == nil {
			return c, nil
		}
		if errors.Is(err, ErrUnreachable) || ctx.Err() != nil {
			return nil, err
		}
		errs = append(errs, fmt.Errorf("version %s: %w", version, err))
	}
	return nil, fmt.Errorf("handshake with %s: %w", addr, errors.Join(errs...))
}

func dialVersion(ctx context.Context, addr, localKey string, version wire.Version, handle func([]byte)) (*Conn, error) {
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	c := &Conn{
		conn:    conn,
		codec:   wire.Codec{LocalKey: localKey, ConnectNonce: 10000 + rand.Uint32N(22767)},
		version: version,
		handle:  handle,
		seq:     100000 + rand.Uint32N(900000),
		done:    make(chan struct{}),
	}
	if err := c.hello(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	go c.readLoop()
	go c.pingLoop()
	return c, nil
}

func (c *Conn) hello(ctx context.Context) error {
	c.conn.SetDeadline(time.Now().Add(helloTimeout))
	stop := context.AfterFunc(ctx, func() { c.conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	err := c.write(wire.Message{Version: c.version, Seq: 1, Random: c.codec.ConnectNonce, Protocol: wire.HelloRequest})
	if err != nil {
		return fmt.Errorf("send hello: %w", err)
	}
	for {
		m, err := c.read()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("read hello: %w", err)
		}
		if m.Protocol == wire.HelloResponse {
			c.codec.AckNonce = m.Random
			break
		}
	}
	if !stop() {
		return ctx.Err()
	}
	return c.conn.SetDeadline(time.Time{})
}

// Send sends a request payload. Replies are delivered to the handler.
func (c *Conn) Send(payload []byte) error {
	return c.send(wire.GeneralRequest, payload)
}

func (c *Conn) send(protocol wire.Protocol, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	// Vacuums hang up when the sequence number does not increase.
	c.seq++
	c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	err := c.write(wire.Message{
		Version:  c.version,
		Seq:      c.seq,
		Random:   10000 + rand.Uint32N(90000),
		Protocol: protocol,
		Payload:  payload,
	})
	if err != nil {
		c.shutdown(err)
	}
	return err
}

func (c *Conn) write(m wire.Message) error {
	m.Timestamp = uint32(time.Now().Unix())
	frame, err := c.codec.Encode(m)
	if err != nil {
		return err
	}
	packet := binary.BigEndian.AppendUint32(make([]byte, 0, 4+len(frame)), uint32(len(frame)))
	_, err = c.conn.Write(append(packet, frame...))
	return err
}

// read returns the next message. On the LAN, every frame follows its length.
func (c *Conn) read() (wire.Message, error) {
	var prefix [4]byte
	if _, err := io.ReadFull(c.conn, prefix[:]); err != nil {
		return wire.Message{}, err
	}
	size := binary.BigEndian.Uint32(prefix[:])
	if size > maxFrame {
		return wire.Message{}, fmt.Errorf("%w: frame of %d bytes", wire.ErrMalformed, size)
	}
	frame := make([]byte, size)
	if _, err := io.ReadFull(c.conn, frame); err != nil {
		return wire.Message{}, err
	}
	m, _, err := c.codec.Decode(frame)
	return m, err
}

func (c *Conn) readLoop() {
	for {
		c.conn.SetReadDeadline(time.Now().Add(idleTimeout))
		m, err := c.read()
		if err != nil {
			c.shutdown(err)
			return
		}
		if len(m.Payload) > 0 {
			c.handle(m.Payload)
		}
	}
}

func (c *Conn) pingLoop() {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			if c.send(wire.PingRequest, nil) != nil {
				return
			}
		}
	}
}

func (c *Conn) shutdown(err error) {
	c.closeOnce.Do(func() {
		c.err = err
		c.conn.Close()
		close(c.done)
	})
}

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err returns why the connection ended. It must only be called after Done is closed.
func (c *Conn) Err() error { return c.err }

// Close ends the connection.
func (c *Conn) Close() { c.shutdown(net.ErrClosed) }
