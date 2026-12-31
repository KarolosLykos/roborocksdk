// Package server is roborockmcp's MCP server: the tools it offers, on top of
// roborocksdk.
package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

// Options configure which tools the server offers.
type Options struct {
	// Version is reported to clients.
	Version string
	// ReadOnly leaves out the tools that change something.
	ReadOnly bool
	// AllowDelete adds the tools for what can't be undone.
	AllowDelete bool
}

// Server keeps the connections to the vacuums.
type Server struct {
	client *roborocksdk.Client
	opts   Options

	mu      sync.Mutex
	devices map[string]*roborocksdk.Device // by ID
	account string                         // the token the devices were opened with
}

// New returns a Server. It doesn't need a login yet: until there is one, tools
// return an error that tells how to log in.
func New(client *roborocksdk.Client, opts Options) *Server {
	return &Server{client: client, opts: opts, devices: make(map[string]*roborocksdk.Device)}
}

// Close disconnects from the vacuums.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeDevices()
}

func (s *Server) closeDevices() {
	for id, device := range s.devices {
		device.Close()
		delete(s.devices, id)
	}
}

// MCP returns the MCP server.
func (s *Server) MCP() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "roborockmcp", Title: "Roborock", Version: s.opts.Version},
		&mcp.ServerOptions{Instructions: s.instructions()})
	s.addReadTools(srv)
	if !s.opts.ReadOnly {
		s.addWriteTools(srv)
	}
	if s.opts.AllowDelete && !s.opts.ReadOnly {
		s.addDeleteTools(srv)
	}
	return srv
}

func (s *Server) instructions() string {
	var b strings.Builder
	b.WriteString(`This server controls Roborock robot vacuums.

Tools take the name or ID of a vacuum in "vacuum", which can be left out if there is only one. Rooms can be given by name or ID; list_rooms has them.

Commands return once the vacuum has accepted them, not when it is done. Use get_status to follow what it is doing. If a command fails with a timeout, check get_status before trying again, as the vacuum may have received it.`)
	switch {
	case s.opts.ReadOnly:
		b.WriteString("\n\nThis server is read-only: it can't start cleaning or change anything.")
	case !s.opts.AllowDelete:
		b.WriteString("\n\nDeleting schedules and resetting consumables is turned off. If the user wants that, tell them to use roborockctl or to restart roborockmcp with --allow-delete.")
	default:
		b.WriteString("\n\nDeleting a schedule and resetting a consumable can't be undone. Confirm with the user first.")
	}
	return b.String()
}

// load returns the stored login. It is read every time, so that the user can
// log in while the server is running.
func (s *Server) load(ctx context.Context) (*app.Session, error) {
	session, err := app.Load()
	if err == nil && session.Home == nil {
		err = session.Refresh(ctx, s.client)
	}
	if errors.Is(err, app.ErrNotLoggedIn) || errors.Is(err, roborocksdk.ErrUnauthorized) {
		return nil, fmt.Errorf(`%w. Ask the user to run "roborockmcp login" in a terminal, and then try again`, err)
	}
	return session, err
}

// device returns the vacuum with the given name or ID.
func (s *Server) device(ctx context.Context, name string) (*roborocksdk.Device, *app.Session, error) {
	session, err := s.load(ctx)
	if err != nil {
		return nil, nil, err
	}
	info, err := session.Find(name)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.account != session.Account.Token {
		s.closeDevices() // the user has logged in again
		s.account = session.Account.Token
	}
	device := s.devices[info.ID]
	if device == nil {
		if device, err = session.Open(info); err != nil {
			return nil, nil, err
		}
		s.devices[info.ID] = device
	}
	return device, session, nil
}

// text is the summary of a result. The SDK adds the structured output.
func text(format string, args ...any) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(format, args...)}}}
}
