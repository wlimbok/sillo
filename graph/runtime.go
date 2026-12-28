package graph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/wlimbok/sillo/objects"
)

type runtime struct {
	// 可持久化的运行实例；dump/load只处理这部分。
	// Persistent runtime instance. dump and load handle only this part.
	vessel
	parent *runtime
	// 子图 init 时记下的直接父 runtime、父 frame 和父 OpId。根 runtime 为空。发出事件时写入 meta，之后不变。
	// Direct parent runtime, parent frame, and parent OpId recorded when a subgraph is initialized. Empty on the root runtime. Event emission writes them to meta, and they do not change afterward.
	parentRunId   string
	parentFrameId string
	parentOpId    string
	// 从根到这个子图节点的路径，例如 agent.review。进入 init 前由父路径和当前节点名算出。根 runtime 为空。不进 checkpoint。
	// Node path from the root to this subgraph node, such as agent.review. It is computed from the parent path and the current node name before init. Empty on the root runtime. It is not stored in the checkpoint.
	nodePath string
	// 当前runtime的根取消域；root继承Run context，SubRt继承所属frame context。
	// Root cancellation domain of this runtime. The root inherits the Run context, and a nested runtime inherits its frame context.
	ctx context.Context
	// 仅root runtime持有；subruntime结束不能反向取消整个Run。
	// Held only by the root runtime. Ending a nested runtime cannot cancel the whole Run.
	cancel context.CancelFunc
	// 当前 runtime 执行的只读Graph定义。
	// Read-only Graph definition executed by this runtime.
	graph *Graph
	// 运行时非持久化依赖：SysConfig、Slot 等。
	// Non-persistent runtime dependencies, including SysConfig and Slot.
	slot *objects.Map[string, any]
	// 父子runtime共享的run级暂停标记，只阻止下一轮调度，不中断本轮task。
	// Run-level pause flag shared by parent and child runtimes. It blocks the next scheduling round and does not interrupt the current tasks.
	pauseFlag *atomic.Bool
	// root Run 的并发执行额度；subruntime继承同一channel。
	// Concurrency budget of the root Run. A nested runtime inherits the same channel.
	taskPermits chan struct{}
	wakeChan    chan struct{}
	eventPipe   *objects.Pipe[Event]
	storer      Storer
	// 初始化读取或解码失败延迟到drive，通过统一runtime事件链路报告。
	// An initialization read or decode failure is deferred to drive and reported through the unified runtime event path.
	initErr error
	rwLock  sync.RWMutex
}

func (rt *runtime) wake() {
	if rt.wakeChan == nil {
		return
	}
	select {
	case rt.wakeChan <- struct{}{}:
	default:
	}
}

