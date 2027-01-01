package graph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/wlimbok/sillo/objects"
)

func startFn(ctx context.Context, m map[string]*objects.Value) (map[string]*objects.Value, error) {
	sp := GetSpirit(ctx)
	sp.rt.createRack()
	sp.rt.internalEvent(Event{Name: StartEvent, Data: map[string]*objects.Value{"input": objects.NewValue(m)}})
	return m, nil
}

func endFn(ctx context.Context, m map[string]*objects.Value) (map[string]*objects.Value, error) {
	sp := GetSpirit(ctx)
	sp.rt.releaseRack()
	sp.rt.internalEvent(Event{Name: EndEvent, Data: map[string]*objects.Value{"output": objects.NewValue(m)}})
	return m, nil
}

func (b *Builder) buildExecutor(atr any, rtr any) func(context.Context, *spirit) report {
	// Actor、Router和子图通过panic表达的控制信号统一在worker边界转换为report。
	// Control signals raised by panic from an Actor, Router, or subgraph are converted to a report at the worker boundary.
	recoveredReport := func(v any) report {
		if msg, ok := v.(suspendMsg); ok {
			return report{code: taskSuspendedCode, output: msg, err: fmt.Errorf("suspended")}
		}
		if _, ok := v.(idleSignal); ok {
			return report{code: taskIdleCode}
		}
		if _, ok := v.(sleepSignal); ok {
			return report{code: taskSleepCode}
		}
		if e, ok := v.(*Event); ok {
			switch e.Name {
			case NodeErrEvent:
				return report{code: taskSubGraphNodeFailedCode, output: e.Data, err: fmt.Errorf("subRuntime nodes raise error")}
			case ErrEvent:
				return report{code: taskSubGraphRuntimeFailedCode, output: e.Data, err: fmt.Errorf("subRuntime err: %s", objects.ValueTo[string](e.Data["errMsg"]))}
			case SuspendEvent:
				return report{code: taskSubGraphSuspendedCode, output: e.Data, err: fmt.Errorf("suspended")}
			case IdleEvent:
				return report{code: taskSubGraphIdleCode, output: e.Data, err: fmt.Errorf("idle")}
			case CancelEvent:
				return report{code: taskCanceledCode, err: fmt.Errorf("subRuntime canceled: %s", objects.ValueTo[string](e.Data["reason"]))}
			}
		}
		return report{code: taskFailedCode, err: fmt.Errorf("%v", v)}
	}
	return func(frameCtx context.Context, sp *spirit) report {
		// 每次进入先清掉这一次的调用序号。已经返回的次数留着，Suspend 和 idle 之后不会把 Sleep 再等一遍。
		// Each entry clears this entry's call index. The returned count stays, so Suspend and idle do not make an already returned Sleep wait again.
		sp.task.SleepMark &^= sleepStepMask
		// Progress是下一执行阶段；retry task更换ID后，Router仍要恢复actor完成时的cache。
		// Progress is the next execution stage. After a retry task changes id, the Router still restores the cache from the completed actor.
		progress := sp.task.Progress
		if progress != nil && progress.Stage == taskProgressRouter {
			sp.rt.restoreBuffer(sp.task, progress.Buffer)
		}

		sysCfg, _ := sp.rt.getSlot()[SysName].(SysConfig)
		var configured time.Duration
		if sysCfg.ExecutionPolicy != nil {
			configured = sysCfg.ExecutionPolicy.MaxDuration
		}
		if sp.task != nil && sp.task.Request != nil && sp.rt.graph != nil {
			if nodeDuration := sp.rt.graph.policies[sp.task.Request.Target].MaxDuration; nodeDuration != nil {
				configured = *nodeDuration
			}
		}
		duration := taskDuration(configured)
		taskCtx := frameCtx
		// Graph只是子runtime容器，不占节点timeout；内部节点使用子图自己的节点策略，没有则用这次运行的执行时间。0 表示不限时。
		// A Graph node is only a nested-runtime container and does not consume the node timeout. Inner nodes use the subgraph's node policy, or the run's execution time when that policy is unset. Zero means no timeout.
		if duration > 0 {
			if _, isSubGraph := atr.(*Graph); !isSubGraph {
				var cancel context.CancelFunc
				taskCtx, cancel = context.WithTimeout(frameCtx, duration)
				defer cancel()
			}
		}
		sp.task.ctx = taskCtx

		// worker结果使用buffered channel，timeout后迟归也不会阻塞，更不会被调度层再次采纳。
		// Worker results use a buffered channel. A late result after timeout neither blocks nor is accepted by the scheduler again.
		wait := func(pipe <-chan report) report {
			select {
			case result := <-pipe:
				return result
			case <-taskCtx.Done():
				if err := frameCtx.Err(); err != nil {
					return report{code: taskCanceledCode, err: err}
				}
				return report{code: taskFailedCode, progress: progress, err: fmt.Errorf("exec timeout after %s", duration)}
			}
		}

		var output map[string]*objects.Value
		if progress != nil && progress.Stage == taskProgressRouter {
			output = progress.Output
		} else {
			progress = nil
			// actor可能忽略context；独立worker让executor可以按timeout返回并撤销task写权限。
			// An actor may ignore context. A separate worker lets the executor return on timeout and revoke the task's write permission.
			actorPipe := make(chan report, 1)
			go func() {
				result := report{code: taskCompletedCode}
				defer func() {
					if v := recover(); v != nil {
						result = recoveredReport(v)
					}
					actorPipe <- result
				}()
				switch actor := atr.(type) {
				case nil:
					result.output = maps.Clone(sp.task.Request.Input)
				case Resource:
					// 资源 Load 和 Actor 一样要看到 spirit。返回的函数会在节点结束后再读 slot。
					// Resource Load sees the spirit, the same as an Actor. A returned function reads the slot after the node finishes.
					_, outputKey, err := sp.rt.loadResource(WithSpirit(taskCtx, sp), sp.task, sp.task.Request.Target, sp.task.Request.Input)
					if err != nil {
						result.err = err
						break
					}
					result.output = map[string]*objects.Value{
						outputKey: objects.NewValue(sp.task.Request.Target),
					}
				case ResourceFunc:
					_, outputKey, err := sp.rt.loadResource(WithSpirit(taskCtx, sp), sp.task, sp.task.Request.Target, sp.task.Request.Input)
					if err != nil {
						result.err = err
						break
					}
					result.output = map[string]*objects.Value{
						outputKey: objects.NewValue(sp.task.Request.Target),
					}
				case Actor:
					result.output, result.err = actor.Perform(WithSpirit(taskCtx, sp), maps.Clone(sp.task.Request.Input))
				case ActorFunc:
					result.output, result.err = actor(WithSpirit(taskCtx, sp), maps.Clone(sp.task.Request.Input))
				case *Graph:
					// 子图继承 slot 和 input，不继承 meta、storer 和 shared。meta 是这次 Launch 的调用方标记，留在父图。跨 frame/子图交换必须显式走父图 shared API。
					// A subgraph inherits slot and input, not meta, storer, or shared. Meta is the caller's mark for this Launch and stays on the parent. Exchange across frames or subgraphs must use the parent graph's shared API.
					mails := sp.task.Request.Mails
					sp.task.Request.Mails = nil
					cfg := Config{
						Input: maps.Clone(sp.task.Request.Input),
						Mails: slices.Clone(mails),
					}
					subRt := sp.task.SubRt
					if subRt == nil {
						subRt = &runtime{}
					}
					func() {
						sp.rt.rwLock.Lock()
						defer sp.rt.rwLock.Unlock()
						sp.task.SubRt = subRt
						nodePath := sp.rt.nodePath
						if nodePath == "" {
							nodePath = sp.task.Request.Target
						} else {
							nodePath += "." + sp.task.Request.Target
						}
						subRt.nodePath = nodePath
						subRt.parentRunId = sp.rt.RunId
						subRt.parentFrameId = sp.task.FrameId
						subRt.parentOpId = sp.task.OpId
						subRt.ctx = frameCtx
						subRt.init(
							sp.rt,
							actor,
							objects.NewPipe[Event](),
							sp.rt.pauseFlag,
							sp.rt.slot,
							cfg.Storer,
							cfg.ThreadId,
							cfg.CheckpointId,
							cfg.Meta,
							cfg.ResumeInput,
							nil,
						)
					}()
					done := make(chan struct{})
					go func() {
						defer close(done)
						subRt.drive(cfg.Input, cfg.Mails)
					}()
					var terminal *Event
					subRt.eventPipe.Range(func(e Event) {
						switch e.Name {
						case LaunchEvent, EofEvent:
						case NodeErrEvent, ErrEvent, SuspendEvent, IdleEvent, CancelEvent:
							terminal = &e
						case EndEvent:
							result.output = objects.ValueTo[map[string]*objects.Value](e.Data["output"])
							fallthrough
						default:
							sp.rt.internalEvent(e)
						}
					})
					// eventPipe会先于drive返回关闭；复用SubRt前必须等旧drive完全退出。
					// The event pipe closes before drive returns. Reusing a nested runtime must wait until the old drive has fully exited.
					<-done
					if terminal != nil {
						panic(terminal)
					}
					sp.rt.rwLock.Lock()
					sp.task.SubRt = nil
					sp.rt.rwLock.Unlock()
				default:
					result.err = fmt.Errorf("unsupported node actor: %T", atr)
				}
				if result.err != nil {
					result.code = taskFailedCode
					result.output = nil
				}
			}()

			actorResult := wait(actorPipe)
			if actorResult.code != taskCompletedCode {
				return actorResult
			}
			output = actorResult.output
			if rtr != nil {
				// Router失败时从这里重入；快照隔离失败Router对task cache的半途修改。
				// A failed Router re-enters here. The snapshot isolates partial cache writes made by the failed Router.
				progress = &taskProgress{
					Stage:  taskProgressRouter,
					Output: maps.Clone(output),
					Buffer: sp.rt.snapshotBuffer(sp.task),
				}
			}
		}

		var commands []command
		if rtr != nil {
			// Router与actor共享同一个task deadline，剩余时间不会在阶段切换时重置。
			// The Router and actor share one task deadline. Remaining time is not reset when the stage changes.
			// 第一次进入 Router 时 progress 还不是 Router。actor 里已经返回的 Sleep 不再重放，次数清掉。
			// On the first Router entry, progress is not Router yet. Actor Sleep calls are not replayed, so their returned count is cleared.
			if sp.task.Progress == nil || sp.task.Progress.Stage != taskProgressRouter {
				sp.task.SleepMark = 0
			}
			routerPipe := make(chan report, 1)
			go func() {
				result := report{code: taskCompletedCode}
				defer func() {
					if v := recover(); v != nil {
						result = recoveredReport(v)
					}
					routerPipe <- result
				}()
				var routes []Route
				var err error
				switch router := rtr.(type) {
				case Router:
					routes, err = router.Select(WithSpirit(taskCtx, sp), maps.Clone(output))
				case RouterFunc:
					routes, err = router(WithSpirit(taskCtx, sp), maps.Clone(output))
				default:
					err = fmt.Errorf("unsupported node router: %T", rtr)
				}
				if err != nil {
					result.code = taskFailedCode
					result.err = err
					return
				}
				result.commands = make([]command, 0, len(routes))
				for _, route := range routes {
					route.Payload = maps.Clone(route.Payload)
					route.Await = slices.Clone(route.Await)
					result.commands = append(result.commands, command{Route: route})
				}
			}()

			routerResult := wait(routerPipe)
			if routerResult.code != taskCompletedCode {
				switch {
				case routerResult.code == taskSuspendedCode:
					// suspend是continuation，保留Router退出时的cache；失败retry则恢复入口快照。
					// Suspend is a continuation and keeps the cache at Router exit. A failed retry restores the entry snapshot.
					routerResult.progress = &taskProgress{
						Stage:  taskProgressRouter,
						Output: progress.Output,
						Buffer: sp.rt.snapshotBuffer(sp.task),
					}
				case routerResult.code == taskSleepCode || routerResult.code == taskIdleCode:
					// sleep 和 idle 从头再进当前阶段，沿用进入 Router 时的 progress，不倒回 actor。
					// Sleep and idle re-enter the current stage from the start. They keep the progress captured at Router entry and do not fall back to the actor.
					routerResult.progress = progress
				case routerResult.code >= taskFailedCode && routerResult.progress == nil:
					routerResult.progress = progress
				}
				return routerResult
			}
			commands = routerResult.commands
		}
		return report{
			code:     taskCompletedCode,
			output:   output,
			commands: commands,
		}
	}
}
