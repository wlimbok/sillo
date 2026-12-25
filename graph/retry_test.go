package graph

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/objects"
)

func retryNodePolicy(retry RetryPolicy) *NodePolicy {
	return &NodePolicy{Retry: &retry}
}

func TestRetryCreatesTaskWithNewIdentityAndBlocksNextFrameRound(t *testing.T) {
	var attempts atomic.Uint32
	var firstTask atomic.Pointer[task]
	var retryTask atomic.Pointer[task]
	var downstream atomic.Bool

	nodeOptions := map[string]*NodeOptions{}
	ensureOptions := func(name string) *NodeOptions {
		if nodeOptions[name] == nil {
			nodeOptions[name] = &NodeOptions{}
		}
		return nodeOptions[name]
	}
	next := func(name string, targets ...string) {
		options := ensureOptions(name)
		options.Next = append(options.Next, targets...)
	}
	optionsFor := func(name string, options *NodeOptions) *NodeOptions {
		configured := nodeOptions[name]
		if configured == nil {
			return options
		}
		if options == nil {
			return configured
		}
		options.Next = append(options.Next, configured.Next...)
		if len(configured.Keymaps) != 0 {
			if options.Keymaps == nil {
				options.Keymaps = map[string]map[string]string{}
			}
			for target, mapping := range configured.Keymaps {
				options.Keymaps[target] = mapping
			}
		}
		return options
	}
	next("work", []string{"downstream"}...)

	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			attempt := attempts.Add(1)
			sp := GetSpirit(ctx)
			if attempt == 1 {
				firstTask.Store(sp.task)
				if err := sp.SetCache("attempt", objects.NewValue(attempt)); err != nil {
					return nil, err
				}
				return nil, errors.New("temporary")
			}
			retryTask.Store(sp.task)
			if sp.GetCaches([]string{"attempt"})[0] != nil {
				return nil, errors.New("retry reused failed task cache")
			}
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, optionsFor("work", nil)).
		AddFuncActor("downstream", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			downstream.Store(true)
			return nil, nil
		}, optionsFor("downstream", nil)).
		SetEntry("work", nil).
		SetExit("downstream", nil).
		SetPolicy(Policy{Retry: &RetryPolicy{
			MaxAttempts: 1,
			Backoff: RetryBackoff{
				Mode:         BackoffFixed,
				InitialDelay: 50 * time.Millisecond,
			},
		}}).
		Build("retry-identity")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	var taskIds, opIds []string
	var retryCount, taskEndCount int
	var retryAttempt, retryMax uint
	var retrySource, retryNext, retryOpId string
	var downstreamBeforeRetry bool
	var status string
	if err := run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
		if objects.ValueTo[string](event.Meta["_executor"]) != "work" {
			return
		}
		switch event.Name {
		case TaskStartEvent:
			taskIds = append(taskIds, objects.ValueTo[string](event.Meta["_task_id"]))
			opIds = append(opIds, objects.ValueTo[string](event.Meta["_op_id"]))
		case RetryEvent:
			retryCount++
			retrySource = objects.ValueTo[string](event.Meta["_task_id"])
			retryOpId = objects.ValueTo[string](event.Meta["_op_id"])
			retryNext = objects.ValueTo[string](event.Data["nextTaskId"])
			retryAttempt = objects.ValueTo[uint](event.Data["attempt"])
			retryMax = objects.ValueTo[uint](event.Data["maxAttempts"])
			downstreamBeforeRetry = downstream.Load()
		case TaskEndEvent:
			taskEndCount++
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if attempts.Load() != 2 || retryCount != 1 || retryAttempt != 1 || retryMax != 1 || taskEndCount != 2 {
		t.Fatalf("unexpected retry execution: attempts=%d retries=%d retryAttempt=%d retryMax=%d taskEnds=%d", attempts.Load(), retryCount, retryAttempt, retryMax, taskEndCount)
	}
	if downstreamBeforeRetry || !downstream.Load() {
		t.Fatalf("downstream crossed retry barrier: before=%v after=%v", downstreamBeforeRetry, downstream.Load())
	}
	if firstTask.Load() == nil || retryTask.Load() == nil || firstTask.Load() == retryTask.Load() {
		t.Fatalf("retry did not create a new task object: first=%p retry=%p", firstTask.Load(), retryTask.Load())
	}
	if firstTask.Load().OpId == "" || firstTask.Load().OpId != retryTask.Load().OpId {
		t.Fatalf("retry changed logical operation identity: first=%q retry=%q", firstTask.Load().OpId, retryTask.Load().OpId)
	}
	if len(opIds) != 2 || opIds[0] != firstTask.Load().OpId || opIds[1] != firstTask.Load().OpId || retryOpId != firstTask.Load().OpId {
		t.Fatalf("task events lost operation identity: starts=%#v retry=%q want=%q", opIds, retryOpId, firstTask.Load().OpId)
	}
	if len(taskIds) != 2 || taskIds[0] == "" || taskIds[1] == "" || taskIds[0] == taskIds[1] {
		t.Fatalf("retry did not create a new task: %#v", taskIds)
	}
	if retrySource != taskIds[0] || retryNext != taskIds[1] {
		t.Fatalf("retry event did not link failed and queued tasks: source=%q next=%q tasks=%#v", retrySource, retryNext, taskIds)
	}
}

