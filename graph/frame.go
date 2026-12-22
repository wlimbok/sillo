package graph

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
)

// frame task 批次按 Empty -> Ready -> Active -> Done -> Empty 流转；Done 结果尚未 settle，仍不允许 checkpoint。
// A frame task batch moves Empty, Ready, Active, Done, Empty. Done results are not settled yet, so a checkpoint is still not allowed.
const (
	frameTaskEmpty int32 = iota
	frameTaskReady
	frameTaskActive
	frameTaskDone
)

// frame 是 dock island 的一次运行实例；ordinary output、调度缓存和等待关系都被限制在 frame 内。
// A frame is one run of a dock island. Ordinary output, scheduling cache, and wait relations stay inside the frame.
type frame struct {
	// frame 路径 id：main 为 f0，child 为 f0/0、f0/1、f0/0/0。
	// Frame path id. The main frame is f0. Children are f0/0, f0/1, f0/0/0.
	Id string
	// 本 frame 可由 Spirit 显式设置的唯一名称。
	// Unique name explicitly set by Spirit for this frame.
	Name string
	// 本 frame 可由 Spirit 显式设置的说明。运行时不解释内容。
	// Description explicitly set by Spirit for this frame. The runtime does not interpret the text.
	Des string
	// 本 frame 可由 Spirit 显式设置的标记。运行时不解释内容。它不是 Name，也不占用 Des。
	// Mark explicitly set by Spirit for this frame. The runtime does not interpret it. It is not the Name and does not use Des.
	Mark string
	// 父 frame id；main 为空。
	// Parent frame id. Empty for the main frame.
	ParentId string
	// 本 frame 的 dock 入口节点名；main 固定为 __START__。
	// Dock entry node of this frame. The main frame is fixed to __START__.
	Dock string
	// 从 main 到当前 frame 的 child order 路径；f0/1/0 表示 []int{1,0}。
	// Child-order path from main to this frame. f0/1/0 is []int{1, 0}.
	Path  []int
	Async bool
	// child frame 的触发命令；main frame 保持零值。
	// Command that triggered a child frame. The main frame keeps the zero value.
	Trigger command
	// 下一个直接 child 的 order，checkpoint 后继续递增保证 frame id 不复用。
	// Order of the next direct child. It keeps increasing after a checkpoint so frame ids are not reused.
	SpawnSeq int
	// frame 局部状态；background 自然完成后为 completed，main 由 runtime status 管理。
	// Local frame status. A background frame becomes completed when it finishes naturally. The main frame follows the runtime status.
	Status int
	// frame 失败原因；async frame 局部失败后保留用于 Promise 和 frame tree 观测。
	// Frame failure reason. After a local async-frame failure it is kept for Promise and frame-tree observation.
	Error string
	// 当前 frame 已完成并可供 input/keymap 读取的节点名，按最近一次完成顺序排列。
	// Node names completed in this frame and readable by input or keymap, in latest completion order.
	Resolved []string
	// map[target]commands，发往同一 target 的命令列表；多 author、多次 command 都保持原始调度顺序,等待依赖满足后转为 task。
	// Commands by target. Commands from multiple authors and multiple sends keep their scheduling order and become tasks after their dependencies are ready.
	Backlog map[string][]command
	// 直接同步 child frame id 列表；只等直接 child，自然完成会从这里删除。
	// Ids of direct synchronous child frames. Only direct children are awaited, and they are removed here when they finish naturally.
	Awaiting []string
	// 当前 frame 执行轮的 task 列表；同一 frame 内按批次同步 drain。
	// Tasks of the current frame round. One frame drains them together as a batch.
	Tasks []*task
	// 已返回并在等 mail 的 task。它们不在当前批次里，frame 保持 running。
	// Tasks that have returned and are waiting for mail. They are outside the current batch, and the frame stays running.
	Lobby []*task
	// 已生成但尚未到可执行时间的task；非空时当前frame不从Backlog生成普通task。
	// Tasks created but not yet ready to run. While this list is non-empty, the frame does not create ordinary tasks from the backlog.
	Queue []*task
	// 继承父frame的运行时取消域，不参与checkpoint。
	// Cancellation domain inherited from the parent frame. It is not part of a checkpoint.
	ctx context.Context
	// 仅用于主动终止当前frame及后代，不参与checkpoint。
	// Used only to cancel this frame and its descendants. It is not part of a checkpoint.
	cancel    context.CancelFunc
	taskState atomic.Int32
}

