package graph

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/wlimbok/sillo/internal/objects"
)

// state 保存graph调度现场；节点output和shared分别独立持有。
// state stores the graph scheduling site. Node output and shared state are held separately.
type state struct {
	Meta  map[string]*objects.Value
	Mails map[string][]Mail
	// 包含 main 和所有 background frame 的 checkpoint 状态，按创建顺序保存调度顺序。
	// Checkpoint state of the main frame and every background frame, stored in creation order.
	Frames []*frame
	// map[frameId]Frames index，frame 创建后不移动不删除。
	// Index of frameId in Frames. A frame is never moved or deleted after creation.
	FramePos map[string]int
	// map[frameId]map[nodeName]output，节点重复执行时覆盖同 frame 同 node output。
	// Output by frame and node. A repeated execution overwrites the same frame and node.
	Outputs map[string]map[string]map[string]*objects.Value
	// map[frameId]map[nodeName]input，Resource恢复时用于重建frame-local资源。
	// Input by frame and node, used to rebuild a frame-local Resource on resume.
	ResourceInputs map[string]map[string]map[string]*objects.Value
	// map[frameId]map[As]Promise，状态和结果按 frame 隔离。
	// Promises by frame and As name. Status and result stay inside that frame.
	Promises map[string]map[string]PromiseState
	// map[frameId]cargo，Spirit.GetCargos/SetCargo 只访问当前 task 的 frame。
	// Cargo by frame. Spirit.GetCargos and SetCargo only touch the current task's frame.
	Rack map[string]map[string]*objects.Value
	// map[frameId]map[taskId]cache，Spirit.GetCaches/SetCache只访问当前task。
	// Cache by frame and task. Spirit.GetCaches and SetCache only touch the current task.
	Buffers map[string]map[string]map[string]*objects.Value
	// map[lockId]mutex，AcquireMutex/ReleaseMutex 使用的持久化锁状态。
	// Persistent mutex state used by AcquireMutex and ReleaseMutex.
	Mutexes map[string]mutexState
}

// vessel 保存一个runtime实例可持久化的身份和运行现场。
// vessel stores the persistent identity and execution site of one runtime instance.
type vessel struct {
	GraphId string
	// 当前可恢复state对应的Graph结构标识；shared不使用该字段。
	// Graph structure id of the restorable state. Shared state does not use this field.
	GraphHash    string
	ThreadId     string
	RunId        string
	Trigger      string
	CheckpointId string
	// runtime checkpoint 状态：0 pending，1 running，2 completed，3 suspended，4 failed，5 idle，6 canceled。
	// Runtime checkpoint status: 0 pending, 1 running, 2 completed, 3 suspended, 4 failed, 5 idle, 6 canceled.
	Status    int
	StepCount int
	State     *state
	Shared    map[string]*objects.Value
}

func (rt *runtime) validateCheckpointIdentity(checkpoint *Checkpoint, threadId, checkpointId string) error {
	if checkpoint == nil {
		return fmt.Errorf("checkpoint not found: %s", checkpointId)
	}
	if checkpoint.GraphId != rt.graph.id {
		return fmt.Errorf("checkpoint graph id mismatch: got %s want %s", checkpoint.GraphId, rt.graph.id)
	}
	if threadId != "" && checkpoint.ThreadId != threadId {
		return fmt.Errorf("checkpoint thread id mismatch: got %s want %s", checkpoint.ThreadId, threadId)
	}
	if checkpointId != "" && checkpoint.CheckpointId != checkpointId {
		return fmt.Errorf("checkpoint id mismatch: got %s want %s", checkpoint.CheckpointId, checkpointId)
	}
	if checkpoint.ThreadId == "" || checkpoint.RunId == "" || checkpoint.CheckpointId == "" {
		return fmt.Errorf("checkpoint identity is incomplete")
	}
	return nil
}

