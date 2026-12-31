# roborockctl

Controls Roborock vacuums from the command line. Built on
[roborocksdk](https://github.com/karoloslykos/roborocksdk).

## Install

```sh
go install github.com/karoloslykos/roborocksdk/cmd/roborockctl@latest
```

Or with Homebrew: `brew install --cask karoloslykos/tap/roborockctl`.

## Quick start

```sh
roborockctl login                       # with a code sent by email
roborockctl status
roborockctl clean kitchen "living room" # or start, for the whole floor
roborockctl dock
```

`roborockctl --help` lists all commands. Add `-o json` for output to use in
scripts.

Full documentation: [karoloslykos.github.io/roborocksdk/roborockctl](https://karoloslykos.github.io/roborocksdk/roborockctl/)
