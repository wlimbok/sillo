package storer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wlimbok/sillo/graph"
)

var _ graph.Storer = (*File)(nil)

// File 把检查点正文放在 root/checkpoints，把每个线程还留着的检查点放在 root/threads。
// File stores checkpoint bodies under root/checkpoints and each thread's remaining checkpoints under root/threads.
type File struct {
	root string
	// mu 串行化同一进程里对同一份名单的追加和替换。
	// mu serializes appends and replacements of one list in a single process.
	mu sync.Mutex
}

// NewFile 返回以 root 为根目录的存储。命令传入的 root 是图目录。
// NewFile returns a store rooted at root. The command passes the graph directory.
func NewFile(root string) *File {
	return &File{root: root}
}

func (f *File) Write(ctx context.Context, checkpoint graph.Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateFileCheckpoint(checkpoint); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.retryPendingBodies()
	name, err := checkpointFileName(checkpoint.CheckpointId)
	if err != nil {
		return err
	}
	dir := filepath.Join(f.root, "checkpoints")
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
	if err := replaceFile(path, body); err != nil {
		return err
	}
	written, err := f.appendLine(checkpoint.GraphId, checkpoint.ThreadId, checkpoint.CheckpointId, checkpoint.RunId)
	if err != nil && !written {
		var torn listTornError
		if !errors.As(err, &torn) {
			if rmErr := os.Remove(path); rmErr != nil && !os.IsNotExist(rmErr) {
				err = errors.Join(err, fmt.Errorf("remove checkpoint body: %w", rmErr))
				if pendErr := f.rememberPendingBodies([]string{checkpoint.CheckpointId}); pendErr != nil {
					err = errors.Join(err, pendErr)
				}
				return err
			}
		}
	}
	return err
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
	if checkpointId == "" {
		lines, err := f.readLines(graphId, threadId)
		if err != nil || len(lines) == 0 {
			return nil, err
		}
		checkpointId = lines[len(lines)-1][0]
	}
	name, err := checkpointFileName(checkpointId)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(filepath.Join(f.root, "checkpoints", name))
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
	if graphId != "" && record.GraphId != graphId {
		return nil, fmt.Errorf("checkpoint not found: %s", checkpointId)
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

// KeepLatest 只留这一组 graphId 加 threadId 的最新 limit 份，并返回已经不再出现的 RunId。
// KeepLatest keeps the newest limit checkpoints of one graphId and threadId, and returns RunIds that no longer appear.
func (f *File) KeepLatest(ctx context.Context, graphId, threadId string, limit int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit < 1 {
		return nil, fmt.Errorf("checkpoint limit is invalid")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	retryErr := f.retryPendingBodies()
	lines, err := f.readLines(graphId, threadId)
	if err != nil {
		return nil, errors.Join(retryErr, err)
	}
	if len(lines) <= limit {
		return nil, retryErr
	}
	dropped := lines[:len(lines)-limit]
	kept := lines[len(lines)-limit:]
	list, err := f.threadPath(graphId, threadId)
	if err != nil {
		return nil, errors.Join(retryErr, err)
	}
	if err := replaceFile(list, formatLines(kept)); err != nil {
		return nil, errors.Join(retryErr, err)
	}
	gone := missingRuns(dropped, kept)
	var failed []string
	var deleteErr error
	for _, line := range dropped {
		name, nameErr := checkpointFileName(line[0])
		if nameErr != nil {
			deleteErr = errors.Join(deleteErr, nameErr)
			continue
		}
		if rmErr := os.Remove(filepath.Join(f.root, "checkpoints", name)); rmErr != nil && !os.IsNotExist(rmErr) {
			failed = append(failed, line[0])
			deleteErr = errors.Join(deleteErr, rmErr)
		}
	}
	if err := f.rememberPendingBodies(failed); err != nil {
		deleteErr = errors.Join(deleteErr, err)
	}
	return gone, errors.Join(retryErr, deleteErr)
}

func validateFileCheckpoint(checkpoint graph.Checkpoint) error {
	if _, err := pathSegment(checkpoint.GraphId); err != nil {
		return err
	}
	if _, err := pathSegment(checkpoint.ThreadId); err != nil {
		return err
	}
	if _, err := checkpointFileName(checkpoint.RunId); err != nil {
		return fmt.Errorf("checkpoint run id is invalid")
	}
	if _, err := checkpointFileName(checkpoint.CheckpointId); err != nil {
		return err
	}
	if !json.Valid(checkpoint.State) {
		return fmt.Errorf("checkpoint state is invalid JSON")
	}
	if !json.Valid(checkpoint.Shared) {
		return fmt.Errorf("checkpoint shared is invalid JSON")
	}
	return nil
}

func (f *File) appendLine(graphId, threadId, checkpointId, runId string) (bool, error) {
	dir, list, err := f.threadDir(graphId, threadId)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	file, err := os.OpenFile(list, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return false, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return false, err
	}
	before := info.Size()
	line := []byte(checkpointId + " " + runId + "\n")
	n, werr := file.Write(line)
	if n == len(line) {
		file.Close()
		return true, nil
	}
	if n > 0 {
		if terr := file.Truncate(before); terr != nil {
			file.Close()
			if rerr := restoreFilePrefix(list, before); rerr != nil {
				if werr == nil {
					werr = fmt.Errorf("checkpoint list write was short")
				}
				return false, listTornError{fmt.Errorf("%w; truncate checkpoint list: %v; %v", werr, terr, rerr)}
			}
			if werr == nil {
				werr = fmt.Errorf("checkpoint list write was short")
			}
			return false, werr
		}
	}
	file.Close()
	if werr == nil {
		werr = fmt.Errorf("checkpoint list write was short")
	}
	return false, werr
}

// listTornError 表示半行没有截回去。名单已经坏了，这次不删正文。
// listTornError means a partial line could not be truncated. The list is damaged, so this write keeps the body.
type listTornError struct{ error }

func restoreFilePrefix(path string, size int64) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if int64(len(data)) < size {
		return fmt.Errorf("checkpoint list is shorter than before the write")
	}
	if int64(len(data)) == size {
		return nil
	}
	return replaceFile(path, data[:size])
}

func (f *File) readLines(graphId, threadId string) ([][2]string, error) {
	list, err := f.threadPath(graphId, threadId)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(list)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	text := strings.TrimRight(string(body), "\n")
	if text == "" {
		return nil, nil
	}
	return parseList(text)
}

func parseList(text string) ([][2]string, error) {
	raw := strings.Split(text, "\n")
	lines := make([][2]string, 0, len(raw))
	for _, line := range raw {
		checkpointId, runId, ok := strings.Cut(line, " ")
		if !ok || checkpointId == "" || runId == "" || strings.Contains(runId, " ") {
			return nil, fmt.Errorf("checkpoint list is invalid")
		}
		lines = append(lines, [2]string{checkpointId, runId})
	}
	return lines, nil
}

// HasRun 报告这个 RunId 是否还出现在任一线程名单里。
// HasRun reports whether this RunId still appears in any thread list.
func (f *File) HasRun(runID string) (bool, error) {
	if runID == "" {
		return false, fmt.Errorf("run id is empty")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	root := filepath.Join(f.root, "threads")
	graphs, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	for _, graphDir := range graphs {
		if !graphDir.IsDir() {
			continue
		}
		dir := filepath.Join(root, graphDir.Name())
		lists, err := os.ReadDir(dir)
		if err != nil {
			return false, err
		}
		for _, list := range lists {
			if list.IsDir() {
				continue
			}
			body, err := os.ReadFile(filepath.Join(dir, list.Name()))
			if err != nil {
				return false, err
			}
			scanned := strings.TrimRight(string(body), "\n")
			if scanned == "" {
				continue
			}
			lines, err := parseList(scanned)
			if err != nil {
				return false, err
			}
			for _, line := range lines {
				if line[1] == runID {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func (f *File) threadDir(graphId, threadId string) (string, string, error) {
	list, err := f.threadPath(graphId, threadId)
	if err != nil {
		return "", "", err
	}
	return filepath.Dir(list), list, nil
}

func (f *File) threadPath(graphId, threadId string) (string, error) {
	graphSegment, err := pathSegment(graphId)
	if err != nil {
		return "", err
	}
	threadSegment, err := pathSegment(threadId)
	if err != nil {
		return "", err
	}
	return filepath.Join(f.root, "threads", graphSegment, threadSegment), nil
}

func pathSegment(id string) (string, error) {
	if id == "" {
		return "-", nil
	}
	if id == "-" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\n\r") {
		return "", fmt.Errorf("checkpoint path segment is invalid")
	}
	return id, nil
}

func checkpointFileName(id string) (string, error) {
	if strings.ContainsAny(id, " \t\n\r") {
		return "", fmt.Errorf("checkpoint id is invalid")
	}
	segment, err := pathSegment(id)
	if err != nil || segment == "-" {
		return "", fmt.Errorf("checkpoint id is empty")
	}
	return segment, nil
}

func (f *File) retryPendingBodies() error {
	path := filepath.Join(f.root, "checkpoints", ".pending")
	ids, err := readIDLines(path)
	if err != nil || len(ids) == 0 {
		return err
	}
	var left []string
	var errs []error
	for _, id := range ids {
		name, nameErr := checkpointFileName(id)
		if nameErr != nil {
			continue
		}
		if rmErr := os.Remove(filepath.Join(f.root, "checkpoints", name)); rmErr != nil && !os.IsNotExist(rmErr) {
			left = append(left, id)
			errs = append(errs, rmErr)
		}
	}
	if err := writeIDLines(path, left); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (f *File) rememberPendingBodies(ids []string) error {
	path := filepath.Join(f.root, "checkpoints", ".pending")
	existing, err := readIDLines(path)
	if err != nil {
		return err
	}
	return writeIDLines(path, mergeIDs(existing, ids))
}

func readIDLines(path string) ([]string, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	text := strings.TrimRight(string(body), "\n")
	if text == "" {
		return nil, nil
	}
	var ids []string
	for _, line := range strings.Split(text, "\n") {
		if line != "" {
			ids = append(ids, line)
		}
	}
	return ids, nil
}

func writeIDLines(path string, ids []string) error {
	if len(ids) == 0 {
		err := os.Remove(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return replaceFile(path, []byte(strings.Join(ids, "\n")+"\n"))
}

func mergeIDs(existing, extra []string) []string {
	seen := make(map[string]struct{}, len(existing)+len(extra))
	var out []string
	for _, id := range existing {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, id := range extra {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func formatLines(lines [][2]string) []byte {
	var body strings.Builder
	for _, line := range lines {
		body.WriteString(line[0])
		body.WriteByte(' ')
		body.WriteString(line[1])
		body.WriteByte('\n')
	}
	return []byte(body.String())
}

func missingRuns(dropped, kept [][2]string) []string {
	still := make(map[string]struct{}, len(kept))
	for _, line := range kept {
		still[line[1]] = struct{}{}
	}
	var gone []string
	seen := make(map[string]struct{})
	for _, line := range dropped {
		runId := line[1]
		if _, ok := still[runId]; ok {
			continue
		}
		if _, ok := seen[runId]; ok {
			continue
		}
		seen[runId] = struct{}{}
		gone = append(gone, runId)
	}
	return gone
}

func replaceFile(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
