package probe_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"henukit.dev/platform-core/internal/probe"
)

// Start a real broker. Reusing dir simulates restart, never a shared server.
func startBroker(t *testing.T, dir string) (string, func()) {
	t.Helper()
	cmd := exec.Command("nats-server", "-js", "-a", "127.0.0.1", "-p", "-1", "-sd", dir, "--ports_file_dir", dir)
	check(t, cmd.Start())
	stop := func() {
		if cmd.ProcessState == nil {
			check(t, cmd.Process.Signal(os.Interrupt))
			check(t, cmd.Wait())
		}
	}
	t.Cleanup(stop)
	ports := filepath.Join(dir, fmt.Sprintf("nats-server_%d.ports", cmd.Process.Pid))
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var info struct{ Nats []string }
		data, err := os.ReadFile(ports)
		if err == nil && json.Unmarshal(data, &info) == nil && len(info.Nats) > 0 {
			u, err := url.Parse(info.Nats[0])
			check(t, err)
			return u.Port(), stop
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no JetStream port")
	return "", nil
}

func connect(t *testing.T, port string) jetstream.JetStream {
	t.Helper()
	js, err := probe.Connect(port)
	check(t, err)
	t.Cleanup(js.Conn().Close)
	return js
}

type loseAck struct {
	jetstream.JetStream
	ack *jetstream.PubAck
}

func (l *loseAck) Publish(ctx context.Context, subj string, payload []byte, opts ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	ack, err := l.JetStream.Publish(ctx, subj, payload, opts...)
	if err != nil {
		return nil, err
	}
	l.ack = ack
	return nil, context.DeadlineExceeded
}

func TestOutboxWaitsForPubAckAcrossOutageAndRestart(t *testing.T) {
	ctx := t.Context()
	db := openDB(t)
	dir := t.TempDir()
	port, stop := startBroker(t, dir)
	js := connect(t, port)
	key := probe.Key{Namespace: uuid.NewString(), Object: 7, Input: 2}
	tx, err := db.Begin(ctx)
	check(t, err)
	_, err = probe.Register(ctx, tx, key)
	check(t, err)
	check(t, tx.Rollback(ctx))
	if _, err := probe.Publish(ctx, db, js, key.Namespace); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("rolled back delivery: %v", err)
	}
	stop()
	initial, err := probe.Register(ctx, db, key)
	check(t, err)
	if _, err = probe.Publish(ctx, db, js, key.Namespace); err == nil {
		t.Fatal("published while offline")
	}
	port, stop = startBroker(t, dir)
	lost := &loseAck{JetStream: connect(t, port)}
	if _, err = probe.Publish(ctx, db, lost, key.Namespace); !errors.Is(err, context.DeadlineExceeded) || lost.ack == nil {
		t.Fatalf("no real ack lost: %v", err)
	}
	pending, err := probe.Status(ctx, db, key)
	check(t, err)
	if pending.TaskSequence != 0 || pending.MessageID != initial.MessageID {
		t.Fatal("lost ack marked sent")
	}
	if _, err := lost.JetStream.Stream(ctx, lost.ack.Stream); err != nil {
		t.Fatalf("initial stream was not retained for retry: %v", err)
	}
	seq, err := probe.Publish(ctx, db, lost.JetStream, key.Namespace)
	check(t, err)
	if seq != 1 || uint64(seq) != lost.ack.Sequence {
		t.Fatalf("retry sequence %d, first %d", seq, lost.ack.Sequence)
	}
	stop()
	port, _ = startBroker(t, dir)
	stream, err := connect(t, port).Stream(ctx, lost.ack.Stream)
	check(t, err)
	msg, err := stream.GetMsg(ctx, uint64(seq))
	check(t, err)
	sent, err := probe.Status(ctx, openDB(t), key)
	check(t, err)
	if sent.TaskSequence != seq || msg.Header.Get("Nats-Msg-Id") != sent.MessageID {
		t.Fatal("restarted stream and database do not agree")
	}
	t.Logf("restart: task=%s message=%s stream=%s sequence=%d", sent.TaskID, sent.MessageID, lost.ack.Stream, seq)
}

// Drop only the broker confirmation. A different database connection must
// already see the result when the consumer first tries to acknowledge it.
type droppedConfirmation struct {
	jetstream.Msg
	seen   bool
	verify func()
}

func (m *droppedConfirmation) DoubleAck(context.Context) error {
	m.seen = true
	m.verify()
	return context.DeadlineExceeded
}

