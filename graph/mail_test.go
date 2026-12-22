package graph

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestPostMailResolvesNameAndFallsBackToId(t *testing.T) {
	first := &frame{Id: "f0/0", Name: "worker", Status: StatusRunning, Trigger: command{Route: Route{As: "promise"}}}
	second := &frame{Id: "f0/1", Name: "other", Status: StatusRunning}
	rt := &runtime{
		vessel: vessel{
			Status: StatusRunning,
			State: &state{
				Frames:   []*frame{first, second},
				FramePos: map[string]int{first.Id: 0, second.Id: 1},
			},
		},
	}

	if err := rt.postMail(nil, "", "worker", Mail{Type: "name"}); err != nil {
		t.Fatalf("post by name: %v", err)
	}
	if err := rt.postMail(nil, "", second.Id, Mail{Type: "id"}); err != nil {
		t.Fatalf("post by frame id: %v", err)
	}
	if got := rt.State.Mails[first.Id]; len(got) != 1 || got[0].Type != "name" {
		t.Fatalf("name mail was not routed: %#v", got)
	}
	if got := rt.State.Mails[second.Id]; len(got) != 1 || got[0].Type != "id" {
		t.Fatalf("id fallback mail was not routed: %#v", got)
	}

	rt.State.Frames = append(rt.State.Frames, &frame{Id: "f0/2", Name: "worker"})
	if err := rt.postMail(nil, "", "worker", Mail{Type: "ambiguous"}); err == nil {
		t.Fatal("duplicate frame name was not rejected")
	}
}

func TestFrameNameCanBeChangedAndMustBeUnique(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	main := &frame{Id: MainFrameId, Name: MainFrameName, Status: StatusRunning, ctx: ctx}
	child := &frame{Id: "f0/0", Status: StatusRunning, ctx: ctx}
	other := &frame{Id: "f0/1", Name: "taken", Status: StatusRunning, ctx: ctx}
	rt := &runtime{
		ctx: ctx,
		vessel: vessel{
			Status: StatusRunning,
			State: &state{
				Frames:   []*frame{main, child, other},
				FramePos: map[string]int{main.Id: 0, child.Id: 1, other.Id: 2},
			},
		},
	}
	currentTask := &task{FrameId: child.Id}
	if err := rt.setFrameName(currentTask, "first"); err != nil {
		t.Fatalf("set initial frame name: %v", err)
	}
	if err := rt.setFrameName(currentTask, "taken"); err == nil {
		t.Fatal("duplicate frame name was accepted")
	}
	if err := rt.setFrameName(currentTask, "second"); err != nil {
		t.Fatalf("rename frame: %v", err)
	}
	if child.Name != "second" {
		t.Fatalf("frame was not renamed: %q", child.Name)
	}
	otherTask := &task{FrameId: other.Id}
	if err := rt.setFrameName(otherTask, "first"); err != nil {
		t.Fatalf("renamed frame's previous name was not released: %v", err)
	}
	if err := rt.setFrameName(currentTask, ""); err != nil || child.Name != "" {
		t.Fatalf("clear frame name: name=%q err=%v", child.Name, err)
	}
	mainTask := &task{FrameId: main.Id}
	if err := rt.setFrameName(mainTask, "other"); err == nil || main.Name != MainFrameName {
		t.Fatalf("main frame rename: name=%q err=%v", main.Name, err)
	}
}