func TestOpIdChangesForNewLogicalExecution(t *testing.T) {
	var opIds []string
	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			opIds = append(opIds, GetSpirit(ctx).OpId())
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("op-id-new-execution")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected first status: %q", status)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected second status: %q", status)
	}
	if len(opIds) != 2 || opIds[0] == "" || opIds[1] == "" || opIds[0] == opIds[1] {
		t.Fatalf("new logical executions reused operation identity: %#v", opIds)
	}
}

func TestRouterRetryContinuesFromRouter(t *testing.T) {
	var routerCalls atomic.Uint32
	g, err := (&Builder{}).
		AddFuncRouter("work", func(ctx context.Context, _ map[string]*objects.Value) ([]Route, error) {
			sp := GetSpirit(ctx)
			if sp.GetCaches([]string{"router"})[0] != nil {
				return nil, errors.New("failed router cache was retained")
			}
			if err := sp.SetCache("router", objects.NewValue(true)); err != nil {
				return nil, err
			}
			if routerCalls.Add(1) == 1 {
				return nil, errors.New("router temporary")
			}
			return []Route{{Target: "_exit"}}, nil
		}, &NodeOptions{Policy: &NodePolicy{Retry: RetryPolicy{MaxAttempts: 1}}, Next: []string{"_exit"}}).
		SetEntry("work", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("retry-router")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var retryStage string
	var status string
	_ = g.Launch(Config{}).Range(func(event Event) {
		switch event.Name {
		case RetryEvent:
			retryStage = objects.ValueTo[string](event.Data["stage"])
		case EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != RuntimeStatusCompleted || routerCalls.Load() != 2 {
		t.Fatalf("unexpected router retry: status=%q router=%d", status, routerCalls.Load())
	}
	if retryStage != taskProgressRouter {
		t.Fatalf("unexpected retry stage: %q", retryStage)
	}
}

func TestRouterFailureResumesFromCheckpointStage(t *testing.T) {
	var routerCalls atomic.Uint32
	var opIds []string
	g, err := (&Builder{}).
		AddFuncRouter("work", func(ctx context.Context, _ map[string]*objects.Value) ([]Route, error) {
			sp := GetSpirit(ctx)
			opIds = append(opIds, sp.OpId())
			if sp.GetCaches([]string{"router"})[0] != nil {
				return nil, errors.New("router stage cache was not restored")
			}
			if err := sp.SetCache("router", objects.NewValue(true)); err != nil {
				return nil, err
			}
			if routerCalls.Add(1) == 1 {
				return nil, errors.New("router failed")
			}
			return []Route{{Target: "_exit"}}, nil
		}, &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("work", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("retry-router-checkpoint")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusNodeFailed || first.rt.CheckpointId == "" {
		t.Fatalf("unexpected first run: status=%q checkpoint=%q", status, first.rt.CheckpointId)
	}
	failed := first.rt.mainFrame().Tasks[0]
	if failed.Progress == nil || failed.Progress.Stage != taskProgressRouter || failed.Progress.Buffer["router"] != nil {
		t.Fatalf("router progress was not checkpointed at stage entry: %#v", failed.Progress)
	}
	var nodeErrStage, nodeErrOpId string
	for _, event := range first.History() {
		if event.Name != NodeErrEvent {
			continue
		}
		for _, value := range event.Data {
			details := objects.ValueTo[map[string]*objects.Value](value)
			if objects.ValueTo[string](details["executor"]) == "work" {
				nodeErrStage = objects.ValueTo[string](details["stage"])
				nodeErrOpId = objects.ValueTo[string](details["opId"])
			}
		}
	}
	if nodeErrStage != taskProgressRouter || nodeErrOpId != failed.OpId {
		t.Fatalf("NodeErrEvent missing retry state: stage=%q opId=%q", nodeErrStage, nodeErrOpId)
	}

	second := g.Launch(Config{Storer: storer, ThreadId: "thread", CheckpointId: first.rt.CheckpointId})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resumed status: %q", status)
	}
	if routerCalls.Load() != 2 {
		t.Fatalf("checkpoint resume repeated completed stage: router=%d", routerCalls.Load())
	}
	if len(opIds) != 2 || opIds[0] == "" || opIds[0] != opIds[1] {
		t.Fatalf("checkpoint resume changed logical operation identity: %#v", opIds)
	}
}

func TestResumeInputOverridesCurrentRouterStage(t *testing.T) {
	var inputs []string
	var routerInputs []string
	var routerCalls atomic.Uint32
	g, err := (&Builder{}).
		AddFuncActor("work", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			inputs = append(inputs, objects.ValueTo[string](input["value"]))
			return input, nil
		}, &NodeOptions{Next: []string{"workRouter"}}).
		AddFuncRouter("workRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(_ context.Context, input map[string]*objects.Value) ([]Route, error) {
				routerInputs = append(routerInputs, objects.ValueTo[string](input["value"]))
				if routerCalls.Add(1) == 1 {
					return nil, errors.New("router failed")
				}
				return []Route{{Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("work", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("retry-stage-override")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{
		Storer:   storer,
		ThreadId: "thread",
		Input:    map[string]*objects.Value{"value": objects.NewValue("old")},
	})
	if status := runStatus(first); status != RuntimeStatusNodeFailed || first.rt.CheckpointId == "" {
		t.Fatalf("unexpected first run: status=%q checkpoint=%q", status, first.rt.CheckpointId)
	}
	failed := first.rt.mainFrame().Tasks[0]
	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "thread",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			failed.Id: {"value": objects.NewValue("new")},
		},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resumed status: %q", status)
	}
	if !slices.Equal(inputs, []string{"old"}) || !slices.Equal(routerInputs, []string{"old", "new"}) || routerCalls.Load() != 2 {
		t.Fatalf("resume input did not replace router stage input: inputs=%#v routerInputs=%#v router=%d", inputs, routerInputs, routerCalls.Load())
	}
}

func TestRouterSuspendEventIncludesStageAndResumesRouter(t *testing.T) {
	var routerCalls atomic.Uint32
	g, err := (&Builder{}).
		AddFuncRouter("work", func(ctx context.Context, _ map[string]*objects.Value) ([]Route, error) {
			sp := GetSpirit(ctx)
			if routerCalls.Add(1) == 1 {
				if err := sp.SetCache("router", objects.NewValue(true)); err != nil {
					return nil, err
				}
				sp.Suspend(map[string]*objects.Value{"reason": objects.NewValue("wait")})
			}
			if !objects.ValueTo[bool](sp.GetCaches([]string{"router"})[0]) {
				return nil, errors.New("router suspend cache was not restored")
			}
			if !objects.ValueTo[bool](sp.ResumeValue()["resume"]) {
				return nil, errors.New("router resume value was not delivered")
			}
			return []Route{{Target: "_exit"}}, nil
		}, &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("work", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("retry-router-suspend-stage")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusSuspended || first.rt.CheckpointId == "" {
		t.Fatalf("unexpected suspended run: status=%q checkpoint=%q", status, first.rt.CheckpointId)
	}
	var taskId, opId, stage string
	for _, event := range first.History() {
		if event.Name != SuspendEvent {
			continue
		}
		for id, value := range event.Data {
			details := objects.ValueTo[map[string]*objects.Value](value)
			if objects.ValueTo[string](details["executor"]) == "work" {
				taskId = id
				opId = objects.ValueTo[string](details["opId"])
				stage = objects.ValueTo[string](details["stage"])
				if objects.ValueTo[string](details["resume"]) != "input" {
					t.Fatalf("SuspendEvent resume: %q", objects.ValueTo[string](details["resume"]))
				}
			}
		}
	}
	if taskId == "" || opId == "" || stage != taskProgressRouter || len(first.rt.mainFrame().Tasks) != 1 || opId != first.rt.mainFrame().Tasks[0].OpId {
		t.Fatalf("SuspendEvent missing task state: task=%q opId=%q stage=%q", taskId, opId, stage)
	}

	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "thread",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			taskId: {"resume": objects.NewValue(true)},
		},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resumed status: %q", status)
	}
	if routerCalls.Load() != 2 {
		t.Fatalf("router suspend did not resume router stage: router=%d", routerCalls.Load())
	}
}

func TestFinalFailureStopsAndPersistsOtherRetries(t *testing.T) {
	var terminalCalls atomic.Uint32
	var pendingCalls atomic.Uint32

	nodeOptions := map[string]*NodeOptions{}
	ensureOptions := func(name string) *NodeOptions {
		if nodeOptions[name] == nil {
			nodeOptions[name] = &NodeOptions{}
		}
		return nodeOptions[name]
	}
	next := func(name string, targets ...string) {
		options := ensureOptions(name)
		options.Next = append(options.Next, targets...)
	}
	optionsFor := func(name string, options *NodeOptions) *NodeOptions {
		configured := nodeOptions[name]
		if configured == nil {
			return options
		}
		if options == nil {
			return configured
		}
		options.Next = append(options.Next, configured.Next...)
		if len(configured.Keymaps) != 0 {
			if options.Keymaps == nil {
				options.Keymaps = map[string]map[string]string{}
			}
			for target, mapping := range configured.Keymaps {
				options.Keymaps[target] = mapping
			}
		}
		return options
	}
	next("_entry", []string{"terminal", "pending"}...)
	next("terminal", []string{"_exit"}...)
	next("pending", []string{"_exit"}...)

	g, err := (&Builder{}).
		AddFuncActor("terminal", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			if terminalCalls.Add(1) <= 2 {
				return nil, errors.New("terminal failure")
			}
			return nil, nil
		}, optionsFor("terminal", &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1, Backoff: RetryBackoff{InitialDelay: 5 * time.Millisecond}})})).
		AddFuncActor("pending", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			if pendingCalls.Add(1) == 1 {
				return nil, errors.New("pending failure")
			}
			return nil, nil
		}, optionsFor("pending", &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 2, Backoff: RetryBackoff{InitialDelay: 100 * time.Millisecond}})})).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		AddActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("retry-final-failure")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusNodeFailed {
		t.Fatalf("unexpected first status: %q", status)
	}
	if terminalCalls.Load() != 2 || pendingCalls.Load() != 1 {
		t.Fatalf("final failure did not stop sibling retry: terminal=%d pending=%d", terminalCalls.Load(), pendingCalls.Load())
	}
	main := first.rt.mainFrame()
	if len(main.Tasks) != 1 || main.Tasks[0].Request.Target != "terminal" || main.Tasks[0].Epoch != 1 {
		t.Fatalf("unexpected terminal task state: %#v", main.Tasks)
	}
	if len(main.Queue) != 1 || main.Queue[0].Request.Target != "pending" || main.Queue[0].Epoch != 1 {
		t.Fatalf("queued task state was not preserved: %#v", main.Queue)
	}
	if first.rt.CheckpointId == "" {
		t.Fatal("failed retry state was not checkpointed")
	}

	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "thread",
		CheckpointId: first.rt.CheckpointId,
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resumed status: %q", status)
	}
	if terminalCalls.Load() != 3 || pendingCalls.Load() != 2 {
		t.Fatalf("resume did not continue preserved attempts: terminal=%d pending=%d", terminalCalls.Load(), pendingCalls.Load())
	}
}

