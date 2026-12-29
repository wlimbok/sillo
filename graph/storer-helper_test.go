package graph

import (
	"context"
	"fmt"
	"sync"
)

type memoryTestThread struct {
	graphId  string
	threadId string
}

type memoryTestCheckpointId struct {
	graphId      string
	checkpointId string
}

type memoryTestStorer struct {
	mu          sync.RWMutex
	latest      map[memoryTestThread]string
	checkpoints map[memoryTestCheckpointId]Checkpoint
}

func newMemoryTestStorer() *memoryTestStorer {
	return &memoryTestStorer{
		latest:      make(map[memoryTestThread]string),
		checkpoints: make(map[memoryTestCheckpointId]Checkpoint),
	}
}

func cloneTestCheckpoint(checkpoint Checkpoint) Checkpoint {
	checkpoint.State = append([]byte(nil), checkpoint.State...)
	checkpoint.Shared = append([]byte(nil), checkpoint.Shared...)
	return checkpoint
}

func (s *memoryTestStorer) Write(ctx context.Context, checkpoint Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	key := memoryTestCheckpointId{graphId: checkpoint.GraphId, checkpointId: checkpoint.CheckpointId}
	if _, exists := s.checkpoints[key]; exists {
		return fmt.Errorf("checkpoint already exists: %s", checkpoint.CheckpointId)
	}
	s.checkpoints[key] = cloneTestCheckpoint(checkpoint)
	s.latest[memoryTestThread{graphId: checkpoint.GraphId, threadId: checkpoint.ThreadId}] = checkpoint.CheckpointId
	return nil
}

func (s *memoryTestStorer) Read(ctx context.Context, graphId, threadId, checkpointId string) (*Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if checkpointId == "" {
		checkpointId = s.latest[memoryTestThread{graphId: graphId, threadId: threadId}]
		if checkpointId == "" {
			return nil, nil
		}
	}
	checkpoint, exists := s.checkpoints[memoryTestCheckpointId{graphId: graphId, checkpointId: checkpointId}]
	if !exists || (threadId != "" && checkpoint.ThreadId != threadId) {
		return nil, fmt.Errorf("checkpoint not found: %s", checkpointId)
	}
	checkpoint = cloneTestCheckpoint(checkpoint)
	return &checkpoint, nil
}
