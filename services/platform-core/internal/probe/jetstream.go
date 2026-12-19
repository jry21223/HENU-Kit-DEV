package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"henukit.dev/platform-core/internal/store"
)

const taskKind = "probe.task"
const eventKind = "probe.completed"

func Connect(port string) (jetstream.JetStream, error) {
	addr, err := localAddress(port)
	if err != nil {
		return nil, err
	}
	nc, err := nats.Connect("nats://"+addr, nats.NoReconnect(), nats.Timeout(2*time.Second))
	if err != nil {
		return nil, fmt.Errorf("%w: connection failed", ErrMessageBusUnavailable)
	}
	js, err := jetstream.New(nc)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, err = js.AccountInfo(ctx)
		cancel()
	}
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("%w: JetStream capability unavailable", ErrMessageBusUnavailable)
	}
	return js, nil
}

func ValidNamespace(space string) bool {
	id, err := uuid.Parse(space)
	return err == nil && id.String() == space && id != uuid.Nil
}

func streamConfig(space, kind string) (jetstream.StreamConfig, error) {
	if !ValidNamespace(space) {
		return jetstream.StreamConfig{}, errors.New("invalid probe namespace")
	}
	cfg := jetstream.StreamConfig{
		Name: "PROBE_" + space + "_TASKS", Subjects: []string{space + "." + kind},
		Storage: jetstream.FileStorage, Retention: jetstream.WorkQueuePolicy, Discard: jetstream.DiscardNew,
		MaxMsgs: 1024, MaxBytes: 2 << 20, MaxMsgSize: 2048, MaxAge: 24 * time.Hour, Duplicates: 2 * time.Second,
	}
	if kind == eventKind {
		cfg.Name = "PROBE_" + space + "_EVENTS"
		cfg.Retention = jetstream.LimitsPolicy
	}
	return cfg, nil
}

// The wire allowlist deliberately excludes the namespace and all free-form data.
type envelope struct {
	MessageID         string    `json:"message_id"`
	TaskID            string    `json:"task_id"`
	Type              string    `json:"type"`
	ObjectRef         int32     `json:"object_ref"`
	InputVersion      int32     `json:"input_version"`
	ProcessingVersion int32     `json:"processing_version"`
	SchemaVersion     int32     `json:"schema_version"`
	CorrelationID     string    `json:"correlation_id"`
	CreatedAt         time.Time `json:"created_at"`
	RouteGeneration   int32     `json:"route_generation"`
}

func payload(e store.ProbeEnvelope) ([]byte, error) {
	return json.Marshal(envelope{MessageID: e.MessageID.String(), TaskID: e.TaskID.String(), Type: e.Kind,
		ObjectRef: e.ObjectRef, InputVersion: e.InputVersion, ProcessingVersion: e.ProcessingVersion,
		SchemaVersion: e.SchemaVersion, CorrelationID: e.TaskID.String(), CreatedAt: e.CreatedAt.Time.UTC(), RouteGeneration: e.RouteGeneration})
}

// Publish locks only one pending row for a bounded round trip. A lost PubAck
// or failed database commit leaves its original message ID available for retry.
func Publish(ctx context.Context, db *pgx.Conn, js jetstream.JetStream, space string) (int64, error) {
	return publish(ctx, db, js, space, taskKind)
}

// PublishEvent is independent so a full retained stream cannot block tasks.
func PublishEvent(ctx context.Context, db *pgx.Conn, js jetstream.JetStream, space string) (int64, error) {
	return publish(ctx, db, js, space, eventKind)
}

func publish(ctx context.Context, db *pgx.Conn, js jetstream.JetStream, space, kind string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var sequence int64
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := store.New(tx)
		e, err := q.LockProbeDelivery(ctx, store.LockProbeDeliveryParams{Space: space, Kind: kind})
		if err != nil {
			return err
		}
		cfg, err := streamConfig(space, e.Kind)
		if err != nil {
			return err
		}
		if _, err = js.CreateOrUpdateStream(ctx, cfg); err != nil {
			return errors.Join(ErrMessageBusUnavailable, err)
		}
		body, err := payload(e)
		if err != nil {
			return err
		}
		ack, err := js.Publish(ctx, cfg.Subjects[0], body, jetstream.WithMsgID(e.MessageID.String()), jetstream.WithExpectStream(cfg.Name))
		if err != nil {
			return errors.Join(ErrMessageBusUnavailable, err)
		}
		if ack.Stream != cfg.Name || ack.Sequence == 0 {
			return errors.New("invalid probe publication acknowledgement")
		}
		sequence = int64(ack.Sequence)
		return q.MarkProbeSent(ctx, store.MarkProbeSentParams{Sequence: sequence, MessageID: e.MessageID.String()})
	})
	if err != nil {
		return 0, err
	}
	return sequence, nil
}