func (rt *runtime) setFrameName(t *task, name string) error {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if rt.State == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if !rt.taskActive(t) {
		return errTaskInactive
	}
	if rt.Status != StatusRunning {
		return fmt.Errorf("runtime is not running")
	}
	fr := rt.frameById(t.FrameId)
	if fr == nil {
		return fmt.Errorf("frame not found: %s", t.FrameId)
	}
	if fr.Id == MainFrameId {
		return fmt.Errorf("main frame name cannot be changed")
	}
	if name != "" {
		for _, candidate := range rt.State.Frames {
			if candidate != nil && candidate != fr && candidate.Name == name {
				return fmt.Errorf("frame name already in use: %s", name)
			}
		}
	}
	if fr.Name == name {
		return nil
	}
	fr.Name = name
	return nil
}

func (rt *runtime) setFrameDes(t *task, des string) error {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if rt.State == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if !rt.taskActive(t) {
		return errTaskInactive
	}
	if rt.Status != StatusRunning {
		return fmt.Errorf("runtime is not running")
	}
	fr := rt.frameById(t.FrameId)
	if fr == nil {
		return fmt.Errorf("frame not found: %s", t.FrameId)
	}
	if fr.Id == MainFrameId {
		return fmt.Errorf("main frame des cannot be changed")
	}
	if fr.Des == des {
		return nil
	}
	fr.Des = des
	return nil
}

func (rt *runtime) setFrameMark(t *task, mark string) error {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if rt.State == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if !rt.taskActive(t) {
		return errTaskInactive
	}
	if rt.Status != StatusRunning {
		return fmt.Errorf("runtime is not running")
	}
	fr := rt.frameById(t.FrameId)
	if fr == nil {
		return fmt.Errorf("frame not found: %s", t.FrameId)
	}
	if fr.Id == MainFrameId {
		return fmt.Errorf("main frame mark cannot be changed")
	}
	if fr.Mark == mark {
		return nil
	}
	fr.Mark = mark
	return nil
}

// info 返回脱离内部可变状态的frame快照，Path必须复制后再向外暴露。
// info returns a frame snapshot detached from mutable internal state. Path must be copied before it is exposed.
func (fr *frame) info() FrameInfo {
	if fr == nil {
		return FrameInfo{}
	}
	return FrameInfo{
		Id: fr.Id, Name: fr.Name, Des: fr.Des, Mark: fr.Mark, ParentId: fr.ParentId, Dock: fr.Dock,
		Path: slices.Clone(fr.Path), Status: fr.Status, Async: fr.Async, Error: fr.Error,
	}
}

func (rt *runtime) frameById(id string) *frame {
	if rt.State == nil || rt.State.FramePos == nil {
		return nil
	}
	idx, exist := rt.State.FramePos[id]
	if !exist || idx < 0 || idx >= len(rt.State.Frames) {
		return nil
	}
	fr := rt.State.Frames[idx]
	if fr == nil || fr.Id != id {
		return nil
	}
	return fr
}

func (rt *runtime) mainFrame() *frame {
	return rt.frameById(MainFrameId)
}

// frameInfos 返回 runId 指定的 runtime 里的 frame，顺序与创建顺序一致。空字符串或当前 RunId 表示收到调用的这一层。
// frameInfos returns frames of the runtime identified by runId, in creation order. An empty string or the current RunId means the runtime that received the call.
func (rt *runtime) frameInfos(runId string) ([]FrameInfo, error) {
	if rt == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if rt.State == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}
	target, err := rt.runtimeByID(runId)
	if err != nil {
		return nil, err
	}
	if target != rt {
		target.rwLock.RLock()
		defer target.rwLock.RUnlock()
	}
	if target.State == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}
	infos := make([]FrameInfo, 0, len(target.State.Frames))
	for _, fr := range target.State.Frames {
		if fr == nil {
			continue
		}
		infos = append(infos, fr.info())
	}
	return infos, nil
}

