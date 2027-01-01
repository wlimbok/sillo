# Graph runtime guide

## Scope

This document describes the current execution semantics, state boundaries, failure recovery, concurrent scheduling, and persistence rules of the graph runtime.

## Core invariants

Changes to the scheduler, task, frame, Promise, executor, or checkpoint logic must be checked against the constraints below. An intentional change is a runtime semantic change and must update this guide and the tests together.

**I1: A task result is committed at most once.** The scheduler accepts the final report of a task ID only once. A late report after timeout, cancellation, or batch settlement cannot commit output, commands, or a Promise result again.

**I2: A Promise accepts only the result of its current binding.** A Promise can settle or fail only while it is pending and the execution carries the same PromiseId as the current Promise of that name. A late result from an old binding cannot overwrite the new binding.

**I3: A checkpoint does not contain an executing task batch.** A checkpoint is written only when no frame task state is `Active` or `Done`. An executing task is not serialized as half-finished. Resume rebuilds `Ready` or `Empty` only from the persisted Tasks.

**I4: Inactive node code cannot modify runtime state.** After a task loses its active status, Spirit writes to shared, slot, cargo, cache, mail, and events are rejected. A late worker can only finish itself. It cannot write the runtime back.

**I5: Main END runs only after the global completion barrier is satisfied.** `__END__` must be in the main frame and be that frame's only ready target. There must be no synchronous Awaiting, live async frame, suspended frame, or task in `Lobby`. Mail left in a mailbox does not block `__END__`.

**I6: A frame advances only one task batch at a time.** Tasks in the same batch may run concurrently. The frame does not start the next batch from Queue or Backlog until that batch has returned and been settled.

**I7: Resume and retry do not repeat a confirmed stage.** An actor, nested runtime, and Router continue from the stage boundary recorded in Progress. After a Router failure, a stage that already succeeded is not executed again. ResumeInput cannot move Progress backward.

**I8: State scope does not implicitly cross a frame boundary.** Output, cargo, Promise, mailbox, and task buffer are isolated by frame or task. A result crosses frames through a Promise, mail, or an explicit shared operation. Background output is not implicitly merged into the parent output.

**I9: An async frame is not a detached job.** A synchronous child enters the parent Awaiting list. An async child does not block the parent from continuing to schedule, but it still belongs to the current Run and is fully stored in a stable checkpoint. Main END and idle must wait until every live async frame is terminal.

**I10: A checkpoint identity is published only after a complete write.** A new CheckpointId becomes the current identity only after State encoding, Shared encoding, and Storer.Write all succeed. A failed write clears that identity. Later events must not refer to a checkpoint that was not saved, or to an older checkpoint loaded earlier.

**I11: Logical operation identity is separate from attempt identity.** `task.Id` identifies only the current attempt. `task.OpId` stays unchanged across retry, suspend/resume, and checkpoint resume. A new logical task must get a new OpId.

---

## Semantic overview

The current runtime has these capabilities:

- A graph has one main result stream.
- `__END__` is the only normal end of the main result stream.
- Nodes can be triggered concurrently. A dock node, which is qualified as an independent entry, carries concurrent execution in a background frame.
- Ready commands for the same ordinary target enter one task together only when they come from different sources. From the same source, ordinary commands take priority and Await reentry waits. After the ordinary commands are gone, Await commands run one per round.
- Automatic firing fills deterministic dependencies.
- Shared state is global. `SetShared` replaces one key directly.
- Suspend/resume, idle/resume, Run cancellation, subgraphs, runtime events, and checkpoints use the same frame and task state model.

Core semantics:

```text
The single main frame owns the final output.
A dock node carries structured background concurrency.
A dock child is synchronous by default and enters the parent frame Awaiting list. A child selected by asyncBook does not enter Awaiting, so the parent frame can keep scheduling.
An async frame is not a detached job. Graph END, completed, and idle still wait for live async frames. A checkpoint can store a live async site that has no Active or Done batch. A node failure propagates along the synchronous parent chain to the nearest async frame and converges there. It does not fail the whole graph directly.
Background output does not implicitly flow back into the parent frame output store. The current frame's Spirit explicitly sets its Name. Shared state remains the global shared channel.
Node input and END input assign fields after keymaps are applied in a determined order. A later write of the same key overwrites the earlier one.
Shared state is replaced per key only through SetShared.
The node output store only overwrites.
State.Mails[FrameId] is each frame mailbox. Main uses Mails[MainFrameId]. A node takes mail by type with TakeMails.
```

---

## Terms

### Main frame

Each graph run has one main frame.

The main frame carries the main result stream:

```text
__START__ -> ... -> __END__
```

The main frame completes normally only when it reaches `__END__`. The final graph output is the output map built when the main frame reaches `__END__`.

### Background frame

A background frame is the execution space the runtime creates internally for a dock node.

A background frame runs an independent branch concurrently. It usually:

- writes shared state
- emits events
- calls tools, child agents, retrieval, or analysis
- warms a cache or adds context

A background frame does not join the main output and does not enter the parent `__END__`. It is completed when it naturally has nothing left to run.

### Mail

A `Mail` is one item in a frame mailbox. Its fields are `id`, `type`, and `body`. Callers may assign an ID to correlate delivery with consumption. `State.Mails[frameId]` is that frame's mailbox. Main uses `Mails[MainFrameId]`.

Delivery:

- `Run.Post(runId, target, mails...)` and `Spirit.PostMail(runId, target, mails...)` deliver into one runtime. An empty `runId` is the runtime that received the call. A non-empty value is the `RunId` of one retained subgraph, searched downward from that runtime. The same `RunId` also means the current runtime. `target` first matches the explicitly assigned non-empty `Name` of every frame in that runtime, including completed frames. Names are unique inside one runtime. Another runtime may use the same name. Updating a name releases that frame's previous name; an empty string means no name. When no name matches, `target` is a frame ID in that same runtime. The target frame must be running. The caller runtime must be running. A released subgraph has no runtime to receive mail. A dock has no target name or frame ID until its frame is created.
- Mail that nobody takes stays in the mailbox. It does not trigger a node and does not block `__END__`.

Consumption:

- The node that is executing calls `TakeMails(types, wait)` and takes every mail of the selected types from the current frame. One call can select several types. Types that were not selected stay in the mailbox.
- With `wait` false and no such mail, it returns empty immediately and the task completes.
- With `wait` true and no such mail, the current task becomes idle and returns immediately. It does not block inside `Perform` and does not produce downstream commands. The node runs from the start next time, so a waiting `TakeMails` goes before side effects.
- After mail is taken, the task completes. Downstream receives only that batch. It also emits `TakeMailsEvent`. `types` lists the mail types taken this time, in mailbox order, with each type once; `ids` lists the corresponding mail IDs in mailbox order, including empty IDs when callers omitted them. No event is emitted when nothing is taken.
- The `runtime.TakeMails` node calls this method. `types` needs at least one non-empty type.

Idle:

- When a task waits and no mail is present, `Response.Code` is idle and the task records those types in `MailNeeds`. Settle does not put the task on the completed list and does not suspend the frame. After `Tasks` is cleared, the task sits on the frame `Lobby`. The frame stays running, and the batch `taskState` returns to Empty.
- `recallLobby` moves a task back onto `Tasks` only when the mailbox already contains one of its `MailNeeds`. Other tasks in the same round do not pull it back by themselves.
- When only `Lobby` tasks remain and none of their `MailNeeds` have mail, the Run becomes idle, emits `IdleEvent`, then emits `EofEvent` with `status` `idle`, and this `drive` ends. `IdleEvent` `Data` is keyed by frame id. The value is the mail types that frame is waiting for. Types from several tasks in one frame are merged, and duplicates are kept once. If resume still puts no task back onto `Tasks`, it becomes idle and ends again.
- An idle task is still unfinished, so the Run does not reach `__END__` at that point. A live async frame also blocks `__END__`.
- A subgraph idle ends that subgraph drive. The parent task is handled as a suspend.
- Every Launch appends `Config.Mails` to this runtime's main mailbox in `prepare`, in any status. Mail already in the checkpoint stays. `prepare` does not move `Lobby`. The following `fillTasks` calls `recallLobby`, and only a matching task returns to `Tasks`.

Sleep:

- The node that is executing calls `Sleep(duration)`. `duration` is the earliest time it may continue, and the actual wait is not shorter. It does not return an error.
- A duration that is not positive, a task that is not executing, or a runtime that is not running returns without parking.
- When `ReadyAt` is zero and `duration` is positive, it records `now + duration` and parks. It does not commit output, does not produce downstream commands, does not emit `TaskEnd`, and does not release the task buffer. `Response.Code` is sleep. Settle does not put the task on the completed list or on `Lobby`. After `Tasks` is cleared, the same task stays on the frame `Queue`. The frame stays running, and the batch `taskState` returns to Empty.
- This is not a failure. It does not retry, does not change the task ID, does not increment `Epoch`, and does not emit `RetryEvent`.
- While `Queue` is non-empty, this frame does not create the next ordinary round from the backlog. Other frames keep scheduling. The task is not active. It does not consume the node timeout or a parallelism slot.
- `fillTasks` moves the task back onto `Tasks` only after `ReadyAt` is due. Mail, another frame finishing, or an early `wake` does not move it earlier. A retry clears `ReadyAt` when the attempt starts. A parked `Sleep` keeps `ReadyAt` until that call returns. The node then runs from the start. `Sleep` counts its own calls in the current stage: a call that already returned returns immediately, the call that parked returns, and a later `Sleep` parks again. The stage is the task progress. Entering the Router drops the actor count, because a later entry does not run the actor again. A new retry attempt does not inherit the count, so its `Sleep` waits for its own duration.
- Resume uses the original `ReadyAt` and the returned count stored in the checkpoint. It does not calculate `duration` again.
- The `runtime.Sleep` node calls this method. `duration` is a number of seconds. A fractional value is truncated toward zero, and a negative value is treated as `0`. `0` does not park.
- The `runtime.SleepUntil` node also calls this method. `at` is an RFC3339 time and must include a numeric offset. The offset selects the instant. A blank value, the present, and a past time do not park. A duration that does not fit in `time.Duration` fails.