func TestSharedWorkerCommitsBeforeAckAndDeduplicatesOutsideWindow(t *testing.T) {
	ctx := t.Context()
	db, observer := openDB(t), openDB(t)
	dir := t.TempDir()
	port, stop := startBroker(t, dir)
	first, second := connect(t, port), connect(t, port)
	key := probe.Key{Namespace: uuid.NewString(), Object: 3, Input: 8}
	job, err := probe.Register(ctx, db, key)
	check(t, err)
	lost := &loseAck{JetStream: first}
	if _, err = probe.Publish(ctx, db, lost, key.Namespace); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	msg, err := probe.Pull(ctx, first, key.Namespace, "work")
	check(t, err)
	var id string
	drop := &droppedConfirmation{Msg: msg, verify: func() {
		status, err := probe.Status(ctx, observer, key)
		check(t, err)
		id = status.ReceiptID
		if id == "" || status.TaskSequence != 0 {
			t.Fatalf("invalid state at ack: %+v", status)
		}
	}}
	_, err = db.Exec(ctx, "SET default_transaction_read_only = on")
	check(t, err)
	if _, err = probe.Consume(ctx, db, key.Namespace, "work", drop); err == nil || drop.seen {
		t.Fatal("acknowledged failed write")
	}
	_, err = db.Exec(ctx, "RESET default_transaction_read_only")
	check(t, err)
	if _, err = probe.Consume(ctx, db, key.Namespace, "work", drop); !errors.Is(err, context.DeadlineExceeded) || !drop.seen {
		t.Fatalf("missing dropped ack: %v", err)
	}
	first.Conn().Close()
	redelivery, err := probe.Pull(ctx, second, key.Namespace, "work")
	check(t, err)
	meta, err := redelivery.Metadata()
	check(t, err)
	if meta.NumDelivered != 2 || meta.Sequence.Stream != lost.ack.Sequence {
		t.Fatal("worker did not resume shared progress")
	}
	replay, err := probe.Consume(ctx, db, key.Namespace, "work", redelivery)
	check(t, err)
	if replay != id {
		t.Fatal("redelivery changed receipt")
	}
	stream, err := second.Stream(ctx, meta.Stream)
	check(t, err)
	info, err := stream.Info(ctx)
	check(t, err)
	if _, err := probe.Pull(ctx, second, key.Namespace, "work"); !errors.Is(err, probe.ErrPullTimeout) {
		t.Fatalf("idle pull: %v", err)
	}
	if info.State.Consumers != 1 || info.State.Msgs != 0 || info.Config.Duplicates > 5*time.Second {
		t.Fatalf("unexpected queue state %+v", info.State)
	}
	time.Sleep(info.Config.Duplicates + 100*time.Millisecond)
	seq, err := probe.Publish(ctx, db, second, key.Namespace)
	check(t, err)
	if seq != 2 {
		t.Fatalf("expected new stream sequence, got %d", seq)
	}
	stop()
	port, _ = startBroker(t, dir)
	after, err := probe.Pull(ctx, connect(t, port), key.Namespace, "work")
	check(t, err)
	result, err := probe.Consume(ctx, db, key.Namespace, "work", after)
	check(t, err)
	status, err := probe.Status(ctx, openDB(t), key)
	check(t, err)
	if result != id || status.ReceiptID != id || status.TaskSequence != seq || status.MessageID != job.MessageID {
		t.Fatalf("restart changed receipt %+v", status)
	}
	t.Logf("message=%s first=%d redeliveries=%d restart=%d receipt=%s", status.MessageID, lost.ack.Sequence, meta.NumDelivered-1, seq, id)
}

