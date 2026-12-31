# roborocktui

`roborocktui` shows and controls a vacuum in the terminal.

```sh
go install github.com/karoloslykos/roborocksdk/cmd/roborocktui@latest   # or: brew install --cask karoloslykos/tap/roborocktui
roborocktui
```

The first time, it asks for your email address and the code Roborock sends to
it. The login is shared with [roborockctl](roborockctl.md). If you have several
vacuums it asks which one to show, or use `roborocktui -d <name>`.

The terminal has to be at least 80 columns by 24 rows, and should support
colors for the map.

## Sections

| Section | |
| --- | --- |
| Overview | what the vacuum is doing, updated every 3 seconds |
| Rooms | select rooms and clean them |
| Map | the floor plan with its rooms, the vacuum and the dock |
| Settings | suction, water flow, volume, do-not-disturb hours and so on |
| Dock | empty the dustbin, wash or dry the mop |
| Maintenance | wear of the brushes and filter, and resetting their counters |
| History | the last 15 cleanings |
| Routines | start the routines made in the Roborock app |
| Schedules | turn the schedules stored on the vacuum on or off, or delete them |

Except for the overview, sections are loaded once. Press `r` to update them.

## Keys

| Key | |
| --- | --- |
| `↑` `↓` | move |
| `enter`, `tab` | go into a section; do what is selected |
| `esc` | go back |
| `space`, `x` | in Rooms: select a room, change how many times to clean |
| `S` | start cleaning the whole floor |
| `P` | pause or resume |
| `X` | stop |
| `D` | return to the dock |
| `L` | make the vacuum say where it is |
| `r` | refresh |
| `q` | quit |

The keys that make the vacuum move are capitals, so that they aren't pressed by
accident. What can't be undone is asked first.