Both an ordinary workflow and a permanent loop graph must keep a static termination path from the public entry node to an explicit exit node. The Builder then connects `__START__ -> entry` and `exit -> __END__` internally. If there is no next node, `__END__` has not been reached, and there is no idle task, queued task waiting for `ReadyAt`, or live async frame, the Run fails.

### Dock node

Dock is a node attribute. It means the node is qualified, like `__START__`, as the entry of its own work domain and can be started as a background frame by a command.

For a user or IR, this should be expressed as whether the node can be the entry of an independent work domain, not as whether it forks or runs concurrently:

```json
{
  "name": "agent",
  "nodeId": "Agent",
  "dock": true
}
```

The Go builder does not add a separate API for dock nodes. `AddActor`, `AddFuncActor`, and `AddGraphActor` are the three actor entries. `Actor`, `ActorFunc`, and `Graph` are actor node forms. Dock is one piece of node metadata on the internal node definition, and all three entries can set the same bool. A nil value at any of the three entries creates a pass-through node: the runtime copies the current task input as output. That node can still have a keymap, dock, and ordinary edges. Routing is expressed by separate `AddRouter` and `AddFuncRouter` nodes.

`fork` and `background frame` are runtime concepts. They are not route semantics. A node's `dock` only declares entry qualification. Whether a trigger from a source to a dock is asynchronous is configured separately by the graph or IR top-level `asyncBook`.

### Command

A command is one node trigger request. It contains at least:

- target: the target node
- payload: the input of this trigger
- source: the source node

An ordinary edge and a router node are only different ways to produce a command.

A route expresses only:

```text
where to go, and which payload to carry
```

A route does not express whether to open a background frame. The dock attribute and asyncBook still decide frame scheduling. A route can declare a result binding with `As` and Promise dependencies of the current command with `Await`.

### Router node

A Router is an independent graph node.

The Go builder adds a router node with `AddRouter` or `AddFuncRouter`. `NodeOptions.Next` of a router node is the route-target allowlist. The Builder records those targets as `CONDITIONEDGE`. The runtime accepts a `Route.Target` returned by `Router.Select` only when it is on that allowlist. `NodeOptions.Next` of an actor node is an ordinary `COMMONEDGE`. Both `COMMONEDGE` and `CONDITIONEDGE` use the issuing node's output as the target input. A non-nil `Route.Payload` replaces the router output as the target input.

For a static route, split the work explicitly into an actor node and a router node. The actor node produces data the router can inspect. The router node declares allowed targets through `Next` and chooses the target input by route.

### Shared

Shared state is global state inside one graph run.

Every frame reads and writes the same shared state. Shared state is not isolated by frame.

Shared state is the global channel every frame can read and write directly. Route.As provides a separate directed binding for a child result. The runtime stores only a declared result in the issuing frame Promise. It does not change cargo, shared state, or the parent frame output store.

### Input assignment

An edge means both control and data. After dependencies are satisfied, the source output enters the target input. A non-nil router route `Payload` replaces the router output. A keymap declares field mapping and extra dependencies from a source node. A nil or empty keymap means the whole source: every source field is passed under its original name. A non-empty keymap maps the listed fields, and unlisted fields are still passed under their original names. An empty target string drops that source field.

Node input is a map. When several sources or fields write the same key, the runtime assigns them in the determined input order and a later write overwrites an earlier one. Append, sum, or object combination must be expressed by an ordinary node in the graph.

### Go callback error

Execution callbacks of the Go Builder return an error explicitly:

```go
type Actor interface {
    Perform(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error)
}

type ActorFunc func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error)
type Router interface {
    Select(context.Context, map[string]*objects.Value) ([]Route, error)
}
type RouterFunc func(context.Context, map[string]*objects.Value) ([]Route, error)
```

When a node or function returns a non-nil error, that output is not committed and the router is not called. When a Router returns a non-nil error, the node output is not committed and the routes returned with it are not scheduled. Both execution errors converge through the existing task and frame failure path.

`Spirit.Suspend`, `Spirit.Sleep`, and nested-runtime Suspend or Idle still use an internal runtime panic as a control signal. An unexpected panic is still recovered by the executor and becomes a failure. A single tool-call result, and a data-level failure already defined by the Agent protocol, still follow their own output protocols. Callback error support does not promote them to a graph failure.

### Value ownership

`objects.Value` is an immutable value container initialized once. Callers create values with `objects.NewValue`. Construction copies the input, and `objects.ValueTo[T]` copies again on read, so a caller cannot modify the Value through the original object or the converted result. `NewValue(nil)` is also an initialized value.

`Value.UnmarshalJSON` may initialize only a fresh zero Value, which is used by checkpoint and other JSON recovery. After one decode, or after construction by `NewValue`, another Unmarshal returns an error and does not change the original value. The JSON form of a Value is still the wrapped value. It does not include the internal initialization mark.

A `*objects.Value` can be shared safely inside the runtime. The input, output, shared, Promise, and event maps that carry it are still shallow-copied at ownership boundaries. `Run.History`, `Run.Range`, and `Spirit.ListEventHistory` return independent event Data and Meta maps.

---

## Execution model

### Single main frame

Each graph run creates one main frame:

```text
f0
```

The public Builder sets one entry and one exit with `SetEntry(entry)` and `SetExit(exit)`. Internal `__START__` only passes graph input to the entry through an ordinary edge. The public API cannot refer to or bind a router directly. A branch at startup must be an explicit entry or lifecycle node. The main island may contain only reserved nodes such as START and END. Business flow then starts from a dock child frame.

The same ordinary node inside the main frame can run again in sequence, for example a self-loop produced by a condition edge or a router route:

```text
LLM@f0 -> LLM@f0
```

The same ordinary node in one frame can run repeatedly in sequence. A repeated execution overwrites that node's output in the frame. Ready commands from different sources can enter the same task, and their input is built in a determined order. From the same source, every command without Await is scheduled first. Await reentry waits for a later round.

### Ordinary node

The default node is an ordinary node.

When a command targets an ordinary node, it belongs to the current scheduling stream and runs in the current frame. Commands for the same target are split into ready and pending by their own `Await` state. Only ready commands enter this round's task. Pending commands stay in the backlog unchanged.

### Dock node

When a command targets a dock node, the runtime first checks whether the current frame already belongs to that dock node's island.

- If the current frame does not belong to that island, this is an external entry into the dock. The runtime creates a background frame to execute the command.
- If the current frame already belongs to that island, this is an internal return to the island entry. It reenters in order inside the current frame and does not create a new background frame.

This does not depend on the command source:

- An ordinary edge to a dock node uses the previous node's output as payload.
- A router route to a dock node follows the route payload rule.
- A bound router to a dock node follows the route payload rule.

Dock means the node can be the entry of an independent work domain. It does not mean that every reference opens a new frame.

### Background wait rules

An external command enters the issuing frame backlog and creates a child frame only after its own `Await` is satisfied. Whether it blocks the parent frame depends on whether `asyncBook[source]` contains that dock.

Synchronous child, the default:

- The child ID is added to the parent frame `Awaiting` list.
- Ordinary and reentry commands of the parent frame stay in the backlog. They continue after `Awaiting` is empty.
- This is the structured join for "finish the child agent, then let the parent read shared state".

Asynchronous child, selected by `asyncBook`:

- The child is not added to the parent frame `Awaiting` list.
- The parent frame can keep scheduling ordinary and reentry tasks. Mail is taken only when a node calls `TakeMails`.
- An async edge is not a dependency of the current frame and is not part of a same-frame cycle. It only opens the child frame. A conditional edge that stays in the current frame is still part of that frame's dependencies.
- The async frame remains in the current run's frame tree. A failure converges inside the nearest async boundary. An external Suspend waits for active tasks to finish.
- Live async frames are a global barrier for END and idle. Main cannot execute `__END__` or enter idle before every async frame is completed or failed.

Example:

```text
A@f0
├── Agent@f0/0      // asyncBook[A] contains Agent, so it runs asynchronously
└── B@f0            // does not wait for Agent and can continue

...                 // main can keep handling mail and ordinary tasks
Agent@f0/0 completed
__END__@f0          // allowed only after live async frames are gone
```

A shared write does not promise an order among concurrent tasks. Each `SetShared` writes one key, and event updates record only that key and value. When a stable order is required, the node should write `frameId`, a business `index`, or `order` into shared state, and the consumer sorts them.

---

## Command classification

One completed task produces a batch of outgoing commands, including:

- commands added automatically for ordinary edges
- commands returned by the router bound to the node

The runtime classifies them by the target node, the current frame `dock`, and asyncBook:

