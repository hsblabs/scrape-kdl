package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/hsblabs/scrape-kdl/internal/mcpserver"
)

func (cli command) runMCP(ctx context.Context, args []string) int {
	if hasHelpFlag(args) {
		cli.helpMCP(cli.io.stdout)
		return exitSuccess
	}

	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var rootDir string
	maxFileBytes := mcpserver.DefaultMaxFileBytes
	flags.StringVar(&rootDir, "root", "", "confine local file reads and KDL imports to DIR")
	flags.Int64Var(&maxFileBytes, "max-file-bytes", mcpserver.DefaultMaxFileBytes, "maximum local file size in bytes")

	if err := flags.Parse(args); err != nil {
		return cli.usageError("mcp", err.Error())
	}
	if flags.NArg() != 0 {
		return cli.usageError("mcp", "mcp does not accept positional arguments")
	}
	if maxFileBytes <= 0 {
		return cli.usageError("mcp", "--max-file-bytes must be positive")
	}

	server, err := mcpserver.New(mcpserver.Options{
		Version:      version,
		RootDir:      rootDir,
		MaxFileBytes: maxFileBytes,
	})
	if err != nil {
		fmt.Fprintln(cli.io.stderr, err)
		return exitProcessing
	}
	defer server.Close()

	if err := server.Serve(ctx, cli.io.stdin, cli.io.stdout); err != nil {
		if errors.Is(err, context.Canceled) {
			return exitProcessing
		}
		fmt.Fprintln(cli.io.stderr, err)
		return exitProcessing
	}
	return exitSuccess
}

func (cli command) helpMCP(writer io.Writer) {
	fmt.Fprint(writer, `Run the offline Model Context Protocol (MCP) server over stdio.

USAGE
  scrape-kdl mcp [options]

TOOLS
  get_catalog       Export closed-world built-in transforms and language keywords
  inspect_html      Extract a bounded, noise-stripped DOM skeleton from HTML
  probe_selector    Evaluate a portable CSS selector and sample matching elements
  verify_extractor  Run three-stage static, snapshot, and assertion verification

EXAMPLES
  scrape-kdl mcp
  scrape-kdl mcp --root ./workspace

OPTIONS
  --root DIR              Confine all local file reads and KDL imports to DIR
  --max-file-bytes BYTES  Maximum local file size in bytes (default 33554432)
  -h, --help              Show full help

All MCP tools execute offline with zero network, browser, or JavaScript
activity. JSON-RPC 2.0 messages are exchanged over stdin and stdout; diagnostic
errors are written only to stderr.
`)
}
