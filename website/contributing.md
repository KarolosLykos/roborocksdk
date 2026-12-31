# Contributing

Issues and pull requests are welcome on
[GitHub](https://github.com/karoloslykos/roborocksdk).

## Repository layout

The repository holds four Go modules:

| Path | What it is |
| --- | --- |
| `/` | the library |
| `cmd/roborockctl` | the command-line client |
| `cmd/roborocktui` | the terminal UI |
| `cmd/roborockmcp` | the MCP server |

Each tool is its own module so that its dependencies don't end up with those who
only import the library, which has none. `go.work` ties the modules together, so
the tools always build against the library in your checkout. Their `go.mod` files
pin a published version of it, and don't have to change when the library does. What the tools share
is in `internal/app`.

Every change should pass, in each module:

```sh
go build ./... && go vet ./... && test -z "$(gofmt -l .)" && go test ./... -race && golangci-lint run ./...
```

The tests use a fake vacuum, in `internal/fakevacuum`, so they need neither a
vacuum nor an account.

## Documentation

This site is in `website/`, and is published when a change reaches `main`. To
preview it:

```sh
pip install zensical && zensical serve
```

## Releasing

The library and the tools share one version number and are released together by
the **Release** workflow (Actions → Release → Run workflow), run on `main` with a
version like `v0.2.0`:

1. With **dry run** ticked (the default), it checks that CI passed on `main` and
   the tags are free, then builds every binary as a snapshot. Nothing is
   published.
2. Without it, it tags the library (`v0.2.0`), waits for the Go module proxy to
   pick it up, points each tool's `go.mod` at that version on a release commit,
   tags the tools (`cmd/roborockctl/v0.2.0` and so on), and publishes binaries for
   Linux, macOS and Windows (amd64 and arm64) to GitHub Releases with GoReleaser.
3. It then adds roborockmcp's MCP bundle (`roborockmcp.mcpb`, built by
   `cmd/roborockmcp/mcpb/build.sh`) to the release and lists it in the
   [MCP registry](https://registry.modelcontextprotocol.io) as
   `io.github.KarolosLykos/roborockmcp`. If only this last job fails, re-run the
   failed job; the release itself is already done.

Homebrew casks go to `KarolosLykos/homebrew-tap` when the repository has a
`HOMEBREW_TAP_TOKEN` secret: a fine-grained token with read and write access to
that repository's contents. AUR packages (`roborockctl-bin`, `roborocktui-bin`,
`roborockmcp-bin`) go to the AUR when it has an `AUR_KEY` secret: the private half
of an SSH key, without a passphrase, whose public half is on the maintainer's AUR
account. Without its secret, each is skipped.

The release commit only exists under the tools' tags. `main` doesn't need it, since
development uses `go.work`.

To try the GoReleaser config locally:

```sh
goreleaser release --snapshot --clean   # builds into dist/
```