```text
command.target.dock == false
  -> ordinary command inside the current island or main

command.target == currentFrame.dock
  && asyncBook does not match
  -> sequential dock reentry inside the current frame

command.target.dock == true
  && (command.target != currentFrame.dock || asyncBook matches)
  -> create a child frame; several frames may reuse the same island template
```

Rules:

1. Every legal command first enters the issuing frame backlog. Only a command whose Await is satisfied enters this round's classification.
2. A ready command that targets another dock, or that asyncBook explicitly matches against this island's own dock, creates a child frame.
3. A child matched by asyncBook is marked async and is not added to the parent `Awaiting` list. Otherwise it is added as a synchronous child.
4. A non-async ready command for the same dock reenters the current frame in order. An ordinary ready command enters the current frame task.
5. A parent frame with a non-empty `Awaiting` list does not create the next round of tasks. If the only children are async, the parent frame can keep creating tasks from the backlog.
6. Commands for the same target check `Await` separately. Ready commands from different sources can enter one task together. If the same source still has a command without Await, only those commands are selected and Await reentry waits.
7. After commands without Await from the same source are gone, one ready Await command is scheduled per round. Whether several commands without Await are legal is decided by the pre-execution guard.
8. An async frame does not detach the graph. END and idle still check live async frames. A checkpoint excludes only Active and Done batches and stores the remaining live async site. A failed frame is no longer counted as live async after it becomes locally terminal.
9. A non-empty `Queue` in the current frame is a frame-local task barrier. Only tasks whose `task.ReadyAt` has arrived move into `Tasks`. The next ordinary round is not created from the command backlog. Other running frames keep scheduling.

Commands with the same `target + Author + EdgeFlag` use a two-level schedule:

```text
First priority: ordinary commands without Await
Second priority: Await reentry whose Promise is already terminal
```

- While that source still has an ordinary command, this round selects only ordinary commands. Await reentry stays in the backlog even if it is ready.
- After every ordinary command is gone, one ready Await reentry is selected per round. The rest keep their order for later rounds.
- Several ordinary commands enter the candidate task together. The pre-execution `SrcCmds` guard in `drive` decides whether they are an illegal repeated source. `fillTasks` only selects. It does not raise that error while preparing.
- Ready commands with a different `Author + EdgeFlag` can still enter the same target task. Input is assigned in a determined order, and a later write of the same key overwrites the earlier one.

The runtime does not invent commands. For example, `LLM -> LLM` must come from a condition edge in the graph definition and a route from the bound router. The runtime only discovers it, holds it, and schedules it after background frames complete.

---

## Background island

### Definition

The child chain reachable inside the parent graph structure, starting from a dock node, is a background island.

A background island is nested. Main itself can be understood as the root island. A dock node opens a child island, and a child island can open a deeper child island:

```text
f0 island
└── Agent island
    └── SubAgent island
```

Every island has one dock. The main island dock is `__START__`. A background island dock is the corresponding dock node. A frame records the dock of its current island. The runtime uses it to decide whether a command is sequential reentry inside this island or an external entry into a child island.

```text
Agent@f0/0 dock = Agent
SubAgent@f0/0/0 dock = SubAgent
```

A background island may contain:

- ordinary nodes
- routers
- self-loops
- sequential reentry back to this island's dock
- a dock node that triggers a child island
- subgraph nodes

### Island flow

Inside the current island, the runtime allows:

- flow among the nodes of this island
- return to this island's dock node as a sequential loop inside the current frame
- a trigger of a child island dock node, which creates a child background frame; the parent waits synchronously by default, and keeps scheduling when `asyncBook` matches
- reads and writes of shared state
- completed when there is naturally nothing left to run

A child island cannot return to an ancestor island:

- It cannot return to an ordinary node of an ancestor island.
- It cannot return to the dock node of an ancestor island.
- It cannot read ordinary node output of an ancestor island.

A child island is not an implicit ordinary dependency of an ancestor island. To return an execution result, the triggering Route stores it in the issuing frame Promise through `As`. Global sharing continues to use shared state.

### Structural constraints

Build checks whether a dock node is qualified as the entry of an independent work domain.

A background island must satisfy:

1. It cannot reach the parent graph `__END__`.
2. It cannot flow back to an ordinary node of an ancestor island or the main frame.
3. It cannot flow back to the dock node of an ancestor island.
4. It cannot depend on ordinary node output of an ancestor island or the main frame.
5. Its node set does not intersect any ancestor island, except where the intersection is the child island's dock entry boundary.
6. Multiple commands inside an island use the same rule as the main frame: different sources can enter one task together; ordinary commands from the same source take priority, then Await reentry runs one per round.
7. A command inside the island that targets this island's dock is sequential reentry by default. It creates a child frame that reuses the same island template only when that source-to-dock pair explicitly matches asyncBook.
8. A command inside the island that targets another dock node is a child island dock. It creates the next background frame and waits by the same rules.
9. A dock can have several trigger sources and can be triggered across levels. The frame `ParentId` and `Path` express the actual level.
10. Crossing an island can trigger only the dock entry. It cannot reach an ordinary node inside the child island directly.
11. A dock entry cannot have an external keymap that is not backed by a real edge. A pure external `#` dependency would let the child frame read another frame's output.
12. If a real edge exists from an external source to the dock, a keymap from that source to the dock is legal. The start payload is fixed in the child frame `Trigger`.

These constraints make a dock node a real independent entry. It depends only on the `Trigger` start payload, shared state, slot, task cache, frame cargo, config, and other shared or current-frame input. It does not read intermediate output of an ancestor island or the main path.

### Runtime guard

Structural legality is finished at build time. The runtime handles only runtime choice and quantity:

- A command returned by a router that is not on that node's condition-edge `to` allowlist is discarded, keeping the current behavior.
- Ready commands for the same target are handled by `Author + EdgeFlag` first. Different sources can enter one task together. If the same source has a command without Await, only those ordinary commands are scheduled first. Await reentry is scheduled one per round after they are gone.
- Whether several ordinary commands from the same source are illegal is decided only by the `SrcCmds` guard in `drive` before the node runs. `fillTasks` does not produce that error.
- A runtime failure such as a runtime guard error or a checkpoint/resume structure error is failed.
- Inconsistent checkpoint/resume state and frame information is failed.

The runtime guard is a safety net. It does not replace static checks at build time.

---

## Node input, output, and shared state

### Run input

A Launch carries two values. On a new Run, `Config.Input` enters the graph as `__START__` input. `Config.Mails` is appended to the main mailbox on every Launch, in any status. The field itself is not stored in the checkpoint; once appended, that mail is saved with the mailbox like any other mail. Once the runtime is already running, new `Input` has no protocol meaning. Drive advances the existing site and ignores that `Input`.

### Command payload

The direct input of one node execution comes from the command payload.

Route payload rules stay:

- A non-nil payload uses the route payload.
- A nil payload inherits the current task output, fixed when the command is created.

When an ordinary edge targets a dock node, the previous node output is copied as the background frame start payload. That output still belongs to the main frame and can still be read by later main nodes.

### Dock input

Dock only qualifies a node as an independent work-domain entry. It does not bypass input construction.

After an external command satisfies Await and triggers a dock, each ready command starts its own frame:

- An ordinary edge uses the triggering source node output as the child frame start payload.
- A router route uses the route payload when it is non-nil, and otherwise inherits the triggering source node output.
- A dock can be triggered by several sources and across levels. Each command creates its own child frame. Commands are not aggregated by source or level.
- Starting a child frame uses only this command's source and payload, fixed on the frame `Trigger`. It does not wait for other sources in the parent island, and it does not read parent frame output.

After the child frame starts, the dock node still builds input inside its own island by the ordinary node input rules:

- A `source -> dock` keymap maps payload fields. An external source keymap must be backed by a real edge. It cannot be a pure `#` dependency.
- If the dock node depends on other node output in the same island, that dependency is filled by the current frame rules.
- A missing same-island dependency can still reverse-fire inside the current island.
- When several fields write the same key, the later write in input order overwrites the earlier one.

A dock does not join multiple parent commands. Inside the dock frame, input completion and reverse firing stay enabled.

### Input body

Before a node runs, the runtime collects and orders every input source, then applies keymaps and writes fields in that order. It does not write while collecting.

Input source order is fixed:

1. The first dock entry of a child frame uses the actual Trigger command payload in the backlog to fill the cross-frame start source. That source is not in the child frame `Resolved` list. The actual Trigger command of an ordinary edge and of a condition-only edge can both provide this payload.
2. On same-frame dock reentry, the original `Trigger.Author` is filled only by the dock's real static dependency type. A common edge, a keymap, or a combined dependency that includes a common edge can reuse `Trigger.Payload`. A condition-only dependency is not filled automatically.
3. Other sources are visited in the current frame `Resolved` order. When the same node completes again, its old position is removed and it is placed at the end of the completion order.
4. For one source, if this target already received that source's command payload, those command payloads are used in the order they entered the backlog. The same source's frame output is not added as well.
5. A source with no command payload, but which is a required dependency and is already resolved, uses that source's output in the current frame.

Priority among different sources is always the frame completion order. Several command payloads from the same source always keep their original scheduling order. A final boundary that converts a map directly into command or task order is sorted by name, including edge targets, backlog and ready targets, final reverse-fire targets, and fields of a single payload. An intermediate map used only to build a dependency set or collect candidates is not sorted. An explicit slice keeps its order, so resume after a checkpoint uses the same scheduling order.

When several sources write the same field, assignment follows the input order above and a later write overwrites an earlier one. The input body does not read a node-internal policy. Append, sum, or object combination must be an ordinary node in the graph.

