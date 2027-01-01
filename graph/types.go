package graph

import (
	"context"
	"time"

	"github.com/wlimbok/sillo/objects"
)

const (
	COMMONEDGE    int = 1
	CONDITIONEDGE int = 2

	START string = "__START__"
	END   string = "__END__"

	SysName       string = "__SYS__"
	SlotName      string = "__SLOT__"
	ShareName     string = "__SHARE__"
	BufferName    string = "__BUFFER__"
	RackName      string = "__RACK__"
	MainFrameId   string = "f0"
	MainFrameName string = "main"

	StatusPending   int = 0
	StatusRunning   int = 1
	StatusCompleted int = 2
	StatusSuspended int = 3
	StatusFailed    int = 4
	StatusIdle      int = 5
	StatusCanceled  int = 6

	RuntimeStatusInvalid    string = "invalid"
	RuntimeStatusRunning    string = "running"
	RuntimeStatusCompleted  string = "completed"
	RuntimeStatusNodeFailed string = "nodeFailed"
	RuntimeStatusSuspended  string = "suspended"
	RuntimeStatusFailed     string = "failed"
	RuntimeStatusIdle       string = "idle"
	RuntimeStatusCanceled   string = "canceled"

	PromisePending   string = "pending"
	PromiseCompleted string = "completed"
	PromiseFailed    string = "failed"

	LaunchEvent    string = "__LAUNCH__"
	StartEvent     string = START
	EndEvent       string = END
	StoreEvent     string = "__STORE__"
	ErrEvent       string = "__ERROR__"
	NodeErrEvent   string = "__NODEERROR__"
	IdleEvent      string = "__IDLE__"
	SuspendEvent   string = "__SUSPEND__"
	CancelEvent    string = "__CANCEL__"
	RetryEvent     string = "__RETRY__"
	TaskStartEvent string = "__TASKSTART__"
	TaskEndEvent   string = "__TASKEND__"
	ShareEvent     string = ShareName
	RackEvent      string = RackName
	TakeMailsEvent string = "__TAKEMAILS__"
	CustomEvent    string = "__CUSTOM__"
	EofEvent       string = "__EOF__"
)

// Actor 实例可能被同一 Run 的多个 frame 或同一 Graph 的多个 Run 并发调用；有状态实现必须自行保证并发安全。
// An Actor may run concurrently across frames of one Run and across Runs of one Graph; stateful implementations must be concurrency-safe.
// Perform 返回非 nil error 时，runtime 不提交同时返回的 output。
// When Perform returns a non-nil error, the runtime does not commit the output returned with it.
type Actor interface {
	Perform(ctx context.Context, input map[string]*objects.Value) (output map[string]*objects.Value, err error)
}

// ActorFunc 返回非 nil error 时，runtime 不提交同时返回的 output。
// When ActorFunc returns a non-nil error, the runtime does not commit the output returned with it.
type ActorFunc func(ctx context.Context, input map[string]*objects.Value) (output map[string]*objects.Value, err error)

// Resource 使用静态节点配置构造当前 Run 的运行时资源；资源本身不进入 checkpoint。
// A Resource builds a runtime value for the current Run from node input; the value itself is not stored in a checkpoint.
type Resource interface {
	Load(ctx context.Context, input map[string]*objects.Value) (value any, outputKey string, err error)
}

type ResourceFunc func(ctx context.Context, input map[string]*objects.Value) (value any, outputKey string, err error)

// Router 实例可能被同一 Run 的多个 frame 或同一 Graph 的多个 Run 并发调用；有状态实现必须自行保证并发安全。
// A Router may run concurrently across frames of one Run and across Runs of one Graph; stateful implementations must be concurrency-safe.
// Select 返回非 nil error 时，runtime 不调度同时返回的 routes。
// When Select returns a non-nil error, the runtime does not schedule the routes returned with it.
type Router interface {
	Select(ctx context.Context, input map[string]*objects.Value) (next []Route, err error)
}

// RouterFunc 返回非 nil error 时，runtime 不调度同时返回的 routes。
// When RouterFunc returns a non-nil error, the runtime does not schedule the routes returned with it.
type RouterFunc func(ctx context.Context, input map[string]*objects.Value) (next []Route, err error)

type NodeOptions struct {
	Dock bool
	Next []string
	// Keymaps[to][fromKey] = toKey，将当前节点输出或Route payload字段映射为目标节点输入字段。
	// Keymaps[to][fromKey] = toKey maps an output field, or a Route payload field, to an input field of the target node.
	Keymaps map[string]map[string]string
	Policy  *NodePolicy
}

