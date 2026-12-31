// Package app has what roborockctl, roborocktui and roborockmcp share: the
// stored login, the settings by name, and the JSON they output.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/karoloslykos/roborocksdk"
)

// ErrNotLoggedIn means there is no stored login.
var ErrNotLoggedIn = errors.New("not logged in to Roborock")

// Session is what is kept between runs. It contains secrets.
type Session struct {
	Account *roborocksdk.Account `json:"account"`
	Home    *roborocksdk.Home    `json:"home,omitempty"`
	// Addresses has the last known addresses by device ID.
	Addresses map[string]string `json:"addresses,omitempty"`
}

// StatePath returns the file the login is stored in. The environment variable
// ROBOROCK_STATE overrides it.
func StatePath() (string, error) {
	if path := os.Getenv("ROBOROCK_STATE"); path != "" {
		return path, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "roborock", "state.json"), nil
}

// Load returns the stored login, or [ErrNotLoggedIn].
func Load() (*Session, error) {
	path, err := StatePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotLoggedIn
	}
	if err != nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if s.Account == nil {
		return nil, ErrNotLoggedIn
	}
	return &s, nil
}

// Save stores the session. It replaces the file at once, so that it is never
// left incomplete.
func (s *Session) Save() error {
	path, err := StatePath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "state-*") // readable by the user only
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Clear removes the stored login, if any.
func Clear() error {
	path, err := StatePath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Login completes a login and stores it, together with the user's home.
func Login(ctx context.Context, client *roborocksdk.Client, challenge *roborocksdk.Challenge, code string) (*Session, error) {
	account, err := client.Login(ctx, challenge, code)
	if err != nil {
		return nil, err
	}
	s := &Session{Account: account}
	if old, err := Load(); err == nil {
		s.Addresses = old.Addresses
	}
	// Save now, so that the login isn't lost if fetching the home fails.
	if err := s.Save(); err != nil {
		return nil, err
	}
	return s, s.Refresh(ctx, client)
}

// Refresh fetches the devices and rooms again. Roborock allows this only a few
// times per hour.
func (s *Session) Refresh(ctx context.Context, client *roborocksdk.Client) error {
	home, err := client.Home(ctx, s.Account)
	if err != nil {
		return err
	}
	s.Home = home
	return s.Save()
}

// Vacuums returns the devices that can be controlled.
func (s *Session) Vacuums() []roborocksdk.DeviceInfo {
	if s.Home == nil {
		return nil
	}
	var vacuums []roborocksdk.DeviceInfo
	for _, d := range s.Home.Devices {
		if d.Supported() {
			vacuums = append(vacuums, d)
		}
	}
	return vacuums
}

// Find returns the vacuum with the given name or ID. The name may be empty if
// there is only one.
func (s *Session) Find(name string) (roborocksdk.DeviceInfo, error) {
	vacuums := s.Vacuums()
	var names []string
	for _, d := range vacuums {
		if d.ID == name || strings.EqualFold(d.Name, name) || name == "" && len(vacuums) == 1 {
			return d, nil
		}
		names = append(names, d.Name)
	}
	switch {
	case len(vacuums) == 0:
		return roborocksdk.DeviceInfo{}, errors.New("the account has no supported vacuum")
	case name == "":
		return roborocksdk.DeviceInfo{}, fmt.Errorf("there are several vacuums, choose one of: %s", strings.Join(names, ", "))
	default:
		return roborocksdk.DeviceInfo{}, fmt.Errorf("no vacuum %q; there is: %s", name, strings.Join(names, ", "))
	}
}

// Open returns a Device for a vacuum. It connects when needed.
func (s *Session) Open(info roborocksdk.DeviceInfo, opts ...roborocksdk.DeviceOption) (*roborocksdk.Device, error) {
	all := []roborocksdk.DeviceOption{roborocksdk.WithAddress(s.Addresses[info.ID])}
	if s.Home != nil {
		all = append(all, roborocksdk.WithRooms(s.Home.Rooms))
	}
	return roborocksdk.NewDevice(s.Account, info, append(all, opts...)...)
}

// RememberAddress stores the address of a vacuum that has been connected to,
// so that it doesn't have to be discovered the next time.
func (s *Session) RememberAddress(device *roborocksdk.Device) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	address, err := device.Address(ctx)
	id := device.Info().ID
	if err != nil || s.Addresses[id] == address {
		return err
	}
	// Another program may have changed the file since it was loaded.
	current, err := Load()
	if err != nil {
		return err
	}
	if current.Addresses == nil {
		current.Addresses = make(map[string]string)
	}
	current.Addresses[id] = address
	s.Addresses = current.Addresses
	return current.Save()
}

// MatchRooms returns the IDs of rooms given by name or ID.
func MatchRooms(rooms []roborocksdk.FloorRoom, names []string) ([]int, error) {
	ids := make([]int, 0, len(names))
	for _, name := range names {
		var matches []int
		var known []string
		for _, room := range rooms {
			if strings.EqualFold(room.Name, strings.TrimSpace(name)) || fmt.Sprint(room.ID) == name {
				matches = append(matches, room.ID)
			}
			known = append(known, fmt.Sprintf("%s (%d)", room.Name, room.ID))
		}
		switch len(matches) {
		case 0:
			return nil, fmt.Errorf("no room %q; there is: %s", name, strings.Join(known, ", "))
		case 1:
			ids = append(ids, matches[0])
		default:
			return nil, fmt.Errorf("several rooms are called %q, use the ID: %s", name, strings.Join(known, ", "))
		}
	}
	return ids, nil
}

// FindRoutine returns the routine with the given name or ID.
func FindRoutine(routines []roborocksdk.Routine, name string) (roborocksdk.Routine, error) {
	var names []string
	for _, r := range routines {
		if strings.EqualFold(r.Name, strings.TrimSpace(name)) || fmt.Sprint(r.ID) == name {
			return r, nil
		}
		names = append(names, r.Name)
	}
	if len(names) == 0 {
		return roborocksdk.Routine{}, errors.New("there are no routines; make them in the Roborock app")
	}
	return roborocksdk.Routine{}, fmt.Errorf("no routine %q; there is: %s", name, strings.Join(names, ", "))
}