### Node output store

After a node finishes, its output is written to the current frame's node result:

```text
result[frame][node] = output
```

A repeated execution of the same node in the same frame overwrites it.

The node output store does no field-level processing.

### Mutex

`AcquireMutex` takes the runtime lock named by config `key` before the task is appended. `frameLocal` false locks the whole run as `run:<key>`. `frameLocal` true locks only the current frame as `frame:<frameId>:<key>`. When that lock is already held, this scheduling step does not start the task, and the command stays pending until the lock is released. The builder rejects a blank `key`.

`ReleaseMutex` releases that lock when its task is scheduled. `frameLocal` must match the acquire, or a different lock is released. Releasing a lock that is not held still succeeds.

Neither node interprets its input. The output is the input. `key` and `frameLocal` are config, not wired inputs. The lock table is part of the checkpoint.

### Background output

Node output of a background frame stays in that background frame by default. It does not implicitly become ordinary upstream output of the parent frame.

A Router can bind an execution result explicitly with `Route.As`:

```go
Route{
    Target: "queryFlow",
    As:    "queryResult",
}
```

Promises are stored in runtime state:

```text
State.Promises[frameId][As] = { status, result }
```

- After an ordinary target succeeds, a map snapshot of that task output is stored in `Promise[As].Result` of the issuing frame.
- After a dock target finishes naturally, a map snapshot of the latest output of the child frame's last resolved node is stored in `Promise[As].Result` of the parent frame.
- Stability of a multi-exit island is the graph's responsibility. When a determined result is required, the graph should add an ordinary aggregation node. The runtime does not restrict or infer this at build time.
- Rebinding the same As replaces the old Promise with a new pending Promise. The old Result expires with the old Promise. A late result from the old execution cannot overwrite the new Promise because the PromiseId does not match.
- An empty As does not register a Promise and does not copy an extra result.

`Route.Await` is a frame-local Promise condition:

```go
Route{
    Target: "consume",
    Await:  []string{"queryResult"},
}
```

- Route.As registers a `pending` Promise in `State.Promises[frameId]`. Status, result, and failure reason are stored on that Promise.
- The command becomes ready only after every Promise in Await is terminal, either `completed` or `failed`.
- If an Await Promise is not yet registered in the issuing frame, the command stays in the backlog and keeps waiting. Registration may happen after Await. The Run does not end early. If nobody ever registers it, the Run ends with the same `not end but no next node to run` reason as any other case with no next node. A Promise that is registered but still `pending` keeps waiting normally.
- Ready commands from different sources can enter one task execution together. If the same source has an ordinary command, an Await completion event stays in the backlog. After ordinary commands are gone, one Await event runs per round.
- On an ordinary task or synchronous child failure, the Promise stays `pending`. After the Run stops, resume can retry it. After final success it becomes `completed` and stores Result. When an async child fails at the nearest async boundary, the parent Promise becomes `failed`, Result stays nil, and Error is stored, which releases Await. The consumer uses `Spirit.GetPromises` to tell success from failure. `GetPromises` reads the names in order in one pass and clones each Result. A missing name is an empty state at that index.
- `AddAsync` only decides whether the child joins the parent `Awaiting` list. The As binding still belongs to the issuing frame. A successful async child completes the Promise. A local failure fails the Promise.

Background output stays in its frame. Data shared across frames goes through the explicit shared API or Route.As. Shared state and the frame-local Promise result of Route.As are orthogonal.

### Shared update

A Resource is one Actor execution form and can receive ordinary node input. After the first successful Load, the input is written to `ResourceInputs[frameId][nodeName]` in the checkpoint, and the instance is written to the non-persistent internal Slot. A Resource instance is isolated by runtime, frame, and node. Concurrent gets of the same frame and key run Load only once. After resume, `Spirit.GetResource(ctx, key)` rebuilds it on demand from the stored input. When a frame becomes terminal, both the Resource instance and the stored input are released.

Shared state is global concurrent state. It is not isolated by frame. A node writes it only through `Spirit.SetShared(key, value)`. Each call replaces one key directly. It does not append, sum, or combine objects.

`SetShared` accepts a write only while the Run is still `StatusRunning`, the context is not canceled, and the current task is still active. The check and the field update share one write-lock critical section. A completed, failed, suspended, idle, or canceled Run cannot be modified backward.

A shared update does not roll back. If a background frame later fails, shared content already written is not revoked automatically.

---

## Firing and dependencies

Automatic firing remains, but it must respect frame boundaries.

Dependencies follow the dependency path from `traceDepend(target)` inside the island of the current frame:

- A path provides a required dependency only when the whole path has no condition-only edge.
- If any edge on the path is condition-only, a later node might never run. The whole path cannot block the current target and cannot trigger reverse firing.
- A keymap is an explicit data dependency. If its path has no condition-only edge, it is also a required dependency.

The runtime does not invent a command for a missing source. When a target lacks a required dependency, the runtime walks the same island-scoped `traceDepend(target)` result, finds upstream nodes whose current dependencies are already satisfied, and places those nodes directly in the current frame `Tasks`. These firing tasks have no `SrcCmds`, but their input is still built by the same input body rules.

A resolved static input source is filled inside the island of the current frame. A common-edge source and a keymap source can be filled. A source that is only a condition-only edge is not filled automatically. A child frame `Trigger.Author` can read the fixed `Trigger.Payload` across islands, but after the first entry it follows the same dependency-type rules.

### Main frame firing

When an ordinary node in the main frame lacks a dependency, the runtime can fire only a dependency node on a legal main-frame path.

The main frame cannot fire a node inside a background island to fill ordinary input. Background work is not an implicit ordinary dependency of main. A result uses Route.As bound to the main frame Promise, or the explicit shared API.

### Background frame firing

When a node in a background frame lacks a dependency, the runtime can fire only a dependency node inside its own background island.

A background frame cannot fire an ordinary node on the main path, and it cannot read ordinary node output on the main path.

A background frame can read shared state, slot, task cache, current frame cargo, and config. It can also read its own start payload and output already produced inside the background island.

---

## END rules

### Parent END

The parent `__END__` belongs only to the main frame.

The main frame creates an `__END__` task only when all of these are true:

- END is the only ready target of the main frame.
- `Awaiting` of main and synchronous children is empty.
- There is no async frame in `StatusRunning`.
- No frame still has a task in `Lobby`.

After the END task actually runs, the graph completes normally and emits one EndEvent and one EOF completed.

Main can continue ordinary work while an async frame runs, but it cannot run END early. Mail that nobody has taken does not block END. A task still in `Lobby` is unfinished work and does block END.

A background island cannot reach the parent `__END__`. Build rejects that through island reachability. If a background command targets the parent `__END__` at runtime, it is discarded as a command outside the legal `to` range.

### END output

EndEvent output is the output map built when the main frame reaches `__END__`.

END input uses the ordinary input body rules: keymaps are applied in the determined input order, and a later write of the same key overwrites the earlier one. END does not need a special input policy.

### Subgraph END

A subgraph has its own `__START__` and `__END__`.

If a dock node is itself a subgraph node, the inside of the subgraph still follows the subgraph's own rules. The subgraph main frame succeeds only when it reaches the subgraph's own `__END__`.

What is forbidden is a background island reaching the parent `__END__`. A subgraph reaching its own `__END__` is not forbidden.

---

## Completion, failure, and pause

### Main frame completed or idle

After the main frame actually executes the parent `__END__` and there is no live async frame, the graph is completed.

If the main frame currently has no runnable task and has not reached `__END__`:

- With a live async frame, it stays running and waits on the wake channel for async completion. `Run.Post` can deliver mail while the Run is still running. It does not busy-loop.
- With no live async frame, no `Lobby` task, and `__END__` not reached, the graph fails. Not reaching END is not a normal end. Mail left in a mailbox does not enter this decision.
- With no live async frame, but tasks still in `Lobby` whose `MailNeeds` have no mail, the Run becomes idle, emits `IdleEvent` and `EofEvent`, and this `drive` ends.

### Background frame completed

A background frame is completed when it naturally has nothing left to run. The result is copied to the parent Promise outside the scope first. Then the current frame's Resolved list, scheduling cache, output, Promise, cargo, mailbox, and every task buffer are cleared. The frame tree and trigger metadata stay. Running async descendants are not cleaned up recursively.

Background completion does not emit EndEvent and does not enter graph output. After main reaches END and emits EndEvent, the execution site is cleared the same way. A completed checkpoint keeps only the terminal frame tree and runtime shared state.

### Background frame failed

Failure of a synchronous background frame propagates up ParentId. If the parent chain has no async frame, the current graph still enters `nodeFailed` and keeps the failed task for checkpoint and resume. A suspend in the failed frame's current batch is overwritten. Other frames, whether they just suspended in this round or were already suspended, keep their tasks and resume points.

The first async frame met by failure propagation is the local failure boundary. That frame enters `StatusFailed`. Synchronous descendants that are still running or suspended also become failed. Resolved, backlog, tasks, Awaiting, mailbox, output, Promise, cargo, and every task buffer inside the failure scope are released together through frame release. Shared writes do not roll back, so an async execution domain is not a transaction. The frame tree keeps only identity, level, name, and terminal metadata such as `Status` and `Error`. If Route.As is set, the parent Promise outside the scope becomes `failed` and releases Await. The main failure detail is observed through events.

