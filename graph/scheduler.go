package graph

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/wlimbok/sillo/internal/objects"
)

func (rt *runtime) active() bool {
	for _, fr := range rt.frames() {
		state := fr.taskState.Load()
		if state == frameTaskActive || state == frameTaskDone {
			return true
		}
	}
	return false
}

func (rt *runtime) runnable() bool {
	for _, fr := range rt.frames() {
		if fr != nil && fr.Status == StatusRunning && fr.taskState.Load() == frameTaskReady {
			return true
		}
	}
	return false
}

func (rt *runtime) hasLiveAsync() bool {
	for _, fr := range rt.frames() {
		if fr != nil && fr.Async && fr.Status == StatusRunning {
			return true
		}
	}
	return false
}

func (rt *runtime) hasSuspendedFrames() bool {
	for _, fr := range rt.frames() {
		if fr != nil && fr.Status == StatusSuspended {
			return true
		}
	}
	return false
}

// shouldWait 只让局部async失败等待其子树；graph级失败和run级pause等待整个runtime。
// shouldWait makes only a local async failure wait for its subtree. A graph-level failure and a run-level pause wait for the whole runtime.
func (rt *runtime) shouldWait(failed []*task, pause bool) bool {
	if pause {
		return rt.active()
	}
	boundaries := make(map[string]struct{})
	for _, t := range failed {
		if t == nil {
			continue
		}
		boundary := rt.nearestAsyncFrame(rt.frameById(t.FrameId))
		// 没有async边界的失败会结束Run，必须等待所有已开始的task停止写状态。
		// A failure with no async boundary ends the Run, so every started task must stop writing state first.
		if boundary == nil {
			return rt.active()
		}
		boundaries[boundary.Id] = struct{}{}
	}
	for boundaryId := range boundaries {
		boundary := rt.frameById(boundaryId)
		for ancestorId := range boundaries {
			if boundaryId != ancestorId && rt.inScope(boundary, ancestorId) {
				// 祖先失败作用域已经覆盖当前作用域，等待时只保留最外层清理根。
				// An ancestor failure scope already covers this scope. While waiting, keep only the outermost cleanup root.
				delete(boundaries, boundaryId)
				break
			}
		}
	}
	// 失败作用域内仍有active或尚未settle的done frame时不能清理该作用域。
	// A failure scope cannot be cleaned up while it still has an active frame or a done frame that has not been settled.
	for _, fr := range rt.frames() {
		if fr == nil {
			continue
		}
		state := fr.taskState.Load()
		if state != frameTaskActive && state != frameTaskDone {
			continue
		}
		for boundaryId := range boundaries {
			if rt.inScope(fr, boundaryId) {
				return true
			}
		}
	}
	return false
}

// cancelAsyncFailureScopes只发送协作取消信号；frame终态、Promise失败和现场清理仍由settleAsyncFailures统一提交。
// cancelAsyncFailureScopes only sends a cooperative cancel signal. Frame terminal status, Promise failure, and site cleanup are committed together by settleAsyncFailures.
func (rt *runtime) cancelAsyncFailureScopes(tasks []*task) {
	canceled := make(map[string]struct{})
	for _, t := range tasks {
		if t == nil {
			continue
		}
		boundary := rt.nearestAsyncFrame(rt.frameById(t.FrameId))
		if boundary == nil || boundary.cancel == nil {
			continue
		}
		if _, exists := canceled[boundary.Id]; exists {
			continue
		}
		canceled[boundary.Id] = struct{}{}
		boundary.cancel()
	}
}

