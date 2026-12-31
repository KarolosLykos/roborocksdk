package cmd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

func (c *cli) cleaningCommands() []*cobra.Command {
	type d = roborocksdk.Device
	return []*cobra.Command{
		c.action("start", "Clean the whole floor", "Cleaning", (*d).Start),
		c.cleanCommand(),
		c.action("spot", "Clean the area around the vacuum", "Cleaning", (*d).CleanSpot),
		c.action("pause", "Pause cleaning", "Paused", (*d).Pause),
		c.action("resume", "Continue a paused cleaning", "Resumed", (*d).Resume),
		c.action("stop", "End the cleaning, staying in place", "Stopped", (*d).Stop),
		c.action("dock", "Return to the dock", "Returning to the dock", (*d).Dock),
		c.gotoCommand(),
	}
}

func (c *cli) cleanCommand() *cobra.Command {
	var repeat int
	var zones []string
	cmd := &cobra.Command{
		Use:   "clean <room>...",
		Short: "Clean rooms or zones",
		Long: `Clean rooms, given by name or ID as listed by "roborockctl rooms", or zones.

A zone is a rectangle between two corners, in millimetres on the map.`,
		Example: `  roborockctl clean kitchen "living room"
  roborockctl clean 16 --repeat 2
  roborockctl clean --zone 25000,24000,27000,26000`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if (len(args) > 0) == (len(zones) > 0) {
				return errors.New(`give either rooms or --zone; use "roborockctl start" for the whole floor`)
			}
			areas := make([]roborocksdk.Area, len(zones))
			for i, zone := range zones {
				n, err := parseInts(zone, 4)
				if err != nil {
					return fmt.Errorf("invalid zone %q: %w", zone, err)
				}
				areas[i] = roborocksdk.Area{From: floormap.Point{X: n[0], Y: n[1]}, To: floormap.Point{X: n[2], Y: n[3]}}
			}
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				if len(areas) > 0 {
					if err := device.CleanZones(ctx, areas, repeat); err != nil {
						return err
					}
					return c.done(cmd, "Cleaning zones")
				}
				rooms, err := device.Rooms(ctx)
				if err != nil {
					return err
				}
				ids, err := app.MatchRooms(rooms, args)
				if err != nil {
					return err
				}
				if err := device.CleanRooms(ctx, ids, repeat); err != nil {
					return err
				}
				return c.done(cmd, "Cleaning %s", strings.Join(args, ", "))
			})
		},
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			var names []string
			if s, err := app.Load(); err == nil && s.Home != nil {
				for _, room := range s.Home.Rooms {
					names = append(names, room.Name)
				}
			}
			return names, cobra.ShellCompDirectiveNoFileComp
		},
	}
	cmd.Flags().IntVar(&repeat, "repeat", 1, "how many times to clean, 1 to 3")
	cmd.Flags().StringArrayVar(&zones, "zone", nil, "zone to clean, as x1,y1,x2,y2 (can be repeated)")
	return cmd
}

func (c *cli) gotoCommand() *cobra.Command {
	return &cobra.Command{
		Use: "goto <x,y>", Short: "Send the vacuum to a position on the map", Args: cobra.ExactArgs(1),
		Long: `Send the vacuum to a position on the map in millimetres, without cleaning.
The dock is usually near 25500,25500.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := parseInts(args[0], 2)
			if err != nil {
				return fmt.Errorf("invalid position %q: %w", args[0], err)
			}
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				if err := device.GoTo(ctx, floormap.Point{X: n[0], Y: n[1]}); err != nil {
					return err
				}
				return c.done(cmd, "Going to %s", args[0])
			})
		},
	}
}

// parseInts parses count numbers separated by commas.
func parseInts(s string, count int) ([]int, error) {
	fields := strings.Split(s, ",")
	if len(fields) != count {
		return nil, fmt.Errorf("want %d numbers separated by commas", count)
	}
	numbers := make([]int, count)
	for i, field := range fields {
		n, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil {
			return nil, fmt.Errorf("%q is not a number", field)
		}
		numbers[i] = n
	}
	return numbers, nil
}

func (c *cli) dockCommands() []*cobra.Command {
	type d = roborocksdk.Device
	command := func(use, short, started, stopped string, start, stop func(*d, context.Context) error) *cobra.Command {
		var end bool
		cmd := &cobra.Command{
			Use: use, Short: short, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return c.withLocalDevice(cmd, func(ctx context.Context, device *d) error {
					f, done := start, started
					if end {
						f, done = stop, stopped
					}
					if err := f(device, ctx); err != nil {
						return err
					}
					return c.done(cmd, "%s", done)
				})
			},
		}
		cmd.Flags().BoolVar(&end, "stop", false, "stop doing so")
		return cmd
	}
	return []*cobra.Command{
		command("empty", "Empty the dustbin into the dock", "Emptying the dustbin", "Stopped emptying", (*d).StartEmptying, (*d).StopEmptying),
		command("wash", "Wash the mop in the dock", "Washing the mop", "Stopped washing", (*d).StartWashing, (*d).StopWashing),
		command("dry", "Dry the mop in the dock", "Drying the mop", "Stopped drying", (*d).StartDrying, (*d).StopDrying),
		c.action("locate", "Make the vacuum say where it is", "The vacuum should be talking now", (*d).Locate),
	}
}
