package outbox

import (
	"context"
	"log"
	"time"

	"github.com/jjmrocha/go-algo/future"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/storage"
)

const retryDelay = time.Second
const stopTimeout = 5 * time.Second

type Worker struct {
	idx     *index.Index
	rootDir string
	wake    chan struct{}
	cancel  context.CancelFunc
	done    *future.Future[struct{}]
}

func Start(idx *index.Index, rootDir string) *Worker {
	ctx, cancel := context.WithCancel(context.Background())

	w := &Worker{
		idx:     idx,
		rootDir: rootDir,
		wake:    make(chan struct{}, 1),
		cancel:  cancel,
	}
	w.done = future.AsyncWithContext(ctx, w.run)

	return w
}

func (w *Worker) Wake() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Worker) Stop() {
	w.cancel()

	if _, err := w.done.AwaitWithTimeout(stopTimeout); err != nil {
		log.Printf("the outbox worker did not stop in time: %v", err)
	}
}

func (w *Worker) run(ctx context.Context) (struct{}, error) {
	for ctx.Err() == nil {
		err := w.idx.FlushOutbox(ctx, func(file index.PendingFile) error {
			return Apply(w.rootDir, file)
		})
		if err != nil {
			log.Printf("failed to write pending files, retrying in %s: %v", retryDelay, err)
		}

		w.waitForWork(ctx, err != nil)
	}

	return struct{}{}, nil
}

func Apply(rootDir string, file index.PendingFile) error {
	if file.Delete {
		return storage.DeleteFile(rootDir, file.URI)
	}

	return storage.SaveFile(rootDir, file.URI, file.Content)
}

func (w *Worker) waitForWork(ctx context.Context, retry bool) {
	var retryTimer <-chan time.Time
	if retry {
		retryTimer = time.After(retryDelay)
	}

	select {
	case <-ctx.Done():
	case <-w.wake:
	case <-retryTimer:
	}
}