// settleAsyncFailures 在最近的 async frame 边界收敛节点失败；不属于 async 子树的失败仍交给 graph 级失败流程。
// settleAsyncFailures converges a node failure at the nearest async frame boundary. A failure outside an async subtree still uses the graph-level failure flow.
func (rt *runtime) settleAsyncFailures(tasks []*task) []*task {
	global := make([]*task, 0, len(tasks))
	groups := make(map[string][]*task)
	order := make([]string, 0)
	// 同一async边界可能同时收到多个后代失败，按首次出现顺序聚合为一个稳定错误。
	// One async boundary may receive several descendant failures at once. They are aggregated into one stable error in first-seen order.
	for _, t := range tasks {
		if t == nil {
			continue
		}
		boundary := rt.nearestAsyncFrame(rt.frameById(t.FrameId))
		if boundary == nil {
			// main和同步frame失败保留原task，由graph级checkpoint/resume继续处理。
			// A main or synchronous frame failure keeps the original task for graph-level checkpoint and resume.
			global = append(global, t)
			continue
		}
		if _, exists := groups[boundary.Id]; !exists {
			order = append(order, boundary.Id)
		}
		groups[boundary.Id] = append(groups[boundary.Id], t)
	}

	// 内层先收敛，外层随后只给仍在运行的后代补充祖先失败，不能覆盖更近的失败边界。
	// Inner scopes converge first. An outer scope then adds the ancestor failure only to descendants that are still running, and it must not cover a nearer failure boundary.
	slices.SortStableFunc(order, func(a, b string) int {
		return cmp.Compare(len(rt.frameById(b).Path), len(rt.frameById(a).Path))
	})
	for _, boundaryId := range order {
		boundary := rt.frameById(boundaryId)
		if boundary == nil {
			continue
		}
		var message strings.Builder
		message.WriteString("async frame ")
		message.WriteString(boundary.Id)
		message.WriteString(" failed")
		for _, t := range groups[boundaryId] {
			message.WriteString("\n  ")
			if t.Request != nil {
				message.WriteString(t.Request.Target)
			} else {
				message.WriteString("unknown node")
			}
			message.WriteString(": ")
			if t.Response != nil {
				message.WriteString(t.Response.Err)
			}
		}
		reason := message.String()
		boundary.Status = StatusFailed
		boundary.Error = reason

		parentId := boundary.ParentId
		alias := boundary.Trigger.As
		promiseId := boundary.Trigger.PromiseId
		// shouldWait已保证作用域内没有worker写状态，此处才能丢弃整棵失败子树的执行现场。
		// shouldWait has already guaranteed that no worker inside the scope is writing state, so the failed subtree's execution site can be discarded here.
		for _, fr := range rt.frames() {
			if fr == nil || !rt.inScope(fr, boundary.Id) {
				continue
			}
			if fr.Id != boundary.Id && slices.Contains([]int{StatusRunning, StatusSuspended}, fr.Status) {
				fr.Status = StatusFailed
				if fr.Error == "" {
					fr.Error = fmt.Sprintf("async ancestor frame %s failed", boundary.Id)
				}
			}
			rt.releaseFrame(fr)
		}
		// async触发不在parent.Awaiting中，通过失败Promise唤醒显式Await后继。
		// An async trigger is not in the parent's Awaiting list. A failed Promise wakes successors that explicitly Await it.
		if parent := rt.frameById(parentId); parent != nil {
			rt.failPromise(parent.Id, alias, promiseId, reason)
		}
	}
	return global
}

