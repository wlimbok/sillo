package graph

import (
	"maps"

	"github.com/wlimbok/sillo/internal/objects"
)

// registerPromise 用新的PromiseId覆盖同名绑定，旧执行结果因此不能写回新Promise。
// registerPromise replaces the binding of the same name with a new PromiseId, so an old execution result cannot write back to the new Promise.
func (rt *runtime) registerPromise(frameId, name, id string) {
	if rt.frameById(frameId) == nil || name == "" || id == "" {
		return
	}
	if rt.State.Promises == nil {
		rt.State.Promises = make(map[string]map[string]PromiseState)
	}
	if rt.State.Promises[frameId] == nil {
		rt.State.Promises[frameId] = make(map[string]PromiseState)
	}
	rt.State.Promises[frameId][name] = PromiseState{Id: id, Status: PromisePending}
}

// settlePromise 将匹配的pending Promise置为completed并保存结果。
// settlePromise marks the matching pending Promise completed and stores its result.
func (rt *runtime) settlePromise(frameId, name, id string, output map[string]*objects.Value) {
	if rt.frameById(frameId) == nil || name == "" || id == "" {
		return
	}
	promise, exists := rt.State.Promises[frameId][name]
	if !exists || promise.Id != id || promise.Status != PromisePending {
		return
	}
	promise.Status = PromiseCompleted
	promise.Result = maps.Clone(output)
	promise.Error = ""
	rt.State.Promises[frameId][name] = promise
}

// failPromise 将匹配的pending Promise置为failed并保存原因。
// failPromise marks the matching pending Promise failed and stores the reason.
func (rt *runtime) failPromise(frameId, name, id, reason string) {
	if rt.frameById(frameId) == nil || name == "" || id == "" {
		return
	}
	promise, exists := rt.State.Promises[frameId][name]
	if !exists || promise.Id != id || promise.Status != PromisePending {
		return
	}
	promise.Status = PromiseFailed
	promise.Result = nil
	promise.Error = reason
	rt.State.Promises[frameId][name] = promise
}

// promisesReady 判断Await依赖是否全部进入completed或failed终态。
// promisesReady reports whether every Await dependency is completed or failed. A name that is not registered yet is not ready.
func (rt *runtime) promisesReady(frameId string, names []string) bool {
	promises := rt.State.Promises[frameId]
	for _, name := range names {
		promise, exists := promises[name]
		if !exists {
			return false
		}
		switch promise.Status {
		case PromiseCompleted, PromiseFailed:
		default:
			return false
		}
	}
	return true
}

// getPromises 按名字顺序读取 frame 里的 Promise，并复制每份 Result。frame 不存在或名字未注册时，对应项是空状态和 false。
// getPromises reads the frame's Promises in name order and clones each Result. A missing frame or unregistered name is an empty state and false at that index.
func (rt *runtime) getPromises(frameId string, names []string) ([]PromiseState, []bool) {
	states := make([]PromiseState, len(names))
	exists := make([]bool, len(names))
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if rt.frameById(frameId) == nil {
		return states, exists
	}
	promises := rt.State.Promises[frameId]
	for i, name := range names {
		promise, ok := promises[name]
		if !ok {
			continue
		}
		promise.Result = maps.Clone(promise.Result)
		states[i] = promise
		exists[i] = true
	}
	return states, exists
}
