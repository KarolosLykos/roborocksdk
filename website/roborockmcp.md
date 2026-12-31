# roborockmcp

`roborockmcp` is an [MCP](https://modelcontextprotocol.io) server. It lets AI
assistants such as Claude see and control your vacuum.

```sh
go install github.com/karoloslykos/roborocksdk/cmd/roborockmcp@latest   # or: brew install --cask karoloslykos/tap/roborockmcp
roborockmcp login    # not needed if you use roborockctl or roborocktui
roborockmcp status   # checks that the vacuum can be reached
```

## Adding it to a client

Claude Code:

```sh
claude mcp add roborock --scope user -- roborockmcp
```

Clients with a JSON configuration, such as Claude Desktop:

```json
{
  "mcpServers": {
    "roborock": { "command": "roborockmcp" }
  }
}
```

Or download the bundle for Claude Desktop, `roborockmcp.mcpb`, from the
[releases](https://github.com/karoloslykos/roborocksdk/releases) and open it. It
contains the server, but logging in still takes one of the tools in a terminal.

With the configuration above, use the full path of the program if the client
can't find it. It has to run on the same network as the vacuum.

Then ask for instance:

- "Clean the kitchen and the hall, twice."
- "Is the vacuum done? How much did it clean?"
- "Mop only, with little water, and be quiet after ten."
- "Which parts need replacing?"

## Tools

| Tool | |
| --- | --- |
| `list_vacuums`, `list_rooms` | what there is |
| `get_status` | what the vacuum is doing |
| `get_map` | the map as an image, with the size and position of the rooms |
| `get_settings`, `get_consumables`, `get_history` | |
| `list_plans` | routines and schedules |
| `start_cleaning` | the whole floor, rooms or zones |
| `control_vacuum` | pause, resume, stop, dock, locate, and what the dock can do |
| `change_setting` | suction, water flow, volume and so on |
| `run_routine`, `enable_schedule` | |
| `delete_schedule`, `reset_consumable` | only with `--allow-delete` |

## Limiting what it can do

| Flag | |
| --- | --- |
| `--read-only` | only offer the tools that don't change anything |
| `--allow-delete` | also offer the tools for what can't be undone |

```sh
claude mcp add roborock --scope user -- roborockmcp --read-only
```

The assistant never gets to see your login or the vacuum's key. It does get the
names of your rooms, and the map if it asks for it.
