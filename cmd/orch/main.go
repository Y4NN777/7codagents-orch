package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/Y4NN777/7codagents-orch/internal/cli"
)

func main() {
	app := cli.New(os.Stdout, os.Stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	app.Ctx = ctx
	code := app.Run(os.Args[1:])
	stop()
	os.Exit(code)
}