func (rt *runtime) drainTasks() (*objects.Slice[*task], *objects.Slice[*task], *objects.Slice[*task], bool, bool, bool) {
	completeList := objects.NewSlice[*task]()
	failList := objects.NewSlice[*task]()
	suspendList := objects.NewSlice[*task]()
	queued := false
	executed := false
	initialPass := true
	for {
		canceled := rt.ctx != nil && rt.ctx.Err() != nil
		frames := slices.Clone(rt.frames())
		slices.SortStableFunc(frames, func(a, b *frame) int {
			if len(a.Path) != len(b.Path) {
				return cmp.Compare(len(b.Path), len(a.Path))
			}
			return cmp.Compare(rt.State.FramePos[a.Id], rt.State.FramePos[b.Id])
		})
		for _, fr := range frames {
			if fr == nil || fr.Status != StatusRunning || len(fr.Tasks) == 0 {
				continue
			}
			completed := objects.NewSlice[*task]()
			failed := objects.NewSlice[*task]()
			suspended := objects.NewSlice[*task]()
			queueLen := len(fr.Queue)
			switch fr.taskState.Load() {
			case frameTaskDone:
				completed, failed, suspended = rt.settleFrameTasks(fr)
				executed = true
			case frameTaskReady:
				if canceled || !initialPass {
					continue
				}
				// idle、sleep、重试不进结果列表，但 task 已经执行，这一轮要计数。
				// Idle, sleep, and retry do not enter the result lists, but the task ran, so this round counts.
				executed = true
				fr.taskState.Store(int32(frameTaskActive))
				if fr.Async {
					go func() {
						rt.drainFrameTasks(fr)
						fr.taskState.Store(int32(frameTaskDone))
						rt.wake()
					}()
				} else {
					rt.drainFrameTasks(fr)
					fr.taskState.Store(int32(frameTaskDone))
					completed, failed, suspended = rt.settleFrameTasks(fr)
				}
			}
			if len(fr.Queue) > queueLen {
				queued = true
			}
			completeList.Push(completed.Value()...)
			failList.Push(failed.Value()...)
			suspendList.Push(suspended.Value()...)
		}

		rt.cancelAsyncFailureScopes(failList.Value())
		pause := rt.pauseFlag != nil && rt.pauseFlag.Load()
		canceled = rt.ctx != nil && rt.ctx.Err() != nil
		// 取消会等待全部runtime task wrapper归位；graph失败和run级pause沿用原等待范围。
		// Cancellation waits until every runtime task wrapper has returned. A graph failure and a run-level pause keep their original wait scope.
		wait := (canceled && rt.active()) || rt.shouldWait(failList.Value(), pause)
		waitOnce := initialPass && rt.active() && completeList.Len() == 0 && failList.Len() == 0 && suspendList.Len() == 0 && !rt.runnable()
		if !wait && !waitOnce {
			noResults := !queued && completeList.Len() == 0 && failList.Len() == 0 && suspendList.Len() == 0
			if availableAt := rt.nextQueuedAt(); noResults && !availableAt.IsZero() && !rt.runnable() && time.Now().Before(availableAt) {
				timer := time.NewTimer(time.Until(availableAt))
				select {
				case <-timer.C:
				case <-rt.wakeChan:
				case <-rt.ctx.Done():
				}
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				pause = rt.pauseFlag != nil && rt.pauseFlag.Load()
				canceled = rt.ctx != nil && rt.ctx.Err() != nil
			}
			return completeList, failList, suspendList, pause, canceled, executed
		}
		if canceled {
			<-rt.wakeChan
		} else {
			select {
			case <-rt.wakeChan:
			case <-rt.ctx.Done():
			}
		}
		// wake后只接收已归位结果；Ready task留给drive完成本轮提交后再统一执行。
		// After wake, only returned results are accepted. Ready tasks are left for drive to execute together after this round commits.
		initialPass = false
	}
}

// commitResults 只提交已完成 task 的 frame-local output 和 resolved 顺序；这里不做调度校验。
// commitResults commits only the frame-local output and resolved order of completed tasks. It does not validate scheduling here.
func (rt *runtime) commitResults(tasks []*task) {
	for _, t := range tasks {
		fr := rt.frameById(t.FrameId)
		if rt.State.Outputs[fr.Id] == nil {
			rt.State.Outputs[fr.Id] = make(map[string]map[string]*objects.Value)
		}
		rt.State.Outputs[fr.Id][t.Request.Target] = maps.Clone(t.Response.Output)
		fr.Resolved = slices.DeleteFunc(fr.Resolved, func(e string) bool { return e == t.Request.Target })
		fr.Resolved = append(fr.Resolved, t.Request.Target)
		for _, source := range t.SrcCmds {
			if source.As != "" && source.FrameId == t.FrameId {
				rt.settlePromise(source.FrameId, source.As, source.PromiseId, t.Response.Output)
			}
		}
	}
}

