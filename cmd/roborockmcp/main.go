// Command roborockmcp is an MCP (Model Context Protocol) server for Roborock
// vacuums, built on github.com/karoloslykos/roborocksdk. MCP clients such as
// Claude Code start it and talk to it over stdio.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/cmd/roborockmcp/internal/server"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

const usage = `roborockmcp is an MCP server for Roborock vacuums.

Usage:
  roborockmcp [flags]     serve MCP over stdio (what an MCP client runs)
  roborockmcp login       log in with a code sent by email
  roborockmcp status      show whether the vacuums can be reached
  roborockmcp --version   print the version

Flags for serving:
  --read-only       offer only tools that don't change anything
  --allow-delete    offer tools for what can't be undone: deleting schedules
                    and resetting the counters of consumables

The login is shared with roborockctl and roborocktui, so there is no need to
log in again if you use those.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "roborockmcp:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "login":
			return login(ctx)
		case "status":
			return status(ctx)
		case "version", "--version", "-v":
			fmt.Println("roborockmcp", resolveVersion())
			return nil
		case "help", "--help", "-h":
			fmt.Print(usage)
			return nil
		}
	}
	return serve(ctx, args)
}

func serve(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("roborockmcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	readOnly := flags.Bool("read-only", false, "")
	allowDelete := flags.Bool("allow-delete", false, "")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w\n\n%s", err, usage)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unknown argument %q\n\n%s", flags.Arg(0), usage)
	}
	s := server.New(roborocksdk.NewClient(), server.Options{
		Version: resolveVersion(), ReadOnly: *readOnly, AllowDelete: *allowDelete,
	})
	defer s.Close()
	// Stdout carries the protocol.
	fmt.Fprintln(os.Stderr, "roborockmcp: serving MCP over stdio")
	if err := s.MCP().Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func login(ctx context.Context) error {
	stdin := bufio.NewScanner(os.Stdin)
	ask := func(question string) (string, error) {
		fmt.Print(question)
		if !stdin.Scan() || strings.TrimSpace(stdin.Text()) == "" {
			return "", errors.New("no input")
		}
		return strings.TrimSpace(stdin.Text()), nil
	}
	client := roborocksdk.NewClient()
	email, err := ask("Email: ")
	if err != nil {
		return err
	}
	challenge, err := client.RequestCode(ctx, email)
	if err != nil {
		return err
	}
	code, err := ask("Code sent to " + email + ": ")
	if err != nil {
		return err
	}
	session, err := app.Login(ctx, client, challenge, code)
	if err != nil {
		return err
	}
	for _, d := range session.Vacuums() {
		fmt.Println("Found", d.Name)
	}
	fmt.Println("Logged in. Now add roborockmcp to your MCP client.")
	return nil
}

func status(ctx context.Context) error {
	session, err := app.Load()
	if err != nil {
		return err
	}
	for _, info := range session.Vacuums() {
		device, err := session.Open(info)
		if err != nil {
			return err
		}
		s, err := device.Status(ctx)
		if err != nil {
			fmt.Printf("%s: can't be reached: %v\n", info.Name, err)
		} else {
			fmt.Printf("%s: %s, %d%%\n", info.Name, s.State, s.Battery)
		}
		device.Close()
	}
	return nil
}
