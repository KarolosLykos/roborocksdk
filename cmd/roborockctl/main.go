// Command roborockctl controls Roborock vacuums from the command line. It is
// built on github.com/karoloslykos/roborocksdk.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/karoloslykos/roborocksdk/cmd/roborockctl/cmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := cmd.New(resolveVersion()).ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", cmd.Explain(err))
		os.Exit(1)
	}
}
