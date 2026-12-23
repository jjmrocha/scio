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
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/outbox"
	"github.com/jjmrocha/scio/internal/resources"
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/tools"
)

var version = "dev"

func main() {
	rebuild := flag.Bool("rebuild-db", false, "rebuild the index from the files before serving")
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
	err := run(ctx, root, *rebuild, &mcp.StdioTransport{})
	stop()

	if err != nil {
		log.Fatal(err)
	}
}

func usage() {
	_, _ = fmt.Fprint(flag.CommandLine.Output(),
		"Usage: scio [--rebuild-db] [root]\n",
		"Serves the knowledge store in root (default: the current folder) over MCP stdio.\n",
		"With --rebuild-db, it first rebuilds the index from the files.\n")
}

func run(ctx context.Context, root string, rebuild bool, transport mcp.Transport) error {
	if err := storage.InitRootDirs(root); err != nil {
		return fmt.Errorf("failed to create the root folders: %w", err)
	}

	idx, err := openIndex(ctx, root, rebuild)
	if errors.Is(err, context.Canceled) {
		return nil
	}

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
	tools.Register(server, idx, root, worker.Wake, time.Now)

	if err := server.Run(ctx, transport); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("server stopped: %w", err)
	}

	return nil
}

func openIndex(ctx context.Context, root string, rebuild bool) (*index.Index, error) {
	path := filepath.Join(root, "knowledge.db")

	_, err := os.Stat(path)
	if err == nil {
		if rebuild {
			return rebuildIndex(ctx, root, path)
		}

		return index.Open(path)
	}

	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("failed to check %s: %w", path, err)
	}

	return buildIndex(root, path)
}

func buildIndex(root, path string) (*index.Index, error) {
	entities, err := scanEntities(root)
	if err != nil {
		return nil, err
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

func rebuildIndex(ctx context.Context, root, path string) (*index.Index, error) {
	idx, err := index.Open(path)
	if err != nil {
		return nil, err
	}

	count, err := idx.Rebuild(ctx,
		func(file index.PendingFile) error { return outbox.Apply(root, file) },
		func() ([]storage.EntityFile, error) { return scanEntities(root) },
	)
	if err != nil {
		_ = idx.Close()
		return nil, err
	}

	log.Printf("indexed %d entities from %s", count, root)

	return idx, nil
}

func scanEntities(root string) ([]storage.EntityFile, error) {
	entities, err := storage.ScanEntities(root)
	if err != nil {
		return nil, fmt.Errorf("found bad entity files:\n%w", err)
	}

	return entities, nil
}

func removeIndexFiles(path string) {
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("failed to remove %s: %v", name, err)
		}
	}
}
