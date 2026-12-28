package graph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/wlimbok/sillo/objects"
)

type ctxKey string

func WithSpirit(ctx context.Context, sp *spirit) context.Context {
	return context.WithValue(ctx, ctxKey("__WFRUNTIME__"), sp)
}

func GetSpirit(ctx context.Context) *spirit {
	sp, ok := ctx.Value(ctxKey("__WFRUNTIME__")).(*spirit)
	if !ok {
		return nil
	}
	return sp
}

type spirit struct {
	rt    *runtime
	frame *frame
	task  *task
}

// suspend和resume依赖storer
// Suspend and resume require a Storer.
func (sp spirit) Suspend(msg map[string]*objects.Value) {
	sp.rt.suspend(sp.task, msg)
}

func (sp spirit) ResumeValue() map[string]*objects.Value {
	return sp.rt.resumeValue(sp.task)
}

// OpId 返回当前逻辑节点执行的稳定身份；retry和checkpoint恢复不改变该值。
// OpId returns the stable identity of the current logical node execution. Retry and checkpoint resume do not change it.
func (sp spirit) OpId() string {
	if sp.task == nil {
		return ""
	}
	return sp.task.OpId
}

// FrameInfo 返回当前 frame 的快照。
// FrameInfo returns a snapshot of the current frame.
func (sp spirit) FrameInfo() FrameInfo {
	sp.rt.rwLock.RLock()
	defer sp.rt.rwLock.RUnlock()
	return sp.frame.info()
}

// SetFrameName 设置或修改当前 frame 的唯一名称；空名称会清除名称。
// SetFrameName sets or changes the unique name of the current frame. An empty name clears it.
func (sp spirit) SetFrameName(name string) error {
	return sp.rt.setFrameName(sp.task, name)
}

// SetFrameDes 设置或修改当前 frame 的说明；空字符串清除说明。主 frame 不能设置。
// SetFrameDes sets or changes the description of the current frame. An empty string clears it. The main frame cannot be set.
func (sp spirit) SetFrameDes(des string) error {
	return sp.rt.setFrameDes(sp.task, des)
}

// SetFrameMark 设置或修改当前 frame 的标记；空字符串清除标记。主 frame 不能设置。
// SetFrameMark sets or changes the mark of the current frame. An empty string clears it. The main frame cannot be set.
func (sp spirit) SetFrameMark(mark string) error {
	return sp.rt.setFrameMark(sp.task, mark)
}

// NodeName 返回当前执行节点名；Router 阶段返回绑定 Router 的 author 节点名。
// NodeName returns the node currently executing. During the Router stage it returns the author node bound to the Router.
func (sp spirit) NodeName() string {
	if sp.task == nil || sp.task.Request == nil {
		return ""
	}
	return sp.task.Request.Target
}

// Frames 返回 runId 指定的 runtime 里的 frame，顺序与创建顺序一致。空字符串表示收到调用的这一层。
// Frames returns frames of the runtime identified by runId, in creation order. An empty string means the runtime that received the call.
func (sp spirit) Frames(runId string) ([]FrameInfo, error) {
	return sp.rt.frameInfos(runId)
}

func (sp spirit) GetSlot() map[string]any {
	if v, ok := sp.rt.getSlot()[SlotName].(*objects.Map[string, any]); ok {
		return v.Value()
	}
	return nil
}

func (sp spirit) SetSlot(k string, v any) error {
	return sp.rt.setSlot(sp.task, k, v)
}

func (sp spirit) GetResource(ctx context.Context, key string) (any, error) {
	if sp.task == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}
	return sp.rt.getResource(ctx, sp.task, key)
}

// GetCaches 按 key 顺序返回当前 task 的 cache。没有 task 或 key 不存在时，对应项是 nil。
// GetCaches returns the current task's cache in key order. A missing task or key is nil at that index.
//
// 临时缓存，当前节点内有效；Router阶段retry会恢复Actor成功后的快照，suspend/resume继续保留当前现场。
// Temporary cache valid inside the current node. A Router-stage retry restores the snapshot from the successful Actor. Suspend and resume keep the current site.
func (sp spirit) GetCaches(keys []string) []*objects.Value {
	if sp.task == nil {
		return make([]*objects.Value, len(keys))
	}
	return sp.rt.getCaches(sp.task, keys)
}

func (sp spirit) SetCache(k string, v *objects.Value) error {
	return sp.rt.setCache(sp.task, k, v)
}

// GetCargos 按 key 顺序返回当前 frame 的 cargo。没有 task 或 key 不存在时，对应项是 nil。
// GetCargos returns the current frame's cargo in key order. A missing task or key is nil at that index.
//
// frame-local 缓存，同一 frame 内节点共享；节点不能直接访问其他 frame。
// Frame-local cache shared by nodes in the same frame. A node cannot directly access another frame.
func (sp spirit) GetCargos(keys []string) []*objects.Value {
	if sp.task == nil {
		return make([]*objects.Value, len(keys))
	}
	return sp.rt.getCargos(sp.task, keys)
}

