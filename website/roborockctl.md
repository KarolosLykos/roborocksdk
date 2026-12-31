# roborockctl

`roborockctl` controls Roborock vacuums from the command line.

```sh
go install github.com/karoloslykos/roborocksdk/cmd/roborockctl@latest   # or: brew install --cask karoloslykos/tap/roborockctl
```

## Logging in

```sh
roborockctl login
```

This asks for your email address and the code Roborock sends to it. It works
with Roborock accounts, not with Mi Home accounts.

The login is stored in `roborock/state.json` in your configuration directory
(`~/.config` on Linux), or in the file named by the environment variable
`ROBOROCK_STATE`. `roborocktui` and `roborockmcp` use it too. The file gives
control over your vacuum, so keep it secret. `roborockctl logout` removes it.

If you add a vacuum or rename rooms, run `roborockctl devices --refresh`.

## Cleaning

| Command | |
| --- | --- |
| `start` | clean the whole floor |
| `clean kitchen "living room"` | clean rooms, by name or ID; `--repeat 2` to clean them twice |
| `clean --zone 25000,24000,27000,26000` | clean a rectangle on the map, in millimetres |
| `spot` | clean around the vacuum |
| `pause`, `resume`, `stop` | |
| `dock` | return to the dock |
| `goto 25500,24000` | drive to a position on the map |

## The vacuum and its dock

| Command | |
| --- | --- |
| `status` | what the vacuum is doing |
| `settings` | show all settings |
| `set fan-speed turbo` | change a setting; `set --help` lists them |
| `locate` | make the vacuum say where it is |
| `empty`, `wash`, `dry` | empty the dustbin, wash or dry the mop; `--stop` to stop |
| `rooms` | list the rooms |
| `map home.png` | save the map as an image |
| `floors`, `floors use 1` | list the saved maps, or switch between them |
| `consumables` | wear of the brushes, filter and so on |
| `consumables reset filter` | after replacing it |
| `history`, `history map <id>` | past cleanings, and the map of one of them |
| `schedules` | list the schedules on the vacuum; also `enable`, `disable` and `delete` |
| `routines`, `routines run "After dinner"` | routines made in the Roborock app |
| `call get_carpet_mode` | send any command of the protocol |

## Options

| Option | |
| --- | --- |
| `-o json` | output JSON |
| `-d <name>` | choose the vacuum, if you have several |
| `--address <ip>` | connect to this address, instead of finding the vacuum |
| `-v` | log connection details |

`roborockctl completion --help` explains how to have your shell complete
commands, rooms and settings.

## Scripting

```sh
# Clean the kitchen if the battery is full
[ "$(roborockctl status -o json | jq .battery)" = 100 ] && roborockctl clean kitchen
```

Commands that can't be undone ask for confirmation, or need `--yes` in scripts.
The exit status is 1 after an error. After a timeout, check `status` before
trying again: the vacuum may have received the command.
