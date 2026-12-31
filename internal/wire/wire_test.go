package wire

import (
	"encoding/hex"
	"errors"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The vector below is the one python-roborock verifies its codec against.
func TestL01KnownAnswer(t *testing.T) {
	c := Codec{LocalKey: "b8Hj5mFk3QzT7rLp", ConnectNonce: 893563, AckNonce: 485592656}
	m := Message{
		Version: L01, Seq: 1, Random: 304251, Timestamp: 1753606905,
		Payload: []byte(`{"dps":{"101":"{\"id\":1806,\"method\":\"get_prop\",\"params\":[\"get_status\"]}"},"t":1753606905}`),
	}
	const want = "fd60c8daca1ccae67f6077477bfa9d37189a38d75b3c4a907c2435d3c146ee84d8f99597e3e1571a015961ceaa4d64bc3695fae024c341" +
		"6737d77150341de29cad2f95bfaf532358f12bbff89f140fef5b1ee284c3abfe3b83a577910a72056dab4d5a75b182d1a0cba145e3e450" +
		"f3927443"
	got, err := c.seal(m)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(got) != want {
		t.Errorf("seal = %x, want %s", got, want)
	}
	plain, err := c.open(m, unhex(t, want))
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != string(m.Payload) {
		t.Errorf("open = %q", plain)
	}
}

func TestDecodeBroadcastKnownAnswers(t *testing.T) {
	tests := map[string]struct {
		data string
		want Broadcast
	}{
		"L01": {
			"4c30310000000000000043841496d5a31e34b5b02c1867c445509ba5a21aec1fa4b307bddeb27a75d9b366193e8a97d0534dc39851c" +
				"980609f2670cdcaee04594ec5c93e3c5ae609b0c9a203139ac8e40c8c",
			Broadcast{DUID: "ZrQn1jfZtJQLoPOL7620e", IP: "192.168.1.4"},
		},
		"V1": {
			"312e30000003e003e80040b87035058b439f36af42f249605f8661897173f111bb849a6231831f5874a0cf220a25872ea412d796b4902ee" +
				"57fdc120074b901b482acb1fe6d06317e3a72ddac654fe0",
			Broadcast{DUID: "h96rOV3e8DTPMAOLiypREl", IP: "192.168.20.250"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := DecodeBroadcast(unhex(t, tt.data))
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRoundTrip(t *testing.T) {
	c := Codec{LocalKey: "0123456789abcdef", ConnectNonce: 1, AckNonce: 2}
	for _, version := range []Version{V1, L01} {
		for _, payload := range []string{"", "x", "exactly 16 bytes", `{"dps":{}}`} {
			in := Message{Version: version, Seq: 7, Random: 8, Timestamp: 1753606905, Protocol: RPCRequest, Payload: []byte(payload)}
			frame, err := c.Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			out, rest, err := c.Decode(frame)
			if err != nil {
				t.Fatalf("%s %q: %v", version, payload, err)
			}
			if len(rest) != 0 || out.Seq != in.Seq || out.Random != in.Random || out.Protocol != in.Protocol || string(out.Payload) != payload {
				t.Errorf("%s %q: got %+v, rest %x", version, payload, out, rest)
			}
		}
	}
}

func TestDecodeSeveralFrames(t *testing.T) {
	c := Codec{LocalKey: "0123456789abcdef"}
	a, _ := c.Encode(Message{Version: V1, Seq: 1, Payload: []byte("a")})
	b, _ := c.Encode(Message{Version: V1, Seq: 2, Payload: []byte("b")})
	_, rest, err := c.Decode(append(a, b...))
	if err != nil {
		t.Fatal(err)
	}
	m, rest, err := c.Decode(rest)
	if err != nil || m.Seq != 2 || len(rest) != 0 {
		t.Errorf("second frame = %+v, rest %x, err %v", m, rest, err)
	}
}

func TestDecodeRejectsCorruption(t *testing.T) {
	c := Codec{LocalKey: "0123456789abcdef"}
	frame, _ := c.Encode(Message{Version: V1, Payload: []byte("hello")})
	corrupt := append([]byte(nil), frame...)
	corrupt[25] ^= 1
	for name, data := range map[string][]byte{
		"empty": nil, "truncated": frame[:len(frame)-3], "corrupt": corrupt, "version": append([]byte("XXX"), frame[3:]...),
	} {
		if _, _, err := c.Decode(data); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err = %v, want ErrMalformed", name, err)
		}
	}
	other := Codec{LocalKey: "fedcba9876543210"}
	if _, _, err := other.Decode(frame); err == nil {
		t.Error("decoding with the wrong key succeeded")
	}
}

func FuzzDecode(f *testing.F) {
	c := Codec{LocalKey: "0123456789abcdef"}
	frame, _ := c.Encode(Message{Version: V1, Payload: []byte("hello")})
	f.Add(frame)
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _, _ = c.Decode(data)
		_, _ = DecodeBroadcast(data)
	})
}