func (sp spirit) SetCargo(k string, v *objects.Value) error {
	return sp.rt.setCargo(sp.task, k, v)
}

// GetShared 按 key 顺序返回当前 run 的 shared。没有 task 或 key 不存在时，对应项是 nil。
// GetShared returns the current run's shared values in key order. A missing task or key is nil at that index.
func (sp spirit) GetShared(keys []string) []*objects.Value {
	if sp.task == nil {
		return make([]*objects.Value, len(keys))
	}
	return sp.rt.getShared(keys)
}

func (sp spirit) SetShared(k string, v *objects.Value) error {
	return sp.rt.setShared(sp.task, k, v)
}

// DeleteShared 从当前 run 的 shared 去掉这些 key。不存在的 key 不算失败。
// DeleteShared removes these keys from the current run's shared state. A missing key is not a failure.
func (sp spirit) DeleteShared(keys []string) error {
	return sp.rt.deleteShared(sp.task, keys)
}

// GetPromises 按名字顺序返回当前 frame 中这些 Promise 的状态和结果，并复制每份 Result。没有 task、frame 不存在或名字未注册时，对应项是空状态和 false。
// GetPromises returns the status and result of these Promises in the current frame, in name order, and clones each Result. A missing task, frame, or name is an empty state and false at that index.
func (sp spirit) GetPromises(names []string) ([]PromiseState, []bool) {
	if sp.task == nil {
		return make([]PromiseState, len(names)), make([]bool, len(names))
	}
	return sp.rt.getPromises(sp.task.FrameId, names)
}

// PostMail 把信投进 runId 指定的 runtime。空字符串表示收到调用的这一层。target 先按该 runtime 里唯一的非空 Name 匹配，没有再按 frame ID。目标 frame 必须仍在运行。
// PostMail delivers mail into the runtime identified by runId. An empty string means the runtime that received the call. target matches a unique non-empty Name in that runtime, then a frame ID. The target frame must still be running.
func (sp spirit) PostMail(runId, target string, mails ...Mail) error {
	return sp.rt.postMail(sp.task, runId, target, mails...)
}

// TakeMails 从当前 frame 的 mailbox 取走 types 里全部信。wait 为 false 且没有这些信时返回空。wait 为 true 且没有这些信时，把当前 task 标成 idle 并立刻返回。
// TakeMails takes every mail of the given types from the current frame mailbox. With wait false and no such mail, it returns empty. With wait true and no such mail, it marks the current task idle and returns immediately.
func (sp spirit) TakeMails(types []string, wait bool) []Mail {
	return sp.rt.takeMails(sp.task, sp.frame, types, wait)
}

// Sleep 把当前 task 推迟到 duration 之后继续。duration 是最早可继续的间隔，实际等待不会更短。
// Sleep defers the current task until duration has elapsed. duration is the earliest it may continue, and the actual wait is not shorter.
// 这一次进入里的第几次调用由 Sleep 自己数，阶段就是 task 的 progress。已经返回过的调用直接返回。上次停住的调用在到点后返回。否则 duration 大于 0 时写下 ReadyAt 并停住，不提交输出。
// Sleep counts which call this is in the current entry. The stage is the task progress. A call that already returned returns immediately. The call that parked returns once it is due. Otherwise a positive duration records ReadyAt and parks without committing output.
// duration 小于等于 0 时不停住，并算作已经返回。ReadyAt 未到时再次进入不改写原来的时间。
// A duration that is not positive does not park, and counts as returned. Re-entry before ReadyAt does not rewrite the original time.
func (sp spirit) Sleep(d time.Duration) {
	sp.rt.sleep(sp.task, d)
}

func (sp spirit) EmitEvent(name string, data map[string]*objects.Value) {
	sp.rt.emitEvent(sp.frame, sp.task, Event{Name: CustomEvent + name, Data: data})
}

func (sp spirit) ListEventHistory() []Event {
	return sp.rt.listEventHistory()
}

func (sp spirit) Invoke(ctx context.Context, name string, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	if sp.rt == nil || sp.rt.graph == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}
	resolved := name
	if sp.task != nil && sp.task.Request != nil {
		current, exists := sp.rt.graph.nodes[sp.task.Request.Target]
		if exists && current.local != "" {
			scope, root, ok := splitComponentLocal(current.local)
			if ok {
				candidate := scope + "@" + name
				if name == root {
					candidate = scope
					for {
						if _, found := sp.rt.graph.nodes[candidate]; found {
							break
						}
						parent, _, found := splitComponentLocal(candidate)
						if !found {
							break
						}
						candidate = parent
					}
				}
				if _, exists := sp.rt.graph.nodes[candidate]; exists {
					resolved = candidate
				}
			}
		}
	}
	node, exists := sp.rt.graph.nodes[resolved]
	if !exists {
		return nil, fmt.Errorf("node not found: %s", name)
	}
	if resolved == START || resolved == END {
		return nil, fmt.Errorf("node is not invokable: %s", name)
	}
	if !node.dock && (node.router != nil || isResourceActor(node.actor)) {
		return nil, fmt.Errorf("node is not invokable: %s", name)
	}
	return invokeNode(ctx, sp.rt.graph, resolved, node, input)
}

