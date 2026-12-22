package graph

import (
	"maps"
	"slices"

	"github.com/wlimbok/sillo/internal/objects"
)

func (e Event) clone() Event {
	e.Data = maps.Clone(e.Data)
	e.Meta = maps.Clone(e.Meta)
	return e
}

func (rt *runtime) internalEvent(e Event) {
	if rt == nil || rt.eventPipe == nil {
		return
	}
	meta := maps.Clone(e.Meta)
	if meta == nil {
		meta = make(map[string]*objects.Value)
	}
	if rt.State != nil {
		maps.Copy(meta, rt.State.Meta)
	}
	meta["_graph_id"] = objects.NewValue(rt.GraphId)
	if rt.ThreadId != "" {
		meta["_thread_id"] = objects.NewValue(rt.ThreadId)
	}
	// 子图事件已经带了自己的 _run_id 和直接父 runtime。本层只给还没有的事件写上。
	// A subgraph event already carries its own _run_id and its direct parent runtime. This layer writes them only when the event does not have them.
	if _, exists := meta["_run_id"]; !exists && rt.RunId != "" {
		meta["_run_id"] = objects.NewValue(rt.RunId)
	}
	if _, exists := meta["_parent_run_id"]; !exists && rt.parentRunId != "" {
		meta["_parent_run_id"] = objects.NewValue(rt.parentRunId)
	}
	if _, exists := meta["_parent_frame_id"]; !exists && rt.parentFrameId != "" {
		meta["_parent_frame_id"] = objects.NewValue(rt.parentFrameId)
	}
	if _, exists := meta["_parent_op_id"]; !exists && rt.parentOpId != "" {
		meta["_parent_op_id"] = objects.NewValue(rt.parentOpId)
	}
	// 子图事件已经带了从第二层接下来的 _node_path。本层只给还没有的事件写上。
	// A subgraph event already carries the _node_path built from the second layer. This layer writes it only when the event does not have one.
	if _, exists := meta["_node_path"]; !exists && rt.nodePath != "" {
		meta["_node_path"] = objects.NewValue(rt.nodePath)
	}
	switch e.Name {
	case StoreEvent, ErrEvent, NodeErrEvent, SuspendEvent, IdleEvent, CancelEvent:
		if rt.CheckpointId != "" {
			meta["_checkpoint_id"] = objects.NewValue(rt.CheckpointId)
		}
	}
	rt.eventPipe.Push(Event{Meta: meta, Name: e.Name, Data: maps.Clone(e.Data)})
}

func (rt *runtime) listEventHistory() []Event {
	events := rt.eventPipe.History()
	for i := range events {
		events[i] = events[i].clone()
	}
	return events
}

// buildTaskEvent 使用调用方持有的所属 frame 补充事件元数据。只写入创建后不再变化的字段。
// buildTaskEvent fills event metadata from the frame held by the caller. It writes only fields that do not change after creation.
func (rt *runtime) buildTaskEvent(fr *frame, t *task, e Event) Event {
	meta := maps.Clone(e.Meta)
	if meta == nil {
		meta = make(map[string]*objects.Value)
	}
	if t != nil {
		meta["_task_id"] = objects.NewValue(t.Id)
		meta["_op_id"] = objects.NewValue(t.OpId)
		if fr != nil {
			trigger := map[string]any(nil)
			if fr.Trigger.Author != "" || fr.Trigger.TaskId != "" || fr.Trigger.FrameId != "" {
				trigger = map[string]any{
					"author":  fr.Trigger.Author,
					"taskId":  fr.Trigger.TaskId,
					"frameId": fr.Trigger.FrameId,
				}
			}
			meta["_frame"] = objects.NewValue(map[string]any{
				"id":       fr.Id,
				"parentId": fr.ParentId,
				"path":     slices.Clone(fr.Path),
				"dock":     fr.Dock,
				"trigger":  trigger,
			})
		}
		if t.Request != nil {
			if rt.nodePath == "" {
				meta["_executor"] = objects.NewValue(t.Request.Target)
			} else {
				meta["_executor"] = objects.NewValue(rt.nodePath + "." + t.Request.Target)
			}
		}
	}
	e.Meta = meta
	return e
}

// emitEvent 只接受这次执行的 context 还没取消的 Spirit 事件。
// emitEvent accepts only Spirit events from an attempt whose context is not canceled.
func (rt *runtime) emitEvent(fr *frame, t *task, e Event) {
	rt.rwLock.RLock()
	defer rt.rwLock.RUnlock()
	if !rt.taskActive(t) || rt.Status != StatusRunning {
		return
	}
	rt.internalEvent(rt.buildTaskEvent(fr, t, e))
}