func (rt *runtime) bindCheckpoint(checkpoint *Checkpoint, threadId, checkpointId string) error {
	if err := rt.validateCheckpointIdentity(checkpoint, threadId, checkpointId); err != nil {
		return err
	}
	if checkpoint.Status != rt.Status {
		return fmt.Errorf("checkpoint status mismatch: got %d want %d", checkpoint.Status, rt.Status)
	}
	rt.GraphId = checkpoint.GraphId
	rt.ThreadId = checkpoint.ThreadId
	rt.RunId = checkpoint.RunId
	rt.CheckpointId = checkpoint.CheckpointId
	return nil
}

func (rt *runtime) loadCheckpoint(threadId, checkpointId string) error {
	if checkpointId == "" {
		if threadId == "" {
			rt.reset(nil)
			return nil
		}
		checkpoint, err := rt.storer.Read(rt.ctx, rt.graph.id, threadId, "")
		if err != nil {
			return fmt.Errorf("read latest checkpoint: %w", err)
		}
		if checkpoint == nil {
			rt.reset(nil)
			return nil
		}
		if err := rt.validateCheckpointIdentity(checkpoint, threadId, ""); err != nil {
			return err
		}
		var shared map[string]*objects.Value
		if err := json.Unmarshal(checkpoint.Shared, &shared); err != nil {
			return fmt.Errorf("decode checkpoint shared: %w", err)
		}
		if shared == nil {
			shared = make(map[string]*objects.Value)
		}
		rt.reset(shared)
		return nil
	}

	if !strings.Contains(checkpointId, "&") {
		checkpoint, err := rt.storer.Read(rt.ctx, rt.graph.id, threadId, checkpointId)
		if err != nil {
			return fmt.Errorf("read checkpoint %s: %w", checkpointId, err)
		}
		if checkpoint == nil {
			return fmt.Errorf("checkpoint not found: %s", checkpointId)
		}
		if err := rt.load(checkpoint.State, checkpoint.Shared); err != nil {
			return err
		}
		if err := rt.bindCheckpoint(checkpoint, threadId, checkpointId); err != nil {
			return err
		}
		if slices.Contains([]int{StatusCompleted, StatusCanceled}, rt.Status) {
			rt.reset(rt.Shared)
		}
		return nil
	}

	ids := strings.SplitN(checkpointId, "&", 2)
	stateId, sharedId := ids[0], ids[1]
	if stateId == "" && sharedId == "" {
		return fmt.Errorf("checkpoint selection is empty")
	}
	var stateCheckpoint, sharedCheckpoint *Checkpoint
	if stateId != "" {
		var err error
		stateCheckpoint, err = rt.storer.Read(rt.ctx, rt.graph.id, threadId, stateId)
		if err != nil {
			return fmt.Errorf("read state checkpoint %s: %w", stateId, err)
		}
		if stateCheckpoint == nil {
			return fmt.Errorf("checkpoint not found: %s", stateId)
		}
	}
	if sharedId != "" {
		var err error
		sharedCheckpoint, err = rt.storer.Read(rt.ctx, rt.graph.id, threadId, sharedId)
		if err != nil {
			return fmt.Errorf("read shared checkpoint %s: %w", sharedId, err)
		}
		if sharedCheckpoint == nil {
			return fmt.Errorf("checkpoint not found: %s", sharedId)
		}
		if err := rt.validateCheckpointIdentity(sharedCheckpoint, threadId, sharedId); err != nil {
			return err
		}
	}
	if stateId == "" {
		var shared map[string]*objects.Value
		if err := json.Unmarshal(sharedCheckpoint.Shared, &shared); err != nil {
			return fmt.Errorf("decode checkpoint shared: %w", err)
		}
		if shared == nil {
			shared = make(map[string]*objects.Value)
		}
		rt.reset(shared)
		return nil
	}
	sharedData := []byte("{}")
	if sharedCheckpoint != nil {
		sharedData = sharedCheckpoint.Shared
	}
	if err := rt.load(stateCheckpoint.State, sharedData); err != nil {
		return err
	}
	if err := rt.bindCheckpoint(stateCheckpoint, threadId, stateId); err != nil {
		return err
	}
	if slices.Contains([]int{StatusCompleted, StatusCanceled}, rt.Status) {
		rt.reset(rt.Shared)
	}
	return nil
}

