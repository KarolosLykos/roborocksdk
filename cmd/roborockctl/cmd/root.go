// Package cmd has roborockctl's commands.
package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

// cli holds the global flags.
type cli struct {
	device  string
	address string
	output  string
	verbose bool

	client *roborocksdk.Client
}

// New returns the root command.
func New(version string) *cobra.Command { return newRoot(version, roborocksdk.NewClient()) }

func newRoot(version string, client *roborocksdk.Client) *cobra.Command {
	c := &cli{client: client}
	root := &cobra.Command{
		Use:   "roborockctl",
		Short: "Control Roborock vacuums from the command line",
		Long: `roborockctl controls Roborock vacuums, built on
github.com/karoloslykos/roborocksdk.

Run "roborockctl login" once. After that, commands go directly to the vacuum
over your network; only the map and routines need the internet.`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			if c.output != "text" && c.output != "json" {
				return fmt.Errorf(`invalid --output %q: must be "text" or "json"`, c.output)
			}
			return nil
		},
	}
	flags := root.PersistentFlags()
	flags.StringVarP(&c.device, "device", "d", "", "name or ID of the vacuum, if there are several")
	flags.StringVar(&c.address, "address", "", "IP address of the vacuum, instead of finding it")
	flags.StringVarP(&c.output, "output", "o", "text", `output format: "text" or "json"`)
	flags.BoolVarP(&c.verbose, "verbose", "v", false, "log connection details to stderr")
	_ = root.RegisterFlagCompletionFunc("output", cobra.FixedCompletions([]string{"text", "json"}, cobra.ShellCompDirectiveNoFileComp))
	_ = root.RegisterFlagCompletionFunc("device", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		var names []string
		if s, err := app.Load(); err == nil {
			for _, d := range s.Vacuums() {
				names = append(names, d.Name)
			}
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	})

	const cleaning, vacuum, account = "cleaning", "vacuum", "account"
	root.AddGroup(
		&cobra.Group{ID: cleaning, Title: "Cleaning:"},
		&cobra.Group{ID: vacuum, Title: "The vacuum and its dock:"},
		&cobra.Group{ID: account, Title: "Account and devices:"},
	)
	add := func(group string, commands ...*cobra.Command) {
		for _, command := range commands {
			command.GroupID = group
			root.AddCommand(command)
		}
	}
	add(cleaning, c.cleaningCommands()...)
	add(vacuum, c.statusCommand(), c.settingsCommand(), c.setCommand(), c.roomsCommand(), c.mapCommand(), c.floorsCommand(),
		c.consumablesCommand(), c.historyCommand(), c.schedulesCommand(), c.routinesCommand(), c.callCommand())
	add(vacuum, c.dockCommands()...)
	add(account, c.loginCommand(), c.logoutCommand(), c.devicesCommand(), c.discoverCommand())
	return root
}

// withDevice calls f with the selected vacuum.
func (c *cli) withDevice(cmd *cobra.Command, f func(context.Context, *roborocksdk.Device) error) error {
	session, err := app.Load()
	if err != nil {
		return err
	}
	if session.Home == nil {
		if err := session.Refresh(cmd.Context(), c.client); err != nil {
			return err
		}
	}
	info, err := session.Find(c.device)
	if err != nil {
		return err
	}
	var opts []roborocksdk.DeviceOption
	if c.address != "" {
		opts = append(opts, roborocksdk.WithAddress(c.address))
	}
	level := slog.LevelWarn
	if c.verbose {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: level}))
	device, err := session.Open(info, append(opts, roborocksdk.WithLogger(logger))...)
	if err != nil {
		return err
	}
	defer device.Close()
	return f(cmd.Context(), device)
}

// withLocalDevice is like withDevice, for functions that use the LAN.
func (c *cli) withLocalDevice(cmd *cobra.Command, f func(context.Context, *roborocksdk.Device) error) error {
	return c.withDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
		if err := f(ctx, device); err != nil {
			return err
		}
		if session, err := app.Load(); err == nil {
			_ = session.RememberAddress(device) // merely makes the next command faster
		}
		return nil
	})
}

// action returns a command without output other than what was done.
func (c *cli) action(use, short, done string, f func(*roborocksdk.Device, context.Context) error) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				if err := f(device, ctx); err != nil {
					return err
				}
				return c.done(cmd, "%s", done)
			})
		},
	}
}

// done reports that a command succeeded.
func (c *cli) done(cmd *cobra.Command, format string, args ...any) error {
	if c.output == "json" {
		return c.json(cmd, map[string]bool{"ok": true})
	}
	fmt.Fprintf(cmd.OutOrStdout(), format+"\n", args...)
	return nil
}

func (c *cli) json(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// show outputs v as JSON or else as a table.
func (c *cli) show(cmd *cobra.Command, v any, header []string, rows [][]string) error {
	if c.output == "json" {
		return c.json(cmd, v)
	}
	return writeTable(cmd.OutOrStdout(), header, rows)
}

func writeTable(w io.Writer, header []string, rows [][]string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if header != nil {
		fmt.Fprintln(tw, strings.Join(header, "\t"))
	}
	for _, row := range rows {
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	return tw.Flush()
}

// Explain adds what the user can do about an error.
func Explain(err error) string {
	hint := ""
	switch {
	case errors.Is(err, app.ErrNotLoggedIn):
		hint = `run "roborockctl login"`
	case errors.Is(err, roborocksdk.ErrUnauthorized):
		hint = `the login has expired; run "roborockctl login" again`
	case errors.Is(err, roborocksdk.ErrRateLimited):
		hint = "Roborock limits how often this can be done; wait an hour"
	case errors.Is(err, roborocksdk.ErrAccountNotFound):
		hint = "Mi Home accounts don't work; add the vacuum to the Roborock app"
	case errors.Is(err, context.Canceled):
		return "interrupted"
	case errors.Is(err, context.DeadlineExceeded):
		hint = `is the vacuum on and on this network? Check "roborockctl discover", and "roborockctl status" before trying again`
	}
	if hint == "" {
		return err.Error()
	}
	return err.Error() + "\n" + hint
}
