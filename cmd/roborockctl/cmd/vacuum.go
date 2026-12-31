package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/app"
)

func (c *cli) statusCommand() *cobra.Command {
	return &cobra.Command{
		Use: "status", Short: "Show what the vacuum is doing", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				status, err := device.Status(ctx)
				if err != nil {
					return err
				}
				s := app.NewStatus(device.Info().Name, status)
				battery := strconv.Itoa(s.Battery) + "%"
				if s.Charging && s.Battery < 100 {
					battery += ", charging"
				}
				rows := [][]string{{"Name", s.Name}, {"State", s.State}, {"Battery", battery}}
				if s.Error != "none" {
					rows = append(rows, []string{"Error", s.Error})
				}
				if s.DockError != "none" {
					rows = append(rows, []string{"Dock", s.DockError})
				}
				if s.Cleaning {
					job := s.Job
					if s.Progress > 0 {
						job += fmt.Sprintf(", %d%% done", s.Progress)
					}
					rows = append(rows, []string{"Cleaning", job})
				}
				label := "Last cleaning"
				if s.Cleaning {
					label = "So far"
				}
				rows = append(rows, []string{label, fmt.Sprintf("%.1f m² in %s", s.CleanArea, app.FormatDuration(status.CleanTime))},
					[]string{"Fan speed", s.FanSpeed})
				if s.WaterFlow != "" {
					rows = append(rows, []string{"Water flow", s.WaterFlow})
				}
				if s.MopRoute != "" {
					rows = append(rows, []string{"Mop route", s.MopRoute})
				}
				if s.DryingMop {
					rows = append(rows, []string{"Mop", "drying"})
				}
				return c.show(cmd, s, nil, rows)
			})
		},
	}
}

func (c *cli) settingsCommand() *cobra.Command {
	return &cobra.Command{
		Use: "settings", Short: "Show the settings", Args: cobra.NoArgs,
		Long: `Show the settings the vacuum has. Change them with "roborockctl set".`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				settings, err := app.ReadSettings(ctx, device)
				if err != nil {
					return err
				}
				var rows [][]string
				for _, s := range settings {
					rows = append(rows, []string{s.Name, s.Value, s.Description})
				}
				return c.show(cmd, settings, []string{"SETTING", "VALUE", "DESCRIPTION"}, rows)
			})
		},
	}
}

func (c *cli) setCommand() *cobra.Command {
	var help strings.Builder
	help.WriteString("Change a setting. Not every vacuum has all of these settings and values:\n\n")
	for _, s := range app.Settings() {
		values := strings.Join(s.Values, ", ")
		if s.Free {
			values = "such as " + values
		}
		fmt.Fprintf(&help, "  %-20s %s\n", s.Name, values)
	}
	return &cobra.Command{
		Use: "set <setting> <value>", Short: "Change a setting", Args: cobra.ExactArgs(2),
		Long: strings.TrimSpace(help.String()),
		Example: `  roborockctl set fan-speed turbo
  roborockctl set clean-type vacuum
  roborockctl set do-not-disturb 22:00-08:00`,
		RunE: func(cmd *cobra.Command, args []string) error {
			setting, err := app.FindSetting(args[0])
			if err != nil {
				return err
			}
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				if err := setting.Set(ctx, device, args[1]); err != nil {
					return err
				}
				value, err := setting.Get(ctx, device)
				if err != nil {
					return err
				}
				return c.show(cmd, map[string]string{setting.Name: value}, nil, [][]string{{setting.Name, value}})
			})
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			var words []string
			switch len(args) {
			case 0:
				for _, s := range app.Settings() {
					words = append(words, s.Name)
				}
			case 1:
				if s, err := app.FindSetting(args[0]); err == nil {
					words = s.Values
				}
			}
			return words, cobra.ShellCompDirectiveNoFileComp
		},
	}
}

func (c *cli) roomsCommand() *cobra.Command {
	return &cobra.Command{
		Use: "rooms", Short: "List the rooms", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				rooms, err := device.Rooms(ctx)
				if err != nil {
					return err
				}
				var rows [][]string
				for _, r := range rooms {
					rows = append(rows, []string{strconv.Itoa(r.ID), r.Name})
				}
				return c.show(cmd, app.NewRooms(rooms), []string{"ID", "NAME"}, rows)
			})
		},
	}
}

