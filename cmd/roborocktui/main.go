// Command roborocktui is a terminal UI for Roborock vacuums. It is built on
// github.com/karoloslykos/roborocksdk.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/karoloslykos/roborocksdk/cmd/roborocktui/internal/ui"
)

func main() {
	device := flag.String("d", "", "name or ID of the vacuum, if there are several")
	version := flag.Bool("version", false, "print the version")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), `roborocktui is a terminal UI for Roborock vacuums. It asks you to log in the first time.

Usage:
  roborocktui [flags]

Flags:
`)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *version {
		fmt.Println("roborocktui", resolveVersion())
		return
	}
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := ui.Run(*device); err != nil {
		fmt.Fprintln(os.Stderr, "roborocktui:", err)
		os.Exit(1)
	}
}
