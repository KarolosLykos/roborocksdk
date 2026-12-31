# Getting started

## Install

### The library

```sh
go get github.com/karoloslykos/roborocksdk
```

Requires Go 1.26 or later.

### The tools

With Homebrew, on macOS or Linux:

```sh
brew install --cask karoloslykos/tap/roborockctl
brew install --cask karoloslykos/tap/roborocktui
brew install --cask karoloslykos/tap/roborockmcp
```

The binaries aren't signed by Apple, so on macOS the Homebrew install clears
the quarantine flag that would stop them from running.

Or with Go:

```sh
go install github.com/karoloslykos/roborocksdk/cmd/roborockctl@latest
go install github.com/karoloslykos/roborocksdk/cmd/roborocktui@latest
go install github.com/karoloslykos/roborocksdk/cmd/roborockmcp@latest
```

Or download an archive for Linux, macOS or Windows (amd64 or arm64) from the
[GitHub releases](https://github.com/karoloslykos/roborocksdk/releases). AUR
packages are coming.

### From source

```sh
git clone https://github.com/karoloslykos/roborocksdk
cd roborocksdk
go run ./cmd/roborocktui   # the folder, not main.go
```

## Log in

You log in once, with the email address of your Roborock account and the code
Roborock sends to it. The three tools share the login.

=== "roborocktui"

    ```sh
    roborocktui
    ```

    It asks for your email address and the code, then opens the dashboard.

=== "roborockctl"

    ```sh
    roborockctl login
    roborockctl status
    ```

=== "roborockmcp"

    ```sh
    roborockmcp login
    roborockmcp status
    ```

=== "Library"

    See [Logging in](library/index.md#logging-in).

This works with Roborock accounts, not with Mi Home accounts. Your computer has
to be on the same network as the vacuum.

## Where next

- [roborockctl](roborockctl.md) for the commands
- [roborocktui](roborocktui.md) for keys and screens
- [roborockmcp](roborockmcp.md) to connect an AI assistant
- [The library](library/index.md) for the Go API