func TestCancelInterruptsRetryBackoff(t *testing.T) {
	var calls atomic.Uint32
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			calls.Add(1)
			return nil, errors.New("temporary")
		}, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 2, Backoff: RetryBackoff{InitialDelay: time.Hour}})}).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("retry-cancel")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	started := time.Now()
	storer := newMemoryTestStorer()
	run := g.Launch(Config{Storer: storer, ThreadId: "thread"})
	var status string
	var retrySeen, checkpointed bool
	if err := run.Range(func(event Event) {
		switch event.Name {
		case RetryEvent:
			retrySeen = true
		case StoreEvent:
			if retrySeen && objects.ValueTo[bool](event.Data["success"]) {
				checkpointed = true
				run.Cancel()
			}
		case EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
	if !checkpointed {
		t.Fatal("queued task was not checkpointed before backoff")
	}
	if calls.Load() != 1 {
		t.Fatalf("task retried after cancel: %d", calls.Load())
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("cancel did not interrupt retry backoff: %s", elapsed)
	}
}

func TestRetryPolicyRetriesTimeout(t *testing.T) {
	useMinimumTaskDuration(t, 5*time.Millisecond)
	var calls atomic.Uint32
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			if calls.Add(1) == 1 {
				time.Sleep(30 * time.Millisecond)
			}
			return nil, nil
		}, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1})}).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("retry-timeout")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 5 * time.Millisecond}}})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if calls.Load() != 2 {
		t.Fatalf("timeout was not retried: %d", calls.Load())
	}
}