// drive 只负责推进一个 runtime：先处理已有执行结果，再释放完成的 background frame，最后从各 frame backlog 调度下一轮 task。
// drive advances one runtime: it handles existing results, releases finished background frames, then schedules the next tasks from each frame backlog.
func (rt *runtime) drive(input map[string]*objects.Value, mails []Mail) (status, reason string) {
	if rt == nil || rt.eventPipe == nil {
		return RuntimeStatusInvalid, "invalid runtime"
	}
	defer func() {
		if rt.parent == nil && rt.cancel != nil {
			rt.cancel()
		}
		if v := recover(); v != nil {
			status = RuntimeStatusFailed
			reason = fmt.Sprintf("%v", v)
			rt.internalEvent(Event{Name: ErrEvent, Data: map[string]*objects.Value{"errMsg": objects.NewValue(reason)}})
			rt.internalEvent(Event{Name: EofEvent, Data: map[string]*objects.Value{"status": objects.NewValue(status), "reason": objects.NewValue(reason)}})
		}
	}()
	rt.internalEvent(Event{Name: LaunchEvent, Data: nil})
	status = RuntimeStatusRunning
	if err := rt.prepare(input, mails); err != nil {
		if rt.ctx == nil || rt.ctx.Err() == nil {
			panic(err)
		}
		status = RuntimeStatusCanceled
		reason = rt.ctx.Err().Error()
	}
	var checkpointPolicy *CheckpointPolicy
	if rt.slot != nil {
		sysCfg, _ := rt.slot.Load(SysName).(SysConfig)
		checkpointPolicy = sysCfg.CheckpointPolicy
	}
	// executed 只表示上一轮执行或结算过 task。循环开头用完就清掉，空转不会再存。
	// executed means the previous round executed or settled a task. The loop head consumes it, so an empty round does not store again.
	executed := false
	for {
		if status == RuntimeStatusRunning && rt.ctx != nil && rt.ctx.Err() != nil {
			status = RuntimeStatusCanceled
			reason = rt.ctx.Err().Error()
		}
		if status == RuntimeStatusRunning {
			for _, fr := range rt.frames() {
				if fr.Status != StatusRunning {
					continue
				}
				for _, t := range fr.Queue {
					if t == nil || t.Request == nil || t.FrameId != fr.Id {
						status = RuntimeStatusFailed
						reason = "task queue state inconsistent"
						break
					}
					if _, exists := rt.graph.nodes[t.Request.Target]; !exists {
						status = RuntimeStatusFailed
						reason = fmt.Sprintf("node not found: %s", t.Request.Target)
						break
					}
				}
				if status != RuntimeStatusRunning {
					break
				}
				if fr.taskState.Load() != frameTaskReady {
					continue
				}
				for _, t := range fr.Tasks {
					if t == nil || t.Request == nil || t.FrameId != fr.Id {
						status = RuntimeStatusFailed
						reason = "task state inconsistent"
						break
					}
					if _, exist := rt.graph.nodes[t.Request.Target]; !exist {
						status = RuntimeStatusFailed
						reason = fmt.Sprintf("node not found: %s", t.Request.Target)
						break
					}
					if t.Request.Target == END && fr.Dock != START {
						status = RuntimeStatusFailed
						reason = fmt.Sprintf("background frame %s reaches %s", fr.Id, END)
						break
					}
					sources := map[string]struct{}{}
					for _, c := range t.SrcCmds {
						key := fmt.Sprintf("%s_%d", c.Author, c.EdgeFlag)
						if _, exist := sources[key]; exist {
							status = RuntimeStatusFailed
							reason = fmt.Sprintf("ordinary node received multiple concurrent commands: %s", t.Request.Target)
							break
						}
						sources[key] = struct{}{}
					}
					if status != RuntimeStatusRunning {
						break
					}
					t.Response = nil
				}
				if status != RuntimeStatusRunning {
					break
				}
			}
		}
		rt.rwLock.Lock()
		if status == RuntimeStatusCanceled {
			rt.cancelFrames(reason)
		}
		switch status {
		case RuntimeStatusCompleted:
			rt.Status = StatusCompleted
		case RuntimeStatusSuspended:
			rt.Status = StatusSuspended
		case RuntimeStatusIdle:
			rt.Status = StatusIdle
		case RuntimeStatusCanceled:
			rt.Status = StatusCanceled
		case RuntimeStatusRunning:
			rt.Status = StatusRunning
		default:
			rt.Status = StatusFailed
		}
		rt.rwLock.Unlock()
		shouldStoreCheckpoint := rt.storer != nil && executed && !rt.active()
		executed = false
		if shouldStoreCheckpoint && checkpointPolicy != nil && status == RuntimeStatusRunning {
			shouldStoreCheckpoint = checkpointPolicy.StepInterval > 0 && uint(rt.StepCount)%checkpointPolicy.StepInterval == 0
		}
		if shouldStoreCheckpoint {
			checkpointId := uuid.NewString()
			rt.CheckpointId = checkpointId
			encodeStarted := time.Now()
			state, shared, err := rt.dump()
			encodeDuration := time.Since(encodeStarted)
			writeDuration := time.Duration(0)
			if err == nil {
				storeCtx := rt.ctx
				// Run取消后的最终现场仍需落盘；WithoutCancel保留context value且不复用已取消信号。
				// The final site after a Run is canceled still needs to be stored. WithoutCancel keeps context values without reusing the canceled signal.
				if status == RuntimeStatusCanceled {
					storeCtx = context.WithoutCancel(storeCtx)
				}
				writeStarted := time.Now()
				err = rt.storer.Write(storeCtx, Checkpoint{
					GraphId:      rt.GraphId,
					ThreadId:     rt.ThreadId,
					RunId:        rt.RunId,
					CheckpointId: checkpointId,
					Status:       rt.Status,
					State:        state,
					Shared:       shared,
				})
				writeDuration = time.Since(writeStarted)
			}
			storeData := map[string]*objects.Value{
				"success":        objects.NewValue(err == nil),
				"stateBytes":     objects.NewValue(len(state)),
				"sharedBytes":    objects.NewValue(len(shared)),
				"encodeDuration": objects.NewValue(encodeDuration.String()),
				"writeDuration":  objects.NewValue(writeDuration.String()),
			}
			if err != nil {
				rt.CheckpointId = ""
				storeData["errMsg"] = objects.NewValue(err.Error())
				if checkpointPolicy != nil && checkpointPolicy.FailureMode == CheckpointStrict && (rt.ctx == nil || rt.ctx.Err() == nil) {
					status = RuntimeStatusFailed
					reason = fmt.Sprintf("checkpoint write failed: %v", err)
					rt.rwLock.Lock()
					rt.Status = StatusFailed
					rt.rwLock.Unlock()
				}
			} else {
				storeData["checkpointId"] = objects.NewValue(checkpointId)
			}
			rt.internalEvent(Event{Name: StoreEvent, Data: storeData})
		}
		// context可能在checkpoint I/O期间取消，先回到稳定态保存canceled现场，不再进入下一轮调度。
		// The context may be canceled during checkpoint I/O. Return to a stable state, store the canceled site, and do not enter another scheduling round.
		if status == RuntimeStatusRunning && rt.ctx != nil && rt.ctx.Err() != nil {
			status = RuntimeStatusCanceled
			reason = rt.ctx.Err().Error()
			executed = true
			continue
		}
		switch status {
		case RuntimeStatusNodeFailed:
			reason = "some nodes raise error"
			data := make(map[string]*objects.Value)
			for _, t := range rt.Tasks() {
				if t == nil || t.Response == nil {
					continue
				}
				switch t.Response.Code {
				case taskSubGraphNodeFailedCode:
					maps.Copy(data, t.Response.Output)
				case taskFailedCode, taskSubGraphRuntimeFailedCode:
					event := rt.buildTaskEvent(nil, t, Event{})
					stage := ""
					if t.Progress != nil {
						stage = t.Progress.Stage
					}
					data[t.Id] = objects.NewValue(map[string]*objects.Value{
						"opId":     objects.NewValue(t.OpId),
						"executor": event.Meta["_executor"],
						"message":  objects.NewValue(t.Response.Err),
						"stage":    objects.NewValue(stage),
					})
				}
			}
			rt.internalEvent(Event{Name: NodeErrEvent, Data: data})
		case RuntimeStatusSuspended:
			data := make(map[string]*objects.Value)
			for _, t := range rt.Tasks() {
				if t == nil || t.Response == nil {
					continue
				}
				switch t.Response.Code {
				case taskSubGraphSuspendedCode:
					maps.Copy(data, t.Response.Output)
				case taskSubGraphIdleCode, taskSuspendedCode:
					event := rt.buildTaskEvent(nil, t, Event{})
					stage := ""
					if t.Progress != nil {
						stage = t.Progress.Stage
					}
					resume := "input"
					if t.Response.Code == taskSubGraphIdleCode {
						resume = "mails"
					}
					data[t.Id] = objects.NewValue(map[string]*objects.Value{
						"opId":     objects.NewValue(t.OpId),
						"executor": event.Meta["_executor"],
						"message":  objects.NewValue(t.Response.Output),
						"stage":    objects.NewValue(stage),
						"resume":   objects.NewValue(resume),
					})
				}
			}
			rt.internalEvent(Event{Name: SuspendEvent, Data: data})
		case RuntimeStatusIdle:
			data := make(map[string]*objects.Value)
			for _, fr := range rt.frames() {
				if fr == nil {
					continue
				}
				var types []string
				seen := map[string]struct{}{}
				for _, t := range fr.Lobby {
					if t == nil {
						continue
					}
					for _, typ := range t.MailNeeds {
						if _, ok := seen[typ]; ok {
							continue
						}
						seen[typ] = struct{}{}
						types = append(types, typ)
					}
				}
				if types == nil {
					continue
				}
				data[fr.Id] = objects.NewValue(types)
			}
			rt.internalEvent(Event{Name: IdleEvent, Data: data})
		case RuntimeStatusCanceled:
			rt.internalEvent(Event{Name: CancelEvent, Data: map[string]*objects.Value{"reason": objects.NewValue(reason)}})
		case RuntimeStatusFailed:
			rt.internalEvent(Event{Name: ErrEvent, Data: map[string]*objects.Value{"errMsg": objects.NewValue(reason)}})
		}
		if status != RuntimeStatusRunning {
			rt.internalEvent(Event{Name: EofEvent, Data: map[string]*objects.Value{"status": objects.NewValue(status), "reason": objects.NewValue(reason)}})
			break
		}

		completeList, failList, suspendList, pause, canceled, ran := rt.drainTasks()
		rt.rwLock.Lock()
		if ran {
			rt.StepCount++
			executed = true
		}
		if canceled {
			status = RuntimeStatusCanceled
			reason = rt.ctx.Err().Error()
			rt.cancelFrames(reason)
		} else {
			rt.commitResults(completeList.Value())
			rt.stageCommands(completeList.Value())
			globalFailures := rt.settleAsyncFailures(failList.Value())
			suspended := slices.DeleteFunc(slices.Clone(suspendList.Value()), func(t *task) bool {
				if t == nil {
					return true
				}
				fr := rt.frameById(t.FrameId)
				if fr == nil {
					delete(rt.State.Buffers[t.FrameId], t.Id)
					if len(rt.State.Buffers[t.FrameId]) == 0 {
						delete(rt.State.Buffers, t.FrameId)
					}
					return true
				}
				return fr.Status == StatusFailed
			})
			if len(globalFailures) > 0 {
				status = RuntimeStatusNodeFailed
				failedFrames := make(map[string]struct{})
				// 当前批次已由settleFrameTasks清空；失败frame只回填失败task。
				// The current batch was cleared by settleFrameTasks. A failed frame is filled back with only its failed tasks.
				for _, t := range globalFailures {
					if fr := rt.frameById(t.FrameId); fr != nil {
						failedFrames[fr.Id] = struct{}{}
						fr.Tasks = append(fr.Tasks, t)
						fr.taskState.Store(int32(frameTaskReady))
					}
				}
				// 其他frame的suspend仍是独立恢复点；async失败scope中的task已在上方过滤。
				// A suspend in another frame is still an independent resume point. Tasks inside an async failure scope were filtered above.
				for _, t := range suspended {
					fr := rt.frameById(t.FrameId)
					if fr == nil {
						continue
					}
					if _, failed := failedFrames[fr.Id]; failed {
						delete(rt.State.Buffers[t.FrameId], t.Id)
						if len(rt.State.Buffers[t.FrameId]) == 0 {
							delete(rt.State.Buffers, t.FrameId)
						}
						continue
					}
					fr.Status = StatusSuspended
					fr.Tasks = append(fr.Tasks, t)
					fr.taskState.Store(int32(frameTaskReady))
				}
			} else {
				// 节点suspend只冻结所属frame；已提交的output、Resolved和其他执行现场保持可恢复。
				// A node suspend freezes only its frame. Committed output, Resolved, and the rest of the execution site remain recoverable.
				for _, t := range suspended {
					fr := rt.frameById(t.FrameId)
					fr.Status = StatusSuspended
					fr.Tasks = append(fr.Tasks, t)
					fr.taskState.Store(int32(frameTaskReady))
				}
				rt.settleFrames()
				rt.fillTasks()
				if !rt.runnable() {
					status = RuntimeStatusFailed
					reason = "not end but no next node to run"
					mainFrame := rt.mainFrame()
					active := rt.active()
					switch {
					case active || rt.hasQueuedTasks():
						status = RuntimeStatusRunning
						reason = ""
					case rt.hasSuspendedFrames():
						// 没有active/runnable工作时，suspend优先于仅在等待后代或Promise的running frame。
						// When nothing is active or runnable, suspend takes priority over a running frame that is only waiting for descendants or Promises.
						status = RuntimeStatusSuspended
						reason = ""
					case rt.hasIdleTasks():
						status = RuntimeStatusIdle
						reason = "idle"
					case mainFrame != nil && len(mainFrame.Resolved) > 0 && mainFrame.Resolved[len(mainFrame.Resolved)-1] == END:
						mainFrame.Status = StatusCompleted
						rt.releaseFrame(mainFrame)
						status = RuntimeStatusCompleted
						reason = ""
					}
				}
				if pause && status == RuntimeStatusRunning {
					status = RuntimeStatusSuspended
				}
			}
		}
		// 在释放调度写锁前同步终态，外部shared写入不能观察到过期的running状态。
		// Synchronize the terminal status before releasing the scheduling write lock, so an external shared write cannot observe a stale running status.
		switch status {
		case RuntimeStatusCompleted:
			rt.Status = StatusCompleted
		case RuntimeStatusSuspended:
			rt.Status = StatusSuspended
		case RuntimeStatusIdle:
			rt.Status = StatusIdle
		case RuntimeStatusCanceled:
			rt.Status = StatusCanceled
		case RuntimeStatusRunning:
			rt.Status = StatusRunning
		default:
			rt.Status = StatusFailed
		}
		rt.rwLock.Unlock()
	}
	return
}

