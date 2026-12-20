package graph

import (
	"fmt"
	"maps"

	"github.com/wlimbok/sillo/internal/objects"
)

func (rt *runtime) frameOutput(frameId, nodeName string) map[string]*objects.Value {
	if rt.State == nil || rt.State.Outputs == nil || rt.State.Outputs[frameId] == nil {
		return nil
	}
	return maps.Clone(rt.State.Outputs[frameId][nodeName])
}

func (rt *runtime) getShared(keys []string) []*objects.Value {
	values := make([]*objects.Value, len(keys))
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if rt.State == nil {
		return values
	}
	for i, key := range keys {
		values[i] = rt.Shared[key]
	}
	return values
}

func (rt *runtime) setShared(t *task, k string, v *objects.Value) error {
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
	rt.Shared[k] = v
	rt.internalEvent(rt.buildTaskEvent(rt.frameById(t.FrameId), t, Event{Name: ShareEvent, Data: map[string]*objects.Value{
		"values":  objects.NewValue(maps.Clone(rt.Shared)),
		"updates": objects.NewValue([]objects.KVS[string, *objects.Value]{{Key: k, Val: v}}),
	}}))
	return nil
}

func (rt *runtime) deleteShared(t *task, keys []string) error {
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
	removed := make([]objects.KVS[string, *objects.Value], 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, done := seen[key]; done {
			continue
		}
		seen[key] = struct{}{}
		if _, exists := rt.Shared[key]; !exists {
			continue
		}
		delete(rt.Shared, key)
		removed = append(removed, objects.KVS[string, *objects.Value]{Key: key})
	}
	if len(removed) == 0 {
		return nil
	}
	rt.internalEvent(rt.buildTaskEvent(rt.frameById(t.FrameId), t, Event{Name: ShareEvent, Data: map[string]*objects.Value{
		"values":  objects.NewValue(maps.Clone(rt.Shared)),
		"updates": objects.NewValue(removed),
	}}))
	return nil
}

func (rt *runtime) getCargos(t *task, keys []string) []*objects.Value {
	values := make([]*objects.Value, len(keys))
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if t == nil || rt.State == nil || rt.State.Rack == nil {
		return values
	}
	cargo := rt.State.Rack[t.FrameId]
	for i, key := range keys {
		values[i] = cargo[key]
	}
	return values
}

func (rt *runtime) setCargo(t *task, k string, v *objects.Value) error {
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
	if rt.State.Rack == nil {
		rt.State.Rack = make(map[string]map[string]*objects.Value)
	}
	if rt.State.Rack[t.FrameId] == nil {
		rt.State.Rack[t.FrameId] = make(map[string]*objects.Value)
	}
	rt.State.Rack[t.FrameId][k] = v
	rt.internalEvent(rt.buildTaskEvent(rt.frameById(t.FrameId), t, Event{Name: RackEvent, Data: map[string]*objects.Value{
		"values":  objects.NewValue(maps.Clone(rt.State.Rack[t.FrameId])),
		"updates": objects.NewValue([]objects.KVS[string, *objects.Value]{{Key: k, Val: v}}),
	}}))
	return nil
}

// rack：runtime周期内的 frame-local 缓存空间，start节点开辟，end节点释放，对应数据为cargo。
// rack is frame-local cache for the runtime lifetime. The start node allocates it, the end node releases it, and the data is cargo.
func (rt *runtime) createRack() {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if rt.State.Rack == nil {
		rt.State.Rack = make(map[string]map[string]*objects.Value)
	}
}

func (rt *runtime) releaseRack() {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	rt.State.Rack = make(map[string]map[string]*objects.Value)
}

func (rt *runtime) getCaches(t *task, keys []string) []*objects.Value {
	values := make([]*objects.Value, len(keys))
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if t == nil || rt.State == nil || rt.State.Buffers == nil {
		return values
	}
	cache := rt.State.Buffers[t.FrameId][t.Id]
	for i, key := range keys {
		values[i] = cache[key]
	}
	return values
}

func (rt *runtime) setCache(t *task, k string, v *objects.Value) error {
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
	if rt.State.Buffers == nil {
		rt.State.Buffers = make(map[string]map[string]map[string]*objects.Value)
	}
	if rt.State.Buffers[t.FrameId] == nil {
		rt.State.Buffers[t.FrameId] = make(map[string]map[string]*objects.Value)
	}
	if rt.State.Buffers[t.FrameId][t.Id] == nil {
		rt.State.Buffers[t.FrameId][t.Id] = make(map[string]*objects.Value)
	}
	rt.State.Buffers[t.FrameId][t.Id][k] = v
	return nil
}

// buffer：task周期内的缓存空间，对应数据为cache。
// buffer is cache for one task's lifetime. The data is the task cache.
func (rt *runtime) createBuffer(t *task) {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if rt.State.Buffers == nil {
		rt.State.Buffers = make(map[string]map[string]map[string]*objects.Value)
	}
	if rt.State.Buffers[t.FrameId] == nil {
		rt.State.Buffers[t.FrameId] = make(map[string]map[string]*objects.Value)
	}
	if rt.State.Buffers[t.FrameId][t.Id] == nil {
		rt.State.Buffers[t.FrameId][t.Id] = make(map[string]*objects.Value)
	}
}

func (rt *runtime) snapshotBuffer(t *task) map[string]*objects.Value {
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if rt.State == nil || rt.State.Buffers == nil || rt.State.Buffers[t.FrameId] == nil {
		return nil
	}
	return maps.Clone(rt.State.Buffers[t.FrameId][t.Id])
}

func (rt *runtime) restoreBuffer(t *task, buffer map[string]*objects.Value) {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if rt.State.Buffers == nil {
		rt.State.Buffers = make(map[string]map[string]map[string]*objects.Value)
	}
	if rt.State.Buffers[t.FrameId] == nil {
		rt.State.Buffers[t.FrameId] = make(map[string]map[string]*objects.Value)
	}
	rt.State.Buffers[t.FrameId][t.Id] = maps.Clone(buffer)
}

func (rt *runtime) releaseBuffer(t *task) {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	delete(rt.State.Buffers[t.FrameId], t.Id)
	if len(rt.State.Buffers[t.FrameId]) == 0 {
		delete(rt.State.Buffers, t.FrameId)
	}
}

func (rt *runtime) getSlot() map[string]any {
	return rt.slot.Value()
}

func (rt *runtime) setSlot(t *task, k string, v any) error {
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if rt.State == nil || rt.slot == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if !rt.taskActive(t) {
		return errTaskInactive
	}
	if rt.Status != StatusRunning {
		return fmt.Errorf("runtime is not running")
	}
	if o, ok := rt.getSlot()[SlotName].(*objects.Map[string, any]); ok {
		o.Set(k, v)
	} else {
		rt.slot.Set(SlotName, objects.NewMap(map[string]any{k: v}))
	}
	return nil
}