func (rt *runtime) attachResume(resumeInput map[string]map[string]*objects.Value, resumeMails map[string][]Mail) {
	// taskState不参与checkpoint序列化，每层SubRt都必须按持久化Tasks重建。
	// taskState is not serialized. Every nested runtime rebuilds it from the persisted Tasks.
	for _, fr := range rt.frames() {
		state := frameTaskEmpty
		if fr != nil && len(fr.Tasks) > 0 {
			state = frameTaskReady
		}
		if fr != nil {
			fr.taskState.Store(int32(state))
		}
	}
	for _, t := range rt.Tasks() {
		if payload, exist := resumeInput[t.Id]; exist {
			var code int
			if t.Response != nil {
				code = t.Response.Code
			}
			t.resumeInput = &objects.KVS[int, map[string]*objects.Value]{Key: code, Val: payload}
		}
		if mails := resumeMails[t.Id]; len(mails) > 0 {
			t.resumeMails = slices.Clone(mails)
		}
		if t.SubRt != nil {
			t.SubRt.attachResume(resumeInput, resumeMails)
		}
	}
}

func (fr *frame) canResume() bool {
	if fr == nil || len(fr.Tasks) == 0 {
		return false
	}
	for _, t := range fr.Tasks {
		if t == nil || t.Response == nil {
			return false
		}
		resumable := false
		switch t.Response.Code {
		case taskSuspendedCode:
			resumable = t.resumeInput != nil
		case taskSubGraphIdleCode:
			resumable = len(t.resumeMails) > 0
		case taskSubGraphSuspendedCode:
			resumable = t.resumeInput != nil || (t.SubRt != nil && t.SubRt.canResume())
		}
		if !resumable {
			return false
		}
	}
	return true
}

func (rt *runtime) canResume() bool {
	if rt == nil {
		return false
	}
	if rt.runnable() {
		return true
	}
	for _, fr := range rt.frames() {
		if fr == nil || fr.Status != StatusSuspended {
			continue
		}
		if fr.canResume() {
			return true
		}
	}
	return false
}

// promoteResume 只把已经能整批恢复的 frame 改成在跑，再改它里面的子 frame。
// promoteResume marks a frame running only when its whole batch can resume, and only then marks frames inside it.
func (rt *runtime) promoteResume() {
	if rt == nil {
		return
	}
	for _, fr := range rt.frames() {
		if fr == nil || fr.Status != StatusSuspended || !fr.canResume() {
			continue
		}
		fr.Status = StatusRunning
		for _, t := range fr.Tasks {
			if t != nil && t.SubRt != nil {
				t.SubRt.promoteResume()
			}
		}
	}
}

func (rt *runtime) reset(shared map[string]*objects.Value) {
	if shared == nil {
		shared = make(map[string]*objects.Value)
	}
	graphId, graphHash := "", ""
	if rt.graph != nil {
		graphId = rt.graph.id
		graphHash = rt.graph.hash
	}
	startTaskId := uuid.NewString()
	rt.vessel = vessel{
		GraphId:   graphId,
		GraphHash: graphHash,
		RunId:     uuid.NewString(),
		Status:    StatusRunning,
		Shared:    shared,
		State: &state{
			Meta:  make(map[string]*objects.Value),
			Mails: make(map[string][]Mail),
			Frames: []*frame{{
				Id:     MainFrameId,
				Name:   MainFrameName,
				Dock:   START,
				Path:   []int{},
				Status: StatusRunning,
				Tasks: []*task{{
					Id:      startTaskId,
					OpId:    startTaskId,
					FrameId: MainFrameId,
					Inputs:  []inputEntry{},
					Request: &request{Target: START},
				}},
				Resolved: make([]string, 0),
				Backlog:  make(map[string][]command),
			}},
			FramePos:       map[string]int{MainFrameId: 0},
			Outputs:        make(map[string]map[string]map[string]*objects.Value),
			ResourceInputs: make(map[string]map[string]map[string]*objects.Value),
			Promises:       make(map[string]map[string]PromiseState),
			Rack:           make(map[string]map[string]*objects.Value),
			Buffers:        make(map[string]map[string]map[string]*objects.Value),
			Mutexes:        make(map[string]mutexState),
		},
	}
	rt.State.Frames[0].taskState.Store(int32(frameTaskReady))
}

