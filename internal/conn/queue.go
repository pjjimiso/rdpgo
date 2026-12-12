package conn

import "sync"

// queue is an unbounded FIFO: push never blocks, so the Manager
// can't deadlock on a slow reader. Order is kept.
type queue struct {
	out  chan Event
	mu   sync.Mutex
	buf  []Event
	wake chan struct{}
}

func newQueue() *queue {
	q := &queue{out: make(chan Event), wake: make(chan struct{}, 1)}
	go q.pump()
	return q
}

func (q *queue) push(e Event) {
	q.mu.Lock()
	q.buf = append(q.buf, e)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue) pump() {
	for range q.wake {
		for {
			q.mu.Lock()
			if len(q.buf) == 0 {
				q.mu.Unlock()
				break
			}
			e := q.buf[0]
			q.buf = q.buf[1:]
			q.mu.Unlock()
			q.out <- e
		}
	}
}