// Component 是带公开 root 的局部节点配置；合入后 root 保持公开，内部节点隐藏。
// A Component is a local node group with a public root; after it is merged, the root stays public and the inner nodes are hidden.
type Component struct {
	root  string
	local localNodes
}

// ComponentFactory 为 AddComponent 构造一个独立局部组件。
// A ComponentFactory builds one independent local component for AddComponent.
type ComponentFactory func() (*Component, error)

// GraphFactory 为每次 AddGraphActor 调用构造一个运行时隔离子图。
// A GraphFactory builds a runtime-isolated subgraph for each AddGraphActor call.
type GraphFactory func() (*Graph, error)

const (
	BackoffFixed       = "fixed"
	BackoffExponential = "exponential"

	CheckpointBestEffort = "bestEffort"
	CheckpointStrict     = "strict"
)

// RetryBackoff 定义失败attempt到下一次执行之间的确定性延迟；MaxDelay为0时不限制指数增长。
// RetryBackoff is the deterministic delay between a failed attempt and the next one; MaxDelay 0 does not cap exponential growth.
type RetryBackoff struct {
	Mode         string
	InitialDelay time.Duration
	MaxDelay     time.Duration
	Multiplier   uint
}

// Policy 汇总当前Graph的执行策略；Retry默认应用于全部非系统节点。
// Policy is the Graph execution policy; Retry applies to every non-system node by default.
type Policy struct {
	Retry *RetryPolicy
}

// NodePolicy 覆盖节点执行策略；Retry为nil或true时继承图级策略，false时关闭，具体策略完整替换图级策略。
// NodePolicy overrides one node's execution policy. A nil or true Retry inherits the graph policy, false disables retry, and a concrete policy replaces the graph policy.
// MaxDuration 非 nil 时替换这次运行的单节点执行时间。指向 0 表示这个节点不限时；正值少于 30 秒时按 30 秒执行。nil 沿用运行配置。
// A non-nil MaxDuration replaces the run's per-node execution time. A pointer to zero means this node has no timeout. A positive value below 30 seconds runs as 30 seconds. Nil uses the run setting.
type NodePolicy struct {
	Retry       any
	MaxDuration *time.Duration
}

// RetryPolicy 定义失败后的重试次数和退避规则。
// RetryPolicy is the retry count and backoff after a failure.
type RetryPolicy struct {
	// 首次失败后最多追加的retry attempt数，不包含首次正常执行。
	// Maximum extra retry attempts after the first failure, not counting the first execution.
	MaxAttempts uint
	Backoff     RetryBackoff
}

type Route struct {
	Target  string
	Payload map[string]*objects.Value
	// As 命名本 Route 代表的 task 或 child frame Promise。
	// As names the Promise owned by the task or child frame created for this Route.
	As string
	// Await 使本 Route 只在发起 frame 中对应的 Promise 全部进入终态后才可调度。
	// Await schedules this Route only after every named Promise in the issuing frame has reached a terminal state.
	// 尚未登记的 Promise 不会立刻失败；命令留在 backlog，直到它登记并进入终态，或 Run 已无后续节点。
	// A Promise that is not registered yet does not fail the Run immediately. The command stays in the backlog until that Promise is registered and terminal, or the Run has no next node.
	Await []string
}

// Mail 是 frame mailbox 的一封信。调用方可用 Id 关联投递与消费事件；节点用 TakeMails 按 type 取走，没人取的信留在 mailbox。
// Mail is one item in a frame mailbox. Callers can use Id to correlate delivery with consumption events. A node takes it by type with TakeMails. Mail nobody takes stays in the mailbox.
type Mail struct {
	Id   string
	Type string
	Body map[string]*objects.Value
}

type PromiseState struct {
	Id     string
	Status string
	Result map[string]*objects.Value
	// failed Promise的错误；Result保持nil。
	// Error of a failed Promise; Result stays nil.
	Error string
}

type FrameInfo struct {
	Id   string
	Name string
	Des  string
	// 当前 frame 的标记。不是 Name，也不占用 Des。空字符串表示没有标记。
	// Mark of the current frame. It is not the Name and does not use Des. An empty string means there is no mark.
	Mark     string
	ParentId string
	Dock     string
	Path     []int
	Status   int
	Async    bool
	// StatusFailed或StatusCanceled frame的终态原因；其他状态为空。
	// Terminal reason of a failed or canceled frame; empty in every other status.
	Error string
}

