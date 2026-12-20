package storer

import (
	"context"
	"errors"
	"testing"

	"github.com/wlimbok/sillo/graph"
)

func TestMemoryIsolatesGraphs(t *testing.T) {
	storer := NewMemory()
	if err := storer.Write(context.Background(), graph.Checkpoint{
		GraphId: "graph-a", ThreadId: "thread", RunId: "run-a", CheckpointId: "checkpoint",
		Status: graph.StatusRunning, State: []byte(`{"graph":"a"}`), Shared: []byte(`{"shared":"a"}`),
	}); err != nil {
		t.Fatalf("write graph-a checkpoint: %v", err)
	}
	if err := storer.Write(context.Background(), graph.Checkpoint{
		GraphId: "graph-b", ThreadId: "thread", RunId: "run-b", CheckpointId: "checkpoint",
		Status: graph.StatusRunning, State: []byte(`{"graph":"b"}`), Shared: []byte(`{"shared":"b"}`),
	}); err != nil {
		t.Fatalf("write graph-b checkpoint: %v", err)
	}

	checkpoint, err := storer.Read(context.Background(), "graph-a", "thread", "")
	if err != nil {
		t.Fatalf("read graph-a checkpoint: %v", err)
	}
	if checkpoint == nil || checkpoint.GraphId != "graph-a" || checkpoint.ThreadId != "thread" || checkpoint.RunId != "run-a" || checkpoint.CheckpointId != "checkpoint" || checkpoint.Status != graph.StatusRunning || string(checkpoint.State) != `{"graph":"a"}` || string(checkpoint.Shared) != `{"shared":"a"}` {
		t.Fatalf("graph-a read crossed graph boundary: %#v", checkpoint)
	}
	checkpoint, err = storer.Read(context.Background(), "graph-b", "thread", "checkpoint")
	if err != nil {
		t.Fatalf("read graph-b checkpoint: %v", err)
	}
	if checkpoint == nil || checkpoint.GraphId != "graph-b" || checkpoint.RunId != "run-b" || string(checkpoint.State) != `{"graph":"b"}` || string(checkpoint.Shared) != `{"shared":"b"}` {
		t.Fatalf("unexpected graph-b checkpoint: %#v", checkpoint)
	}
}

func TestMemoryIsolatesCheckpointBytes(t *testing.T) {
	storer := NewMemory()
	checkpoint := graph.Checkpoint{
		GraphId: "graph", ThreadId: "thread", RunId: "run", CheckpointId: "checkpoint",
		Status: graph.StatusRunning, State: []byte(`{"state":true}`), Shared: []byte(`{"shared":true}`),
	}
	if err := storer.Write(context.Background(), checkpoint); err != nil {
		t.Fatalf("write checkpoint: %v", err)
	}
	checkpoint.State[0] = '['
	checkpoint.Shared[0] = '['
	first, err := storer.Read(context.Background(), "graph", "thread", "checkpoint")
	if err != nil {
		t.Fatalf("read checkpoint: %v", err)
	}
	first.State[0] = '['
	first.Shared[0] = '['
	second, err := storer.Read(context.Background(), "graph", "thread", "checkpoint")
	if err != nil {
		t.Fatalf("reread checkpoint: %v", err)
	}
	if string(second.State) != `{"state":true}` || string(second.Shared) != `{"shared":true}` {
		t.Fatalf("checkpoint bytes were shared across storage boundary: state=%s shared=%s", second.State, second.Shared)
	}
}

func TestMemoryAcceptsEmptyGraphId(t *testing.T) {
	storer := NewMemory()
	checkpoint := graph.Checkpoint{
		ThreadId: "thread", RunId: "run", CheckpointId: "checkpoint",
		Status: graph.StatusRunning, State: []byte(`{}`), Shared: []byte(`{}`),
	}
	if err := storer.Write(context.Background(), checkpoint); err != nil {
		t.Fatalf("write checkpoint without graph id: %v", err)
	}
	stored, err := storer.Read(context.Background(), "", "thread", "checkpoint")
	if err != nil {
		t.Fatalf("read checkpoint without graph id: %v", err)
	}
	if stored == nil || stored.GraphId != "" || stored.ThreadId != checkpoint.ThreadId || stored.CheckpointId != checkpoint.CheckpointId {
		t.Fatalf("unexpected checkpoint: %#v", stored)
	}
}

func TestMemoryValidatesWrites(t *testing.T) {
	storer := NewMemory()
	if err := storer.Write(context.Background(), graph.Checkpoint{GraphId: "graph", RunId: "run", CheckpointId: "checkpoint", State: []byte(`{}`), Shared: []byte(`{}`)}); err == nil {
		t.Fatal("empty thread id was accepted")
	}
	if err := storer.Write(context.Background(), graph.Checkpoint{GraphId: "graph", ThreadId: "thread", RunId: "run", CheckpointId: "checkpoint", State: []byte(`invalid`), Shared: []byte(`{}`)}); err == nil {
		t.Fatal("invalid state JSON was accepted")
	}
	if err := storer.Write(context.Background(), graph.Checkpoint{GraphId: "graph", ThreadId: "thread", RunId: "run", CheckpointId: "checkpoint", State: []byte(`{}`), Shared: []byte(`invalid`)}); err == nil {
		t.Fatal("invalid shared JSON was accepted")
	}
}

func TestMemoryHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	storer := NewMemory()
	checkpoint := graph.Checkpoint{
		GraphId: "graph", ThreadId: "thread", RunId: "run", CheckpointId: "checkpoint",
		Status: graph.StatusRunning, State: []byte(`{}`), Shared: []byte(`{}`),
	}
	if err := storer.Write(ctx, checkpoint); !errors.Is(err, context.Canceled) {
		t.Fatalf("write error: %v", err)
	}
	if _, err := storer.Read(ctx, "graph", "thread", "checkpoint"); !errors.Is(err, context.Canceled) {
		t.Fatalf("read error: %v", err)
	}
}
