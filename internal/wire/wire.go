// Package wire encodes and decodes the binary frames that Roborock vacuums
// exchange over both the LAN and Roborock's MQTT broker.
//
// A frame is, in big-endian order:
//
//	version(3) seq(4) random(4) timestamp(4) protocol(2) [length(2) payload] crc32(4)
//
// The payload is encrypted with a key derived from the device's local key.
package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
)

// Version identifies the framing and encryption scheme of a message.
type Version string

const (
	// V1 encrypts payloads with AES-128-ECB.
	V1 Version = "1.0"
	// L01 encrypts payloads with AES-256-GCM, and is only used on the LAN.
	L01 Version = "L01"
)

// Protocol identifies the purpose of a message.
type Protocol uint16

// Message protocols used by V1 vacuums.
const (
	HelloRequest    Protocol = 0
	HelloResponse   Protocol = 1
	PingRequest     Protocol = 2
	PingResponse    Protocol = 3
	GeneralRequest  Protocol = 4
	GeneralResponse Protocol = 5
	RPCRequest      Protocol = 101
	RPCResponse     Protocol = 102
	MapPart         Protocol = 300 // every part of a split map but the last
	MapResponse     Protocol = 301
)

const (
	headerSize = 17
	lengthSize = 2
	crcSize    = 4
)

// ErrMalformed reports a frame that does not follow the expected layout.
var ErrMalformed = errors.New("malformed frame")

// Message is a decoded frame. Payload holds plaintext and is empty for
// handshake and keep-alive messages.
type Message struct {
	Version   Version
	Seq       uint32
	Random    uint32
	Timestamp uint32
	Protocol  Protocol
	Payload   []byte
}

// Codec encrypts and decrypts frames for a single device.
type Codec struct {
	// LocalKey is the device's secret, issued by the Roborock cloud.
	LocalKey string
	// ConnectNonce and AckNonce are exchanged in the LAN handshake. Only L01
	// uses them.
	ConnectNonce uint32
	AckNonce     uint32
}

// Encode returns the frame for m.
func (c Codec) Encode(m Message) ([]byte, error) {
	if m.Version != V1 && m.Version != L01 {
		return nil, fmt.Errorf("unsupported version %q", m.Version)
	}
	frame := make([]byte, 0, headerSize+lengthSize+len(m.Payload)+32+crcSize)
	frame = append(frame, m.Version...)
	frame = binary.BigEndian.AppendUint32(frame, m.Seq)
	frame = binary.BigEndian.AppendUint32(frame, m.Random)
	frame = binary.BigEndian.AppendUint32(frame, m.Timestamp)
	frame = binary.BigEndian.AppendUint16(frame, uint16(m.Protocol))
	if len(m.Payload) > 0 {
		sealed, err := c.seal(m)
		if err != nil {
			return nil, fmt.Errorf("encrypt payload: %w", err)
		}
		if len(sealed) > math.MaxUint16 {
			return nil, fmt.Errorf("payload of %d bytes is too large", len(sealed))
		}
		frame = binary.BigEndian.AppendUint16(frame, uint16(len(sealed)))
		frame = append(frame, sealed...)
	}
	return binary.BigEndian.AppendUint32(frame, crc32.ChecksumIEEE(frame)), nil
}

// Decode reads the first frame in data and returns it with the bytes after it.
func (c Codec) Decode(data []byte) (Message, []byte, error) {
	if len(data) < headerSize {
		return Message{}, nil, fmt.Errorf("%w: %d bytes is shorter than a header", ErrMalformed, len(data))
	}
	m := Message{
		Version:   Version(data[:3]),
		Seq:       binary.BigEndian.Uint32(data[3:]),
		Random:    binary.BigEndian.Uint32(data[7:]),
		Timestamp: binary.BigEndian.Uint32(data[11:]),
		Protocol:  Protocol(binary.BigEndian.Uint16(data[15:])),
	}
	if m.Version != V1 && m.Version != L01 {
		return Message{}, nil, fmt.Errorf("%w: unsupported version %q", ErrMalformed, m.Version)
	}

	// Messages without a payload end after the header, optionally followed by
	// four bytes whose meaning varies by firmware, so they are not verified.
	rest := data[headerSize:]
	if len(rest) <= crcSize {
		return m, nil, nil
	}
	size := int(binary.BigEndian.Uint16(rest))
	if size == 0 {
		return m, rest[crcSize:], nil
	}
	end := headerSize + lengthSize + size
	if len(data) < end+crcSize {
		return Message{}, nil, fmt.Errorf("%w: truncated payload", ErrMalformed)
	}
	if got, want := crc32.ChecksumIEEE(data[:end]), binary.BigEndian.Uint32(data[end:]); got != want {
		return Message{}, nil, fmt.Errorf("%w: checksum mismatch", ErrMalformed)
	}
	payload, err := c.open(m, data[headerSize+lengthSize:end])
	if err != nil {
		return Message{}, nil, fmt.Errorf("decrypt payload: %w", err)
	}
	m.Payload = payload
	return m, data[end+crcSize:], nil
}