// stageCommands 提交完成task产生的command，并为执行期间新收到的mail生成下一批command。
// stageCommands commits commands produced by completed tasks and creates the next commands for mail received during execution.
func (rt *runtime) stageCommands(tasks []*task) {
	// command 顺序就是后续 input 写入优先级：同 task 先 common 后 router，不同 task 按settle后的稳定task顺序。
	// Command order is the later input write priority: within one task, common commands precede router commands; across tasks, the stable order after settle is used.
	commands := []command{}
	for _, t := range tasks {
		for _, target := range sortedKeys(rt.graph.nodes[t.Request.Target].edgeOut) {
			flag := rt.graph.nodes[t.Request.Target].edgeOut[target]
			if flag%10&COMMONEDGE == 0 {
				continue
			}
			commands = append(commands, command{
				TaskId:   t.Id,
				Author:   t.Request.Target,
				FrameId:  t.FrameId,
				EdgeFlag: COMMONEDGE,
				Route: Route{
					Target:  target,
					Payload: rt.frameOutput(t.FrameId, t.Request.Target),
				},
			})
		}
		for _, c := range t.ResCmds {
			c.TaskId = t.Id
			c.Author = t.Request.Target
			c.FrameId = t.FrameId
			flag, exist := rt.graph.nodes[c.Author].edgeOut[c.Target]
			c.EdgeFlag = CONDITIONEDGE
			if !exist || flag%10&CONDITIONEDGE == 0 {
				continue
			}
			if c.Payload == nil {
				c.Payload = rt.frameOutput(c.FrameId, c.Author)
			}
			c.Await = slices.Clone(c.Await)
			if c.As != "" {
				c.PromiseId = uuid.NewString()
				rt.registerPromise(c.FrameId, c.As, c.PromiseId)
			}
			commands = append(commands, c)
		}
	}
	// 所有command统一进入发起frame backlog；Await ready后再由fillTasks分类。
	// Every command enters the issuing frame's backlog. fillTasks classifies it after Await is ready.
	for _, c := range commands {
		fr := rt.frameById(c.FrameId)
		if fr == nil {
			continue
		}
		if fr.Backlog == nil {
			fr.Backlog = make(map[string][]command)
		}
		fr.Backlog[c.Target] = append(fr.Backlog[c.Target], c)
	}
}

// settleFrames 让 background frame 在无 backlog/awaiting/tasks 时自然完成。
// settleFrames lets a background frame complete naturally when it has no backlog, awaiting children, or tasks.
func (rt *runtime) settleFrames() {
	changed := true
	for changed {
		changed = false
		for _, fr := range rt.frames() {
			if fr.taskState.Load() != frameTaskEmpty {
				continue
			}
			if fr.Dock == START || fr.Status != StatusRunning {
				continue
			}
			if len(fr.Backlog) > 0 || len(fr.Awaiting) > 0 || len(fr.Tasks) > 0 || len(fr.Queue) > 0 || len(fr.Lobby) > 0 {
				continue
			}
			if parent := rt.frameById(fr.ParentId); parent != nil {
				if fr.Trigger.As != "" {
					var output map[string]*objects.Value
					if len(fr.Resolved) > 0 {
						output = rt.frameOutput(fr.Id, fr.Resolved[len(fr.Resolved)-1])
					}
					rt.settlePromise(parent.Id, fr.Trigger.As, fr.Trigger.PromiseId, output)
				}
				parent.Awaiting = slices.DeleteFunc(parent.Awaiting, func(id string) bool { return id == fr.Id })
				changed = true
			}
			fr.Status = StatusCompleted
			rt.releaseFrame(fr)
		}
	}
}

// frameNodePending 在runtime调度锁内判断frame是否已有同target的command、当前task或排队task。
// frameNodePending reports, under the runtime scheduling lock, whether the frame already has a command, current task, or queued task for the same target.
// 调用方必须已持有rt.rwLock；fillTasks运行在写锁内，这里不能重复加锁。
// The caller must already hold rt.rwLock. fillTasks runs under the write lock, so this must not lock again.
func (rt *runtime) frameNodePending(fr *frame, target string) bool {
	if rt == nil || fr == nil {
		return false
	}
	if _, exists := fr.Backlog[target]; exists {
		return true
	}
	matches := func(t *task) bool {
		return t != nil && t.FrameId == fr.Id && t.Request != nil && t.Request.Target == target
	}
	return slices.ContainsFunc(fr.Tasks, matches) || slices.ContainsFunc(fr.Queue, matches) || slices.ContainsFunc(fr.Lobby, matches)
}