Nested async uses the nearest boundary. An inner async failure does not take the outer async frame with it. A terminal async failure is no longer counted as live async, so after other frames finish, main can continue to END or idle. A local failure waits only for frames in that async boundary subtree that are already active, or done but not yet settled, so no worker is still writing state before cleanup. Unrelated active and suspended frames stay. The failed Promise can release Await first. If a graph-level failure or an external pause appears while waiting, the wait scope is immediately raised to the whole runtime. A local failure does not emit a graph-level NodeErrEvent or ErrEvent and does not stop the Run. It cannot be resumed in place from the original checkpoint. A later flow retries it by triggering a new async frame.

### Retry and backoff

Without a Graph or node retry policy, the runtime does not retry automatically. A Graph provides a default retry policy for every non-system node through `Policy`. `NodePolicy.Retry` can inherit it, disable it, or replace it completely:

```go
builder.SetPolicy(graph.Policy{
    Retry: &graph.RetryPolicy{
        MaxAttempts: 3,
        Backoff: graph.RetryBackoff{
            Mode:         graph.BackoffExponential,
            InitialDelay: time.Second,
            MaxDelay:     30 * time.Second,
            Multiplier:   2,
        },
    },
})

// A node without NodePolicy uses the graph retry policy. false disables it.
builder.AddFuncActor("nonIdempotent", fn, &graph.NodeOptions{Policy: &graph.NodePolicy{Retry: false}})

// RetryPolicy or *RetryPolicy replaces the graph policy completely. Fields are not inherited.
builder.AddFuncActor("special", fn, &graph.NodeOptions{Policy: &graph.NodePolicy{Retry: graph.RetryPolicy{
    MaxAttempts: 1,
    Backoff: graph.RetryBackoff{Mode: graph.BackoffFixed, InitialDelay: 3 * time.Second},
}}})
```

`NodePolicy.Retry` is an `any` checked by the Builder. `nil` or `true` inherits the graph `Policy.Retry`. `false` disables retry. `RetryPolicy` or `*RetryPolicy` uses the node's own complete policy. Any other type fails the build. Setting `true` when the current Graph has no retry policy also fails the build. The runtime starts from the graph default and then applies the current node configuration.

`MaxAttempts` counts only extra retry attempts after the first failure. It does not count the first execution and is at least 1. For example, 1 means at most one more execution after the first failure. An empty backoff mode or `fixed` uses `InitialDelay` every time. `exponential` grows with the retry attempt and is capped by a non-zero `MaxDelay`. A Multiplier of 0 defaults to 2.

After a Node, Func, nil actor, or Graph task has an effective retry policy, these task execution failures trigger it:

- A Node or Func returns a non-nil error or panics. Output returned with the node is not committed.
- A Graph nested runtime ends as nodeFailed or failed, mapped to Graph task 501 or 502.
- The Router bound to the node returns an error or panics. That output and those routes are not committed.
- A non-Graph task exceeds its execution time. That time is the node's MaxDuration when the node sets one, otherwise `ExecutionPolicy.MaxDuration`. Zero means no timeout. Timeout only cooperatively cancels the old goroutine. An old execution that ignores context may overlap the new attempt.

The task scheduler only builds input and settles the executor's final report. The executor owns the actor or nested runtime, the Router, and the single task timeout that covers both. An inner worker returns only through a local result channel and does not modify task fields. The executor advances Progress locally and hands it to the scheduler once with the final report, so Progress has no concurrent writer and needs no lock or clone. Retry continues from the stable stage known to the runtime. It does not unconditionally rerun the whole task. A Node or Func failure or timeout reruns the actor. A Graph nested runtime that fails as 501 or 502 keeps `SubRt` and drives the original site again. A Router failure keeps the actor output and the task buffer snapshot from before the Router, and reruns only the Router. Intermediate results before Node or Router success are not committed to frame output or the command backlog. After a subgraph completes normally, `SubRt` can be released. Its output remains on the task as the outer Router stage site, so a later stage failure does not rerun the subgraph. Replacing a failed task input through ResumeInput does not move Progress backward. It applies to the current resume stage: the actor stage replaces `Request.Input`, and the Router stage replaces the stored actor output and keeps the entry buffer.

The caller that enables the policy is still responsible for making the failed stage repeatable and external side effects idempotent. The runtime rolls back only state it controls. A Router retry restores the task buffer snapshot from after Node success and drops cache changes made by the failed Router. Shared state, cargo, slot, mail, or external side effects already changed by a Node or Router through Spirit are not rolled back automatically. These results do not trigger retry at the current level:

- `Spirit.Suspend`, `Spirit.Sleep`, and nested-runtime suspend or idle. Suspend, idle, and Sleep all continue the original task and do not create a new attempt.
- Run context cancellation, `Run.Cancel()`, or cancellation while waiting for a permit. They converge directly to canceled.
- Guard, checkpoint encode or decode, and Storer read or write errors of the current runtime. They are not task execution errors. A nested runtime guard failure is mapped to 502 and can be handled by the parent Graph node policy.

Each task ID is one policy attempt. `OpId` of the same logical execution chain stays unchanged across attempts. A failed task keeps `Response.Code` 500, 501, or 502, emits its own TaskEndEvent, and releases the current task buffer. When retry is allowed, the runtime creates a new task object and task ID, inherits OpId, and shallow-moves FrameId, SrcCmds, Inputs, the current Request.Input, and the required stage progress or `SubRt`. It does not deep-copy read-only slices, maps, or immutable Values. The new task's Response, ResumeInput, ResCmds, and active flag are zero. Node, timeout, and subgraph stage retries use a new empty task buffer. The Router stage restores the buffer snapshot from after actor success onto the new task ID. A 501 or 502 retry of a Graph task moves the original `SubRt` to the new task. Its inner failed task continues from the nested runtime site. The next attempt inherits the original command and Promise binding. It does not consume the backlog again or register the Promise again. Suspend, idle, and Sleep belong to the original task. They do not create a new attempt.

After the ID changes, the task enters the frame `Queue`. Its `Epoch` increments from the original task, and `ReadyAt` records the earliest scheduling time. Both are general execution generation and scheduling state. They are not retry-only fields. Actor output and the Router entry buffer snapshot needed to continue the Router are stored in task progress, and that state is written to the checkpoint with the task. During backoff the task is not active and does not hold an `ExecutionPolicy.MaxParallelCount` permit. The runtime waits for the nearest `ReadyAt` in the whole Run and also responds to async completion, mail, `Run.Suspend()`, and Run context cancellation. When the time arrives, the task moves from `Queue` into the same frame's `Tasks`. While `Queue` is non-empty, commands produced by completed sibling tasks stay in the command backlog and do not start the next ordinary round.

After any task in the same frame exhausts its retries, that is a final failure. The current Run does not execute later attempts in that frame Queue. Other failed tasks in the same batch that still have attempts are scheduled for the next attempt and kept in Queue, so a recoverable site can continue later. Siblings that are already active return with the original batch. When a main or synchronous failure causes `nodeFailed`, Queue and the final failed task stay with the checkpoint. When a terminal async boundary fails, Tasks, Queue, and buffers of the whole failure scope are released together. Only a failure that cannot schedule another attempt enters the existing nearest-async-boundary or graph-level failure convergence.

Every outer attempt arranged by RetryPolicy uses an independent task ID and emits its own TaskStartEvent and TaskEndEvent. TaskStart means the whole executor attempt starts. `input` records the task `Request.Input`. It does not promise that the actor will run again. A Router-stage attempt skips stages that already completed. Changing the parent task ID of a Graph node retry does not rebuild the nested runtime or inner task identity it keeps. After a failed attempt, `RetryEvent` uses the old task ID as `_task_id` and carries the stable `_op_id`. Data contains `nextTaskId`, `attempt`, `maxAttempts`, `stage`, `error`, `delay`, and `availableAt` of the next attempt. `stage` is the current task progress. An empty value means there is no successful stage to skip yet. `router` means the next attempt enters at the Router. Attempts are linked by RetryEvent and share one persistent OpId in the checkpoint.

A node reads that identity through `Spirit.OpId()` and gives it to an external system for lookup or deduplication. A task in a restored site that lacks Id or OpId is a runtime failure. The identity is not derived or filled from another field. To keep OpId stable across a process crash, a checkpoint that contains a task waiting to run must be written successfully before the actor starts. `CheckpointPolicy{StepInterval: 1, FailureMode: CheckpointStrict}` provides that precondition. Other checkpoint policies still keep OpId stable for retry and for a site that was already stored, but they do not promise that a task not yet persisted keeps its identity after a crash rebuild. The runtime does not judge external side-effect state and does not promise exactly-once.

### Suspend

When a task in any main or background frame suspends itself:

- Only the frame that owns the task enters `StatusSuspended`, and that frame's full execution site is kept.
- `Resolved`, output, backlog, Awaiting, Promise, mailbox, cargo, task cache, and Trigger are not cleared.
- A suspended frame does not create or run a new task. Its async Promise stays `pending`. A synchronous parent keeps waiting through Awaiting.
- Other running frames keep scheduling. Suspend is not raised to a runtime-wide global wait.
- A suspended frame is still not terminal. Main cannot pass it and execute END.
- The graph status becomes suspended, and a checkpoint is created, only when the runtime has no runnable or active work and a suspended frame still exists.
- EndEvent and a final NodeErrEvent or ErrEvent are not emitted.

