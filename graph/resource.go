package graph

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/wlimbok/sillo/internal/objects"
)

type resourceLoading struct {
	done  chan struct{}
	value any
	err   error
}

func (rt *runtime) resourceSlotPrefix(frameId string) string {
	return fmt.Sprintf("__RESOURCE__@%p@%s@", rt, frameId)
}

func (rt *runtime) resourceSlotKey(frameId, resourceKey string) string {
	return rt.resourceSlotPrefix(frameId) + resourceKey
}

func (rt *runtime) getResource(ctx context.Context, task *task, key string) (any, error) {
	if rt == nil || rt.State == nil || rt.slot == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}
	if !rt.taskActive(task) {
		return nil, errTaskInactive
	}
	if rt.Status != StatusRunning {
		return nil, fmt.Errorf("runtime is not running")
	}
	if ctx == nil {
		ctx = rt.ctx
	}
	slotKey := rt.resourceSlotKey(task.FrameId, key)
	loading := &resourceLoading{done: make(chan struct{})}
	owner := false
	var existing any
	rt.slot.SetByFunc(slotKey, func(current any) any {
		if current == nil {
			owner = true
			return loading
		}
		existing = current
		return current
	})
	if !owner {
		if pending, ok := existing.(*resourceLoading); ok {
			select {
			case <-pending.done:
				return pending.value, pending.err
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return existing, nil
	}

	rt.rwLock.RLock()
	input, exists := rt.State.ResourceInputs[task.FrameId][key]
	input = maps.Clone(input)
	rt.rwLock.RUnlock()
	if !exists {
		loading.err = fmt.Errorf("resource input not found: %s", key)
		rt.slot.Delete(slotKey)
		close(loading.done)
		return nil, loading.err
	}
	// 先写成被打断。正常返回会盖掉这个错误。panic 时赋值不会发生，等待者看到错误，done 仍会被关掉。
	// Preset the interrupted error. A normal return overwrites it. A panic skips the assignment, so waiters see the error and done is still closed.
	loading.err = fmt.Errorf("resource %s interrupted", key)
	defer func() {
		if loading.err != nil {
			rt.slot.Delete(slotKey)
		}
		close(loading.done)
	}()
	loading.value, _, loading.err = rt.loadResource(ctx, task, key, input)
	return loading.value, loading.err
}

func (rt *runtime) loadResource(ctx context.Context, task *task, key string, input map[string]*objects.Value) (value any, outputKey string, err error) {
	if rt == nil || rt.State == nil || rt.slot == nil {
		return nil, "", fmt.Errorf("runtime not initialized")
	}
	if !rt.taskActive(task) {
		return nil, "", errTaskInactive
	}
	if rt.Status != StatusRunning {
		return nil, "", fmt.Errorf("runtime is not running")
	}
	if ctx == nil {
		ctx = rt.ctx
	}
	node, exists := rt.graph.nodes[key]
	if !exists {
		return nil, "", fmt.Errorf("resource node not found: %s", key)
	}
	switch resource := node.actor.(type) {
	case Resource:
		value, outputKey, err = resource.Load(ctx, maps.Clone(input))
	case ResourceFunc:
		value, outputKey, err = resource(ctx, maps.Clone(input))
	default:
		return nil, "", fmt.Errorf("node is not a resource: %s", key)
	}
	if err != nil {
		return nil, "", fmt.Errorf("load resource %s: %w", key, err)
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if value == nil {
		return nil, "", fmt.Errorf("resource %s returned nil", key)
	}
	if strings.TrimSpace(outputKey) == "" {
		return nil, "", fmt.Errorf("resource %s returned empty output key", key)
	}
	if !rt.taskActive(task) {
		return nil, "", errTaskInactive
	}
	rt.rwLock.Lock()
	if rt.State.ResourceInputs[task.FrameId] == nil {
		rt.State.ResourceInputs[task.FrameId] = make(map[string]map[string]*objects.Value)
	}
	rt.State.ResourceInputs[task.FrameId][key] = maps.Clone(input)
	rt.rwLock.Unlock()
	rt.slot.Set(rt.resourceSlotKey(task.FrameId, key), value)
	return value, outputKey, nil
}

func (rt *runtime) releaseFrameResources(frameId string) {
	if rt == nil || rt.slot == nil {
		return
	}
	prefix := rt.resourceSlotPrefix(frameId)
	for key := range rt.slot.Value() {
		if strings.HasPrefix(key, prefix) {
			rt.slot.Delete(key)
		}
	}
	if rt.State != nil {
		delete(rt.State.ResourceInputs, frameId)
	}
}
