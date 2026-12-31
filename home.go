package roborocksdk

import "log/slog"

// Home is a user's home. It can be stored as JSON, and must be kept secret as
// it contains the keys of the devices.
type Home struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Devices includes devices others have shared with the user.
	Devices []DeviceInfo `json:"devices"`
	Rooms   []Room       `json:"rooms"`
}

// Room is a named room of a [Home].
type Room struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// DeviceInfo describes a device as known to Roborock's cloud.
type DeviceInfo struct {
	// ID uniquely identifies the device. Roborock calls it the DUID.
	ID string `json:"id"`
	// Name is the name given by the user.
	Name string `json:"name"`
	// Model is the technical name, such as "roborock.vacuum.a27".
	Model string `json:"model"`
	// Product is the marketing name, such as "Roborock S7 MaxV".
	Product string `json:"product"`
	// LocalKey encrypts the traffic with the device. Keep it secret.
	LocalKey string `json:"localKey"`
	// Protocol is the version of the protocol the device uses.
	Protocol string `json:"protocol"`
	Firmware string `json:"firmware"`
	// Online reports whether the device was connected to the cloud.
	Online bool `json:"online"`
}

// Supported reports whether a [Device] can be created for the device.
func (d DeviceInfo) Supported() bool { return d.Protocol == protocolV1 }

// String omits the local key.
func (d DeviceInfo) String() string { return d.Name + " (" + d.Model + ")" }

// GoString is like String, for the %#v verb.
func (d DeviceInfo) GoString() string { return d.String() }

// LogValue omits the local key from structured logs.
func (d DeviceInfo) LogValue() slog.Value { return slog.StringValue(d.String()) }

// homeData is the cloud's representation of a home.
type homeData struct {
	ID              int64        `json:"id"`
	Name            string       `json:"name"`
	Devices         []homeDevice `json:"devices"`
	ReceivedDevices []homeDevice `json:"receivedDevices"`
	Products        []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Model string `json:"model"`
	} `json:"products"`
	Rooms []Room `json:"rooms"`
}

type homeDevice struct {
	DUID      string `json:"duid"`
	Name      string `json:"name"`
	LocalKey  string `json:"localKey"`
	ProductID string `json:"productId"`
	Firmware  string `json:"fv"`
	Protocol  string `json:"pv"`
	Online    bool   `json:"online"`
}

func (h homeData) home() *Home {
	home := &Home{ID: h.ID, Name: h.Name, Rooms: h.Rooms}
	for _, devices := range [][]homeDevice{h.Devices, h.ReceivedDevices} {
		for _, d := range devices {
			info := DeviceInfo{
				ID: d.DUID, Name: d.Name, LocalKey: d.LocalKey,
				Protocol: d.Protocol, Firmware: d.Firmware, Online: d.Online,
			}
			for _, p := range h.Products {
				if p.ID == d.ProductID {
					info.Model, info.Product = p.Model, p.Name
				}
			}
			home.Devices = append(home.Devices, info)
		}
	}
	return home
}
