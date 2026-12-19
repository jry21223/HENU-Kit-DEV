package probe

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"henukit.dev/platform-core/internal/store"
)

var ErrPullTimeout = errors.New("no delivery received before timeout; check task status and retry the same consumer")

func subscription(space, subscriber string) (jetstream.StreamConfig, error) {
	if subscriber == "alpha" || subscriber == "beta" {
		return streamConfig(space, eventKind)
	}
	if subscriber != "work" {
		return jetstream.StreamConfig{}, errors.New("unknown probe subscription")
	}
	return streamConfig(space, taskKind)
}

// Pull resumes one durable cursor regardless of the worker process.
func Pull(ctx context.Context, js jetstream.JetStream, space, subscriber string) (jetstream.Msg, error) {
	cfg, err := subscription(space, subscriber)
	if err != nil {
		return nil, err
	}
	consumer, err := js.CreateConsumer(ctx, cfg.Name, jetstream.ConsumerConfig{
		Durable: subscriber, FilterSubject: cfg.Subjects[0], AckPolicy: jetstream.AckExplicitPolicy,
		AckWait: time.Second, MaxDeliver: 5, MaxAckPending: 8, MaxRequestBatch: 1,
	})
	if err != nil {
		return nil, err
	}
	msg, err := consumer.Next(jetstream.FetchMaxWait(3 * time.Second))
	if errors.Is(err, nats.ErrTimeout) {
		return nil, ErrPullTimeout
	}
	return msg, err
}

// Consume checks the delivery against the exact persisted input. No
// consumer ack is attempted if the outcome of the transaction is uncertain.
func Consume(ctx context.Context, db *pgx.Conn, space, subscriber string, msg jetstream.Msg) (string, error) {
	cfg, err := subscription(space, subscriber)
	if err != nil {
		return "", err
	}
	meta, err := msg.Metadata()
	if err != nil {
		return "", err
	}
	if meta.Stream != cfg.Name || meta.Consumer != subscriber || msg.Subject() != cfg.Subjects[0] {
		return "", errors.New("wrong probe route")
	}
	var result string
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := store.New(tx)
		e, err := q.LockProbeInput(ctx, store.LockProbeInputParams{Space: space, MessageID: msg.Headers().Get("Nats-Msg-Id")})
		if err != nil {
			return err
		}
		expected, err := payload(e)
		if err != nil {
			return err
		}
		if space+"."+e.Kind != msg.Subject() || e.SchemaVersion != 1 || e.ProcessingVersion != 1 || !bytes.Equal(expected, msg.Data()) {
			return errors.New("invalid probe input")
		}
		if e.Kind == eventKind {
			result = e.TaskID.String()
			return q.ReceiveProbeEvent(ctx, store.ReceiveProbeEventParams{TaskID: e.TaskID.String(), Subscriber: subscriber})
		}
		if err = q.CompleteProbe(ctx, e.TaskID.String()); err != nil {
			return err
		}
		result, err = q.ProbeReceipt(ctx, e.TaskID.String())
		return err
	})
	if err != nil {
		return "", err
	}
	return result, msg.DoubleAck(ctx)
}
