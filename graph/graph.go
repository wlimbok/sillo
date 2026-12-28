package graph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/wlimbok/sillo/objects"
)

// Graph 是 Build 后只读的图定义；同一 Run 的多个 frame 和多个并发 Launch 都可能并发调用同一节点或路由实例。
// A Graph is the read-only definition produced by Build. Frames of one Run and concurrent Launches may call the same node or router instance.
type Graph struct {
	id string
	// Build时生成的Graph结构标识。
	// Graph structure id generated at Build.
	hash  string
	nodes map[string]node
	// source 到 dock target 的异步触发表；命中时 child frame 不进入父 frame await barrier。
	// Async trigger table from source to dock target. A match keeps the child frame out of the parent frame's await barrier.
	asyncBook map[string][]string
	islands   map[string]islandInfo
	policy    Policy
	policies  map[string]NodePolicy
}

func (g *Graph) Print() {
	print(g.nodes, "Graph print")
}

// Launch 使用后台context启动一个Run。
// Launch starts a Run with a background context.
func (g *Graph) Launch(cfg Config) *Run {
	return g.LaunchContext(context.Background(), cfg)
}

// LaunchContext 启动一个继承调用方context的Run；context取消或到期会终止整个Run。
// LaunchContext starts a Run that inherits the caller's context. Canceling or expiring that context terminates the whole Run.
func (g *Graph) LaunchContext(ctx context.Context, cfg Config) (run *Run) {
	runCtx, cancel := context.WithCancel(ctx)
	cfg.Input = maps.Clone(cfg.Input)
	cfg.Mails = slices.Clone(cfg.Mails)
	cfg.Slot = maps.Clone(cfg.Slot)
	if cfg.ExecutionPolicy != nil {
		policy := *cfg.ExecutionPolicy
		cfg.ExecutionPolicy = &policy
	}
	if cfg.CheckpointPolicy != nil {
		policy := *cfg.CheckpointPolicy
		cfg.CheckpointPolicy = &policy
	}
	if cfg.ResumeInput != nil {
		rusumeInput := make(map[string]map[string]*objects.Value)
		for k, v := range cfg.ResumeInput {
			rusumeInput[k] = maps.Clone(v)
		}
		cfg.ResumeInput = rusumeInput
	}
	if cfg.ResumeMails != nil {
		resumeMails := make(map[string][]Mail, len(cfg.ResumeMails))
		for id, mails := range cfg.ResumeMails {
			resumeMails[id] = slices.Clone(mails)
		}
		cfg.ResumeMails = resumeMails
	}
	if cfg.Meta != nil {
		meta := make(map[string]*objects.Value)
		for k, v := range cfg.Meta {
			if !strings.HasPrefix(k, "_") {
				meta[k] = v
			}
		}
		cfg.Meta = meta
	}
	run = &Run{rt: &runtime{ctx: runCtx, cancel: cancel}}
	slot := map[string]any{
		SysName:  cfg.SysConfig,
		SlotName: objects.NewMap(cfg.Slot),
	}
	run.rt.init(
		nil,
		g,
		objects.NewPipe[Event](),
		&atomic.Bool{},
		objects.NewMap(slot),
		cfg.Storer,
		cfg.ThreadId,
		cfg.CheckpointId,
		cfg.Meta,
		cfg.ResumeInput,
		cfg.ResumeMails,
	)
	go run.rt.drive(cfg.Input, cfg.Mails)
	return
}

type Run struct {
	rt *runtime
}

// History 返回当前Run已经记录的事件。
// History returns the events already recorded for the current Run.
func (r *Run) History() []Event {
	if r == nil || r.rt == nil || r.rt.eventPipe == nil {
		return nil
	}
	return r.rt.listEventHistory()
}

// Range 按顺序消费当前Run的事件，直到事件流结束。
// Range consumes the current Run's events in order until the stream ends.
func (r *Run) Range(fn func(Event)) error {
	if r == nil || r.rt == nil || r.rt.eventPipe == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if fn == nil {
		return fmt.Errorf("nil fn")
	}
	return r.rt.eventPipe.Range(func(event Event) {
		fn(event.clone())
	})
}

// Post 把信投进 runId 指定的 runtime。空字符串表示当前 Run。target 先按该 runtime 里唯一的非空 Name 匹配，没有再按 frame ID。目标 frame 必须仍在运行。
// Post delivers mail into the runtime identified by runId. An empty string means the current Run. target matches a unique non-empty Name in that runtime, then a frame ID. The target frame must still be running.
func (r *Run) Post(runId, target string, mails ...Mail) error {
	if r == nil || r.rt == nil {
		return fmt.Errorf("runtime not initialized")
	}
	return r.rt.postMail(nil, runId, target, mails...)
}

// Frames 返回 runId 指定的 runtime 里的 frame，顺序与创建顺序一致。空字符串表示当前 Run。
// Frames returns frames of the runtime identified by runId, in creation order. An empty string means the current Run.
func (r *Run) Frames(runId string) ([]FrameInfo, error) {
	if r == nil || r.rt == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}
	return r.rt.frameInfos(runId)
}

// Cancel 协作终止整个Run；已开始节点收到context取消，尚未开始的工作不再调度。
// Cancel cooperatively terminates the Run. Started nodes receive context cancellation, and work that has not started is not scheduled.
func (r *Run) Cancel() {
	if r == nil || r.rt == nil || r.rt.cancel == nil {
		return
	}
	r.rt.cancel()
	r.rt.wake()
}

// Suspend 请求 run 级暂停：runtime 会等当前执行轮正常提交后停止下一轮调度，不取消正在运行的 task。
// Suspend requests a run-level pause. The runtime commits the current round, then stops scheduling the next round, without canceling running tasks.
func (r *Run) Suspend() {
	if r == nil || r.rt == nil || r.rt.pauseFlag == nil {
		return
	}
	r.rt.pauseFlag.Store(true)
	r.rt.wake()
}

type node struct {
	name string
	// Component 内节点的本地作用域，格式为 scope@root。root 是组件里的原名，不含 @。scope 可以含 @，从最后一个 @ 切开。
	// Local scope of nodes inside a Component, formatted as scope@root. root is the original name inside the component and contains no @. scope may contain @, so split at the last @.
	local  string
	exec   func(context.Context, *spirit) report
	actor  any
	router any
	// 节点是否具备独立工作域接入口资质；builder 只记录元信息，具体 frame/island 调度由 runtime 实现。
	// Whether the node can be the entry of its own work domain. The builder only records the metadata; frame and island scheduling belong to the runtime.
	dock    bool
	edgeIn  map[string]int
	edgeOut map[string]int
	// map[src_name]map[src_key]key
	// map[src_name]map[src_key]key.
	kmaps map[string]map[string]string
}
