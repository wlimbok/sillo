package graph

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/wlimbok/sillo/objects"
)

type mutexState struct {
	Locked bool
	// Frame 是持有这把锁的 frame。该 frame 结束时放开。
	// Frame is the frame that holds this lock. The lock is released when that frame ends.
	Frame string
}

// AcquireMutex 在进入节点前取得一把运行时锁。key 必填。frameLocal 为 false 时锁属于整个 run，为 true 时只属于当前 frame。
// 同名锁已被占用时，这次调度不会开始，任务留在待执行队列里，直到这把锁被放开。
// 节点不解释输入，输出就是输入。key 和 frameLocal 都是 config，不是连线输入。
// AcquireMutex takes a runtime lock before the node starts. key is required. A false frameLocal locks the whole run; true limits the lock to the current frame.
// When that lock is already held, this scheduling step does not start and the task stays pending until that lock is released.
// The node does not interpret its input. The output is the input. key and frameLocal are config, not wired inputs.
//
// 可配合 ReleaseMutex 使用。
// Can be used with ReleaseMutex.
type AcquireMutex struct {
	Key        string `json:"key"`
	FrameLocal bool   `json:"frameLocal"`
}

func (AcquireMutex) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	return maps.Clone(input), nil
}

// ReleaseMutex 放开 key 对应的运行时锁。frameLocal 必须和获取时一致，否则放的是另一把锁。
// 锁本来就不存在时也算放开成功。节点不解释输入，输出就是输入。key 和 frameLocal 都是 config。
// ReleaseMutex releases the runtime lock named by key. frameLocal must match the acquire, or a different lock is released.
// Releasing a lock that is not held still succeeds. The node does not interpret its input. The output is the input. key and frameLocal are config.
//
// 可配合 AcquireMutex 使用。
// Can be used with AcquireMutex.
type ReleaseMutex struct {
	Key        string `json:"key"`
	FrameLocal bool   `json:"frameLocal"`
}

func (ReleaseMutex) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	return maps.Clone(input), nil
}

func (b *Builder) validateMutexNodes() error {
	for name, node := range b.nodes {
		switch actor := node.actor.(type) {
		case AcquireMutex:
			if strings.TrimSpace(actor.Key) == "" {
				return fmt.Errorf("AcquireMutex %s requires key", name)
			}
		case *AcquireMutex:
			if actor == nil || strings.TrimSpace(actor.Key) == "" {
				return fmt.Errorf("AcquireMutex %s requires key", name)
			}
		case ReleaseMutex:
			if strings.TrimSpace(actor.Key) == "" {
				return fmt.Errorf("ReleaseMutex %s requires key", name)
			}
		case *ReleaseMutex:
			if actor == nil || strings.TrimSpace(actor.Key) == "" {
				return fmt.Errorf("ReleaseMutex %s requires key", name)
			}
		}
	}
	return nil
}

func mutexId(frameId, key string, frameLocal bool) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("key is required")
	}
	if frameLocal {
		if frameId == "" {
			return "", fmt.Errorf("frame id is required")
		}
		return "frame:" + frameId + ":" + key, nil
	}
	return "run:" + key, nil
}

func (rt *runtime) acquireMutex(frameId, key string, frameLocal bool) (bool, error) {
	if rt.State == nil {
		return false, fmt.Errorf("runtime not initialized")
	}
	lockId, err := mutexId(frameId, key, frameLocal)
	if err != nil {
		return false, err
	}
	if rt.State.Mutexes == nil {
		rt.State.Mutexes = make(map[string]mutexState)
	}
	if lock := rt.State.Mutexes[lockId]; lock.Locked {
		return false, nil
	}
	rt.State.Mutexes[lockId] = mutexState{Locked: true, Frame: frameId}
	return true, nil
}

func (rt *runtime) releaseMutex(frameId, key string, frameLocal bool) error {
	if rt.State == nil {
		return fmt.Errorf("runtime not initialized")
	}
	lockId, err := mutexId(frameId, key, frameLocal)
	if err != nil {
		return err
	}
	delete(rt.State.Mutexes, lockId)
	return nil
}

// startMutexNode 在节点开始前拿锁或放锁。AcquireMutex 没拿到锁时这次不开始。
// startMutexNode acquires or releases before the node starts. An AcquireMutex that does not get the lock does not start this time.
func (rt *runtime) startMutexNode(frameId, target string) bool {
	switch actor := rt.graph.nodes[target].actor.(type) {
	case AcquireMutex:
		acquired, err := rt.acquireMutex(frameId, actor.Key, actor.FrameLocal)
		return err != nil || acquired
	case *AcquireMutex:
		if actor == nil {
			return true
		}
		acquired, err := rt.acquireMutex(frameId, actor.Key, actor.FrameLocal)
		return err != nil || acquired
	case ReleaseMutex:
		_ = rt.releaseMutex(frameId, actor.Key, actor.FrameLocal)
	case *ReleaseMutex:
		if actor != nil {
			_ = rt.releaseMutex(frameId, actor.Key, actor.FrameLocal)
		}
	}
	return true
}
