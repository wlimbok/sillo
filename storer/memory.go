package storer

import (
	"context"
	"fmt"
	"sync"

	"github.com/wlimbok/sillo/graph"
)

var _ graph.Storer = (*Memory)(nil)

type memoryThread struct {
	graphId  string
	threadId string
}

type memoryCheckpointId struct {
	graphId      string
	checkpointId string
}

// Memory 在进程内按 graph、thread 和 checkpoint 隔离保存快照。
// Memory stores snapshots in process, isolated by graph, thread, and checkpoint.
type Memory struct {
	mu          sync.RWMutex
	threads     map[memoryThread][]string
	checkpoints map[memoryCheckpointId]graph.Checkpoint
}

// NewMemory 返回空的进程内 Storer。
// NewMemory returns an empty in-process Storer.
func NewMemory() *Memory {
	return &Memory{}
}

func memoryThreadKey(graphId, threadId string) memoryThread {
	return memoryThread{graphId: graphId, threadId: threadId}
}

func memoryCheckpointKey(graphId, checkpointId string) memoryCheckpointId {
	return memoryCheckpointId{graphId: graphId, checkpointId: checkpointId}
}

func cloneCheckpoint(checkpoint graph.Checkpoint) graph.Checkpoint {
	checkpoint.State = append([]byte(nil), checkpoint.State...)
	checkpoint.Shared = append([]byte(nil), checkpoint.Shared...)
	return checkpoint
}

func (m *Memory) Write(ctx context.Context, checkpoint graph.Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateCheckpoint(checkpoint); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.checkpoints == nil {
		m.checkpoints = make(map[memoryCheckpointId]graph.Checkpoint)
		m.threads = make(map[memoryThread][]string)
	}
	key := memoryCheckpointKey(checkpoint.GraphId, checkpoint.CheckpointId)
	if _, exists := m.checkpoints[key]; exists {
		return fmt.Errorf("checkpoint already exists: %s", checkpoint.CheckpointId)
	}
	m.checkpoints[key] = cloneCheckpoint(checkpoint)
	threadKey := memoryThreadKey(checkpoint.GraphId, checkpoint.ThreadId)
	m.threads[threadKey] = append(m.threads[threadKey], checkpoint.CheckpointId)
	return nil
}

func (m *Memory) Read(ctx context.Context, graphId, threadId, checkpointId string) (*graph.Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if threadId == "" && checkpointId == "" {
		return nil, fmt.Errorf("checkpoint thread id and checkpoint id are empty")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if checkpointId == "" {
		ids := m.threads[memoryThreadKey(graphId, threadId)]
		if len(ids) == 0 {
			return nil, nil
		}
		checkpointId = ids[len(ids)-1]
	}
	checkpoint, exists := m.checkpoints[memoryCheckpointKey(graphId, checkpointId)]
	if !exists || (threadId != "" && checkpoint.ThreadId != threadId) {
		return nil, fmt.Errorf("checkpoint not found: %s", checkpointId)
	}
	checkpoint = cloneCheckpoint(checkpoint)
	return &checkpoint, nil
}
