package graph

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	taskProgressRouter = "router"
)

func validateRetryPolicy(policy RetryPolicy) error {
	if policy.MaxAttempts < 1 {
		return fmt.Errorf("max retry attempts must be at least 1")
	}
	if policy.Backoff.InitialDelay < 0 {
		return fmt.Errorf("initial delay cannot be negative")
	}
	if policy.Backoff.MaxDelay < 0 {
		return fmt.Errorf("max delay cannot be negative")
	}
	if policy.Backoff.MaxDelay > 0 && policy.Backoff.MaxDelay < policy.Backoff.InitialDelay {
		return fmt.Errorf("max delay cannot be less than initial delay")
	}
	switch policy.Backoff.Mode {
	case "", BackoffFixed:
	case BackoffExponential:
		if policy.Backoff.Multiplier == 1 {
			return fmt.Errorf("exponential multiplier must be greater than 1")
		}
		if uint64(policy.Backoff.Multiplier) > uint64(1<<63-1) {
			return fmt.Errorf("exponential multiplier is too large")
		}
	default:
		return fmt.Errorf("unsupported backoff mode: %s", policy.Backoff.Mode)
	}
	return nil
}

func retryDelay(backoff RetryBackoff, retryAttempt uint) time.Duration {
	delay := backoff.InitialDelay
	if backoff.Mode != BackoffExponential || delay == 0 || retryAttempt <= 1 {
		return delay
	}
	multiplier := backoff.Multiplier
	if multiplier == 0 {
		multiplier = 2
	}
	limit := time.Duration(1<<63 - 1)
	if backoff.MaxDelay > 0 {
		limit = backoff.MaxDelay
	}
	for current := uint(1); current < retryAttempt; current++ {
		if delay > limit/time.Duration(multiplier) {
			return limit
		}
		delay *= time.Duration(multiplier)
	}
	return delay
}

func (g *Graph) retryPolicy(target string) *RetryPolicy {
	if g == nil || target == START || target == END {
		return nil
	}
	policy := g.policy.Retry
	if nodePolicy, exists := g.policies[target]; exists {
		switch retry := nodePolicy.Retry.(type) {
		case nil:
		case bool:
			if !retry {
				policy = nil
			}
		case RetryPolicy:
			policy = &retry
		case *RetryPolicy:
			policy = retry
		}
	}
	return policy
}

// buildRetryTask 新建下一attempt并浅转移可恢复现场；Graph节点继续原SubRt。
// buildRetryTask creates the next attempt and shallow-moves the recoverable site. A Graph node keeps its original nested runtime.
func (rt *runtime) buildRetryTask(failed *task) *task {
	if rt == nil || rt.graph == nil || rt.ctx == nil || rt.ctx.Err() != nil || failed == nil || failed.Request == nil || failed.Response == nil {
		return nil
	}
	policy := rt.graph.retryPolicy(failed.Request.Target)
	if policy == nil || failed.Epoch >= policy.MaxAttempts {
		return nil
	}

	nextEpoch := failed.Epoch + 1
	delay := retryDelay(policy.Backoff, nextEpoch)
	readyAt := time.Now().Add(delay).UTC()
	nextTaskId := uuid.NewString()
	next := &task{
		Id:      nextTaskId,
		OpId:    failed.OpId,
		FrameId: failed.FrameId,
		Epoch:   nextEpoch,
		ReadyAt: readyAt,
		SrcCmds: failed.SrcCmds,
		Inputs:  failed.Inputs,
		Request: &request{
			Target: failed.Request.Target,
			Input:  failed.Request.Input,
		},
		Progress: failed.Progress,
		SubRt:    failed.SubRt,
	}
	failed.Progress = nil
	failed.SubRt = nil
	return next
}

func (rt *runtime) hasQueuedTasks() bool {
	for _, fr := range rt.frames() {
		if fr != nil && fr.Status == StatusRunning && len(fr.Queue) > 0 {
			return true
		}
	}
	return false
}

func (rt *runtime) nextQueuedAt() time.Time {
	var next time.Time
	for _, fr := range rt.frames() {
		if fr == nil || fr.Status != StatusRunning {
			continue
		}
		for _, t := range fr.Queue {
			if t == nil || t.ReadyAt.IsZero() {
				continue
			}
			if next.IsZero() || t.ReadyAt.Before(next) {
				next = t.ReadyAt
			}
		}
	}
	return next
}
