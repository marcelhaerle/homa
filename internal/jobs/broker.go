package jobs

import (
	"sync"
)

const subscriberBufferSize = 128

// EventType identifies the SSE event kind delivered to connected browsers.
type EventType string

const (
	// EventSnapshot delivers the initial full JobRun state on SSE connect.
	EventSnapshot EventType = "snapshot"
	// EventStatus delivers a JobRun status transition (queued, running, succeeded, failed, interrupted).
	EventStatus EventType = "status"
	// EventProgress delivers updated completed/total progress counters for a run.
	EventProgress EventType = "progress"
	// EventLog delivers a single structured log line emitted during execution.
	EventLog EventType = "log"
)

// StreamEvent represents a live event broadcast to SSE subscribers.
type StreamEvent struct {
	Type  EventType    `json:"type"`
	RunID string       `json:"run_id"`
	Run   *JobRun      `json:"run,omitempty"`
	Log   *JobLogEntry `json:"log,omitempty"`
}

// Broker fans out live job status, progress, and log events to subscribed SSE clients.
type Broker struct {
	mu         sync.RWMutex
	runSubs    map[string]map[chan StreamEvent]struct{}
	globalSubs map[chan StreamEvent]struct{}
	done       chan struct{}
	closeOnce  sync.Once
}

// NewBroker creates an empty SSE pub/sub broker.
func NewBroker() *Broker {
	return &Broker{
		runSubs:    make(map[string]map[chan StreamEvent]struct{}),
		globalSubs: make(map[chan StreamEvent]struct{}),
		done:       make(chan struct{}),
	}
}

// Done returns a channel closed when the broker shuts down so active SSE handlers exit promptly.
func (b *Broker) Done() <-chan struct{} {
	return b.done
}

// Close signals all active SSE streams to close cleanly during server shutdown.
func (b *Broker) Close() {
	b.closeOnce.Do(func() {
		close(b.done)
	})
}

// SubscribeRun subscribes to live events for a specific job run ID.
// Callers must invoke the returned unsubscribe function when disconnecting.
func (b *Broker) SubscribeRun(runID string) (<-chan StreamEvent, func()) {
	ch := make(chan StreamEvent, subscriberBufferSize)
	b.mu.Lock()
	if b.runSubs[runID] == nil {
		b.runSubs[runID] = make(map[chan StreamEvent]struct{})
	}
	b.runSubs[runID][ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			if subs, ok := b.runSubs[runID]; ok {
				delete(subs, ch)
				if len(subs) == 0 {
					delete(b.runSubs, runID)
				}
			}
			b.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// SubscribeAll subscribes to live status and progress events across all job runs.
func (b *Broker) SubscribeAll() (<-chan StreamEvent, func()) {
	ch := make(chan StreamEvent, subscriberBufferSize)
	b.mu.Lock()
	b.globalSubs[ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.globalSubs, ch)
			b.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// Publish broadcasts an event to matching run subscribers (and global subscribers for status/progress).
func (b *Broker) Publish(ev StreamEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if subs, ok := b.runSubs[ev.RunID]; ok {
		for ch := range subs {
			select {
			case ch <- ev:
			default:
				// Drop oldest-overflowing event for slow subscriber rather than blocking workers.
			}
		}
	}

	if ev.Type == EventStatus || ev.Type == EventProgress {
		for ch := range b.globalSubs {
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

// RunSubscriberCount returns the active SSE subscriber count for a specific run ID.
func (b *Broker) RunSubscriberCount(runID string) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.runSubs[runID])
}