func TestFrameLocalMailListener(t *testing.T) {
	childStarted := make(chan struct{})
	mailHandled := make(chan struct{})
	releaseHold := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseHold) }) })

	launch := ActorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
		return nil, nil
	})
	var started sync.Once
	var sawNamedFrame atomic.Bool
	// 起名和等信分成两步。等信那次 TaskStart 在 frame 已有名字之后发出，不依赖 TakeMails 是否先进入 idle。
	// Naming and waiting are separate. The waiting task starts after the frame already has a name, whether or not TakeMails idles first.
	namer := ActorFunc(func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
		if err := GetSpirit(ctx).SetFrameName("worker"); err != nil {
			return nil, err
		}
		started.Do(func() { close(childStarted) })
		return nil, nil
	})
	listener := ActorFunc(func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
		mails := GetSpirit(ctx).TakeMails([]string{"local"}, true)
		if len(mails) != 1 || objects.ValueTo[string](mails[0].Body["value"]) != "hello" {
			panic("unexpected local mail")
		}
		close(mailHandled)
		return nil, nil
	})

	g, err := (&Builder{}).
		AddFuncActor("launch", launch, &NodeOptions{Next: []string{"launchRouter"}}).
		AddFuncRouter("launchRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "worker", As: "workerResult"}, {Target: "hold"}, {Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"worker", "hold", "_exit"}}).
		AddFuncActor("worker", namer, &NodeOptions{Dock: true, Next: []string{"listen"}}).
		AddFuncActor("listen", listener, nil).
		AddFuncActor("hold", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-releaseHold
			return nil, nil
		}, nil).
		SetEntry("launch", nil).
		AddAsync("launchRouter", []string{"worker"}).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("frame-local-mail")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{})
	statusCh := make(chan string, 1)
	go func() {
		status := ""
		_ = run.Range(func(event Event) {
			if event.Name == TaskStartEvent {
				frame := objects.ValueTo[map[string]any](event.Meta["_frame"])
				if frame["dock"] == "worker" && objects.ValueTo[string](event.Meta["_executor"]) == "listen" {
					sawNamedFrame.Store(true)
				}
			}
			if event.Name == EofEvent {
				status = objects.ValueTo[string](event.Data["status"])
			}
		})
		statusCh <- status
	}()
	select {
	case <-childStarted:
	case <-time.After(time.Second):
		t.Fatal("child frame did not start")
	}
	var workerInfo FrameInfo
	var workerFound bool
	frames, err := run.Frames("")
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	for _, ref := range frames {
		if ref.Name == "worker" {
			workerInfo = ref
			workerFound = true
			break
		}
	}
	if !workerFound || workerInfo.Dock != "worker" || workerInfo.ParentId != MainFrameId {
		t.Fatalf("unexpected worker frame: %#v", workerInfo)
	}
	if err := run.Post("", "worker", Mail{Type: "local", Body: map[string]*objects.Value{"value": objects.NewValue("hello")}}); err != nil {
		t.Fatalf("post frame mail: %v", err)
	}
	releaseOnce.Do(func() { close(releaseHold) })
	select {
	case <-mailHandled:
	case <-time.After(time.Second):
		t.Fatal("frame-local listener did not handle mail")
	}
	select {
	case status := <-statusCh:
		if status != RuntimeStatusCompleted {
			t.Fatalf("unexpected status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("graph did not complete")
	}
	if err := run.rt.postMail(nil, "", workerInfo.Id, Mail{Type: "local"}); err == nil {
		t.Fatal("completed frame accepted mail")
	}
	if !sawNamedFrame.Load() {
		t.Fatal("listen task did not start")
	}
}
func TestTakeMailsReceivesSelectedMails(t *testing.T) {
	var received []Mail
	g, err := (&Builder{}).
		AddFuncActor("main", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			received = GetSpirit(ctx).TakeMails([]string{"message"}, true)
			return nil, nil
		}, &NodeOptions{Next: []string{"handler"}}).
		AddFuncActor("handler", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("main", nil).
		SetExit("handler", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{})
	if err := run.Post("", MainFrameId, Mail{Type: "message", Body: map[string]*objects.Value{"value": objects.NewValue("hello")}}); err != nil {
		t.Fatalf("post mail: %v", err)
	}
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if len(received) != 1 || received[0].Type != "message" || objects.ValueTo[string](received[0].Body["value"]) != "hello" {
		t.Fatalf("handler did not receive mail payload: %#v", received)
	}
}

func TestTakeMailsTakesAllSelectedTypesAndLeavesOthers(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	var first, second []Mail
	g, err := (&Builder{}).
		AddFuncActor("main", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(started)
			<-release
			sp := GetSpirit(ctx)
			first = sp.TakeMails([]string{"message", "notice"}, false)
			second = sp.TakeMails([]string{"trigger"}, false)
			return nil, nil
		}, nil).
		SetEntry("main", nil).
		SetExit("main", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("node did not start")
	}
	if err := run.Post("", MainFrameId, Mail{Id: "trigger-1", Type: "trigger"}, Mail{Id: "message-1", Type: "message"}, Mail{Id: "notice-1", Type: "notice"}); err != nil {
		t.Fatalf("post mail: %v", err)
	}
	once.Do(func() { close(release) })
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if len(first) != 2 || first[0].Type != "message" || first[1].Type != "notice" || len(second) != 1 || second[0].Type != "trigger" {
		t.Fatalf("selected mails were not split: first=%#v second=%#v", first, second)
	}
	var consumed, consumedIDs [][]string
	for _, event := range run.History() {
		if event.Name != TakeMailsEvent {
			continue
		}
		consumed = append(consumed, objects.ValueTo[[]string](event.Data["types"]))
		consumedIDs = append(consumedIDs, objects.ValueTo[[]string](event.Data["ids"]))
	}
	if len(consumed) != 2 || !slices.Equal(consumed[0], []string{"message", "notice"}) || !slices.Equal(consumed[1], []string{"trigger"}) {
		t.Fatalf("consumed mail types: %#v", consumed)
	}
	if len(consumedIDs) != 2 || !slices.Equal(consumedIDs[0], []string{"message-1", "notice-1"}) || !slices.Equal(consumedIDs[1], []string{"trigger-1"}) {
		t.Fatalf("consumed mail IDs: %#v", consumedIDs)
	}
}
func TestTakeMailsWithoutWaitReturnsEmpty(t *testing.T) {
	var got []Mail
	var called bool
	g, err := (&Builder{}).
		AddFuncActor("main", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			called = true
			got = GetSpirit(ctx).TakeMails([]string{"end"}, false)
			return nil, nil
		}, nil).
		SetEntry("main", nil).
		SetExit("main", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{})
	if status := runStatus(run); status != RuntimeStatusCompleted || !called || got != nil {
		t.Fatalf("empty take did not finish: status call=%v got=%#v", called, got)
	}
	for _, event := range run.History() {
		if event.Name == TakeMailsEvent {
			t.Fatalf("empty take emitted mail event: %#v", event.Data)
		}
	}
}
func TestOrdinaryGraphKeepsMailUntilTaken(t *testing.T) {
	gateStarted := make(chan struct{})
	releaseGate := make(chan struct{})
	var startOnce sync.Once
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseGate) }) })

	g, err := (&Builder{}).
		AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			startOnce.Do(func() { close(gateStarted) })
			<-releaseGate
			return nil, nil
		}, nil).
		SetEntry("gate", nil).
		SetExit("gate", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	select {
	case <-gateStarted:
	case <-time.After(time.Second):
		t.Fatal("gate task did not start")
	}
	if err := run.Post("", MainFrameId, Mail{Type: "ignored"}); err != nil {
		t.Fatalf("running frame rejected mail: %v", err)
	}
	if len(run.rt.State.Mails[MainFrameId]) != 1 || run.rt.State.Mails[MainFrameId][0].Type != "ignored" {
		t.Fatalf("untaken mail was not kept: %#v", run.rt.State.Mails[MainFrameId])
	}
	releaseOnce.Do(func() { close(releaseGate) })
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
}

