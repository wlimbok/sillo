package storer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/wlimbok/sillo/graph"
)

func TestFileRoundTripAndLatest(t *testing.T) {
	root := t.TempDir()
	store := NewFile(root)
	first := graph.Checkpoint{
		GraphId: "graph", ThreadId: "thread", RunId: "run-1", CheckpointId: "cp-1",
		Status: graph.StatusSuspended, State: []byte(`{"n":1}`), Shared: []byte(`{"s":1}`),
	}
	second := first
	second.RunId = "run-1"
	second.CheckpointId = "cp-2"
	second.State = []byte(`{"n":2}`)
	if err := store.Write(context.Background(), first); err != nil {
		t.Fatalf("write first: %v", err)
	}
	if err := store.Write(context.Background(), second); err != nil {
		t.Fatalf("write second: %v", err)
	}
	if err := store.Write(context.Background(), second); err == nil {
		t.Fatal("duplicate checkpoint id was accepted")
	}
	latest, err := store.Read(context.Background(), "graph", "thread", "")
	if err != nil {
		t.Fatalf("read latest: %v", err)
	}
	if latest == nil || latest.CheckpointId != "cp-2" || latest.RunId != "run-1" || latest.Status != graph.StatusSuspended || string(latest.State) != `{"n":2}` || string(latest.Shared) != `{"s":1}` {
		t.Fatalf("latest checkpoint: %#v", latest)
	}
	none, err := store.Read(context.Background(), "graph", "other", "")
	if err != nil || none != nil {
		t.Fatalf("missing thread: checkpoint=%#v err=%v", none, err)
	}
}

func TestFileRejectsEmptyThreadWrite(t *testing.T) {
	store := NewFile(t.TempDir())
	checkpoint := graph.Checkpoint{
		GraphId: "graph", RunId: "run", CheckpointId: "cp",
		Status: graph.StatusRunning, State: []byte(`{}`), Shared: []byte(`{}`),
	}
	if err := store.Write(context.Background(), checkpoint); err == nil {
		t.Fatal("empty thread id was accepted")
	}
}

func TestFileIsolatesCheckpointBytes(t *testing.T) {
	root := t.TempDir()
	store := NewFile(root)
	checkpoint := graph.Checkpoint{
		GraphId: "graph", ThreadId: "thread", RunId: "run", CheckpointId: "cp",
		Status: graph.StatusRunning, State: []byte(`{"state":true}`), Shared: []byte(`{"shared":true}`),
	}
	if err := store.Write(context.Background(), checkpoint); err != nil {
		t.Fatalf("write: %v", err)
	}
	checkpoint.State[0] = '['
	checkpoint.Shared[0] = '['
	first, err := store.Read(context.Background(), "graph", "thread", "cp")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	first.State[0] = '['
	first.Shared[0] = '['
	second, err := store.Read(context.Background(), "graph", "thread", "cp")
	if err != nil {
		t.Fatalf("reread: %v", err)
	}
	if string(second.State) != `{"state":true}` || string(second.Shared) != `{"shared":true}` {
		t.Fatalf("bytes were shared: state=%s shared=%s", second.State, second.Shared)
	}
}

func TestFileRejectsEmptyThreadAndCheckpointRead(t *testing.T) {
	store := NewFile(t.TempDir())
	if _, err := store.Read(context.Background(), "graph", "", ""); err == nil {
		t.Fatal("empty thread and checkpoint was accepted")
	}
}

func TestFileKeepsLatestByOrder(t *testing.T) {
	root := t.TempDir()
	store := NewFile(root)
	for _, id := range []string{"cp-1", "cp-2", "cp-3"} {
		checkpoint := graph.Checkpoint{
			GraphId: "graph", ThreadId: "thread", RunId: "run", CheckpointId: id,
			Status: graph.StatusRunning, State: []byte(`{}`), Shared: []byte(`{}`),
		}
		if err := store.Write(context.Background(), checkpoint); err != nil {
			t.Fatalf("write %s: %v", id, err)
		}
	}
	other := graph.Checkpoint{
		GraphId: "graph", ThreadId: "other", RunId: "run", CheckpointId: "cp-o",
		Status: graph.StatusRunning, State: []byte(`{}`), Shared: []byte(`{}`),
	}
	if err := store.Write(context.Background(), other); err != nil {
		t.Fatalf("write other: %v", err)
	}
	if err := store.KeepLatest(context.Background(), "graph", "thread", 5); err != nil {
		t.Fatalf("keep within limit: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "graph", "thread", "cp-1")); err != nil {
		t.Fatalf("checkpoint inside the limit was removed: %v", err)
	}
	if err := store.KeepLatest(context.Background(), "graph", "thread", 2); err != nil {
		t.Fatalf("keep latest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "graph", "thread", "cp-1")); !os.IsNotExist(err) {
		t.Fatalf("old checkpoint remained: %v", err)
	}
	latest, err := store.Read(context.Background(), "graph", "thread", "")
	if err != nil || latest == nil || latest.CheckpointId != "cp-3" {
		t.Fatalf("latest checkpoint: %#v %v", latest, err)
	}
	kept, err := store.Read(context.Background(), "graph", "thread", "cp-2")
	if err != nil || kept == nil {
		t.Fatalf("kept checkpoint: %#v %v", kept, err)
	}
	if _, err := store.Read(context.Background(), "graph", "other", "cp-o"); err != nil {
		t.Fatalf("other thread was trimmed: %v", err)
	}
	if err := store.KeepLatest(context.Background(), "graph", "absent", 1); err != nil {
		t.Fatalf("missing thread: %v", err)
	}
}

func TestFileKeepLatestRacesWrites(t *testing.T) {
	root := t.TempDir()
	store := NewFile(root)
	const count = 40
	done := make(chan error, 2)
	go func() {
		for i := 0; i < count; i++ {
			err := store.Write(context.Background(), graph.Checkpoint{
				GraphId: "graph", ThreadId: "thread", RunId: "run", CheckpointId: fmt.Sprintf("cp-%02d", i),
				Status: graph.StatusRunning, State: []byte(`{}`), Shared: []byte(`{}`),
			})
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	go func() {
		for i := 0; i < count; i++ {
			if err := store.KeepLatest(context.Background(), "graph", "thread", 2); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if err := store.KeepLatest(context.Background(), "graph", "thread", 2); err != nil {
		t.Fatal(err)
	}
	latest, err := store.Read(context.Background(), "graph", "thread", "")
	if err != nil || latest == nil || latest.CheckpointId != "cp-39" {
		t.Fatalf("latest checkpoint: %#v %v", latest, err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "graph", "thread"))
	if err != nil {
		t.Fatal(err)
	}
	files := 0
	for _, entry := range entries {
		if entry.Name() != "order" {
			files++
		}
	}
	if files != 2 {
		t.Fatalf("checkpoint files: %d", files)
	}
}