func (rt *runtime) frames() []*frame {
	if rt.State == nil {
		return nil
	}
	return rt.State.Frames
}

// runtimeByID 从当前 runtime 往下找 RunId。调用方持有当前 runtime 的锁。空字符串或当前 RunId 就是这一层。
// runtimeByID searches downward from the current runtime for a RunId. The caller holds the current runtime lock. An empty string or the current RunId is this runtime.
func (rt *runtime) runtimeByID(id string) (*runtime, error) {
	if id == "" || id == rt.RunId {
		return rt, nil
	}
	for _, fr := range rt.frames() {
		if fr == nil {
			continue
		}
		for _, tasks := range [][]*task{fr.Tasks, fr.Queue, fr.Lobby} {
			for _, task := range tasks {
				if task == nil || task.SubRt == nil || task.SubRt.RunId == "" {
					continue
				}
				sub := task.SubRt
				sub.rwLock.RLock()
				found, err := sub.runtimeByID(id)
				sub.rwLock.RUnlock()
				if err == nil {
					return found, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("runtime unavailable: %s", id)
}

func (rt *runtime) initFrameContext(fr *frame) {
	if fr == nil {
		return
	}
	parentCtx := rt.ctx
	if parent := rt.frameById(fr.ParentId); parent != nil && parent.ctx != nil {
		parentCtx = parent.ctx
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	fr.ctx, fr.cancel = context.WithCancel(parentCtx)
}

func (rt *runtime) initFrameContexts() {
	for _, fr := range rt.frames() {
		rt.initFrameContext(fr)
	}
}

// nearestAsyncFrame 沿父链查找包含自身在内的最近async frame。
// nearestAsyncFrame walks parent links and returns the nearest async frame, including itself.
func (rt *runtime) nearestAsyncFrame(fr *frame) *frame {
	for fr != nil {
		if fr.Async {
			return fr
		}
		fr = rt.frameById(fr.ParentId)
	}
	return nil
}

// inScope 判断fr是否属于rootId为根的frame作用域；作用域包含根frame自身。
// inScope reports whether fr belongs to the frame scope rooted at rootId. The scope includes the root frame.
func (rt *runtime) inScope(fr *frame, rootId string) bool {
	for fr != nil {
		if fr.Id == rootId {
			return true
		}
		fr = rt.frameById(fr.ParentId)
	}
	return false
}

// releaseFrame 释放终态frame拥有的task buffer和frame-local执行数据，保留frame树与trigger元数据。
// releaseFrame releases the task buffer and frame-local execution data of a terminal frame. The frame tree and trigger metadata stay.
func (rt *runtime) releaseFrame(fr *frame) {
	if fr == nil || rt.State == nil {
		return
	}
	fr.Resolved = nil
	fr.Backlog = nil
	fr.Awaiting = nil
	fr.Tasks = nil
	fr.Lobby = nil
	fr.Queue = nil
	fr.taskState.Store(int32(frameTaskEmpty))
	fr.Trigger.Payload = nil
	delete(rt.State.Mails, fr.Id)
	delete(rt.State.Outputs, fr.Id)
	delete(rt.State.Promises, fr.Id)
	delete(rt.State.Rack, fr.Id)
	delete(rt.State.Buffers, fr.Id)
	for id, lock := range rt.State.Mutexes {
		if lock.Frame == fr.Id {
			delete(rt.State.Mutexes, id)
		}
	}
	rt.releaseFrameResources(fr.Id)
}

// cancelFrames 终止全部未结束frame并释放执行现场；调用方必须持有runtime写锁。
// cancelFrames terminates every unfinished frame and releases its execution site. The caller must hold the runtime write lock.
func (rt *runtime) cancelFrames(reason string) {
	for _, fr := range rt.frames() {
		if fr == nil {
			continue
		}
		switch fr.Status {
		case StatusCompleted, StatusFailed, StatusCanceled:
			continue
		}
		fr.Status = StatusCanceled
		fr.Error = reason
		rt.releaseFrame(fr)
	}
}
