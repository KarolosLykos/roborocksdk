// Command roborockctl shows the status and map of Roborock vacuums.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/floormap"
)

const usage = `Usage: roborockctl [flags] <command>

Commands:
  login       log in with a code sent by email
  devices     list the devices of the account
  discover    list the vacuums on the local network
  status      show what the vacuum is doing
  map [file]  save the map as a PNG image (default map.png)

Flags:
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		if errors.Is(err, roborocksdk.ErrUnauthorized) {
			fmt.Fprintln(os.Stderr, "Run 'roborockctl login' to log in again.")
		}
		os.Exit(1)
	}
}

type app struct {
	statePath string
	state     state
	device    string
	address   string
	refresh   bool
	scale     int
	logger    *slog.Logger
}

func run(ctx context.Context) error {
	var a app
	flag.StringVar(&a.device, "device", "", "name or ID of the vacuum, if there are several")
	flag.StringVar(&a.address, "address", "", "IP address of the vacuum, instead of finding it")
	flag.BoolVar(&a.refresh, "refresh", false, "devices: fetch the list again (limited to a few times per hour)")
	flag.IntVar(&a.scale, "scale", 0, "map: pixels per 5 cm of floor (default 4)")
	verbose := flag.Bool("v", false, "log connection details")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), usage)
		flag.PrintDefaults()
	}
	flag.Parse()

	level := slog.LevelWarn
	if *verbose {
		level = slog.LevelDebug
	}
	a.logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	a.statePath = filepath.Join(configDir, "roborock", "state.json")

	switch flag.Arg(0) {
	case "login":
		return a.login(ctx)
	case "discover":
		return discover(ctx)
	case "devices", "status", "map":
	default:
		flag.Usage()
		os.Exit(2)
	}

	if err := a.state.load(a.statePath); err != nil {
		return err
	}
	switch flag.Arg(0) {
	case "devices":
		return a.devices(ctx)
	case "status":
		return a.status(ctx)
	default:
		return a.saveMap(ctx, flag.Arg(1))
	}
}

func (a *app) login(ctx context.Context) error {
	stdin := bufio.NewScanner(os.Stdin)
	email, err := prompt(stdin, "Email: ")
	if err != nil {
		return err
	}
	client := roborocksdk.NewClient()
	challenge, err := client.RequestCode(ctx, email)
	if err != nil {
		return err
	}
	code, err := prompt(stdin, "Code sent to "+email+": ")
	if err != nil {
		return err
	}
	a.state.Account, err = client.Login(ctx, challenge, code)
	if err != nil {
		return err
	}
	// Save now, so that the login isn't lost if fetching the home fails.
	if err := a.state.save(a.statePath); err != nil {
		return err
	}
	a.refresh = true
	return a.devices(ctx)
}

func prompt(stdin *bufio.Scanner, text string) (string, error) {
	fmt.Fprint(os.Stderr, text)
	if !stdin.Scan() {
		return "", errors.Join(errors.New("no input"), stdin.Err())
	}
	if answer := strings.TrimSpace(stdin.Text()); answer != "" {
		return answer, nil
	}
	return "", errors.New("no input")
}

// home returns the stored home, fetching it if needed.
func (a *app) home(ctx context.Context) (*roborocksdk.Home, error) {
	if a.state.Home == nil || a.refresh {
		home, err := roborocksdk.NewClient().Home(ctx, a.state.Account)
		if err != nil {
			return nil, err
		}
		a.state.Home = home
		if err := a.state.save(a.statePath); err != nil {
			return nil, err
		}
	}
	return a.state.Home, nil
}

func (a *app) devices(ctx context.Context) error {
	home, err := a.home(ctx)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tPRODUCT\tMODEL\tPROTOCOL\tID")
	for _, d := range home.Devices {
		protocol := d.Protocol
		if !d.Supported() {
			protocol += " (unsupported)"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", d.Name, d.Product, d.Model, protocol, d.ID)
	}
	return w.Flush()
}

func discover(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	found, err := roborocksdk.Discover(ctx)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errors.New("no vacuums found; a firewall may be blocking UDP port 58866")
	}
	for _, d := range found {
		fmt.Printf("%s  %s\n", d.Address, d.DeviceID)
	}
	return nil
}

// open returns the selected device.
func (a *app) open(ctx context.Context) (*roborocksdk.Device, error) {
	home, err := a.home(ctx)
	if err != nil {
		return nil, err
	}
	var matches []roborocksdk.DeviceInfo
	for _, d := range home.Devices {
		if a.device == d.ID || strings.EqualFold(a.device, d.Name) || a.device == "" && d.Supported() {
			matches = append(matches, d)
		}
	}
	switch len(matches) {
	case 0:
		return nil, errors.New("no such vacuum; see 'roborockctl devices'")
	case 1:
	default:
		return nil, errors.New("there are several vacuums; choose one with -device")
	}

	address := a.address
	if address == "" {
		address = a.state.Addresses[matches[0].ID]
	}
	return roborocksdk.NewDevice(a.state.Account, matches[0],
		roborocksdk.WithAddress(address), roborocksdk.WithRooms(home.Rooms), roborocksdk.WithLogger(a.logger))
}

func (a *app) status(ctx context.Context) error {
	device, err := a.open(ctx)
	if err != nil {
		return err
	}
	defer device.Close()
	status, err := device.Status(ctx)
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "Name:\t%s\n", device.Info().Name)
	fmt.Fprintf(w, "State:\t%s\n", status.State)
	fmt.Fprintf(w, "Battery:\t%d%%\n", status.Battery)
	fmt.Fprintf(w, "Error:\t%s\n", status.Error)
	fmt.Fprintf(w, "Cleaning:\t%.1f m² in %s\n", status.CleanArea, status.CleanTime)
	fmt.Fprintf(w, "Fan speed:\t%s\n", status.FanSpeed)
	if err := w.Flush(); err != nil {
		return err
	}

	address, err := device.Address(ctx)
	if err != nil {
		return err
	}
	id := device.Info().ID
	if a.state.Addresses[id] == address {
		return nil
	}
	if a.state.Addresses == nil {
		a.state.Addresses = make(map[string]string)
	}
	a.state.Addresses[id] = address
	return a.state.save(a.statePath)
}

func (a *app) saveMap(ctx context.Context, path string) error {
	if path == "" {
		path = "map.png"
	}
	device, err := a.open(ctx)
	if err != nil {
		return err
	}
	defer device.Close()
	m, err := device.Map(ctx)
	if err != nil {
		return err
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = m.EncodePNG(f, &floormap.ImageOptions{Scale: a.scale})
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	fmt.Println("Saved", path)
	for _, room := range m.Rooms {
		name := room.Name
		if name == "" {
			name = "(unnamed)"
		}
		fmt.Printf("  room %d: %s, %.1f m²\n", room.ID, name, room.Area)
	}
	return nil
}

// state is what is kept between runs. It contains secrets.
type state struct {
	Account   *roborocksdk.Account `json:"account"`
	Home      *roborocksdk.Home    `json:"home,omitempty"`
	Addresses map[string]string    `json:"addresses,omitempty"` // by device ID
}

func (s *state) load(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("not logged in; run 'roborockctl login'")
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, s); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if s.Account == nil {
		return errors.New("not logged in; run 'roborockctl login'")
	}
	return nil
}

// save replaces the file at once, so that it is never left incomplete.
func (s *state) save(path string) error {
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
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