func TestTimedOutRetryCannotWriteNextAttempt(t *testing.T) {
	useMinimumTaskDuration(t, 10*time.Millisecond)
	var calls atomic.Uint32
	secondStarted := make(chan struct{})
	lateWriteDone := make(chan struct{})
	var lateWriteErr error
	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if calls.Add(1) == 1 {
				<-ctx.Done()
				<-secondStarted
				lateWriteErr = sp.SetCache("late", objects.NewValue(true))
				close(lateWriteDone)
				return nil, nil
			}
			close(secondStarted)
			<-lateWriteDone
			if sp.GetCaches([]string{"late"})[0] != nil {
				return nil, errors.New("timed out attempt wrote into the next attempt")
			}
			return nil, nil
		}, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1})}).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("retry-timeout-isolation")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 10 * time.Millisecond}}})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if calls.Load() != 2 || lateWriteErr != errTaskInactive {
		t.Fatalf("timed out attempt wrote into the next attempt: calls=%d err=%v", calls.Load(), lateWriteErr)
	}
}

func TestTimedOutRetryCannotTakeMail(t *testing.T) {
	useMinimumTaskDuration(t, 10*time.Millisecond)
	var calls atomic.Uint32
	secondStarted := make(chan struct{})
	lateTakeDone := make(chan struct{})
	var lateTaken []Mail
	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if calls.Add(1) == 1 {
				<-ctx.Done()
				<-secondStarted
				lateTaken = sp.TakeMails([]string{"job"}, false)
				close(lateTakeDone)
				return nil, nil
			}
			close(secondStarted)
			<-lateTakeDone
			got := sp.TakeMails([]string{"job"}, false)
			if len(got) != 1 || got[0].Id != "m1" {
				return nil, errors.New("mail missing after timed out take")
			}
			return nil, nil
		}, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1})}).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("retry-timeout-mail")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	status := runStatus(g.Launch(Config{
		SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 10 * time.Millisecond}},
		Mails:     []Mail{{Id: "m1", Type: "job"}},
	}))
	if status != RuntimeStatusCompleted || calls.Load() != 2 || len(lateTaken) != 0 {
		t.Fatalf("timed out attempt took mail: status=%s calls=%d taken=%#v", status, calls.Load(), lateTaken)
	}
}

