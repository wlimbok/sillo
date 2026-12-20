package graph

import (
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

// command 是进入 frame 调度层的命令；普通命令来自 graph edge。
// A command enters the frame scheduler. Ordinary commands come from graph edges.
type command struct {
	Route
	// 发起命令的 task id；系统命令没有源 task 时使用新 id。
	// Task id that issued the command. A system command with no source task uses a new id.
	TaskId string
	// 命令产生时所在 frame id；Payload 只能读取这个 frame 的 output。
	// Frame id where the command was created. Payload can read only that frame's output.
	FrameId string
	// 发起命令的节点名，也是 Payload 在目标输入里的来源 author；系统命令为空。
	// Node that issued the command, and the payload's source author in the target input. Empty for a system command.
	Author string
	// 生成该命令的边类型：COMMONEDGE/CONDITIONEDGE；系统命令为0。
	// Edge type that created the command: COMMONEDGE or CONDITIONEDGE. A system command uses 0.
	EdgeFlag int
	// As 非空时标识本次赋值；同名 As 后续重绑后，旧执行结果不能覆盖新值。
	// When As is non-empty, it identifies this assignment. After the same As is bound again, an old result cannot overwrite the new value.
	PromiseId string
}

type report struct {
	// 1完成；2当前task suspend；22子图suspend；23子图idle；500执行失败；501子图节点失败；502子图runtime失败。
	// 1 completed; 2 current task suspended; 22 subgraph suspended; 23 subgraph idle; 500 execution failed; 501 subgraph node failed; 502 subgraph runtime failed.
	code   int
	output map[string]*objects.Value
	// 仅 router 返回的动态 command；common edge command 由 runtime 补齐。
	// Only dynamic commands returned by the router. Common-edge commands are added by the runtime.
	commands []command
	// executor返回时已确认的下一阶段现场，由调度层整体写入task。
	// The next-stage site confirmed when the executor returns. The scheduler writes it into the task as a whole.
	progress *taskProgress
	err      error
}

type request struct {
	// 本次 task 要执行的节点名。
	// Node name this task executes.
	Target string
	// 已按 Inputs 的确定顺序应用 keymap 后生成的节点输入。
	// Node input produced by applying keymaps in the determined Inputs order.
	Input map[string]*objects.Value
	// 本次执行交给子runtime的mail。不进checkpoint。
	// Mail given to the nested runtime for this execution. It is not stored in the checkpoint.
	Mails []Mail `json:"-"`
}

type response struct {
	// 1完成；2当前task suspend；22子图suspend；23子图idle；499取消；500执行失败；501子图节点失败；502子图runtime失败。
	// 1 completed; 2 current task suspended; 22 subgraph suspended; 23 subgraph idle; 499 canceled; 500 execution failed; 501 subgraph node failed; 502 subgraph runtime failed.
	Code int
	// 成功output、suspend payload或子图错误详情。
	// Successful output, suspend payload, or subgraph error detail.
	Output map[string]*objects.Value
	// 失败、suspend或取消原因，事件输出使用。
	// Failure, suspend, or cancel reason, used by event output.
	Err string
}

type inputEntry struct {
	// 输入来源节点名；用于 keymap 查找和事件/debug 定位。
	// Input source node name, used for keymap lookup and event or debug location.
	Source string
	// 该来源贡献的一段 payload；同 source 多段 payload 仍按 Inputs 顺序处理。
	// One payload contributed by this source. Several payloads from the same source are still processed in Inputs order.
	Payload map[string]*objects.Value
}

// taskProgress 保存已确认的Router阶段边界；字段内容创建后只读，retry直接转移所有权。
// taskProgress stores the confirmed Router-stage boundary. Its contents are read-only after creation, and retry transfers ownership directly.
type taskProgress struct {
	Stage string
	// actor已确认的output，也是Router阶段输入。
	// Output confirmed by the actor, also the Router stage input.
	Output map[string]*objects.Value
	// Router入口或suspend点的task cache快照。
	// Task cache snapshot at Router entry or at the suspend point.
	Buffer map[string]*objects.Value
}

// task 是一次节点执行attempt；Epoch标识同一逻辑执行链中的代次。
// A task is one node-execution attempt. Epoch identifies the generation in the same logical execution chain.
type task struct {
	Id string
	// 同一逻辑执行在retry和checkpoint恢复中保持不变；Id只标识当前attempt。
	// The same logical execution stays unchanged across retry and checkpoint resume. Id identifies only the current attempt.
	OpId    string
	FrameId string
	// 同一逻辑执行链中的task代次；首次为0，创建后继task时递增。
	// Task generation in one logical execution chain. The first is 0, and creating a successor increments it.
	Epoch uint
	// TakeMails 等待中的 mail type。非空只表示这个 task 在等这些 type，不表示批次状态。
	// Mail types this task is waiting for. A non-empty value only means the task is waiting for those types, not a batch state.
	MailNeeds []string
	// task最早可调度时间；零值表示立即可执行。重试放回执行时清掉。Sleep 写下的时间留到那一次调用返回。
	// Earliest time this task may be scheduled. The zero value means it can run immediately. A retry clears it when the attempt starts. A time written by Sleep stays until that call returns.
	ReadyAt time.Time
	// SleepMark 的低 32 位是这一次进入里的调用序号，高 32 位是当前 progress 阶段里已经返回的次数。
	// 停住时低位是 0。actor 的次数不带进 Router。新 attempt 从 0 开始，不从重试前的 task 继承。
	// The low 32 bits of SleepMark are the call index in this entry. The high 32 bits are how many Sleep calls have returned in the current progress stage.
	// The low bits are 0 while parked. The actor count does not carry into the Router. A new attempt starts at 0 and does not inherit the count from the task before retry.
	SleepMark int64
	// 本次 task 由哪些 command 触发；执行前 guard 用它检查 ordinary 同批冲突。
	// Commands that triggered this task. The pre-execution guard uses them to detect ordinary same-batch conflicts.
	SrcCmds []command
	// 本次 task 完成后由 router 返回的 command，stage 时跟 common edge command 一起落入 frame。
	// Commands returned by the router after this task completes. At stage time they enter the frame together with common-edge commands.
	ResCmds []command
	// 已排好序但尚未写入 Request.Input 的输入片段；同一source的command payload优先于frame output。
	// Ordered input fragments not yet written to Request.Input. A command payload from the same source takes priority over frame output.
	Inputs   []inputEntry
	Request  *request
	Response *response
	// Router失败时保留已完成阶段，retry与failed checkpoint从Router阶段继续。
	// A Router failure keeps the completed stage. Retry and a failed checkpoint continue from the Router stage.
	Progress *taskProgress
	// Graph节点suspend、idle或失败时保留子runtime，重入后继续同一个子图现场。
	// When a Graph node suspends, goes idle, or fails, its nested runtime is kept and reentry continues the same subgraph site.
	SubRt *runtime
	// Key 是原 Response.Code；Val 是外部 resume 注入的新输入或 resume value。
	// Key is the original Response.Code. Val is the new input or resume value injected by an external resume.
	resumeInput *objects.KVS[int, map[string]*objects.Value]
	// 这次Launch交给该Graph task子runtime的mail。不进checkpoint。
	// Mail given to this Graph task's nested runtime for this Launch. It is not stored in the checkpoint.
	resumeMails []Mail
	// 这次执行的 context。超时或取消后不再允许写 runtime。不进 checkpoint。
	// This attempt's context. After timeout or cancellation it no longer allows writes to the runtime. It is not stored in the checkpoint.
	ctx context.Context
}

type suspendMsg map[string]*objects.Value

type idleSignal struct{}

// sleepSignal 表示当前 task 已经写好 ReadyAt。settle 时进入 Queue，不进 Lobby。
// sleepSignal means the current task has ReadyAt set. Settle puts it on the Queue, not the Lobby.
type sleepSignal struct{}

var errTaskInactive = errors.New("task is not active")

func (rt *runtime) taskActive(t *task) bool {
	if t == nil || (rt.ctx != nil && rt.ctx.Err() != nil) || (t.ctx != nil && t.ctx.Err() != nil) {
		return false
	}
	fr := rt.frameById(t.FrameId)
	return fr != nil && fr.ctx != nil && fr.ctx.Err() == nil
}

func (rt *runtime) suspend(t *task, msg map[string]*objects.Value) {
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if !rt.taskActive(t) || rt.Status != StatusRunning {
		return
	}
	panic(suspendMsg(msg))
}

const (
	sleepStepBits       = 32
	sleepStepMask int64 = 1<<sleepStepBits - 1
)

// sleep 按这一次进入里的调用次序返回。第几次由 Sleep 自己数，阶段就是 task 的 progress。
// sleep returns calls in order for this entry. Sleep counts the calls itself. The stage is the task progress.
// 已经返回的调用直接返回。上次停住的调用在 ReadyAt 到点后返回，并清掉 ReadyAt。
// A call that already returned returns immediately. The call that parked returns once ReadyAt is due, and clears ReadyAt.
// duration 小于等于 0 时不停住，并算作已经返回。停住时把这一次进入的序号清掉，下次进入从 1 再数。新 attempt 不继承已经返回的次数。
// A duration that is not positive does not park, and counts as returned. Parking clears this entry's index so the next entry starts at 1. A new attempt does not inherit the returned count.
func (rt *runtime) sleep(t *task, d time.Duration) {
	if rt == nil || t == nil {
		return
	}
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if rt.State == nil || !rt.taskActive(t) || rt.Status != StatusRunning {
		return
	}
	step := (t.SleepMark & sleepStepMask) + 1
	done := t.SleepMark >> sleepStepBits
	if step <= done {
		t.SleepMark = done<<sleepStepBits | step
		return
	}
	if !t.ReadyAt.IsZero() {
		if t.ReadyAt.After(time.Now()) {
			t.SleepMark = done << sleepStepBits
			panic(sleepSignal{})
		}
		t.ReadyAt = time.Time{}
		t.SleepMark = step<<sleepStepBits | step
		return
	}
	if d <= 0 {
		t.SleepMark = step<<sleepStepBits | step
		return
	}
	t.ReadyAt = time.Now().Add(d).UTC()
	t.SleepMark = done << sleepStepBits
	panic(sleepSignal{})
}

func (rt *runtime) resumeValue(t *task) map[string]*objects.Value {
	if t == nil || t.resumeInput == nil || t.resumeInput.Key != taskSuspendedCode {
		return nil
	}
	return maps.Clone(t.resumeInput.Val)
}

const (
	taskCompletedCode             = 1
	taskSuspendedCode             = 2
	taskIdleCode                  = 3
	taskSleepCode                 = 4
	taskSubGraphSuspendedCode     = 22
	taskSubGraphIdleCode          = 23
	taskCanceledCode              = 499
	taskFailedCode                = 500
	taskSubGraphNodeFailedCode    = 501
	taskSubGraphRuntimeFailedCode = 502
)

const defaultTaskDuration = 5 * time.Minute

var minimumTaskDuration = 30 * time.Second

func taskDuration(configured time.Duration) time.Duration {
	if configured == 0 {
		return defaultTaskDuration
	}
	if configured < minimumTaskDuration {
		return minimumTaskDuration
	}
	return configured
}

func (rt *runtime) Tasks() []*task {
	if rt.State == nil {
		return nil
	}
	tasks := []*task{}
	for _, fr := range rt.frames() {
		if fr != nil {
			tasks = append(tasks, fr.Tasks...)
			tasks = append(tasks, fr.Queue...)
		}
	}
	return tasks
}

func (rt *runtime) hasTasks() bool {
	if rt.State == nil {
		return false
	}
	for _, fr := range rt.frames() {
		if fr != nil && (len(fr.Tasks) > 0 || len(fr.Queue) > 0 || len(fr.Lobby) > 0) {
			return true
		}
	}
	return false
}

func (rt *runtime) drainFrameTasks(fr *frame) {
	frameCtx := fr.ctx
	wg := sync.WaitGroup{}
	tasks := fr.Tasks
	for _, t := range tasks {
		t.Response = &response{}
		if t.Request != nil && len(t.resumeMails) > 0 {
			t.Request.Mails = slices.Clone(t.resumeMails)
		}
		if t.resumeInput == nil || t.resumeInput.Key == taskSuspendedCode {
			if err := rt.buildTaskBody(t); err != nil {
				t.Response.Code = taskFailedCode
				t.Response.Err = err.Error()
				if !slices.Contains([]string{START, END}, t.Request.Target) {
					rt.internalEvent(rt.buildTaskEvent(fr, t, Event{Name: TaskStartEvent, Data: map[string]*objects.Value{
						"input": objects.NewValue(t.Request.Input),
					}}))
					rt.internalEvent(rt.buildTaskEvent(fr, t, Event{Name: TaskEndEvent, Data: map[string]*objects.Value{
						"output": objects.NewValue(nil),
						"err":    objects.NewValue(t.Response.Err),
					}}))
				}
				t.resumeInput = nil
				continue
			}
		} else {
			// failed ResumeInput替换当前恢复阶段的输入，但不倒退已经完成的阶段。
			// ResumeInput for a failure replaces the input of the current resume stage and does not move a completed stage backward.
			switch {
			case t.Progress == nil:
				t.Request.Input = t.resumeInput.Val
			case t.Progress.Stage == taskProgressRouter:
				t.Progress = &taskProgress{
					Stage:  taskProgressRouter,
					Output: t.resumeInput.Val,
					Buffer: t.Progress.Buffer,
				}
			}
		}
		_, isSubGraph := rt.graph.nodes[t.Request.Target].actor.(*Graph)
		releasePermit := func() {}
		if !isSubGraph && rt.taskPermits != nil {
			select {
			case rt.taskPermits <- struct{}{}:
				releasePermit = func() { <-rt.taskPermits }
			case <-frameCtx.Done():
				t.Response.Code = taskCanceledCode
				t.Response.Err = frameCtx.Err().Error()
				continue
			}
		}
		if err := frameCtx.Err(); err != nil {
			releasePermit()
			t.Response.Code = taskCanceledCode
			t.Response.Err = err.Error()
			continue
		}
		sp := &spirit{
			rt:    rt,
			task:  t,
			frame: fr,
		}
		wg.Add(1)
		// 每个task wrapper独立并发；同frame只在下方wg.Wait形成批次屏障。
		// Each task wrapper runs concurrently. A frame forms its batch barrier only at the wg.Wait below.
		go func() {
			defer func() {
				if v := recover(); v != nil {
					log.Printf("--------graph drive step panic------\n\n%v", v)
				}
				// ResumeInput只对本次实际执行有效；再次suspend必须等待新的恢复输入，失败task可沿用当前Request.Input恢复。
				// ResumeInput applies only to this actual execution. Suspending again must wait for new resume input. A failed task may resume with the current Request.Input.
				t.resumeInput = nil
				t.resumeMails = nil
				wg.Done()
				releasePermit()
			}()
			if !slices.Contains([]string{START, END}, t.Request.Target) {
				sp.rt.createBuffer(sp.task)
				rt.internalEvent(rt.buildTaskEvent(fr, t, Event{Name: TaskStartEvent, Data: map[string]*objects.Value{
					"input": objects.NewValue(t.Request.Input),
				}}))
			}
			rpt := rt.graph.nodes[t.Request.Target].exec(frameCtx, sp)
			// executor独占actor、Router、timeout和局部Progress；调度层只采纳这一份最终report。
			// The executor exclusively owns the actor, Router, timeout, and local Progress. The scheduler accepts only this final report.
			t.ResCmds = nil
			t.Progress = rpt.progress
			t.Response.Code = rpt.code
			t.Response.Output = rpt.output
			t.Response.Err = ""
			if rpt.err != nil {
				t.Response.Err = rpt.err.Error()
			}
			if rpt.code == taskCompletedCode {
				t.ResCmds = rpt.commands
			}
			if t.Response.Code == taskCompletedCode {
				t.Progress = nil
			}
			if !slices.Contains([]int{taskSuspendedCode, taskSubGraphSuspendedCode, taskSubGraphIdleCode, taskIdleCode, taskSleepCode}, t.Response.Code) && !slices.Contains([]string{START, END}, t.Request.Target) {
				sp.rt.releaseBuffer(sp.task)
				output := t.Response.Output
				if t.Response.Code != taskCompletedCode {
					output = nil
				}
				rt.internalEvent(rt.buildTaskEvent(fr, t, Event{Name: TaskEndEvent, Data: map[string]*objects.Value{
					"output": objects.NewValue(output),
					"err":    objects.NewValue(t.Response.Err),
				}}))
			}
		}()
	}
	wg.Wait()
}

func (rt *runtime) settleFrameTasks(fr *frame) (*objects.Slice[*task], *objects.Slice[*task], *objects.Slice[*task]) {
	completeList := objects.NewSlice[*task]()
	failList := objects.NewSlice[*task]()
	suspendList := objects.NewSlice[*task]()
	if fr.taskState.Load() != frameTaskDone {
		return completeList, failList, suspendList
	}
	for _, t := range fr.Tasks {
		switch t.Response.Code {
		case taskIdleCode:
			fr.Lobby = append(fr.Lobby, t)
		case taskSleepCode:
			// 时间未到的 Sleep 留在 Queue。到点后 fillTasks 放回同一次 task，不新开 attempt。
			// A sleep that is not yet due stays on the Queue. When it is due, fillTasks returns the same task and does not start a new attempt.
			fr.Queue = append(fr.Queue, t)
		case taskSubGraphIdleCode, taskSubGraphSuspendedCode, taskSuspendedCode:
			suspendList.Push(t)
		case taskFailedCode, taskSubGraphNodeFailedCode, taskSubGraphRuntimeFailedCode:
			if next := rt.buildRetryTask(t); next != nil {
				policy := rt.graph.retryPolicy(t.Request.Target)
				progressStage := ""
				if next.Progress != nil {
					progressStage = next.Progress.Stage
				}
				rt.internalEvent(rt.buildTaskEvent(fr, t, Event{Name: RetryEvent, Data: map[string]*objects.Value{
					"nextTaskId":  objects.NewValue(next.Id),
					"attempt":     objects.NewValue(next.Epoch),
					"maxAttempts": objects.NewValue(policy.MaxAttempts),
					"stage":       objects.NewValue(progressStage),
					"error":       objects.NewValue(t.Response.Err),
					"delay":       objects.NewValue(retryDelay(policy.Backoff, next.Epoch).String()),
					"availableAt": objects.NewValue(next.ReadyAt.Format(time.RFC3339Nano)),
				}}))
				fr.Queue = append(fr.Queue, next)
			} else {
				failList.Push(t)
			}
		case taskCompletedCode:
			completeList.Push(t)
		}
	}
	fr.Tasks = nil
	fr.taskState.Store(int32(frameTaskEmpty))
	return completeList, failList, suspendList
}

func (rt *runtime) buildTaskBody(t *task) error {
	if t.Request.Input != nil {
		return nil
	}
	t.Request.Input = make(map[string]*objects.Value)
	target := rt.graph.nodes[t.Request.Target]
	for _, input := range t.Inputs {
		keymap := target.kmaps[input.Source]
		for _, sourceKey := range sortedKeys(input.Payload) {
			value := input.Payload[sourceKey]
			key := sourceKey
			if targetKey, mapped := keymap[sourceKey]; mapped {
				if targetKey == "" {
					continue
				}
				key = targetKey
			}
			t.Request.Input[key] = value
		}
	}
	return nil
}