// requiredDependencyMap 按当前frame现场返回target所在有效依赖链的直接依赖表。
// requiredDependencyMap returns the direct dependencies of the chain that reaches the target in the current frame site.
// condition-only分支只有在下游已出现，或author可在当前依赖链之前独立求值时才保留。
// A condition-only branch is kept only when its downstream has already appeared, or its author can be evaluated independently before the current dependency chain.
func (rt *runtime) requiredDependencyMap(fr *frame, island islandInfo, target string) map[string]map[string]int {
	// 反转依赖边后从target扩散，可一次得到所有“依赖链会回到当前target”的节点；条件回路不能阻塞自己的author。
	// Reversing dependency edges and spreading from the target finds every node whose chain returns to that target. A conditional cycle cannot block its own author.
	dependents := map[string][]string{}
	for name := range island.nodes {
		for source := range dependencyFlags(rt.graph.nodes[name]) {
			if _, inIsland := island.nodes[source]; !inIsland || asyncEdge(rt.graph.asyncBook, source, name) {
				continue
			}
			dependents[source] = append(dependents[source], name)
		}
	}
	reachesTarget := map[string]struct{}{target: {}}
	queue := []string{target}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		for _, dependent := range dependents[name] {
			if _, exists := reachesTarget[dependent]; exists {
				continue
			}
			reachesTarget[dependent] = struct{}{}
			queue = append(queue, dependent)
		}
	}

	memo := map[string]bool{}
	evaluated := map[string]bool{}
	visiting := map[string]bool{}
	collecting := map[string]bool{}
	var hasRequiredOrigin func(string) bool
	conditionDependency := func(name, source string) (valid, gate bool) {
		// condition author若依赖当前target，就必须先让target处理现有command，不能反向等待本轮下游。
		// If a condition author depends on the current target, the target must handle its existing commands first and cannot wait in reverse for this round's downstream.
		if _, blocked := reachesTarget[source]; blocked {
			return false, false
		}
		// 下游已有结果或执行现场时，条件分支已经被选中；父依赖只需等待或读取下游，不再追溯author。
		// When downstream already has a result or an execution site, the conditional branch has been selected. Parent dependencies only wait for or read downstream and do not trace the author again.
		if slices.Contains(fr.Resolved, name) || rt.frameNodePending(fr, name) {
			return true, false
		}
		// pending优先于历史Resolved，避免节点reentry时把旧结果误判成本轮条件已经拒绝。
		// Pending takes priority over historical Resolved, so reentry does not treat an old result as this round's rejected condition.
		if rt.frameNodePending(fr, source) {
			return true, true
		}
		if slices.Contains(fr.Resolved, source) {
			return false, false
		}
		originValid := hasRequiredOrigin(source)
		return originValid, originValid
	}
	hasRequiredOrigin = func(name string) (valid bool) {
		if collecting[name] || visiting[name] {
			// 回到当前依赖链说明该路径不能在当前target之前完成；同时阻止非法图无限递归。
			// Returning to the current dependency chain means that path cannot finish before the current target. It also stops infinite recursion on an illegal graph.
			return false
		}
		if rt.frameNodePending(fr, name) || slices.Contains(fr.Resolved, name) {
			return true
		}
		if evaluated[name] {
			return memo[name]
		}
		visiting[name] = true
		hasDependency := false
		for source, flag := range dependencyFlags(rt.graph.nodes[name]) {
			if _, inIsland := island.nodes[source]; !inIsland || asyncEdge(rt.graph.asyncBook, source, name) {
				continue
			}
			hasDependency = true
			if conditionOnly(flag) {
				branchValid, _ := conditionDependency(name, source)
				valid = valid || branchValid
				continue
			}
			valid = valid || hasRequiredOrigin(source)
		}
		// 没有island内静态依赖的普通节点是反向点火起点。
		// An ordinary node with no static dependency inside the island is a reverse-fire start.
		if !hasDependency {
			valid = true
		}
		visiting[name] = false
		evaluated[name] = true
		memo[name] = valid
		return valid
	}

	dependencies := map[string]map[string]int{}
	collected := map[string]struct{}{}
	var collect func(string)
	collect = func(name string) {
		if _, exists := collected[name]; exists {
			return
		}
		collected[name] = struct{}{}
		collecting[name] = true
		for source, flag := range dependencyFlags(rt.graph.nodes[name]) {
			if _, inIsland := island.nodes[source]; !inIsland || asyncEdge(rt.graph.asyncBook, source, name) {
				continue
			}
			if conditionOnly(flag) {
				valid, gate := conditionDependency(name, source)
				if !valid || !gate {
					continue
				}
			} else {
				valid := hasRequiredOrigin(source)
				_, blocked := reachesTarget[source]
				if !valid || blocked && (rt.frameNodePending(fr, source) || !slices.Contains(fr.Resolved, source)) {
					// 已完成的循环来源可供reentry复用；未完成的循环来源不能反向阻塞当前target。
					// A completed cyclic source can be reused on reentry. An unfinished cyclic source cannot block the current target in reverse.
					continue
				}
			}
			if dependencies[name] == nil {
				dependencies[name] = map[string]int{}
			}
			dependencies[name][source] = flag
			collect(source)
		}
		delete(collecting, name)
	}
	collect(target)
	return dependencies
}