SuspendEvent Data uses the same source shape as NodeErrEvent. The top level is indexed by task ID. Each value contains `opId`, `executor`, `message`, `stage`, and `resume`. `stage` is the task Progress. An empty value means the actor or nested-runtime stage. `router` means the Router resume entry. `resume` `input` means the caller supplies `ResumeInput` for that task ID. `mails` means `ResumeMails`. For Suspend, message is the payload passed to `Spirit.Suspend`. For subgraph idle, it is the idle payload of the corresponding Graph task. A Router suspend keeps the Router stage, actor output, and the task buffer at suspend time. Resume does not rerun the actor. Code 22 passes the subgraph SuspendEvent Data through directly and does not add the parent Graph task ID, so the caller follows `resume` on the passed-through leaf task to supply `ResumeInput` or `ResumeMails`.

Resume restores the full runtime snapshot. `ResumeInput` still finds the owning frame by the globally unique taskId. Suspended tasks of the same frame are one concurrent batch. The frame returns to `StatusRunning` only after every task in the batch can resume. A frame that has not received resume input stays suspended. Other recoverable or runnable frames continue. Codes 2 and 23 require the current Graph task to receive new ResumeInput. Code 22 can also reenter after recursive resume once the nested runtime already has a runnable frame, which covers run-level pause and inner taskId resume. ResumeInput is valid for one actual task execution. If the task suspends again, it must wait for new resume input. If it fails again, the next failed-checkpoint resume can retry automatically.

If completion, failure, and suspend appear in the same concurrent round:

- A completed task must commit output, commands, shared writes, and frame producer order first. The commit itself does not raise a runtime guard error.
- A final failure inside an async subtree converges at the nearest async boundary first, and drops suspend tasks and Queue inside that failed subtree.
- Remaining graph-level final failures converge to failed first. Suspend tasks and their task cache in the failed frame's current batch are dropped. Only the final failed task is filled back, and Queue that was already created but is not yet due is kept for resume after repair. Suspend or queued tasks produced by other frames in this round, or kept earlier, are written back by frame and stay independent resume points.
- When there is no graph-level final failure, suspend tasks outside the failed async subtree freeze their own frames. Newly created tasks enter the Queue barrier of their own frames. The runtime keeps advancing other frames until natural completion, idle, only suspended work left, or the nearest `ReadyAt`.
- Runtime guards for command count, frame count, depth, and ordinary same-batch concurrency decide status together before the next round of tasks actually runs. When the decision is failed, it does not exit early. The checkpoint still stores the failed status and the current execution point first. Scheduling preparation itself does not raise the error.

### External suspend

An external suspend is a scheduling pause of the graph run. It does not forcibly interrupt a task that is executing.

When suspend is called externally, the atomic pause flag shared by the root and every nested runtime becomes true:

```text
pauseFlag = true
```

If tasks are running, the runtime still waits for this round of running tasks to finish normally:

- A task that finishes normally commits output, commands, and shared updates through the ordinary completion path.
- After the runtime has prepared the next runnable tasks, or has kept a Queue that is not yet due, it pauses and does not execute the next round.
- After every running task in this round has returned and the next `Tasks` and `Queue` can be restored from a checkpoint, graph status is suspended.
- EndEvent is not emitted.
- A final NodeErrEvent or ErrEvent is not emitted.
- The checkpoint stores the full runtime snapshot, including committed task results, commands waiting to be scheduled, frame state, and shared state.

Resuming an external suspend resumes the whole graph run, not one task. The runtime continues scheduling from frame, Tasks, Queue, and backlog state in the checkpoint.

External suspend does not add a new interrupted task status and does not drop the result of a task that is executing. That avoids an unpredictable half-committed state when tasks in the same parallel batch are interrupted at different times.

### Run cancellation

`Graph.LaunchContext(ctx, cfg)` creates a Run that inherits the caller's context. `Graph.Launch(cfg)` is the same as starting with `context.Background()`. The root runtime holds the cancel function. Every frame, nested runtime, and actual task shares the same Run context. Ending a nested runtime cannot cancel the root in reverse. Context values, deadline, and cancel reach Node, Func, and Router.

`Run.Cancel()` can be called concurrently and repeatedly. Cancellation is not suspend:

- After context cancellation, backlog is not turned into tasks and ready tasks are not started. A task waiting for a Run permit exits directly.
- An active task receives cancellation through a task context derived from the Run context. A node `ExecutionPolicy.MaxDuration` is still an independent timeout layered on the Run context. A single-task timeout is still a node failure and does not cancel the Run.
- The runtime no longer accepts a late report from a canceled task. It immediately removes the task's active permission and releases the permit. A goroutine that ignores context and keeps running cannot modify shared state, slot, cargo, cache, mail, or events through Spirit, and it does not block Run terminal convergence.
- Cancel does not roll back shared writes that already completed, or external side effects the node already produced. A node with an irreversible side effect still handles idempotence itself.
- Cancel takes priority over suspend or pause that has not converged yet. A completed, nodeFailed, or failed terminal status that is already confirmed is not overwritten by a later Cancel.

On cancel convergence, main and every frame that is not already completed or failed become `StatusCanceled` and store the reason. Resolved, backlog, tasks, Awaiting, mailbox, output, Promise, cargo, and buffers are then released together. The Run emits `CancelEvent` and then `EOF canceled`. It does not emit EndEvent, NodeErrEvent, ErrEvent, or SuspendEvent.

When a Storer is configured and at least one round has run, the canceled stable terminal status is stored as a checkpoint as usual. A successful CancelEvent carries `_checkpoint_id`. A canceled checkpoint keeps shared state, the frame tree, and terminal information, but the old execution site cannot be restored. Launching it explicitly is the same as a completed checkpoint: only shared state is inherited, and a new Run starts from START. Storer Read and ordinary Write receive the Run context. The final canceled checkpoint after Run cancellation is written with a context that keeps context values but does not carry the canceled signal, so the cancel itself does not prevent the terminal site from being stored.

### Resume

ResumeInput does not need to carry a frame.

A taskId is globally unique:

```text
taskId -> task -> frame
```

The runtime finds the suspended task and its frame through taskId. Only a frame batch that received resume input returns to running. Other suspended frames stay.

### EOF and events

The final events are graph-level only:

```text
EndEvent -> EOF completed
```

or:

```text
IdleEvent -> EOF idle
```

or:

```text
NodeErrEvent -> EOF nodeFailed
ErrEvent -> EOF failed
```

or:

```text
CancelEvent -> EOF canceled
```

A final execution failure of main, or of a node that did not hit an async boundary, stays `nodeFailed` and emits NodeErrEvent. A failure of the current runtime itself, such as a runtime guard, checkpoint read or decode error, or checkpoint structure error, uses `failed` and emits ErrEvent. Both are followed by EOF of the corresponding status. NodeErrEvent Data is indexed directly by task ID. Each source value contains `opId`, `executor`, `message`, and `stage`. `stage` is the task Progress. An empty value means the actor or nested-runtime stage. `router` means the Router resume entry. An ordinary 500 and a subgraph runtime error 502 write the current task's full executor path and error string. A subgraph node error 501 passes the subgraph Data through directly. It is not wrapped as `errMsg/tasks` and does not add a parent Graph task ID the user does not need to handle. Reloading a failed checkpoint automatically continues 500, 501, and 502 failed tasks from the input, actor or nested runtime, or Router stage stored in the checkpoint. ResumeInput only optionally replaces the input of the current resume stage and does not move Progress backward. The actor stage replaces `Request.Input`. The Router stage replaces the stored actor output. If the retry still fails, the corresponding failure mapping is produced again. `runtime.init` does not return an error synchronously to the caller. An initialization error is reported by the drive that starts afterward, through the same event path. A checkpoint encode or write failure is always reported through StoreEvent. bestEffort does not change graph status. strict becomes failed and blocks the next scheduling round. A node inside an async boundary is handled as a local frame failure only after retries are exhausted. It does not change graph status and does not emit a graph-level NodeErrEvent.

A local executor timeout only cooperatively cancels context. It does not kill the goroutine. When `ExecutionPolicy` is nil or `ExecutionPolicy.MaxDuration` is 0, a node that does not set its own MaxDuration has no timeout. A positive value below 30 seconds runs as 30 seconds. An explicit node MaxDuration replaces the run time for that node, and zero means that node has no timeout. After an ordinary task has retry configured, timeout starts the next attempt like any other task failure, so an old goroutine that ignores context may overlap the new attempt. The caller must keep the node idempotent. A non-zero `ExecutionPolicy.MaxParallelCount` is the root Run execution budget. Every frame and nested runtime of the same Run shares the permit. Nil `ExecutionPolicy` or a zero field means unlimited. A Graph node is the container of a nested runtime and does not take a permit. Actual Node, Func, and system tasks do. A task acquires a permit before it becomes active and calls the executor, so queue time is not counted in `ExecutionPolicy.MaxDuration`. When the execution time is positive, the executor creates one timeout context covering both the actor and the Router, and isolates a possibly late worker through a local buffered result channel. After the executor returns a timeout report, the scheduler immediately sets task active to false and releases the permit. Backoff waiting also does not consume runtime budget. Each retry attempt uses an independent task object. A timeout goroutine holding the old task does not see the new attempt's active flag or task ID. Spirit write methods for shared state, slot, cargo, cache, mail, and events accept only the current active task. A call that already entered, and an external side effect produced by the node, are outside runtime control.

