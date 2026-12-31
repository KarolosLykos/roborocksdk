package roborocksdk

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/karoloslykos/roborocksdk/internal/wire"
)

const (
	discoveryPort = 58866
	// discoveryTimeout is long enough to hear the broadcasts, which vacuums
	// send every few seconds.
	discoveryTimeout = 5 * time.Second
)

// Discovered is a vacuum found on the local network.
type Discovered struct {
	// DeviceID matches [DeviceInfo.ID].
	DeviceID string
	Address  netip.Addr
}

// Discover listens for the vacuums on the local network until ctx ends, or for
// five seconds if ctx has no deadline. It needs no account. Vacuums announce
// themselves by UDP broadcast on port 58866, which firewalls often block.
func Discover(ctx context.Context) ([]Discovered, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, discoveryTimeout)
		defer cancel()
	}
	var found []Discovered
	seen := make(map[string]bool)
	err := listen(ctx, func(d Discovered) bool {
		if !seen[d.DeviceID] {
			seen[d.DeviceID] = true
			found = append(found, d)
		}
		return true
	})
	return found, err
}

// discoverDevice returns the address of a single vacuum.
func discoverDevice(ctx context.Context, id string) (netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	var addr netip.Addr
	err := listen(ctx, func(d Discovered) bool {
		if d.DeviceID == id {
			addr = d.Address
			return false
		}
		return true
	})
	if err == nil && !addr.IsValid() {
		err = errors.New("no broadcast received")
	}
	return addr, err
}

// listen calls fn for each broadcast until it returns false or ctx ends.
// Reaching ctx's deadline is not an error.
func listen(ctx context.Context, fn func(Discovered) bool) error {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: discoveryPort})
	if err != nil {
		return fmt.Errorf("roborocksdk: discover: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()

	buf := make([]byte, 2048)
	for {
		n, _, err := conn.ReadFromUDPAddrPort(buf)
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil
			}
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("roborocksdk: discover: %w", err)
		}
		b, err := wire.DecodeBroadcast(buf[:n])
		if err != nil {
			continue // anyone can send to this port
		}
		addr, err := netip.ParseAddr(b.IP)
		if err != nil || b.DUID == "" {
			continue
		}
		if !fn(Discovered{DeviceID: b.DUID, Address: addr}) {
			return nil
		}
	}
}