func (rt *runtime) dump() (stateData, sharedData []byte, err error) {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if rt.State == nil {
		return nil, nil, fmt.Errorf("runtime state is nil")
	}
	shared := rt.Shared
	rt.Shared = make(map[string]*objects.Value)
	defer func() {
		rt.Shared = shared
	}()
	stateData, err = json.Marshal(rt.vessel)
	if err != nil {
		return nil, nil, err
	}
	sharedData, err = json.Marshal(shared)
	if err != nil {
		return nil, nil, err
	}
	return stateData, sharedData, nil
}

func (rt *runtime) load(stateData, sharedData []byte) error {
	var shared map[string]*objects.Value
	if err := json.Unmarshal(sharedData, &shared); err != nil {
		return fmt.Errorf("decode checkpoint shared: %w", err)
	}
	if shared == nil {
		shared = make(map[string]*objects.Value)
	}
	var body vessel
	if err := json.Unmarshal(stateData, &body); err != nil {
		return fmt.Errorf("decode checkpoint state: %w", err)
	}
	if !slices.Contains([]int{StatusRunning, StatusCompleted, StatusSuspended, StatusFailed, StatusIdle, StatusCanceled}, body.Status) {
		return fmt.Errorf("invalid checkpoint status: %d", body.Status)
	}
	if !slices.Contains([]int{StatusCompleted, StatusCanceled}, body.Status) {
		if rt.graph == nil || rt.graph.hash == "" {
			return fmt.Errorf("runtime graph checkpoint hash is empty")
		}
		if body.GraphHash == "" {
			return fmt.Errorf("checkpoint graph hash is empty")
		}
		if body.GraphHash != rt.graph.hash {
			return fmt.Errorf("checkpoint graph hash mismatch: got %s want %s", body.GraphHash, rt.graph.hash)
		}
	}
	if body.State == nil {
		return fmt.Errorf("checkpoint state is nil")
	}
	rt.vessel = body
	rt.Shared = shared
	if rt.State.Meta == nil {
		rt.State.Meta = make(map[string]*objects.Value)
	}
	if rt.State.Mails == nil {
		rt.State.Mails = make(map[string][]Mail)
	}
	if rt.State.Frames == nil {
		rt.State.Frames = make([]*frame, 0)
	}
	if rt.State.FramePos == nil {
		rt.State.FramePos = make(map[string]int)
	}
	if rt.State.Outputs == nil {
		rt.State.Outputs = make(map[string]map[string]map[string]*objects.Value)
	}
	if rt.State.ResourceInputs == nil {
		rt.State.ResourceInputs = make(map[string]map[string]map[string]*objects.Value)
	}
	if rt.State.Promises == nil {
		rt.State.Promises = make(map[string]map[string]PromiseState)
	}
	if rt.State.Rack == nil {
		rt.State.Rack = make(map[string]map[string]*objects.Value)
	}
	if rt.State.Buffers == nil {
		rt.State.Buffers = make(map[string]map[string]map[string]*objects.Value)
	}
	if rt.State.Mutexes == nil {
		rt.State.Mutexes = make(map[string]mutexState)
	}
	return nil
}
