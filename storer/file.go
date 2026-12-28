package storer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wlimbok/sillo/graph"
)

var _ graph.Storer = (*File)(nil)

// File 把整份 Checkpoint 写在 root 下。空的 graphId 或 threadId 用目录名 "-"，记录里的字段仍是空字符串。
// File stores a complete Checkpoint under root. An empty graphId or threadId uses the directory name "-", while the stored field stays empty.
type File struct {
	root string
	// mu 串行化同一进程里的写入和裁剪。运行时在自己的 goroutine 写检查点，命令在事件回调里裁。
	// mu serializes writes and trims in one process. The runtime writes on its goroutine, and the command trims from the event callback.
	mu sync.Mutex
}

// NewFile 返回以 root 为检查点根目录的存储。
// NewFile returns a store whose checkpoint root is root.
func NewFile(root string) *File {
	return &File{root: root}
}

func (f *File) Write(ctx context.Context, checkpoint graph.Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateCheckpoint(checkpoint); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	dir, err := f.threadDir(checkpoint.GraphId, checkpoint.ThreadId)
	if err != nil {
		return err
	}
	name, err := checkpointFileName(checkpoint.CheckpointId)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("checkpoint already exists: %s", checkpoint.CheckpointId)
	} else if !os.IsNotExist(err) {
		return err
	}
	saved := cloneCheckpoint(checkpoint)
	body, err := json.Marshal(checkpointRecord{
		GraphId:      saved.GraphId,
		ThreadId:     saved.ThreadId,
		RunId:        saved.RunId,
		CheckpointId: saved.CheckpointId,
		Status:       saved.Status,
		State:        saved.State,
		Shared:       saved.Shared,
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return err
	}
	order := filepath.Join(dir, "order")
	existing, err := os.ReadFile(order)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(existing) > 0 && !strings.HasSuffix(string(existing), "\n") {
		existing = append(existing, '\n')
	}
	existing = append(existing, checkpoint.CheckpointId...)
	existing = append(existing, '\n')
	return os.WriteFile(order, existing, 0o600)
}

func (f *File) Read(ctx context.Context, graphId, threadId, checkpointId string) (*graph.Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if threadId == "" && checkpointId == "" {
		return nil, fmt.Errorf("checkpoint thread id and checkpoint id are empty")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	dir, err := f.threadDir(graphId, threadId)
	if err != nil {
		return nil, err
	}
	if checkpointId == "" {
		checkpointId, err = latestCheckpointID(dir)
		if err != nil || checkpointId == "" {
			return nil, err
		}
	}
	name, err := checkpointFileName(checkpointId)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("checkpoint not found: %s", checkpointId)
		}
		return nil, err
	}
	var record checkpointRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return nil, err
	}
	if threadId != "" && record.ThreadId != threadId {
		return nil, fmt.Errorf("checkpoint not found: %s", checkpointId)
	}
	checkpoint := cloneCheckpoint(graph.Checkpoint{
		GraphId:      record.GraphId,
		ThreadId:     record.ThreadId,
		RunId:        record.RunId,
		CheckpointId: record.CheckpointId,
		Status:       record.Status,
		State:        record.State,
		Shared:       record.Shared,
	})
	return &checkpoint, nil
}

type checkpointRecord struct {
	GraphId      string `json:"graphId"`
	ThreadId     string `json:"threadId"`
	RunId        string `json:"runId"`
	CheckpointId string `json:"checkpointId"`
	Status       int    `json:"status"`
	State        []byte `json:"state"`
	Shared       []byte `json:"shared"`
}

func (f *File) threadDir(graphId, threadId string) (string, error) {
	graphSegment, err := pathSegment(graphId)
	if err != nil {
		return "", err
	}
	threadSegment, err := pathSegment(threadId)
	if err != nil {
		return "", err
	}
	return filepath.Join(f.root, graphSegment, threadSegment), nil
}

func pathSegment(id string) (string, error) {
	if id == "" {
		return "-", nil
	}
	if id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return "", fmt.Errorf("checkpoint path segment is invalid")
	}
	return id, nil
}

func checkpointFileName(id string) (string, error) {
	segment, err := pathSegment(id)
	if err != nil || segment == "-" {
		return "", fmt.Errorf("checkpoint id is empty")
	}
	return segment, nil
}

func latestCheckpointID(dir string) (string, error) {
	body, err := os.ReadFile(filepath.Join(dir, "order"))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	lines := strings.Split(strings.TrimRight(string(body), "\n"), "\n")
	if len(lines) == 0 || lines[len(lines)-1] == "" {
		return "", nil
	}
	return lines[len(lines)-1], nil
}

// KeepLatest 按写入顺序只保留这一组 graphId 加 threadId 的最新 limit 份，并改写 order。
// KeepLatest keeps the newest limit checkpoints of one graphId and threadId, in write order, and rewrites order.
func (f *File) KeepLatest(ctx context.Context, graphId, threadId string, limit int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if limit < 1 {
		return fmt.Errorf("checkpoint limit is invalid")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	dir, err := f.threadDir(graphId, threadId)
	if err != nil {
		return err
	}
	body, err := os.ReadFile(filepath.Join(dir, "order"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	lines := strings.Split(strings.TrimRight(string(body), "\n"), "\n")
	ids := make([]string, 0, len(lines))
	for _, line := range lines {
		if line != "" {
			ids = append(ids, line)
		}
	}
	if len(ids) <= limit {
		return nil
	}
	for _, id := range ids[:len(ids)-limit] {
		name, err := checkpointFileName(id)
		if err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	kept := ids[len(ids)-limit:]
	return os.WriteFile(filepath.Join(dir, "order"), []byte(strings.Join(kept, "\n")+"\n"), 0o600)
}