A final synchronous background failure with no async boundary on the parent chain makes the graph nodeFailed and emits a graph-level NodeErrEvent. A local failure at an async boundary is observed through the failed attempt's own TaskEndEvent, the failed Promise, and FrameInfo. It does not emit a graph-level NodeErrEvent or ErrEvent. Background completion still does not emit EndEvent. Every outer attempt arranged by RetryPolicy uses an independent task ID. The failed attempt emits TaskEndEvent first, then RetryEvent points at the next attempt's task ID. Changing the parent task ID of a Graph node does not rebuild the failed nested runtime it keeps.

A checkpoint ID is the persistent `vessel.CheckpointId`. Runtime identities such as graph, thread, run, trigger, and checkpoint also use strong fields on the vessel. They are not written to `State.Meta`. Event meta is generated from these fields. Only `StoreEvent` and recoverable or diagnostic terminal events, NodeErr, Err, Suspend, Idle, and Cancel, carry `_checkpoint_id`. Start, End, Launch, EOF, Retry, TaskStart, TaskEnd, Share, Rack, TakeMails, and CustomEvent do not. Task events carry `_task_id`, `_op_id`, `_frame`, and `_executor`. Share and Rack events carry the same meta. A retry attempt exists only in RetryEvent Data. Besides success, checkpointId, or errMsg, StoreEvent also carries stateBytes, sharedBytes, encodeDuration, and writeDuration, so encoding cost can be distinguished from the concrete Storer write cost. After a checkpoint is stored successfully, a terminal event refers to the latest site of this round. If encoding or writing fails, the current checkpoint ID is cleared. The failed StoreEvent and later terminal events no longer refer to an older site that was loaded or stored before. bestEffort keeps the original execution result. strict ends the Run with the checkpoint write error.

---

## Subgraph rules

A subgraph runs by the same rules as the parent graph. Only the level is different.

A subgraph also has:

- one subgraph main frame
- subgraph background frames
- subgraph shared state
- its own `__START__` and `__END__`

The parent graph treats the subgraph as one node:

- When the subgraph main frame reaches the subgraph `__END__`, the subgraph node succeeds. The subgraph END output is that node's output in the parent graph.
- On subgraph nodeFailed, the nested runtime emits a NodeErrEvent keyed by the leaf task ID, with the error string as the value. The Graph executor maps it to 501 and puts the original Data in Response.Output. The parent runtime passes it upward directly, as it does for code 22 suspend, and does not add the parent Graph task ID. If the parent Graph node has retry configured and attempts remain, it keeps `SubRt` and drives the original nested runtime again, continuing from the failure site without rerunning subgraph nodes that already completed. It converges upward only when there is no policy or attempts are exhausted. When resuming a failed checkpoint, each Graph task and subgraph failed task automatically retries with the original input. The caller does not need to know or submit the parent task ID. ResumeInput is provided only when some failed task input needs to be replaced.
- On subgraph runtime failed, the nested runtime emits ErrEvent and the Graph executor maps it to 502. If the parent Graph node has retry configured and attempts remain, it also keeps `SubRt` and drives it again. If the problem remains, it fails again naturally. The final failure is a Graph node failure in the parent runtime and enters nodeFailed or a local async failure. It is written to NodeErrEvent Data under the current Graph task ID. A nested runtime fault is not promoted to a parent runtime failed.
- When the subgraph is suspended, that task in the parent graph is suspended.
- When the subgraph is idle, that task in the parent graph is suspended and the subgraph runtime is kept. On the next Launch, `ResumeMails[taskId]` gives mail to the Graph task that directly owns this idle nested runtime. `drainFrameTasks` writes that task's `Request.Mails`. The executor passes it as the nested runtime's `Config.Mails`, and `prepare` appends it to the subgraph main mailbox. Without `ResumeMails`, this suspended task does not run again.
- On Run context cancellation, the subgraph and parent graph share the cancellation domain and each converge to canceled. The parent graph does not misreport subgraph cancellation as nodeFailed.

Subgraph background frames must finish before the subgraph completes. A subgraph does not return success while its own background frames are unfinished.

A subgraph computes the node path from the root before init, such as `agent.review`, from the parent path and the current node name. The root runtime leaves it empty. It is not stored in the checkpoint. Event output maps it to `_node_path`. A forwarded subgraph event already has its own `_node_path`, and the parent does not replace it. `_run_id` is the runtime that emitted the event. A forwarded subgraph event already has its own `_run_id`, and the parent does not replace it. When a subgraph is initialized it records its direct parent's `RunId`, frame id, and `OpId`. Emission writes them to `_parent_run_id`, `_parent_frame_id`, and `_parent_op_id`. The root runtime does not have them. Forwarding does not replace them. `__START__` opens that runtime and `__END__` closes it. Suspend, idle, and failure do not emit `__END__`, and resuming the same runtime does not emit `__START__` again. Spirit exposes only the current graph and current frame. It does not expose a parent-graph frame API.

---

## Shared API

The name and responsibility are fixed:

```text
shared: global shared state
```

Spirit API:

```go
sp.OpId() string
sp.FrameInfo() FrameInfo
sp.Frames(string) ([]FrameInfo, error)
sp.SetFrameName(string) error
sp.SetFrameDes(string) error
sp.SetFrameMark(string) error
sp.GetShareds([]string) []*objects.Value
sp.SetShared(string, *objects.Value) error
sp.GetSlot() map[string]any
sp.SetSlot(string, any) error
sp.GetCaches([]string) []*objects.Value
sp.SetCache(string, *objects.Value) error
sp.GetCargos([]string) []*objects.Value
sp.SetCargo(string, *objects.Value) error
sp.Sleep(time.Duration)
sp.Invoke(context.Context, string, map[string]*objects.Value) (map[string]*objects.Value, error)
```

GetCaches, GetCargos, and GetShareds read the keys in order in one pass. A missing key is nil at that index. `SetCargo` writes one key on the current frame and emits `__RACK__`. The event data is `values` after the write and `updates` for this write, in the same shape as a shared write. The frame is event meta `_frame`, not a data field. Reading cargo emits no event.

`sp.Invoke` first resolves the node name in the current Component local scope. The `local` of a node inside a Component is `ComponentName@rootLocalName`. A call name equal to the root local name resolves to the Component root. Otherwise it prefers `ComponentName@name`. If the local node does not exist, it falls back to the original graph node name. The target cannot be `__START__` or `__END__`. A non-dock target runs as a one-shot function call: a temporary `__START__ -> target -> __END__` is formed, the target's original keymap and router are disabled, and only that actor output is returned. A non-dock router and a resource cannot be an `Invoke` target. A router has no direct return semantics, and a resource key is unusable after it leaves the frame-local resource slot. A dock target runs as an island call: a temporary main triggers the dock child frame through `Route.As`, then waits for that Promise with `Await`, and returns the island output written to `Promise.Result` when the child frame finishes naturally. Edges, routers, resources, child frames, and return design inside the dock stay. The call does not keep an execution site in the parent runtime, and it does not expose suspend/resume as a callable continuation. When a base higher-order array node calls a mapper, predicate, reduction node, or Component, the target node name comes from that node's static configuration.

Every write method is checked by the runtime, inside the corresponding lock, for Run status, context, and whether the current task is active. Failure returns an error. It is not silently dropped at the Spirit entry.

Serializable Spirit capabilities with cross-node value are exposed to IR by `builtin/runtime`, including run identity, frame snapshots and naming, shared state, frame-local cargo, Promise, frame mail, suspend/resume, custom events, and event history. The `SetFrameName` builtin uses its `name` input, with the configured `Name` as the default; an empty name clears the current frame name. The `SetFrameDes` builtin uses its `des` input, with the configured `Des` as the default; an empty string clears the description. The runtime does not interpret that text. Descriptions are not unique. The main frame cannot be set. The `SetFrameMark` builtin uses its `mark` input, with the configured `Mark` as the default; an empty string clears the mark. A mark is not the frame name and does not use the description. Marks are not unique. The main frame cannot be set. Builtins call only the Spirit API above. They do not bypass the active and runtime status checks. Task-local cache cannot be shared by two nodes, and a raw slot may contain a non-serializable Go value, so neither has a general IR node. ResumeValue is combined with Suspend only inside the same node lifetime.

---

## Task and frame event metadata

Task events carry frame information. A shared write and a cargo write use the same meta. Their data is `values` and `updates`, not the frame. Graph-level lifecycle events, StartEvent, EndEvent, NodeErrEvent, ErrEvent, SuspendEvent, and EOF, stay graph-level. They are not disguised as a task or frame event:

```json
{
  "_frame": {
    "id": "f0/0",
    "parentId": "f0",
    "path": [0],
    "dock": "agent",
    "trigger": {
      "author": "llm",
      "taskId": "...",
      "frameId": "f0"
    }
  }
}
```

`_task_id`, `_op_id`, `_frame`, and `_executor` together identify one attempt, its logical operation, and its frame. `_frame` carries `id`, `parentId`, `path`, `dock`, and `trigger`, which do not change after the frame is created. The current name, description, and mark are on `Run.Frames` and `Spirit.FrameInfo`, not on the event. The frame trigger records the command that created the background frame. `Run.Frames` exposes the frame tree and terminal status. Internal synchronous wait relations stay in the parent `Awaiting` list. The runtime does not emit an extra wait event.

---

## Typical cases

### An LLM starts several child agents and then runs the LLM again

Graph shape:

```text
LLM -> Agent   // Agent dock=true
LLM -> Agent   // Agent dock=true
LLM -> LLM     // condition self-loop command, produced by a router condition
```

Execution:

