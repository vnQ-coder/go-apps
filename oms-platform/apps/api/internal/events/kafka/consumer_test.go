package kafka

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

// fakeReader emulates a Kafka partition as an in-memory queue. It satisfies
// messageReader, so we exercise the whole consume loop with NO broker. This is
// the interface-seam testing pattern: depend on a small interface, fake it.
type fakeReader struct {
	mu        sync.Mutex
	msgs      []kafka.Message
	committed []kafka.Message
	idx       int
}

func (f *fakeReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	f.mu.Lock()
	if f.idx < len(f.msgs) {
		m := f.msgs[f.idx]
		f.idx++
		f.mu.Unlock()
		return m, nil
	}
	// CRITICAL: release the lock BEFORE blocking. Holding it across <-ctx.Done()
	// would deadlock the test's polling goroutine (which needs the same lock to
	// read committed). Mirrors a real reader waiting for new messages; the test
	// cancels ctx to end the loop.
	f.mu.Unlock()
	<-ctx.Done()
	return kafka.Message{}, ctx.Err()
}

func (f *fakeReader) CommitMessages(_ context.Context, msgs ...kafka.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.committed = append(f.committed, msgs...)
	return nil
}
func (f *fakeReader) Close() error { return nil }

type fakeWriter struct {
	mu      sync.Mutex
	written []kafka.Message
}

func (f *fakeWriter) WriteMessages(_ context.Context, msgs ...kafka.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.written = append(f.written, msgs...)
	return nil
}
func (f *fakeWriter) Close() error { return nil }

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func msg(offset int64, val string) kafka.Message {
	return kafka.Message{Topic: "orders", Partition: 0, Offset: offset, Value: []byte(val)}
}

// runUntilDrained runs the consumer and cancels once all input messages have
// been committed or DLQ'd, so the test is deterministic and fast.
func runUntilDrained(t *testing.T, c *Consumer, r *fakeReader, want int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()

	deadline := time.After(2 * time.Second)
	for {
		r.mu.Lock()
		got := len(r.committed)
		r.mu.Unlock()
		if got >= want {
			cancel()
			break
		}
		select {
		case <-deadline:
			cancel()
			t.Fatalf("timed out: committed %d, want %d", got, want)
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned: %v", err)
	}
}

func TestConsumerCommitsAfterSuccess(t *testing.T) {
	r := &fakeReader{msgs: []kafka.Message{msg(0, "a"), msg(1, "b")}}
	var handled []string
	var mu sync.Mutex
	h := HandlerFunc(func(_ context.Context, m kafka.Message) error {
		mu.Lock()
		handled = append(handled, string(m.Value))
		mu.Unlock()
		return nil
	})
	c := NewConsumer(r, &fakeWriter{}, h, discardLogger(), Config{})

	runUntilDrained(t, c, r, 2)

	if len(r.committed) != 2 {
		t.Errorf("committed %d, want 2 (offsets advance only after success)", len(r.committed))
	}
	if len(handled) != 2 {
		t.Errorf("handled %d, want 2", len(handled))
	}
}

func TestConsumerRetriesThenSucceeds(t *testing.T) {
	r := &fakeReader{msgs: []kafka.Message{msg(0, "flaky")}}
	dlq := &fakeWriter{}
	attempts := 0
	h := HandlerFunc(func(_ context.Context, _ kafka.Message) error {
		attempts++
		if attempts < 3 {
			return errors.New("transient")
		}
		return nil // succeeds on the 3rd attempt
	})
	c := NewConsumer(r, dlq, h, discardLogger(), Config{MaxRetries: 3, BaseDelay: time.Millisecond})

	runUntilDrained(t, c, r, 1)

	if attempts != 3 {
		t.Errorf("attempts = %d, want 3", attempts)
	}
	if len(dlq.written) != 0 {
		t.Errorf("nothing should hit the DLQ on eventual success, got %d", len(dlq.written))
	}
	if len(r.committed) != 1 {
		t.Errorf("committed %d, want 1", len(r.committed))
	}
}

func TestConsumerSendsPoisonToDLQ(t *testing.T) {
	r := &fakeReader{msgs: []kafka.Message{msg(0, "poison")}}
	dlq := &fakeWriter{}
	h := HandlerFunc(func(_ context.Context, _ kafka.Message) error {
		return errors.New("always fails") // never succeeds -> DLQ
	})
	c := NewConsumer(r, dlq, h, discardLogger(), Config{MaxRetries: 2, BaseDelay: time.Millisecond})

	runUntilDrained(t, c, r, 1)

	if len(dlq.written) != 1 {
		t.Fatalf("DLQ writes = %d, want 1", len(dlq.written))
	}
	// The DLQ message carries the failure reason in a header for debugging.
	var hasReason bool
	for _, hdr := range dlq.written[0].Headers {
		if hdr.Key == "x-dlq-reason" {
			hasReason = true
		}
	}
	if !hasReason {
		t.Error("DLQ message missing x-dlq-reason header")
	}
	if len(r.committed) != 1 {
		t.Errorf("committed %d, want 1 (offset advances past a DLQ'd poison msg)", len(r.committed))
	}
}
