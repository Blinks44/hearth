package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/egoist/mygo"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Blinks44/hearth/internal/mcpserver"
)

// serveMCP is selected before font registration or window initialization.
// Stdout belongs exclusively to JSON-RPC; diagnostics go to stderr.
// It never touches OS keychains or opens database connections directly; all
// live capabilities go through the running Hearth desktop's 127.0.0.1 bridge.
func serveMCP(args []string, stderr io.Writer) int {
	if len(args) != 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: hearth mcp")
		return 2
	}
	source, err := mcpserver.DefaultReader(mygo.App.Name())
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "Hearth could not locate its local data directories.")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	version := mygo.App.Version()
	if version == "" {
		version = "dev"
	}
	srv := mcpserver.NewWithOptions(source, version, mcpserver.Options{
		SettingsDir: source.SettingsDir,
		Bridge:      mcpserver.LoopbackBridge{SettingsDir: source.SettingsDir},
	})
	if err = srv.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		_, _ = fmt.Fprintln(stderr, "Hearth MCP session ended with an error.")
		return 1
	}
	return 0
}
