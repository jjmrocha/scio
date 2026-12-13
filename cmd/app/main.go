package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/outbox"
	"github.com/jjmrocha/scio/internal/resources"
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

	idx, err := openIndex(root)
	if err != nil {
		return fmt.Errorf("failed to open the index: %w", err)
	}

	defer func() {
		if closeErr := idx.Close(); closeErr != nil {
			log.Printf("failed to close the index: %v", closeErr)
		}
	}()

	worker := outbox.Start(idx, root)
	defer worker.Stop()

	server := mcp.NewServer(&mcp.Implementation{Name: "scio", Version: version}, nil)
	resources.Register(server, idx, root)

	if err := server.Run(ctx, transport); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("server stopped: %w", err)
	}

	return nil
}

func openIndex(root string) (*index.Index, error) {
	path := filepath.Join(root, "knowledge.db")

	_, err := os.Stat(path)
	if err == nil {
		return index.Open(path)
	}

	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("failed to check %s: %w", path, err)
	}

	return buildIndex(root, path)
}

func buildIndex(root, path string) (*index.Index, error) {
	entities, err := storage.ScanEntities(root)
	if err != nil {
		return nil, fmt.Errorf("found bad entity files:\n%w", err)
	}

	idx, err := index.Open(path)
	if err != nil {
		removeIndexFiles(path)
		return nil, err
	}

	if err := idx.AddEntities(entities); err != nil {
		_ = idx.Close()
		removeIndexFiles(path)
		return nil, err
	}

	log.Printf("indexed %d entities from %s", len(entities), root)

	return idx, nil
}

func removeIndexFiles(path string) {
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("failed to remove %s: %v", name, err)
		}
	}
}
