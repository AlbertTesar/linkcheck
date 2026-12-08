package crawler

import (
	"context"
	"sync"
)

type job struct {
	URL   string
	Depth int
}

// live = отложенные + в работе
type queue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	items  []job
	live   int
	closed bool
}

func newQueue() *queue {
	q := &queue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *queue) push(j job) {
	q.mu.Lock()
	q.items = append(q.items, j)
	q.live++
	q.cond.Signal()
	q.mu.Unlock()
}

// ожидание задачи или отмены
func (q *queue) take(ctx context.Context) (job, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	for {
		if ctx.Err() != nil || (q.closed && len(q.items) == 0) {
			return job{}, false
		}
		if len(q.items) > 0 {
			j := q.items[0]
			q.items[0] = job{}
			q.items = q.items[1:]
			return j, true
		}
		q.cond.Wait()
	}
}

func (q *queue) wake() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
}

// пустая очередь, broadcast остальным
func (q *queue) drain() { q.wake() }

// true когда работать некому
func (q *queue) finish() bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.live--
	return len(q.items) == 0 && q.live <= 0
}