func TestTakeMailsWaitsForTheNextBatch(t *testing.T) {
	handlerStarted := make(chan struct{})
	releaseHandler := make(chan struct{})
	var handlerOnce sync.Once
	t.Cleanup(func() { handlerOnce.Do(func() { close(releaseHandler) }) })
	var mu sync.Mutex
	batches := [][]string{}
	g, err := (&Builder{}).
		AddFuncActor("handler", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			for len(batches) < 2 {
				mails := sp.TakeMails([]string{"first", "second"}, true)
				types := make([]string, 0, len(mails))
				for _, mail := range mails {
					types = append(types, mail.Type)
				}
				mu.Lock()
				batches = append(batches, types)
				call := len(batches)
				mu.Unlock()
				if call == 1 {
					close(handlerStarted)
					<-releaseHandler
				}
			}
			return nil, nil
		}, nil).
		SetEntry("handler", nil).
		SetExit("handler", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{})
	if err := run.Post("", MainFrameId, Mail{Type: "first"}); err != nil {
		t.Fatalf("post first mail: %v", err)
	}
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	if err := run.Post("", MainFrameId, Mail{Type: "second"}); err != nil {
		t.Fatalf("post second mail: %v", err)
	}
	handlerOnce.Do(func() { close(releaseHandler) })
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(batches) != 2 || !slices.Equal(batches[0], []string{"first"}) || !slices.Equal(batches[1], []string{"second"}) {
		t.Fatalf("mail batches were mixed: %#v", batches)
	}
}