// drive之前做合法性检查和准备工作
// Validate and prepare before drive.
func (rt *runtime) prepare(input map[string]*objects.Value, mails []Mail) error {
	if rt.initErr != nil {
		return rt.initErr
	}
	if rt.storer != nil && rt.slot != nil {
		sysCfg, _ := rt.slot.Load(SysName).(SysConfig)
		if policy := sysCfg.CheckpointPolicy; policy != nil {
			switch policy.FailureMode {
			case "", CheckpointBestEffort, CheckpointStrict:
			default:
				return fmt.Errorf("unsupported checkpoint failure mode: %s", policy.FailureMode)
			}
		}
	}
	if rt.graph == nil || rt.graph.nodes == nil || rt.State == nil || rt.State.Meta == nil || rt.State.Frames == nil || !rt.hasTasks() {
		return fmt.Errorf("invalid runtime")
	}
	if rt.mainFrame() == nil {
		return fmt.Errorf("frame state inconsistent")
	}
	tasks := rt.Tasks()
	for _, t := range tasks {
		if t == nil || t.Request == nil || rt.frameById(t.FrameId) == nil {
			return fmt.Errorf("frame state inconsistent")
		}
		if t.Id == "" || t.OpId == "" {
			return fmt.Errorf("task identity is incomplete")
		}
	}
	for i, fr := range rt.frames() {
		if fr == nil || fr.ctx == nil || rt.State.FramePos[fr.Id] != i {
			return fmt.Errorf("frame state inconsistent")
		}
		for _, childId := range fr.Awaiting {
			child := rt.frameById(childId)
			if child == nil || child.ParentId != fr.Id {
				return fmt.Errorf("frame state inconsistent")
			}
		}
	}
	if len(tasks) == 1 && tasks[0].Request.Target == START {
		tasks[0].Inputs = []inputEntry{{Source: SysName, Payload: input}}
	}
	if len(mails) > 0 {
		if rt.State.Mails == nil {
			rt.State.Mails = map[string][]Mail{}
		}
		rt.State.Mails[MainFrameId] = append(rt.State.Mails[MainFrameId], mails...)
	}
	return nil
}