func TestRouterTimeoutRetriesFromRouterStage(t *testing.T) {
	useMinimumTaskDuration(t, 50*time.Millisecond)
	var nodeCalls atomic.Uint32
	var routerCalls atomic.Uint32
	secondRouterStarted := make(chan struct{}, 1)
	firstRouterDone := make(chan struct{})
	t.Cleanup(func() {
		select {
		case secondRouterStarted <- struct{}{}:
		default:
		}
	})
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			nodeCalls.Add(1)
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1}), Next: []string{"workRouter"}}).
		AddFuncRouter("workRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(ctx context.Context, _ map[string]*objects.Value) ([]Route, error) {
				if routerCalls.Add(1) == 1 {
					<-ctx.Done()
					<-secondRouterStarted
					close(firstRouterDone)
				} else {
					secondRouterStarted <- struct{}{}
				}
				return []Route{{Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1}), Next: []string{"_exit"}}).
		SetEntry("work", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("retry-router-timeout")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 50 * time.Millisecond}}})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	<-firstRouterDone
	if nodeCalls.Load() != 1 || routerCalls.Load() != 2 {
		t.Fatalf("router timeout repeated completed node: node=%d router=%d", nodeCalls.Load(), routerCalls.Load())
	}
}

func TestSuspendInterruptsRetryBackoff(t *testing.T) {
	var calls atomic.Uint32
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			calls.Add(1)
			return nil, errors.New("temporary")
		}, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 2, Backoff: RetryBackoff{InitialDelay: time.Hour}})}).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("retry-suspend")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	started := time.Now()
	run := g.Launch(Config{})
	var status string
	if err := run.Range(func(event Event) {
		if event.Name == RetryEvent {
			run.Suspend()
		}
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusSuspended || calls.Load() != 1 {
		t.Fatalf("unexpected suspended retry: status=%q calls=%d", status, calls.Load())
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("suspend did not interrupt retry backoff: %s", elapsed)
	}
	queue := run.rt.mainFrame().Queue
	if len(queue) != 1 {
		t.Fatalf("suspend lost queued task: %#v", queue)
	}
	queued := queue[0]
	if queued.Epoch != 1 || queued.ReadyAt.IsZero() {
		t.Fatalf("suspend lost queued task scheduling state: %#v", queued)
	}
}

func TestAsyncFinalFailureDiscardsRemainingRetries(t *testing.T) {
	var terminalCalls atomic.Uint32
	var pendingCalls atomic.Uint32

	nodeOptions := map[string]*NodeOptions{}
	ensureOptions := func(name string) *NodeOptions {
		if nodeOptions[name] == nil {
			nodeOptions[name] = &NodeOptions{}
		}
		return nodeOptions[name]
	}
	next := func(name string, targets ...string) {
		options := ensureOptions(name)
		options.Next = append(options.Next, targets...)
	}
	optionsFor := func(name string, options *NodeOptions) *NodeOptions {
		configured := nodeOptions[name]
		if configured == nil {
			return options
		}
		if options == nil {
			return configured
		}
		options.Next = append(options.Next, configured.Next...)
		if len(configured.Keymaps) != 0 {
			if options.Keymaps == nil {
				options.Keymaps = map[string]map[string]string{}
			}
			for target, mapping := range configured.Keymaps {
				options.Keymaps[target] = mapping
			}
		}
		return options
	}
	next("dock", []string{"terminal", "pending"}...)

	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "dock", As: "result"}, {Target: "finish", Await: []string{"result"}}}, nil
			}
		})("", nil), optionsFor("source", &NodeOptions{Next: []string{"dock", "finish"}})).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		AddFuncActor("terminal", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			terminalCalls.Add(1)
			return nil, errors.New("terminal failure")
		}, optionsFor("terminal", &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1, Backoff: RetryBackoff{InitialDelay: 5 * time.Millisecond}})})).
		AddFuncActor("pending", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			pendingCalls.Add(1)
			return nil, errors.New("pending failure")
		}, optionsFor("pending", &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 2, Backoff: RetryBackoff{InitialDelay: time.Hour}})})).
		AddFuncActor("finish", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"result"})
			promise := states[0]
			if promise.Status != PromiseFailed {
				return nil, errors.New("async failure promise was not settled")
			}
			return nil, nil
		}, optionsFor("finish", nil)).
		SetEntry("source", nil).
		SetExit("finish", nil).
		AddAsync("source", []string{"dock"}).
		Build("retry-async-failure")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if terminalCalls.Load() != 2 || pendingCalls.Load() != 1 {
		t.Fatalf("async final failure continued sibling retry: terminal=%d pending=%d", terminalCalls.Load(), pendingCalls.Load())
	}
	frames, err := run.Frames("")
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	index := slices.IndexFunc(frames, func(fr FrameInfo) bool { return fr.Dock == "dock" })
	if index < 0 || frames[index].Status != StatusFailed {
		t.Fatalf("async frame did not fail: %#v", frames)
	}
	failedFrame := run.rt.frameById(frames[index].Id)
	if len(failedFrame.Tasks) != 0 || len(failedFrame.Queue) != 0 {
		t.Fatalf("terminal async frame retained task state: tasks=%#v queue=%#v", failedFrame.Tasks, failedFrame.Queue)
	}
}