// fillTasks 从各 frame 的 backlog 中挑选依赖已满足的 target；依赖不满足时只在当前 dock island 内反向点火。
// fillTasks selects backlog targets whose dependencies are satisfied. Unsatisfied dependencies reverse-fire only inside the current dock island.
func (rt *runtime) fillTasks() {
	// 只为Empty且Running的frame填充下一轮task；suspended frame保留自己的恢复task。
	// Only an empty running frame receives the next tasks. A suspended frame keeps its own resume tasks.
	inputsOf := func(fr *frame, deps map[string]int, commands []command) []inputEntry {
		commandInputs := map[string][]inputEntry{}
		for _, c := range commands {
			commandInputs[c.Author] = append(commandInputs[c.Author], inputEntry{Source: c.Author, Payload: c.Payload})
		}
		inputs := []inputEntry{}
		// Trigger 是跨 frame 启动源，不在 child frame 的 Resolved 里，需要单独作为启动输入。
		// Trigger is the cross-frame start source. It is not in the child frame's Resolved list and must be supplied separately as start input.
		if _, exist := deps[fr.Trigger.Author]; exist {
			inputs = append(inputs, inputEntry{Source: fr.Trigger.Author, Payload: fr.Trigger.Payload})
			delete(deps, fr.Trigger.Author)
		}
		for _, source := range fr.Resolved {
			if input, exist := commandInputs[source]; exist {
				inputs = append(inputs, input...)
				delete(deps, source)
			}
			if _, exist := deps[source]; exist {
				// condition-only依赖在这里是尚待求值的门，不能把author的历史output当成下游输入。
				// A condition-only dependency here is a gate that has not been evaluated. The author's historical output cannot be used as downstream input.
				if conditionOnly(deps[source]) {
					continue
				}
				inputs = append(inputs, inputEntry{Source: source, Payload: rt.frameOutput(fr.Id, source)})
				delete(deps, source)
			}
		}
		return inputs
	}
	buildReadyMask := func(cmds []command) []bool {
		plainSources := map[string]struct{}{}
		for _, cmd := range cmds {
			if len(cmd.Await) == 0 {
				plainSources[fmt.Sprintf("%s_%d", cmd.Author, cmd.EdgeFlag)] = struct{}{}
			}
		}
		selected := make([]bool, len(cmds))
		selectedAwaitSources := map[string]struct{}{}
		for index, cmd := range cmds {
			if !rt.promisesReady(cmd.FrameId, cmd.Await) {
				continue
			}
			key := fmt.Sprintf("%s_%d", cmd.Author, cmd.EdgeFlag)
			if _, hasPlain := plainSources[key]; hasPlain {
				selected[index] = len(cmd.Await) == 0
				continue
			}
			if _, exists := selectedAwaitSources[key]; exists {
				continue
			}
			selectedAwaitSources[key] = struct{}{}
			selected[index] = true
		}
		return selected
	}
	// dock command会在本轮追加child frame；索引循环保证新frame继续生成入口task。
	// A dock command appends a child frame in this round. The index loop lets the new frame continue creating its entry task.
	for frameIndex := 0; frameIndex < len(rt.frames()); frameIndex++ {
		fr := rt.frames()[frameIndex]
		if fr.taskState.Load() != frameTaskEmpty || fr.Status != StatusRunning {
			continue
		}
		// Queue中的task是当前frame执行轮的延续；全部归位前不从Backlog生成普通task。
		// Queued tasks continue the current frame round. Ordinary tasks are not created from the backlog until all of them have returned.
		if len(fr.Queue) > 0 {
			if len(fr.Awaiting) > 0 {
				continue
			}
			now := time.Now()
			remaining := make([]*task, 0, len(fr.Queue))
			for _, t := range fr.Queue {
				if t == nil {
					continue
				}
				if !t.ReadyAt.IsZero() && t.ReadyAt.After(now) {
					remaining = append(remaining, t)
					continue
				}
				// 重试的 ReadyAt 只是入队门槛，放回执行时清掉。Sleep 停住时 Response 是 sleep，到点时间留到那一次调用返回。
				// A retry ReadyAt is only a queue gate and is cleared when the attempt starts. A parked Sleep keeps Response sleep, and its ReadyAt stays until that call returns.
				if t.Response == nil || t.Response.Code != taskSleepCode {
					t.ReadyAt = time.Time{}
				}
				fr.Tasks = append(fr.Tasks, t)
			}
			fr.Queue = remaining
			rt.recallLobby(fr)
			if len(fr.Tasks) > 0 {
				fr.taskState.Store(int32(frameTaskReady))
			}
			continue
		}
		// frame 等待 child 时整体暂停；Awaiting 是当前 frame 的唯一 barrier。
		// A frame pauses as a whole while waiting for a child. Awaiting is the frame's only barrier.
		if len(fr.Awaiting) > 0 {
			continue
		}
		spawnedSyncChild := false
		readyByTarget := make(map[string][]command)
		pendingByTarget := make(map[string][]command)
		for _, target := range sortedKeys(fr.Backlog) {
			cmds := fr.Backlog[target]
			readyMask := buildReadyMask(cmds)
			remaining := make([]command, 0, len(cmds))
			for index, cmd := range cmds {
				if !readyMask[index] {
					pendingByTarget[target] = append(pendingByTarget[target], cmd)
					remaining = append(remaining, cmd)
					continue
				}
				async := slices.Contains(rt.graph.asyncBook[cmd.Author], cmd.Target)
				isChild := cmd.FrameId == fr.Id && rt.graph.nodes[cmd.Target].dock && (cmd.Target != fr.Dock || async)
				if !isChild {
					readyByTarget[target] = append(readyByTarget[target], cmd)
					remaining = append(remaining, cmd)
					continue
				}
				id := fmt.Sprintf("%s/%d", fr.Id, fr.SpawnSeq)
				child := &frame{
					Id:       id,
					ParentId: fr.Id,
					Dock:     cmd.Target,
					Path:     append(slices.Clone(fr.Path), fr.SpawnSeq),
					Async:    async,
					Trigger:  cmd,
					Status:   StatusRunning,
					Resolved: make([]string, 0),
					Backlog: map[string][]command{
						cmd.Target: {cmd},
					},
				}
				rt.initFrameContext(child)
				fr.SpawnSeq++
				if !async {
					fr.Awaiting = append(fr.Awaiting, id)
					spawnedSyncChild = true
				}
				rt.State.FramePos[id] = len(rt.State.Frames)
				rt.State.Frames = append(rt.State.Frames, child)
			}
			if len(remaining) == 0 {
				delete(fr.Backlog, target)
			} else {
				fr.Backlog[target] = remaining
			}
		}
		if spawnedSyncChild {
			continue
		}
		for _, target := range sortedKeys(readyByTarget) {
			readyCommands := readyByTarget[target]
			// __END__ 只能在 main frame 是本轮唯一 ready target，且 backlog 里没有其他目标时执行。本轮已经排进去的目标仍算就绪，避免提前截断还在走的分支。
			// __END__ runs only when it is the only ready target of the main frame and the backlog has no other target. A target already queued in this round still counts as ready, so a branch that is still running is not cut off early.
			if target == END &&
				(fr.Dock != START || len(fr.Backlog) != 1 || len(readyByTarget) != 1 || len(fr.Awaiting) > 0 || rt.hasLiveAsync() || rt.hasSuspendedFrames() ||
					rt.hasIdleTasks()) {
				continue
			}
			pendingCommands := pendingByTarget[target]
			// 依赖表结合当前frame状态保留待求值的condition门，并裁掉本轮已拒绝或休眠的分支。
			// The dependency table keeps condition gates that still need evaluation and drops branches rejected or sleeping in this round.
			island := rt.graph.islands[fr.Dock]
			nodeDeps := rt.requiredDependencyMap(fr, island, target)

			lackSources := maps.Clone(nodeDeps[target])
			addResolvedStaticSource := func(source string, flag int) {
				if _, sameIsland := island.nodes[source]; !sameIsland {
					return
				}
				if slices.Contains(fr.Resolved, source) {
					if lackSources == nil {
						lackSources = map[string]int{}
					}
					existing := lackSources[source]
					combined := existing%10 | flag%10
					if existing >= 10 || flag >= 10 {
						combined += 10
					}
					lackSources[source] = combined
				}
			}
			// 补已 resolved 的静态输入源：普通边可自动补输入；keymap 是独立的显式数据依赖。
			// Resolved static input sources are filled in. An ordinary edge can supply input automatically. A keymap is an independent explicit data dependency.
			for source, flag := range rt.graph.nodes[target].edgeIn {
				if flag%10&COMMONEDGE == 0 {
					continue
				}
				addResolvedStaticSource(source, flag)
			}
			for source := range rt.graph.nodes[target].kmaps {
				addResolvedStaticSource(source, 10)
			}
			// child frame首次入口消费实际Trigger command；同frame重入只补非condition-only的Trigger依赖。
			// A child frame's first entry consumes the actual Trigger command. Reentry in the same frame only fills Trigger dependencies that are not condition-only.
			if target == fr.Dock && fr.Dock != START {
				flag, exists := dependencyFlags(rt.graph.nodes[target])[fr.Trigger.Author]
				firstRun := !slices.Contains(fr.Resolved, fr.Dock)
				if exists && (firstRun || !conditionOnly(flag)) {
					if lackSources == nil {
						lackSources = map[string]int{}
					}
					lackSources[fr.Trigger.Author] = flag
				}
			}
			// 当前 target 只消费 Await 已满足的 commands；pending commands 原样保留在 backlog。
			// The current target consumes only commands whose Await is satisfied. Pending commands stay in the backlog unchanged.
			inputs := inputsOf(fr, lackSources, readyCommands)
			if len(lackSources) > 0 {
				// 缺 source 时沿它的直接静态依赖继续上溯，只把当前依赖已满足的起点放入 Tasks。
				// A missing source is traced through its direct static dependencies. Only starts whose current dependencies are satisfied are placed in Tasks.
				ignitionInputs := map[string][]inputEntry{}
				visited := map[string]struct{}{}
				var collectIgnitionTargets func(string)
				collectIgnitionTargets = func(source string) {
					if _, exist := visited[source]; exist {
						return
					}
					visited[source] = struct{}{}
					if rt.frameNodePending(fr, source) {
						return
					}

					missingDeps := maps.Clone(nodeDeps[source])
					inputs := inputsOf(fr, missingDeps, nil)
					if len(missingDeps) == 0 {
						ignitionInputs[source] = inputs
						return
					}
					for dependency := range missingDeps {
						collectIgnitionTargets(dependency)
					}
				}
				for source := range lackSources {
					collectIgnitionTargets(source)
				}
				for _, source := range sortedKeys(ignitionInputs) {
					if !rt.startMutexNode(fr.Id, source) {
						continue
					}
					inputs := ignitionInputs[source]
					taskId := uuid.NewString()
					fr.Tasks = append(fr.Tasks, &task{
						Id:      taskId,
						OpId:    taskId,
						FrameId: fr.Id,
						Inputs:  inputs,
						Request: &request{Target: source},
					})
				}
				continue
			}

			taskId := uuid.NewString()
			next := &task{
				Id:      taskId,
				OpId:    taskId,
				FrameId: fr.Id,
				Inputs:  inputs,
				SrcCmds: readyCommands,
				Request: &request{Target: target},
			}
			if !rt.startMutexNode(fr.Id, target) {
				continue
			}
			fr.Tasks = append(fr.Tasks, next)
			if len(pendingCommands) == 0 {
				delete(fr.Backlog, target)
			} else {
				fr.Backlog[target] = pendingCommands
			}
		}
		rt.recallLobby(fr)
		if len(fr.Tasks) > 0 {
			fr.taskState.Store(int32(frameTaskReady))
		}
	}
}
