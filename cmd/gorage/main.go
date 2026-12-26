// Command gorage runs the garage-sale marketplace server.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/maniack/gorage/internal/command"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		// After the first signal, restore default handling so a second one
		// kills the process even if graceful shutdown hangs.
		<-ctx.Done()
		stop()
	}()
	err := command.Run(ctx, version, os.Args, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		os.Exit(1)
	}
}
