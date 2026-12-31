package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

func (c *cli) loginCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "login [email]",
		Short: "Log in with a code sent by email",
		Long: `Log in to your Roborock account with a code sent by email. This accepts the
current version of Roborock's user agreement, as logging in with their app does.

The login is stored in a file only you can read, and is also used by roborocktui
and roborockmcp. Keep it secret, as it gives control over your devices.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			stdin := bufio.NewScanner(cmd.InOrStdin())
			var email string
			var err error
			if len(args) > 0 {
				email = args[0]
			} else if email, err = prompt(cmd, stdin, "Email: "); err != nil {
				return err
			}
			challenge, err := c.client.RequestCode(cmd.Context(), email)
			if err != nil {
				return err
			}
			code, err := prompt(cmd, stdin, "Code sent to "+email+": ")
			if err != nil {
				return err
			}
			session, err := app.Login(cmd.Context(), c.client, challenge, code)
			if err != nil {
				return err
			}
			return c.showDevices(cmd, session)
		},
	}
}

func prompt(cmd *cobra.Command, stdin *bufio.Scanner, text string) (string, error) {
	fmt.Fprint(cmd.ErrOrStderr(), text)
	if !stdin.Scan() {
		return "", errors.Join(errors.New("no input"), stdin.Err())
	}
	if answer := strings.TrimSpace(stdin.Text()); answer != "" {
		return answer, nil
	}
	return "", errors.New("no input")
}

func (c *cli) logoutCommand() *cobra.Command {
	return &cobra.Command{
		Use: "logout", Short: "Remove the stored login", Args: cobra.NoArgs,
		Long: "Remove the stored login, which roborocktui and roborockmcp use as well.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := app.Clear(); err != nil {
				return err
			}
			return c.done(cmd, "Logged out")
		},
	}
}

func (c *cli) devicesCommand() *cobra.Command {
	var refresh bool
	cmd := &cobra.Command{
		Use: "devices", Short: "List the devices of the account", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			session, err := app.Load()
			if err != nil {
				return err
			}
			if refresh || session.Home == nil {
				if err := session.Refresh(cmd.Context(), c.client); err != nil {
					return err
				}
			}
			return c.showDevices(cmd, session)
		},
	}
	cmd.Flags().BoolVar(&refresh, "refresh", false, "fetch the devices and rooms again (possible a few times per hour)")
	return cmd
}

func (c *cli) showDevices(cmd *cobra.Command, session *app.Session) error {
	views := []app.Vacuum{}
	var rows [][]string
	for _, d := range session.Home.Devices {
		v := app.NewVacuum(d)
		views = append(views, v)
		protocol := v.Protocol
		if !v.Supported {
			protocol += " (unsupported)"
		}
		rows = append(rows, []string{v.Name, v.Product, v.Model, v.Firmware, protocol, v.ID})
	}
	return c.show(cmd, views, []string{"NAME", "PRODUCT", "MODEL", "FIRMWARE", "PROTOCOL", "ID"}, rows)
}

func (c *cli) discoverCommand() *cobra.Command {
	return &cobra.Command{
		Use: "discover", Short: "List the vacuums on this network", Args: cobra.NoArgs,
		Long: "List the vacuums on this network. No login is needed.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Second)
			defer cancel()
			found, err := roborocksdk.Discover(ctx)
			if err != nil {
				return err
			}
			if len(found) == 0 {
				return errors.New("no vacuums found; a firewall may be blocking UDP port 58866")
			}
			type vacuum struct {
				ID      string `json:"id"`
				Address string `json:"address"`
			}
			var views []vacuum
			var rows [][]string
			for _, d := range found {
				views = append(views, vacuum{d.DeviceID, d.Address.String()})
				rows = append(rows, []string{d.Address.String(), d.DeviceID})
			}
			return c.show(cmd, views, []string{"ADDRESS", "ID"}, rows)
		},
	}
}