func (c *cli) mapCommand() *cobra.Command {
	var scale int
	cmd := &cobra.Command{
		Use: "map [file]", Short: "Save the map as a PNG image", Args: cobra.MaximumNArgs(1),
		Long: `Save the map as a PNG image, to map.png by default, and list its rooms. The map
comes from Roborock's cloud, as vacuums don't provide it over the network.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.withDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				m, err := device.Map(ctx)
				if err != nil {
					return err
				}
				return c.saveMap(cmd, m, append(args, "map.png")[0], scale)
			})
		},
	}
	cmd.Flags().IntVar(&scale, "scale", 4, "pixels per 5 cm of floor, up to 16")
	return cmd
}

func (c *cli) saveMap(cmd *cobra.Command, m *floormap.Map, path string, scale int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = m.EncodePNG(f, &floormap.ImageOptions{Scale: scale})
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	rooms := app.NewMapRooms(m)
	if c.output == "json" {
		return c.json(cmd, map[string]any{"file": path, "rooms": rooms})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Saved %s\n", path)
	var rows [][]string
	for _, r := range rooms {
		rows = append(rows, []string{strconv.Itoa(r.ID), r.Name, fmt.Sprintf("%.1f m²", r.Area), fmt.Sprintf("%d,%d", r.Center.X, r.Center.Y)})
	}
	return writeTable(cmd.OutOrStdout(), []string{"ID", "NAME", "AREA", "CENTER"}, rows)
}

func (c *cli) floorsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "floors", Short: "List the saved maps, or switch between them", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				maps, err := device.SavedMaps(ctx)
				if err != nil {
					return err
				}
				status, err := device.Status(ctx)
				if err != nil {
					return err
				}
				floors := app.NewFloors(maps, status.MapID)
				var rows [][]string
				for _, f := range floors {
					rows = append(rows, []string{strconv.Itoa(f.ID), f.Name, formatTime(f.Saved), yesNo(f.InUse)})
				}
				return c.show(cmd, floors, []string{"ID", "NAME", "SAVED", "IN USE"}, rows)
			})
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use: "use <id>", Short: "Switch to another saved map", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid ID %q", args[0])
			}
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				if err := device.UseMap(ctx, id); err != nil {
					return err
				}
				return c.done(cmd, "Switched to map %d", id)
			})
		},
	})
	return cmd
}

func (c *cli) consumablesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "consumables", Short: "Show the wear of parts", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				parts, err := device.Consumables(ctx)
				if err != nil {
					return err
				}
				views := app.NewConsumables(parts)
				var rows [][]string
				for _, p := range views {
					rows = append(rows, []string{p.Part, fmt.Sprintf("%d%%", p.Remaining), p.Used, p.Life})
				}
				return c.show(cmd, views, []string{"PART", "LEFT", "USED", "LIFE"}, rows)
			})
		},
	}
	var yes bool
	reset := &cobra.Command{
		Use: "reset <part>", Short: "Tell the vacuum that a part was cleaned or replaced",
		Example: "  roborockctl consumables reset main-brush",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			part, err := roborocksdk.ParsePart(strings.Join(args, " "))
			if err != nil {
				return err
			}
			if err := confirm(cmd, yes, fmt.Sprintf("Reset the counter of the %s? This can't be undone.", part)); err != nil {
				return err
			}
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				if err := device.ResetConsumable(ctx, part); err != nil {
					return err
				}
				return c.done(cmd, "Reset the counter of the %s", part)
			})
		},
	}
	reset.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask for confirmation")
	cmd.AddCommand(reset)
	return cmd
}

// isInteractive reports whether there is someone to answer questions. It is a
// variable for the tests.
var isInteractive = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// confirm returns an error unless the user agrees.
func confirm(cmd *cobra.Command, yes bool, question string) error {
	if yes {
		return nil
	}
	if !isInteractive() {
		return errors.New("not doing this without confirmation; pass --yes")
	}
	fmt.Fprint(cmd.ErrOrStderr(), question+" [y/N] ")
	answer, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if answer = strings.ToLower(strings.TrimSpace(answer)); answer != "y" && answer != "yes" {
		return errors.New("cancelled")
	}
	return nil
}

func (c *cli) historyCommand() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use: "history", Short: "Show past cleanings", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				history, err := device.History(ctx)
				if err != nil {
					return err
				}
				recent := []app.Cleaning{}
				var rows [][]string
				for _, id := range history.Records[:min(max(limit, 0), len(history.Records))] {
					record, err := device.CleanRecord(ctx, id)
					if err != nil {
						return err
					}
					r := app.NewCleaning(record)
					recent = append(recent, r)
					result := "completed"
					if r.Error != "none" {
						result = r.Error
					} else if !r.Completed {
						result = "interrupted"
					}
					rows = append(rows, []string{
						strconv.FormatInt(r.ID, 10), formatTime(r.Begin), app.FormatDuration(record.Duration),
						fmt.Sprintf("%.1f m²", r.Area), r.Job, result,
					})
				}
				h := app.NewHistory(history, recent)
				if c.output == "text" {
					fmt.Fprintf(cmd.OutOrStdout(), "%d cleanings, %.1f hours, %.1f m²\n", h.Cleanings, h.Hours, h.Area)
				}
				return c.show(cmd, h, []string{"ID", "BEGIN", "DURATION", "AREA", "CLEANED", "RESULT"}, rows)
			})
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "n", 10, "how many cleanings to list")

	var scale int
	recordMap := &cobra.Command{
		Use: "map <id> [file]", Short: "Save the map of a past cleaning as a PNG image", Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil {
				return fmt.Errorf("invalid ID %q", args[0])
			}
			return c.withDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				m, err := device.CleanRecordMap(ctx, id)
				if err != nil {
					return err
				}
				return c.saveMap(cmd, m, append(args[1:], args[0]+".png")[0], scale)
			})
		},
	}
	recordMap.Flags().IntVar(&scale, "scale", 4, "pixels per 5 cm of floor, up to 16")
	cmd.AddCommand(recordMap)
	return cmd
}

func (c *cli) schedulesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "schedules", Short: "List the schedules stored on the vacuum", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				schedules, err := device.Schedules(ctx)
				if err != nil {
					return err
				}
				var rows [][]string
				for _, s := range schedules {
					rows = append(rows, []string{s.ID, app.OnOff(s.Enabled), s.Cron})
				}
				return c.show(cmd, app.NewSchedules(schedules), []string{"ID", "ENABLED", "MIN HOUR DAY MONTH WEEKDAY"}, rows)
			})
		},
	}
	enable := func(use, short, done string, on bool) *cobra.Command {
		return &cobra.Command{
			Use: use, Short: short, Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
					if err := device.EnableSchedule(ctx, args[0], on); err != nil {
						return err
					}
					return c.done(cmd, "%s", done)
				})
			},
		}
	}
	var yes bool
	remove := &cobra.Command{
		Use: "delete <id>", Short: "Delete a schedule", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := confirm(cmd, yes, "Delete schedule "+args[0]+"?"); err != nil {
				return err
			}
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				if err := device.DeleteSchedule(ctx, args[0]); err != nil {
					return err
				}
				return c.done(cmd, "Deleted")
			})
		},
	}
	remove.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask for confirmation")
	cmd.AddCommand(enable("enable <id>", "Turn a schedule on", "Enabled", true),
		enable("disable <id>", "Turn a schedule off", "Disabled", false), remove)
	return cmd
}

func (c *cli) routinesCommand() *cobra.Command {
	load := func(ctx context.Context) (*app.Session, []roborocksdk.Routine, error) {
		session, err := app.Load()
		if err != nil {
			return nil, nil, err
		}
		info, err := session.Find(c.device)
		if err != nil {
			return nil, nil, err
		}
		routines, err := c.client.Routines(ctx, session.Account, info.ID)
		return session, routines, err
	}
	cmd := &cobra.Command{
		Use: "routines", Short: "List the routines made in the Roborock app", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, routines, err := load(cmd.Context())
			if err != nil {
				return err
			}
			var rows [][]string
			for _, r := range routines {
				rows = append(rows, []string{strconv.FormatInt(r.ID, 10), r.Name})
			}
			return c.show(cmd, routines, []string{"ID", "NAME"}, rows)
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use: "run <name or id>", Short: "Start a routine", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			session, routines, err := load(cmd.Context())
			if err != nil {
				return err
			}
			routine, err := app.FindRoutine(routines, args[0])
			if err != nil {
				return err
			}
			if err := c.client.RunRoutine(cmd.Context(), session.Account, routine.ID); err != nil {
				return err
			}
			return c.done(cmd, "Started %s", routine.Name)
		},
	})
	return cmd
}

func (c *cli) callCommand() *cobra.Command {
	return &cobra.Command{
		Use: "call <method> [json]", Short: "Send any command and show the answer", Args: cobra.RangeArgs(1, 2),
		Long: `Send any command of the vacuum's protocol, with optional parameters as JSON, and
show the answer. Nothing is checked, so know what you are doing.`,
		Example: `  roborockctl call get_carpet_mode
  roborockctl call set_custom_mode '[102]'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			var params any
			if len(args) > 1 {
				if !json.Valid([]byte(args[1])) {
					return fmt.Errorf("parameters are not valid JSON: %s", args[1])
				}
				params = json.RawMessage(args[1])
			}
			return c.withLocalDevice(cmd, func(ctx context.Context, device *roborocksdk.Device) error {
				result, err := device.Call(ctx, args[0], params)
				if err != nil {
					return err
				}
				return c.json(cmd, result)
			})
		},
	}
}

func formatTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
