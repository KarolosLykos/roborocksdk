package roborocksdk

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"log/slog"
)

// Account holds the credentials obtained by logging in. It can be stored as
// JSON, and must be kept secret: it gives control over the user's devices.
type Account struct {
	Email string `json:"email"`
	// BaseURL is the login API of the region the account belongs to.
	BaseURL string `json:"baseUrl"`
	// ClientID identifies this installation to the login API.
	ClientID string `json:"clientId"`
	Token    string `json:"token"`
	RRIOT    RRIOT  `json:"rriot"`
}

// RRIOT holds the credentials for Roborock's device API and MQTT broker. The
// field names are Roborock's own.
type RRIOT struct {
	User      string    `json:"u"`
	Secret    string    `json:"s"`
	HMACKey   string    `json:"h"`
	Key       string    `json:"k"`
	Endpoints Endpoints `json:"r"`
}

// Endpoints locates the regional servers for an account.
type Endpoints struct {
	API  string `json:"a"`
	MQTT string `json:"m"`
}

// String omits the credentials, so that printing an Account does not leak them.
func (a Account) String() string { return "roborock account " + a.Email }

// GoString is like String, for the %#v verb.
func (a Account) GoString() string { return a.String() }

// LogValue omits the credentials from structured logs.
func (a Account) LogValue() slog.Value { return slog.StringValue(a.String()) }

// String omits the credentials.
func (RRIOT) String() string { return "[redacted]" }

// GoString is like String, for the %#v verb.
func (r RRIOT) GoString() string { return r.String() }

func (r RRIOT) mqttUsername() string { return md5Hex(r.User + ":" + r.Key)[2:10] }

func (r RRIOT) mqttPassword() string { return md5Hex(r.Secret + ":" + r.Key)[16:] }

// mapEndpoint is the name that maps requested by this account are addressed to.
func (r RRIOT) mapEndpoint() string {
	sum := md5.Sum([]byte(r.Key))
	return base64.StdEncoding.EncodeToString(sum[8:14])
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}