type ExecutionPolicy struct {
	// 同一Run中全部frame和nested runtime共享的最大执行task数；Graph容器不占额度，默认不限。
	// Maximum executing tasks shared by every frame and nested runtime in one Run. A Graph container does not consume a slot. The default is unlimited.
	MaxParallelCount uint
	// 单个节点最大执行时间。0 表示不限时。正值少于 30 秒时按 30 秒执行。节点显式设置 MaxDuration 时替换这一档，包括设为 0。
	// Maximum execution time of one node. Zero means no timeout. A positive value below 30 seconds runs as 30 seconds. An explicit node MaxDuration replaces this value, including zero.
	MaxDuration time.Duration
}

type CheckpointPolicy struct {
	// StepInterval为0时只保存退出running的最终现场；非零时还按稳定调度step间隔保存。
	// StepInterval 0 stores only the final checkpoint when the Run leaves running. A non-zero value also stores on that stable step interval.
	StepInterval uint
	// FailureMode为空或bestEffort时仅报告写入失败；strict时写入失败终止Run。
	// An empty or bestEffort FailureMode only reports a write failure. strict fails the Run when a write fails.
	FailureMode string
}

type SysConfig struct {
	// nil时并发不限，单节点不限时。
	// Nil means unlimited parallelism and no per-node timeout.
	ExecutionPolicy *ExecutionPolicy
	// nil时每个稳定调度step保存，写入失败按bestEffort处理。
	// Nil stores a checkpoint on every stable scheduling step and treats write failures as bestEffort.
	CheckpointPolicy *CheckpointPolicy
}

// suspend和resume依赖storer
// Suspend and resume require a Storer.
type Config struct {
	SysConfig
	Storer Storer
	//自定义meta数据，key不能以‘_‘开头，‘_‘开头是系统字段
	// Caller metadata. Keys must not start with '_'; those names are reserved for system fields.
	Meta map[string]*objects.Value
	// 可以指定 thread，同一个 thread 会一直继承 shared；同一 graphId + threadId 的多个 Launch 必须由调用方串行化，Storer 不提供 lease/CAS。
	// Optional thread. The same thread keeps inheriting shared state. The caller must serialize Launches of one graphId and threadId; the Storer provides no lease or CAS.
	ThreadId string
	// 可以指定从某个检查点开始，仅storer非nil时有效，支持使用"&"连接2个id，分别指定state和shared的checkpointId；显式检查点不存在或损坏时runtime进入failed。
	// Optional checkpoint to start from, used only when Storer is non-nil. Two ids joined by '&' select the state and shared checkpoints separately. A missing or corrupt explicit checkpoint fails the runtime.
	CheckpointId string
	// Input在新Run中传给START。恢复已有checkpoint时，Input没有协议含义。
	// Input is passed to START on a new Run. When resuming an existing checkpoint, Input has no protocol meaning.
	Input map[string]*objects.Value
	// Mails在任何状态的Launch中追加到main mailbox，不单独写入checkpoint。
	// Mails is appended to the main mailbox on a Launch in any status. It is not stored as its own checkpoint field.
	Mails []Mail
	//slot传递的是原始值，不会序列化，也不会被系统存储。
	// Slot carries raw values. It is not serialized and is not stored by the system.
	//所以每次运行都需要重新传递
	// It must be supplied again on every Launch.
	Slot map[string]any
	//用于可选替换failed task当前恢复阶段的输入，map[taskId]input；actor替换Request.Input，Router替换Progress.Output且不倒退执行位置。
	// Optional replacement input for the current resume stage of a failed task, keyed by task id. An actor replaces Request.Input. A Router replaces Progress.Output without moving the execution point backward.
	//suspended task不替换阶段输入，只通过ResumeValue读取该输入
	// A suspended task does not replace its stage input; it only reads this map through ResumeValue.
	ResumeInput map[string]map[string]*objects.Value
	// ResumeMails按taskId把信交给这次Launch里对应的Graph task，供它的子runtime使用。不进checkpoint。
	// ResumeMails gives mail to the Graph task with that id for this Launch, for that task's nested runtime. It is not stored in the checkpoint.
	ResumeMails map[string][]Mail
}

type Event struct {
	Name string
	Data map[string]*objects.Value
	Meta map[string]*objects.Value
}

func (e Event) IsEOF() bool {
	return e.Name == EofEvent
}
