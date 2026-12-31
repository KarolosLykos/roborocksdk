package wire

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// salt is a constant shared by every Roborock device and app.
const salt = "TXdfu$jyZ#TZHsg4"

var errPadding = errors.New("invalid padding")

func (c Codec) seal(m Message) ([]byte, error) {
	if m.Version == L01 {
		aead, err := c.l01Cipher(m.Timestamp)
		if err != nil {
			return nil, err
		}
		return aead.Seal(nil, l01Nonce(m), m.Payload, c.l01AAD(m)), nil
	}
	return encryptECB(c.v1Key(m.Timestamp), m.Payload)
}

func (c Codec) open(m Message, sealed []byte) ([]byte, error) {
	if m.Version == L01 {
		aead, err := c.l01Cipher(m.Timestamp)
		if err != nil {
			return nil, err
		}
		return aead.Open(nil, l01Nonce(m), sealed, c.l01AAD(m))
	}
	return decryptECB(c.v1Key(m.Timestamp), sealed)
}

// keyMaterial is hashed to derive the per-message key. The timestamp's hex
// digits are shuffled in a fixed order.
func (c Codec) keyMaterial(timestamp uint32) []byte {
	digits := fmt.Sprintf("%08x", timestamp)
	material := make([]byte, 0, len(digits)+len(c.LocalKey)+len(salt))
	for _, i := range [...]int{5, 6, 3, 7, 1, 2, 0, 4} {
		material = append(material, digits[i])
	}
	material = append(material, c.LocalKey...)
	return append(material, salt...)
}

func (c Codec) v1Key(timestamp uint32) []byte {
	key := md5.Sum(c.keyMaterial(timestamp))
	return key[:]
}

func (c Codec) l01Cipher(timestamp uint32) (cipher.AEAD, error) {
	key := sha256.Sum256(c.keyMaterial(timestamp))
	return newGCM(key[:])
}

func l01Nonce(m Message) []byte {
	var in []byte
	in = binary.BigEndian.AppendUint32(in, m.Seq)
	in = binary.BigEndian.AppendUint32(in, m.Random)
	in = binary.BigEndian.AppendUint32(in, m.Timestamp)
	sum := sha256.Sum256(in)
	return sum[:12]
}

func (c Codec) l01AAD(m Message) []byte {
	var aad []byte
	for _, v := range [...]uint32{m.Seq, c.ConnectNonce, c.AckNonce, m.Random, m.Timestamp} {
		aad = binary.BigEndian.AppendUint32(aad, v)
	}
	return aad
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// encryptECB implements AES-ECB, which the standard library omits because it
// is insecure. The device protocol leaves no choice.
func encryptECB(key, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	n := aes.BlockSize - len(plain)%aes.BlockSize
	out := append(bytes.Clone(plain), bytes.Repeat([]byte{byte(n)}, n)...)
	for i := 0; i < len(out); i += aes.BlockSize {
		block.Encrypt(out[i:], out[i:i+aes.BlockSize])
	}
	return out, nil
}

func decryptECB(key, sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) == 0 || len(sealed)%aes.BlockSize != 0 {
		return nil, errors.New("ciphertext is not a whole number of blocks")
	}
	out := make([]byte, len(sealed))
	for i := 0; i < len(out); i += aes.BlockSize {
		block.Decrypt(out[i:], sealed[i:i+aes.BlockSize])
	}
	return unpad(out)
}

// DecryptCBC decrypts AES-CBC data with a zero IV and PKCS#7 padding, as used
// for maps.
func DecryptCBC(key, sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) == 0 || len(sealed)%aes.BlockSize != 0 {
		return nil, errors.New("ciphertext is not a whole number of blocks")
	}
	out := make([]byte, len(sealed))
	cipher.NewCBCDecrypter(block, make([]byte, aes.BlockSize)).CryptBlocks(out, sealed)
	return unpad(out)
}

func unpad(b []byte) ([]byte, error) {
	n := int(b[len(b)-1])
	if n == 0 || n > aes.BlockSize || n > len(b) {
		return nil, errPadding
	}
	for _, v := range b[len(b)-n:] {
		if int(v) != n {
			return nil, errPadding
		}
	}
	return b[:len(b)-n], nil
}
