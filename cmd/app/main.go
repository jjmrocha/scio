package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/storage"
)

var version = "dev"

func main() {
	flag.Usage = usage
	flag.Parse()

	if flag.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}

	root := flag.Arg(0)
	if root == "" {
		root = "."
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, root, &mcp.StdioTransport{})
	stop()

	if err != nil {
		log.Fatal(err)
	}
}

func usage() {
	_, _ = fmt.Fprint(flag.CommandLine.Output(),
		"Usage: scio [root]\n",
		"Serves the knowledge store in root (default: the current folder) over MCP stdio.\n")
}

func run(ctx context.Context, root string, transport mcp.Transport) error {
	if err := storage.InitRootDirs(root); err != nil {
		return fmt.Errorf("failed to create the root folders: %w", err)
	}

	idx, err := index.Open(filepath.Join(root, "knowledge.db"))
	if err != nil {
		return fmt.Errorf("failed to open the index: %w", err)
	}

	defer func() {
		if closeErr := idx.Close(); closeErr != nil {
			log.Printf("failed to close the index: %v", closeErr)
		}
	}()

	server := mcp.NewServer(&mcp.Implementation{Name: "scio", Version: version}, nil)

	if err := server.Run(ctx, transport); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("server stopped: %w", err)
	}

	return nil
}