func (rt *runtime) init(parent *runtime, graph *Graph, eventPipe *objects.Pipe[Event], pauseFlag *atomic.Bool, slot *objects.Map[string, any], storer Storer, threadId, checkpointId string, meta map[string]*objects.Value, resumeInput map[string]map[string]*objects.Value, resumeMails map[string][]Mail) {
	rt.parent = parent
	if rt.ctx == nil {
		if parent != nil {
			rt.ctx = parent.ctx
			rt.cancel = nil
		} else {
			rt.ctx, rt.cancel = context.WithCancel(context.Background())
		}
	}
	rt.graph = graph
	rt.eventPipe = eventPipe
	rt.pauseFlag = pauseFlag
	rt.wakeChan = make(chan struct{}, 1)
	rt.storer = storer
	rt.slot = slot
	rt.taskPermits = nil
	if parent != nil {
		rt.taskPermits = parent.taskPermits
	} else if slot != nil {
		sysCfg, _ := slot.Load(SysName).(SysConfig)
		policy := sysCfg.ExecutionPolicy
		if policy != nil && policy.MaxParallelCount > 0 {
			rt.taskPermits = make(chan struct{}, int(policy.MaxParallelCount))
		}
	}
	rt.initErr = nil
	if storer != nil {
		rt.initErr = rt.loadCheckpoint(threadId, checkpointId)
		if rt.initErr != nil {
			// 初始化失败只保留事件上报所需的最小状态。
			// An initialization failure keeps only the minimum state needed to report the event.
			rt.reset(nil)
			rt.ThreadId = threadId
			return
		}
		// 调用方没写 threadId 时，沿用检查点里的。检查点也没有则新生成一个，不用图 id。
		// When the caller omits threadId, keep the checkpoint's. If the checkpoint has none either, generate one. The graph id is not used.
		if threadId == "" {
			threadId = rt.ThreadId
			if threadId == "" {
				threadId = uuid.NewString()
			}
		}
	} else if rt.Status == StatusPending {
		rt.reset(nil)
	}
	rt.GraphId = graph.id
	rt.ThreadId = threadId
	maps.Copy(rt.State.Meta, meta)
	rt.initFrameContexts()
	rt.attachResume(resumeInput, resumeMails)
	rt.promoteResume()
}