func TestCompletionBroadcastIndependentInboxes(t *testing.T) {
	ctx := t.Context()
	db := openDB(t)
	port, _ := startBroker(t, t.TempDir())
	js := connect(t, port)
	key := probe.Key{Namespace: uuid.NewString(), Object: 13, Input: 21}
	job, err := probe.Register(ctx, db, key)
	check(t, err)
	_, err = probe.Publish(ctx, db, js, key.Namespace)
	check(t, err)
	task, err := probe.Pull(ctx, js, key.Namespace, "work")
	check(t, err)
	verifyWire(t, task, job.TaskID, "probe.task")
	_, err = probe.Consume(ctx, db, key.Namespace, "work", task)
	check(t, err)
	if _, err := probe.Publish(ctx, db, js, key.Namespace); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("task publisher took pending event: %v", err)
	}
	seq, err := probe.PublishEvent(ctx, db, js, key.Namespace)
	check(t, err)
	if _, err = probe.PublishEvent(ctx, db, js, key.Namespace); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("extra publication: %v", err)
	}
	var stream string
	for i, sub := range []string{"alpha", "beta"} {
		msg, err := probe.Pull(ctx, js, key.Namespace, sub)
		check(t, err)
		verifyWire(t, msg, job.TaskID, "probe.completed")
		meta, err := msg.Metadata()
		check(t, err)
		if meta.NumDelivered != 1 || int64(meta.Sequence.Stream) != seq || meta.Consumer != sub || i == 1 && meta.Stream != stream {
			t.Fatal("subscriptions did not receive same event independently")
		}
		stream = meta.Stream
		drop := &droppedConfirmation{Msg: msg, verify: func() {
			status, err := probe.Status(ctx, db, key)
			check(t, err)
			if len(status.Subscribers) != i+1 || status.Subscribers[i] != sub || status.EventSequence != seq {
				t.Fatalf("unexpected inbox %+v", status)
			}
		}}
		if _, err = probe.Consume(ctx, db, key.Namespace, sub, drop); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	}
	for _, sub := range []string{"alpha", "beta"} {
		msg, err := probe.Pull(ctx, js, key.Namespace, sub)
		check(t, err)
		id, err := probe.Consume(ctx, db, key.Namespace, sub, msg)
		check(t, err)
		if id != job.TaskID {
			t.Fatal("event changed on redelivery")
		}
	}
	status, err := probe.Status(ctx, openDB(t), key)
	check(t, err)
	body, err := json.Marshal(status)
	check(t, err)
	verifyContract(t, "Status", body)
	if fmt.Sprint(status.Subscribers) != "[alpha beta]" {
		t.Fatalf("duplicate inbox delivery %+v", status)
	}
	events, err := js.Stream(ctx, stream)
	check(t, err)
	info, err := events.Info(ctx)
	check(t, err)
	if info.State.Msgs != 1 || info.State.Consumers != 2 {
		t.Fatalf("event retention: %+v", info.State)
	}
	t.Logf("stream=%s seq=%d retained=%d inboxes=%v", stream, seq, info.State.Msgs, status.Subscribers)
}

func verifyWire(t *testing.T, msg jetstream.Msg, taskID, kind string) {
	t.Helper()
	fields := verifyContract(t, "Envelope", msg.Data())
	if len(fields) != 10 || fields["task_id"] != taskID || fields["correlation_id"] != taskID || fields["type"] != kind || fields["object_ref"] != float64(13) || fields["input_version"] != float64(21) || fields["processing_version"] != float64(1) || fields["schema_version"] != float64(1) || fields["route_generation"] != float64(1) || fields["message_id"] != msg.Headers().Get("Nats-Msg-Id") {
		t.Fatal("unexpected probe wire fields")
	}
	_, err := uuid.Parse(msg.Headers().Get("Nats-Msg-Id"))
	check(t, err)
	_, err = time.Parse(time.RFC3339Nano, fmt.Sprint(fields["created_at"]))
	check(t, err)
	for name := range msg.Headers() {
		if name != "Nats-Msg-Id" && name != "Nats-Expected-Stream" {
			t.Fatalf("unexpected header %q", name)
		}
	}
}

// Match both wire payloads and status output against the owner's closed schema.
func verifyContract(t *testing.T, name string, body []byte) map[string]any {
	t.Helper()
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Additional *bool `yaml:"additionalProperties"`
				Required   []string
				Properties map[string]struct {
					Const *int
					Enum  []string
				}
			}
		}
	}
	source, err := os.ReadFile("../../cmd/probe/openapi.yaml")
	check(t, err)
	check(t, yaml.Unmarshal(source, &doc))
	var fields map[string]any
	check(t, json.Unmarshal(body, &fields))
	schema := doc.Components.Schemas[name]
	if schema.Additional == nil || *schema.Additional || len(schema.Required) != len(fields) || len(schema.Properties) != len(fields) {
		t.Fatalf("%s shape changed", name)
	}
	for key, value := range fields {
		prop, ok := schema.Properties[key]
		if !ok || !slices.Contains(schema.Required, key) || prop.Const != nil && value != float64(*prop.Const) || len(prop.Enum) > 0 && !slices.Contains(prop.Enum, fmt.Sprint(value)) {
			t.Fatalf("%s.%s violates contract", name, key)
		}
	}
	return fields
}
