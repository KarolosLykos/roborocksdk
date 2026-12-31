# roborockmcp

An [MCP](https://modelcontextprotocol.io) server for Roborock vacuums, so that
AI assistants can see and control them. Built on
[roborocksdk](https://github.com/karoloslykos/roborocksdk).

## Install

```sh
go install github.com/karoloslykos/roborocksdk/cmd/roborockmcp@latest
```

## Quick start

```sh
roborockmcp login   # not needed if you use roborockctl or roborocktui
claude mcp add roborock --scope user -- roborockmcp
```

Then ask: "vacuum the kitchen twice, quietly".

Full documentation: [website/roborockmcp.md](../../website/roborockmcp.md)