```text
LLM@f0 runs the first time
=> command to Agent, start Agent@f0/0
=> command to Agent, start Agent@f0/1
=> command to LLM, held as a main command
=> schedule Agent@f0/0 and Agent@f0/1
=> both Agents loop, write shared state, and finish naturally
=> release the LLM@f0 command
=> LLM@f0 runs the second time and reads child agent results from shared state
```

`LLM -> LLM` is not invented by the runtime and cannot be an ordinary self-edge. It must come from a condition edge and a route from the bound router.

### An ordinary edge starts background work

```text
A -> Agent(dock)
A -> B(ordinary)
```

Execution:

```text
A@f0 completes
=> A.output is the payload that starts Agent@f0/0
=> the B@f0 command is held
=> Agent@f0/0 completes
=> B@f0 runs
```

`A.output` still belongs to the main frame, so B can read A's output normally.

Agent output does not flow back into main frame-local output. If the Route that triggers Agent declares `As`, the output of the last resolved node after the child completes is stored in the main frame Promise of that name. Without As, a cross-frame result uses the explicit shared API.

### Several ordinary successors

```text
A -> Agent(dock)
A -> B(ordinary)
A -> C(ordinary)
```

B and C are both scheduled after the synchronous Agent completes. If B and C are different ordinary targets, they can run concurrently after Agent completes.

### Several commands for the same ordinary target

```text
A -> Worker
A -> Worker
```

The runtime first splits commands into ready and pending by Await, then groups them by `Author + EdgeFlag`. Ready commands from different sources can enter one task together. If the same source has a command without Await, this round selects only those commands, and every Await reentry stays in the backlog. After commands without Await are gone, one ready Await reentry is consumed per round. Whether several commands without Await are illegal is still decided by the original guard before the node runs.

### Background work does not reach END

```text
Agent(dock) -> Tool -> Agent
Agent(dock) -> DoneNode
```

As long as the background island naturally has nothing left to run, the background frame is completed.

Background work does not need to enter the parent END, and it cannot.

---

## Runtime structure

### Graph and node metadata

A Graph records the `Policy` applied by default to every non-system node. A node records the dock attribute and an optional `NodePolicy`. A node can inherit or disable graph-level retry, or provide a complete replacement policy.

Build checks the background island structure of a dock node and writes islandInfo into the Graph. The runtime only consumes runtime state such as frames, backlog, and awaiting. It does not check island membership.

### Vessel, State, and Shared

The persistent part of a runtime is carried by the vessel. Graph, thread, run, trigger, and checkpoint identity, plus status and step count, use strong fields. `State` stores the scheduling site, including frame-local output, Promise, cargo, mailbox, and task buffer. `Shared` sits beside State and is encoded independently.

- The main output comes only from the input and output of the main frame at END.
- Background frame output stays inside its own frame.
- Shared state is the shared channel for exchanging data across frames.

### Frame, task, and command

The scheduling structure expresses:

- the frame a task belongs to
- the frame tree and the child awaiting barrier
- commands in the frame backlog that have not become tasks yet
- the task-to-frame mapping, used by checkpoint and resume
- the current frame Tasks batch, moving `Empty -> Ready -> Active -> Done -> Empty`: Empty has no execution batch, Ready can be scheduled, Active is executing, and Done has returned but is not settled yet. A task that was created but is not yet due stays in the frame `Queue`. The earliest scheduling time is the task's own `ReadyAt`.
- task batch state is a runtime-only atomic state. A checkpoint is stored only when no frame is Active or Done. After load, it is rebuilt as Empty or Ready according to whether Tasks exist. Queue keeps waiting or is promoted when due, using the absolute `ReadyAt` on the task.

Reverse firing does not write a command. It directly creates the runnable task on the missing dependency chain.

### Checkpoint

A checkpoint stores:

- On the vessel: graph, thread, run, trigger, and checkpoint identity, runtime status and step count, and the stable structure hash generated by the Builder from the current Graph.
- Main and background frame state, including `Async`, `Tasks`, `Lobby`, `Queue`, awaiting, and the command backlog.
- The task-to-frame mapping, `OpId`, `Id`, and `Epoch` that separate logical execution from an attempt, one task response and resume input, `MailNeeds`, `ReadyAt`, Router-stage progress, and the nested runtime snapshot.
- Frame-local node output, frame cargo, and the task buffer stored by `frameId -> taskId`.
- The mutex table used by `AcquireMutex` and `ReleaseMutex`.
- Shared state as independent general data. It does not carry or check the Graph structure hash.

A checkpoint is written only in a stable state with no active frame or task. An executing task is not stored as half-finished. When `SysConfig.CheckpointPolicy` is nil, a checkpoint is written on every stable scheduling step. When an explicit policy has `StepInterval` 0, only the final site that leaves running is written. A non-zero interval writes every corresponding step, and the final site is always written. The runtime encodes the vessel, with the current root Shared temporarily empty, and Shared separately, then gives `Checkpoint{GraphId, ThreadId, RunId, CheckpointId, Status, State, Shared}` to the Storer. The new checkpoint ID is published only after every encode and `Storer.Write` succeed. A successful StoreEvent carries `success=true` and `checkpointId`. If encoding or writing fails, the current checkpoint ID is cleared and a StoreEvent with `success=false` and `errMsg` is emitted. An empty `FailureMode` or `bestEffort` keeps the current scheduling result. `strict` makes the write a persistence barrier before the next scheduling round. After that failure the runtime becomes failed and does not schedule again. On explicit resume, the envelope identity returned by the Storer overwrites the root identity inside the state bytes, so an external Storer can copy State and Shared as they are and form an independent site with a new thread, run, and checkpoint identity. The graph does not need a Fork API. Explicit resume of a running, suspended, failed, or idle state still checks the Graph structure hash first. A mismatch converges as runtime failed before a task runs. An incompatible change of function implementation or business schema is represented by the caller changing the graph ID. Shared state does not join that check. A new Run that only inherits shared state, and a completed or canceled checkpoint, always execute from START. A canceled checkpoint keeps only the terminal frame tree and shared state. Launching it again does not restore the canceled task, backlog, Promise, or mailbox.

`Storer.Read` and `Write` receive the current Run context and must return a complete `Checkpoint` envelope and the actual storage error. The runtime does not depend on the concrete error type. Reading and an ordinary checkpoint write can follow Run cancellation. The final canceled site after Run cancellation is written with a context that keeps context values but does not carry the canceled signal, so the cancel itself does not prevent the terminal site from being stored. If the Run is canceled during checkpoint I/O, the runtime does not converge that context error as a strict storage failure. It returns to a stable boundary and then stores the canceled site. A `checkpointId=""` query for latest with no history returns a nil checkpoint and a nil error, and the runtime starts a new Run. When an explicitly named state or shared checkpoint does not exist, the Storer returns its own error. A read failure, an envelope identity mismatch, or content that cannot be decoded converges as runtime failed. It is not silently reset and rerun from START. The in-memory latest checkpoint index is isolated by graphId and threadId. Fork, branch head, and parent checkpoint are not part of the basic Storer interface. An external Storer that needs them can add a copy method, produce a new envelope, and then hand it to Graph for a normal resume. `storer.go` in the graph package keeps only the `Checkpoint` and `Storer` protocol. The memory and MySQL implementations are in the sibling `storer` package.

### IR and catalog

IR and the builtin catalog JSON express the current implementation protocol:

- the node dock attribute
- shared naming
- the asyncBook source-to-dock async trigger table
- the default retry in Graph policy, and node policy inheritance, disablement, or complete replacement of the graph policy

---

## Boundaries

The current runtime does not provide:

- several implicit final outputs
- automatic flow of undeclared background output back to the parent frame; a cross-frame result must be bound explicitly by Route.As
- a detached long-running background task across runs; `asyncBook` only lets the parent frame keep scheduling inside the current run, and terminal convergence still waits for async completion
- an order guarantee for shared writes among concurrent tasks
- automatic zip, join, group, or cartesian product
- shared transaction rollback
- inference of whether a node is a dock from a route or an edge

When multiple results, business aggregation, or a stable result order are required, an ordinary aggregation node in the graph expresses them. The runtime only stores the result the graph actually produced.

---

## Summary

The current runtime model:

```text
One main frame, and one END output.
Dock is a node attribute. It means the node can be the entry of an independent work domain.
An external command to a dock node starts a background frame. Returning to the island's own dock is sequential reentry.
A synchronous child blocks the parent frame through Awaiting by default. An asyncBook child does not block parent scheduling, but it still blocks terminal convergence such as END and idle.
Route.As names the Promise of an ordinary task or a child frame. A dock result is the output of the last resolved node and is stored in Promise Result.
Route.Await makes only that command wait for a frame Promise. It does not block other ready commands.
Ready commands for the same target from different sources can enter one task together. Ordinary commands from the same source take priority, then Await reentry runs one per round.
Shared state is global concurrent sharing. Cargo is ordinary frame-local state. A Promise is the As result and the Await completion condition.
AcquireMutex and ReleaseMutex take and release a run or frame lock before the task starts. Their output is the input.
Node input and END input are assigned in a determined order. A later write of the same key overwrites the earlier one. Shared state is replaced per key through SetShared.
The node output store only overwrites.
LaunchContext and Run.Cancel provide cooperative cancellation of the whole Run. An unfinished frame converges to canceled and the old execution site is not restored.
```

This model supports dynamic graphs, automatic firing, async frames, flow reuse, and suspend/resume. Result stability and business aggregation are defined explicitly by the graph. The runtime does not add extra business limits.
