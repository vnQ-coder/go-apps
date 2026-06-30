// Package kafka provides a resilient Kafka consumer for event-driven workflows
// (e.g. reacting to order/payment events emitted by other services once the
// monolith is split). It teaches the core consumer concerns: consumer groups,
// at-least-once delivery via manual offset commits, bounded retries with
// backoff, and a dead-letter queue (DLQ) for poison messages.
//
// TEACHING NOTE: this package is built and UNIT-TESTED against interface seams
// (messageReader / messageWriter) using a fake, so the logic is verified
// WITHOUT a live broker. Running it for real needs a Kafka broker (see
// docs/infrastructure.md). The real *kafka.Reader and *kafka.Writer from
// segmentio/kafka-go satisfy these interfaces directly.
package kafka

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/segmentio/kafka-go"
)

// Handler processes a single message. Returning nil means "done, commit the
// offset". Returning an error triggers retry, then DLQ. Handlers MUST be
// idempotent: at-least-once delivery means the same message can arrive twice
// (e.g. if the process dies after handling but before committing the offset).
type Handler interface {
	Handle(ctx context.Context, msg kafka.Message) error
}

// HandlerFunc adapts a plain function to the Handler interface (the standard Go
// adapter idiom, like http.HandlerFunc).
type HandlerFunc func(ctx context.Context, msg kafka.Message) error

func (f HandlerFunc) Handle(ctx context.Context, msg kafka.Message) error { return f(ctx, msg) }

// messageReader is the slice of *kafka.Reader we depend on. Declaring it lets
// tests inject a fake reader. FetchMessage (not ReadMessage) is used so WE
// control when the offset is committed — that's what makes delivery
// at-least-once instead of at-most-once.
type messageReader interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
	Close() error
}

// messageWriter is the slice of *kafka.Writer used to publish to the DLQ.
type messageWriter interface {
	WriteMessages(ctx context.Context, msgs ...kafka.Message) error
	Close() error
}

// Config tunes retry/backoff behavior.
type Config struct {
	MaxRetries int           // attempts per message before sending to DLQ
	BaseDelay  time.Duration // first backoff; doubles each retry
}

// Consumer ties a reader, a handler, and a DLQ writer together.
type Consumer struct {
	reader  messageReader
	dlq     messageWriter
	handler Handler
	logger  *slog.Logger
	cfg     Config
}

func NewConsumer(reader messageReader, dlq messageWriter, handler Handler, logger *slog.Logger, cfg Config) *Consumer {
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = 3
	}
	if cfg.BaseDelay <= 0 {
		cfg.BaseDelay = 100 * time.Millisecond
	}
	return &Consumer{reader: reader, dlq: dlq, handler: handler, logger: logger, cfg: cfg}
}

// Run is the consume loop. It blocks until ctx is cancelled (graceful shutdown)
// or the reader returns a fatal error. The flow per message:
//
//  1. FetchMessage (does NOT advance the committed offset).
//  2. Handle with bounded retries + exponential backoff.
//  3. On success OR after DLQ-ing a poison message, CommitMessages to advance
//     the offset — only now is the message considered "done".
//
// Committing AFTER processing is the at-least-once guarantee: a crash before
// commit means redelivery, never silent loss.
func (c *Consumer) Run(ctx context.Context) error {
	for {
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			// Context cancellation is the normal shutdown path, not a failure.
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				c.logger.Info("kafka consumer stopping", "reason", err)
				return nil
			}
			return err // genuine reader error (broker down, etc.)
		}

		if procErr := c.process(ctx, msg); procErr != nil {
			// Couldn't process even after retries+DLQ (e.g. DLQ write failed).
			// Do NOT commit — let the message be redelivered. Return so a
			// supervisor can restart us; losing the message is worse.
			c.logger.Error("unrecoverable processing failure; not committing",
				"topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "err", procErr)
			return procErr
		}

		if err := c.reader.CommitMessages(ctx, msg); err != nil {
			return err
		}
	}
}

// process runs the handler with retries; if all attempts fail, the message is
// sent to the DLQ so the pipeline isn't blocked by one poison message.
func (c *Consumer) process(ctx context.Context, msg kafka.Message) error {
	delay := c.cfg.BaseDelay
	var lastErr error

	for attempt := 1; attempt <= c.cfg.MaxRetries; attempt++ {
		lastErr = c.handler.Handle(ctx, msg)
		if lastErr == nil {
			return nil // success; caller will commit
		}
		c.logger.Warn("handler failed, will retry",
			"attempt", attempt, "max", c.cfg.MaxRetries, "offset", msg.Offset, "err", lastErr)

		if attempt < c.cfg.MaxRetries {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
				delay *= 2 // exponential backoff
			}
		}
	}

	// Exhausted retries: route to the dead-letter queue and treat as handled.
	c.logger.Error("message exhausted retries, sending to DLQ", "offset", msg.Offset, "err", lastErr)
	return c.toDLQ(ctx, msg, lastErr)
}

func (c *Consumer) toDLQ(ctx context.Context, msg kafka.Message, cause error) error {
	if c.dlq == nil {
		// No DLQ configured: drop with a loud log rather than block forever.
		c.logger.Error("no DLQ configured; dropping poison message", "offset", msg.Offset, "err", cause)
		return nil
	}
	dead := kafka.Message{
		Key:   msg.Key,
		Value: msg.Value,
		Headers: append(msg.Headers,
			kafka.Header{Key: "x-dlq-reason", Value: []byte(cause.Error())},
			kafka.Header{Key: "x-dlq-origin-topic", Value: []byte(msg.Topic)},
		),
	}
	return c.dlq.WriteMessages(ctx, dead)
}

// Close releases the reader and DLQ writer.
func (c *Consumer) Close() error {
	var errs []error
	if c.reader != nil {
		errs = append(errs, c.reader.Close())
	}
	if c.dlq != nil {
		errs = append(errs, c.dlq.Close())
	}
	return errors.Join(errs...)
}