func TestRetryDelay(t *testing.T) {
	backoff := RetryBackoff{Mode: BackoffExponential, InitialDelay: time.Second, MaxDelay: 5 * time.Second, Multiplier: 2}
	for attempt, expected := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second} {
		if got := retryDelay(backoff, uint(attempt+1)); got != expected {
			t.Fatalf("attempt %d delay: got %s want %s", attempt+1, got, expected)
		}
	}
}

func TestSubGraphRouterRetryDoesNotRestartCompletedRuntime(t *testing.T) {
	var childCalls atomic.Uint32
	var routerCalls atomic.Uint32
	child, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			childCalls.Add(1)
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("retry-completed-child")
	if err != nil {
		t.Fatalf("build child graph: %v", err)
	}
	parent, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return child, nil }, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1}), Next: []string{"subRouter"}}).
		AddFuncRouter("subRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				if routerCalls.Add(1) == 1 {
					return nil, errors.New("parent router failed")
				}
				return []Route{{Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1}), Next: []string{"_exit"}}).
		SetEntry("sub", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("retry-completed-parent")
	if err != nil {
		t.Fatalf("build parent graph: %v", err)
	}
	if status := runStatus(parent.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if childCalls.Load() != 1 || routerCalls.Load() != 2 {
		t.Fatalf("graph router retry repeated completed subruntime: child=%d router=%d", childCalls.Load(), routerCalls.Load())
	}
}

func TestSubGraphNodeRetryContinuesExistingRuntime(t *testing.T) {
	var seedCalls atomic.Uint32
	var workCalls atomic.Uint32
	var firstSubRt atomic.Pointer[runtime]
	var retrySubRt atomic.Pointer[runtime]
	nodeOptions := map[string]*NodeOptions{}
	ensureOptions := func(name string) *NodeOptions {
		if nodeOptions[name] == nil {
			nodeOptions[name] = &NodeOptions{}
		}
		return nodeOptions[name]
	}
	next := func(name string, targets ...string) {
		options := ensureOptions(name)
		options.Next = append(options.Next, targets...)
	}
	optionsFor := func(name string, options *NodeOptions) *NodeOptions {
		configured := nodeOptions[name]
		if configured == nil {
			return options
		}
		if options == nil {
			return configured
		}
		options.Next = append(options.Next, configured.Next...)
		if len(configured.Keymaps) != 0 {
			if options.Keymaps == nil {
				options.Keymaps = map[string]map[string]string{}
			}
			for target, mapping := range configured.Keymaps {
				options.Keymaps[target] = mapping
			}
		}
		return options
	}
	next("seed", []string{"work"}...)

	child, err := (&Builder{}).
		AddFuncActor("seed", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			seedCalls.Add(1)
			return map[string]*objects.Value{"seed": objects.NewValue(true)}, nil
		}, optionsFor("seed", nil)).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if workCalls.Add(1) == 1 {
				firstSubRt.Store(sp.rt)
				return nil, errors.New("child failed")
			}
			retrySubRt.Store(sp.rt)
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, optionsFor("work", nil)).
		SetEntry("seed", nil).
		SetExit("work", nil).
		Build("retry-child")
	if err != nil {
		t.Fatalf("build child graph: %v", err)
	}
	parent, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return child, nil }, optionsFor("sub", nil)).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		SetPolicy(Policy{Retry: &RetryPolicy{MaxAttempts: 1}}).
		Build("retry-parent")
	if err != nil {
		t.Fatalf("build parent graph: %v", err)
	}

	var status string
	var taskIds []string
	var retrySource, retryNext, retryStage string
	var retryCount int
	if err := parent.Launch(Config{}).Range(func(event Event) {
		executor := objects.ValueTo[string](event.Meta["_executor"])
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
		if executor != "sub" {
			return
		}
		switch event.Name {
		case TaskStartEvent:
			taskIds = append(taskIds, objects.ValueTo[string](event.Meta["_task_id"]))
		case RetryEvent:
			retryCount++
			retrySource = objects.ValueTo[string](event.Meta["_task_id"])
			retryNext = objects.ValueTo[string](event.Data["nextTaskId"])
			retryStage = objects.ValueTo[string](event.Data["stage"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusCompleted || seedCalls.Load() != 1 || workCalls.Load() != 2 {
		t.Fatalf("subgraph retry restarted completed work: status=%q seed=%d work=%d", status, seedCalls.Load(), workCalls.Load())
	}
	if firstSubRt.Load() == nil || firstSubRt.Load() != retrySubRt.Load() {
		t.Fatalf("subgraph retry did not reuse runtime: first=%p retry=%p", firstSubRt.Load(), retrySubRt.Load())
	}
	if retryCount != 1 || retryStage != "" {
		t.Fatalf("unexpected subgraph retry event: count=%d stage=%q", retryCount, retryStage)
	}
	if len(taskIds) != 2 || taskIds[0] == taskIds[1] || retrySource != taskIds[0] || retryNext != taskIds[1] {
		t.Fatalf("retry event did not link graph task attempts: source=%q next=%q tasks=%#v", retrySource, retryNext, taskIds)
	}
}

func TestSubGraphRuntimeFailureUsesRetryPolicy(t *testing.T) {
	child, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "wait", Await: []string{"missing"}}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"wait"}}).
		AddFuncActor("wait", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("wait", nil).
		Build("retry-runtime-error-child")
	if err != nil {
		t.Fatalf("build child graph: %v", err)
	}
	parent, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return child, nil }, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1})}).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build("retry-runtime-error-parent")
	if err != nil {
		t.Fatalf("build parent graph: %v", err)
	}

	run := parent.Launch(Config{})
	var status string
	var taskStarts, retryCount int
	var retryStage string
	if err := run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
		if objects.ValueTo[string](event.Meta["_executor"]) != "sub" {
			return
		}
		switch event.Name {
		case TaskStartEvent:
			taskStarts++
		case RetryEvent:
			retryCount++
			retryStage = objects.ValueTo[string](event.Data["stage"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusNodeFailed || taskStarts != 2 || retryCount != 1 || retryStage != "" {
		t.Fatalf("unexpected runtime failure retry: status=%q starts=%d retries=%d stage=%q", status, taskStarts, retryCount, retryStage)
	}
	failed := run.rt.mainFrame().Tasks[0]
	if failed.Response == nil || failed.Response.Code != taskSubGraphRuntimeFailedCode || failed.SubRt == nil {
		t.Fatalf("subruntime failure state was not preserved: response=%#v subRt=%p", failed.Response, failed.SubRt)
	}
}

func TestNodeRetryPolicyOverridesGraph(t *testing.T) {
	var calls atomic.Uint32
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			calls.Add(1)
			return nil, errors.New("failed")
		}, &NodeOptions{Policy: &NodePolicy{Retry: RetryPolicy{MaxAttempts: 1}}}).
		SetEntry("work", nil).
		SetExit("work", nil).
		SetPolicy(Policy{Retry: &RetryPolicy{MaxAttempts: 3}}).
		Build("retry-node-override")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusNodeFailed {
		t.Fatalf("unexpected status: %q", status)
	}
	if calls.Load() != 2 {
		t.Fatalf("node retry policy did not override graph policy: %d", calls.Load())
	}
}

