package wire

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
)

// broadcastToken encrypts discovery broadcasts. It is the same for every device.
const broadcastToken = "qWKYcdQWrbm9hPqe"

// Broadcast is what a vacuum periodically announces about itself on the LAN.
type Broadcast struct {
	DUID string `json:"duid"`
	IP   string `json:"ip"`
}

// DecodeBroadcast decodes a UDP discovery datagram.
func DecodeBroadcast(data []byte) (Broadcast, error) {
	const header = 9 // version(3), then six bytes that differ by version
	if len(data) < header+lengthSize+crcSize {
		return Broadcast{}, fmt.Errorf("%w: short broadcast", ErrMalformed)
	}
	end := header + lengthSize + int(binary.BigEndian.Uint16(data[header:]))
	if len(data) < end+crcSize {
		return Broadcast{}, fmt.Errorf("%w: truncated broadcast", ErrMalformed)
	}
	if crc32.ChecksumIEEE(data[:end]) != binary.BigEndian.Uint32(data[end:]) {
		return Broadcast{}, fmt.Errorf("%w: checksum mismatch", ErrMalformed)
	}
	sealed := data[header+lengthSize : end]

	var plain []byte
	var err error
	switch v := Version(data[:3]); v {
	case V1:
		plain, err = decryptECB([]byte(broadcastToken), sealed)
	case L01:
		key := sha256.Sum256([]byte(broadcastToken))
		nonce := sha256.Sum256(data[:header])
		aead, gcmErr := newGCM(key[:])
		if gcmErr != nil {
			return Broadcast{}, gcmErr
		}
		plain, err = aead.Open(nil, nonce[:12], sealed, nil)
	default:
		return Broadcast{}, fmt.Errorf("%w: unsupported version %q", ErrMalformed, v)
	}
	if err != nil {
		return Broadcast{}, fmt.Errorf("decrypt broadcast: %w", err)
	}
	var b Broadcast
	if err := json.Unmarshal(plain, &b); err != nil {
		return Broadcast{}, fmt.Errorf("parse broadcast: %w", err)
	}
	return b, nil
}