func isResourceActor(actor any) bool {
	switch actor.(type) {
	case Resource, ResourceFunc:
		return true
	default:
		return false
	}
}

func invokeNode(ctx context.Context, source *Graph, name string, selected node, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	builder := &Builder{}
	nodes := maps.Clone(source.nodes)
	asyncBook := make(map[string][]string, len(source.asyncBook))
	for key, targets := range source.asyncBook {
		asyncBook[key] = slices.Clone(targets)
	}
	islands := maps.Clone(source.islands)
	if selected.dock {
		collectName := "__INVOKE_RESULT__"
		for {
			if _, exists := nodes[collectName]; !exists {
				break
			}
			collectName += "_"
		}
		promiseName := collectName
		collectActor := ActorFunc(func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if sp == nil {
				return nil, fmt.Errorf("runtime not initialized")
			}
			states, exists := sp.GetPromises([]string{promiseName})
			promise := states[0]
			if !exists[0] {
				return nil, fmt.Errorf("invoke promise not found: %s", name)
			}
			switch promise.Status {
			case PromiseCompleted:
				return maps.Clone(promise.Result), nil
			case PromiseFailed:
				return nil, fmt.Errorf("invoke dock %s: %s", name, promise.Error)
			default:
				return nil, fmt.Errorf("invoke dock %s promise not completed: %s", name, promise.Status)
			}
		})
		nodes[collectName] = node{
			name:    collectName,
			actor:   collectActor,
			exec:    builder.buildExecutor(collectActor, nil),
			edgeIn:  map[string]int{START: CONDITIONEDGE},
			edgeOut: map[string]int{END: COMMONEDGE},
		}
		startRouter := RouterFunc(func(context.Context, map[string]*objects.Value) ([]Route, error) {
			return []Route{
				{Target: name, Payload: maps.Clone(input), As: promiseName},
				{Target: collectName, Await: []string{promiseName}},
			}, nil
		})
		start := nodes[START]
		start.edgeIn = nil
		start.edgeOut = map[string]int{name: CONDITIONEDGE, collectName: CONDITIONEDGE}
		start.kmaps = nil
		start.router = startRouter
		start.exec = builder.buildExecutor(start.actor, startRouter)
		nodes[START] = start
		end := nodes[END]
		end.edgeIn = map[string]int{collectName: COMMONEDGE}
		end.edgeOut = nil
		end.kmaps = nil
		nodes[END] = end
		delete(asyncBook, START)
		islands[START] = islandInfo{
			dock: START,
			nodes: map[string]struct{}{
				START:       {},
				collectName: {},
				END:         {},
			},
			flowNodes: map[string]struct{}{
				START:       {},
				collectName: {},
				END:         {},
			},
			childDocks: map[string]struct{}{name: {}},
		}
	} else {
		invoked := nodes[name]
		invoked.edgeIn = map[string]int{START: COMMONEDGE}
		invoked.edgeOut = map[string]int{END: COMMONEDGE}
		invoked.kmaps = nil
		invoked.router = nil
		invoked.exec = builder.buildExecutor(selected.actor, nil)
		nodes[name] = invoked
		start := nodes[START]
		start.edgeIn = nil
		start.edgeOut = map[string]int{name: COMMONEDGE}
		start.kmaps = nil
		nodes[START] = start
		end := nodes[END]
		end.edgeIn = map[string]int{name: COMMONEDGE}
		end.edgeOut = nil
		end.kmaps = nil
		nodes[END] = end
	}
	temp := &Graph{
		nodes:     nodes,
		asyncBook: asyncBook,
		islands:   islands,
		policy:    source.policy,
		policies:  maps.Clone(source.policies),
	}
	return invokeGraph(ctx, temp, input)
}

func invokeGraph(ctx context.Context, subGraph *Graph, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	if subGraph == nil {
		return maps.Clone(input), nil
	}
	run := subGraph.LaunchContext(ctx, Config{Input: maps.Clone(input)})
	var output map[string]*objects.Value
	var status string
	var reason string
	if err := run.Range(func(event Event) {
		if event.Name == EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
			reason = objects.ValueTo[string](event.Data["reason"])
		}
	}); err != nil {
		return nil, err
	}
	if status != RuntimeStatusCompleted {
		if reason == "" {
			reason = status
		}
		return nil, fmt.Errorf("graph node %s: %s", status, reason)
	}
	return maps.Clone(output), nil
}
