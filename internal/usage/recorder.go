package usage

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// QueueSize is how many counts wait for the writer before Record drops them.
const QueueSize = 1024

// writeTimeout bounds one write. It is short, but longer than SQLite's
// busy_timeout (5 s), so a busy database delays the counts, not loses them.
const writeTimeout = 10 * time.Second

// drainTimeout bounds how long Close writes what is still queued, so a
// hung database cannot hold up the shutdown. A variable for the tests.
var drainTimeout = 3 * time.Second

// Recorder counts operations without slowing them down: Record queues the
// count and one goroutine writes the queue to the Repository. A nil
// *Recorder counts nothing, so callers that have none can leave it out.
type Recorder struct {
	repo Repository
	now  func() time.Time
	log  *slog.Logger

	// ctx is the writes' context; Close cancels it after drainTimeout.
	ctx    context.Context
	cancel context.CancelFunc

	queue   chan Count
	flushes chan chan struct{}
	stop    chan struct{}
	done    chan struct{}

	mu     sync.Mutex // guards closed and makes a send and Close one step
	closed bool

	// dropped counts what Record dropped for a full queue; the writer logs
	// it, so Record does no I/O.
	dropped atomic.Int64
}

// NewRecorder starts the goroutine that writes the counts; Close stops it.
func NewRecorder(repo Repository, now func() time.Time, log *slog.Logger) *Recorder {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Recorder{
		ctx:     ctx,
		cancel:  cancel,
		repo:    repo,
		now:     now,
		log:     log,
		queue:   make(chan Count, QueueSize),
		flushes: make(chan chan struct{}),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go r.run()
	return r
}

// Record counts one operation of the kind through the entry point in the
// current week. It never blocks: when the queue is full the count is
// dropped and the writer logs how many it lost; after Close it is dropped
// with a warning.
// An unknown kind or entry is dropped too, so nothing but these names
// reaches the database; the value is not logged, as it may be anything.
func (r *Recorder) Record(kind, entry string) {
	if r == nil {
		return
	}
	if !validKind(kind) || !validEntry(entry) {
		r.log.Error("usage: unknown operation dropped", "known_kind", validKind(kind), "known_entry", validEntry(entry))
		return
	}
	c := Count{Week: WeekKey(r.now()), Kind: kind, Entry: entry, N: 1}
	r.mu.Lock()
	queued := false
	if !r.closed {
		select {
		case r.queue <- c:
			queued = true
		default:
		}
	}
	closed := r.closed
	r.mu.Unlock()
	switch {
	case !queued && closed:
		r.log.Warn("usage: operation count dropped after close", "kind", kind, "entry", entry)
	case !queued:
		r.dropped.Add(1)
	}
}

// Flush waits until every count Record queued before it was called has
// been written (or failed and been logged), or until ctx is done. After
// Close it returns nil at once.
func (r *Recorder) Flush(ctx context.Context) error {
	if r == nil {
		return nil
	}
	written := make(chan struct{})
	select {
	case r.flushes <- written:
	case <-r.done:
		return nil // stopped: Close wrote or dropped the rest
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-written:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close writes what is queued, for drainTimeout at most, and stops the
// writer; what it could not write in time is dropped with a warning.
// Record drops the counts after it. Close may be called more than once.
func (r *Recorder) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.stop)
	}
	r.mu.Unlock()
	timer := time.AfterFunc(drainTimeout, r.cancel)
	<-r.done
	timer.Stop()
	r.cancel()
}

func (r *Recorder) run() {
	defer close(r.done)
	for {
		select {
		case c := <-r.queue:
			r.write(c)
		case written := <-r.flushes:
			// The counts queued before Flush are the first len(queue).
			for n := len(r.queue); n > 0; n-- {
				r.write(<-r.queue)
			}
			close(written)
		case <-r.stop:
			r.drain()
			return
		}
	}
}

// drain writes what is queued until Close cancels the writes. Record
// queues nothing once stop is closed.
func (r *Recorder) drain() {
	for {
		select {
		case c := <-r.queue:
			r.write(c)
		default:
			r.logDropped()
			return
		}
	}
}

// write adds the count within writeTimeout, or until Close gives up; after
// that it drops the count.
func (r *Recorder) write(c Count) {
	if r.ctx.Err() != nil {
		r.dropped.Add(1)
		return
	}
	ctx, cancel := context.WithTimeout(r.ctx, writeTimeout)
	defer cancel()
	if err := r.repo.AddOperation(ctx, c.Week, c.Kind, c.Entry, c.N); err != nil {
		r.log.Error("usage: cannot write operation count", "week", c.Week, "kind", c.Kind, "entry", c.Entry, "err", err)
	}
	r.logDropped()
}

func (r *Recorder) logDropped() {
	if n := r.dropped.Swap(0); n > 0 {
		r.log.Warn("usage: operation counts dropped", "count", n)
	}
}