func TestPostAndFramesSelectRetainedRuntime(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var got atomic.Value
	sub, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			once.Do(func() { close(entered) })
			<-release
			mails := GetSpirit(ctx).TakeMails([]string{"note"}, false)
			if len(mails) == 1 {
				got.Store(mails[0].Type)
			}
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("runtime-sub")
	if err != nil {
		t.Fatalf("build subgraph: %v", err)
	}
	holdEntered := make(chan struct{})
	releaseHold := make(chan struct{})
	var holdOnce sync.Once
	g, err := (&Builder{}).
		AddFuncRouter("source", func(context.Context, map[string]*objects.Value) ([]Route, error) {
			return []Route{{Target: "hold"}, {Target: "sub"}}, nil
		}, &NodeOptions{Next: []string{"hold", "sub"}}).
		AddFuncActor("hold", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			holdOnce.Do(func() { close(holdEntered) })
			<-releaseHold
			return nil, nil
		}, nil).
		AddGraphActor("sub", func() (*Graph, error) { return sub, nil }, &NodeOptions{Next: []string{"_exit"}}).
		AddFuncActor("_exit", nil, nil).
		SetEntry("source", nil).
		SetExit("_exit", nil).
		Build("runtime-parent")
	if err != nil {
		t.Fatalf("build parent: %v", err)
	}
	run := g.Launch(Config{})
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("subgraph did not start")
	}
	select {
	case <-holdEntered:
	case <-time.After(time.Second):
		t.Fatal("parent hold did not start")
	}
	var id string
	for range 50 {
		for _, event := range run.History() {
			if event.Name == StartEvent && objects.ValueTo[string](event.Meta["_node_path"]) == "sub" {
				id = objects.ValueTo[string](event.Meta["_run_id"])
			}
		}
		if id != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("subgraph run id was not emitted")
	}
	current, err := run.Frames("")
	if err != nil {
		t.Fatalf("current frames: %v", err)
	}
	if len(current) != 1 || current[0].Id != MainFrameId {
		t.Fatalf("current frames include another runtime: %#v", current)
	}
	nested, err := run.Frames(id)
	if err != nil {
		t.Fatalf("subgraph frames: %v", err)
	}
	if len(nested) != 1 || nested[0].Id != MainFrameId {
		t.Fatalf("subgraph frames: %#v", nested)
	}
	if err := run.Post("", MainFrameId, Mail{Type: "parent"}); err != nil {
		t.Fatalf("post current runtime: %v", err)
	}
	if err := run.Post(id, MainFrameId, Mail{Type: "note"}); err != nil {
		t.Fatalf("post subgraph runtime: %v", err)
	}
	if err := run.Post("missing", MainFrameId, Mail{Type: "nope"}); err == nil {
		t.Fatal("missing runtime accepted mail")
	}
	close(release)
	close(releaseHold)
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if got.Load() != "note" {
		t.Fatalf("subgraph mail: %#v", got.Load())
	}
	if _, err := run.Frames(id); err == nil {
		t.Fatal("released runtime still listed frames")
	}
}
