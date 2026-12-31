# roborocksdk

**Control Roborock vacuums from Go, over your own network.**

roborocksdk is a Go library without dependencies, plus three tools built on it:

| | What it is | Use it to |
| --- | --- | --- |
| [**roborocksdk**](library/index.md) | Go library | build your own app or automation |
| [**roborockctl**](roborockctl.md) | command-line client | script your vacuum from a shell, with JSON output |
| [**roborocktui**](roborocktui.md) | terminal UI | see and control the vacuum from the keyboard, with the map of your home |
| [**roborockmcp**](roborockmcp.md) | MCP server | let an AI assistant like Claude see and control the vacuum |

## What it covers

- **Cleaning**: the whole floor, rooms, zones or a spot; pause, resume, dock.
- **Modes**: suction, water flow, mop route, and vacuuming, mopping or both.
- **The dock**: emptying the dustbin, washing and drying the mop.
- **Maps**: rooms, walls and positions as data, or as a PNG.
- **Everything else**: settings, wear of parts, history, schedules and routines.

## What goes where

Commands and status go directly to the vacuum. Roborock's cloud is used to log
in, to list your devices, rooms and routines, and to get maps, which vacuums
don't provide over the network.

## Which vacuums

Those with protocol version `1.0`, which `roborockctl devices` shows. That is
most of them, but not the Q7 and Q10 series, washers and wet-dry vacuums. It is
developed with a Qrevo. Which commands and settings work depends on the model.

## Next steps

- [Getting started](getting-started.md): install and log in
- [The library](library/index.md): guides for the Go API

roborocksdk is an independent project. It isn't affiliated with or endorsed by
Roborock.