func TestNodeRetryPolicyDisablesGraphRetry(t *testing.T) {
	var calls atomic.Uint32
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			calls.Add(1)
			return nil, errors.New("failed")
		}, &NodeOptions{Policy: &NodePolicy{Retry: false}}).
		SetEntry("work", nil).
		SetExit("work", nil).
		SetPolicy(Policy{Retry: &RetryPolicy{MaxAttempts: 3}}).
		Build("retry-node-disabled")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusNodeFailed {
		t.Fatalf("unexpected status: %q", status)
	}
	if calls.Load() != 1 {
		t.Fatalf("node retry policy did not disable graph retry: %d", calls.Load())
	}
}

func TestBuilderRejectsNodeGraphRetryWithoutGraphPolicy(t *testing.T) {
	_, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Policy: &NodePolicy{Retry: true}}).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build()
	if err == nil {
		t.Fatal("node graph retry was accepted without graph policy")
	}
}

func TestBuilderRejectsGraphNodeDefaultRetryWithoutGraphPolicy(t *testing.T) {
	child, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("retry-policy-child")
	if err != nil {
		t.Fatalf("build child graph: %v", err)
	}
	_, err = (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return child, nil }, &NodeOptions{Policy: &NodePolicy{Retry: true}}).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build()
	if err == nil {
		t.Fatal("graph node default retry was accepted without graph policy")
	}
}

func TestBuilderRejectsInvalidRetryPolicy(t *testing.T) {
	_, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 0})}).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build()
	if err == nil {
		t.Fatal("invalid retry policy was accepted")
	}
}
