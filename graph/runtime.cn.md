# graph runtime 说明

## 范围

本文描述当前 graph runtime 的执行语义、状态边界、失败恢复、并发调度和持久化规则。

## 核心不变量

修改scheduler、task、frame、Promise、executor或checkpoint逻辑时必须逐项核对以下约束；任何有意改变都属于runtime语义变更，必须同步修改本说明和测试。

**I1：一个task result最多提交一次。** 同一task ID的最终report只能被调度层采纳一次；timeout、取消或批次归位后的迟到report不能再次提交output、command或Promise结果。

**I2：Promise只接受当前绑定的执行结果。** Promise只有处于pending且执行携带的PromiseId与当前同名Promise的Id一致时才能settle或fail；旧绑定的迟到结果不能覆盖新绑定。

**I3：checkpoint不包含执行中的task batch。** 写入checkpoint时不存在`Active`或`Done` frame task state；执行中的task不会被序列化为半完成状态，恢复后只按持久化Tasks重建`Ready`或`Empty`。

**I4：非active节点代码不能修改runtime状态。** task失去active资格后，节点通过Spirit进行的shared、slot、cargo、cache、mail和event写入全部被拒绝；迟到worker只能结束自身，不能回写runtime。

**I5：main END只能在全局完成屏障满足后执行。** `__END__`必须位于main frame且是该frame唯一ready target，同时不存在同步 Awaiting、live async frame、suspended frame 或 `Lobby` 中的 task。没人取走的 mailbox 不挡住 `__END__`。

**I6：一个frame同时只推进一个task batch。** 同一batch内的task可以并发执行，但该batch全部归位并完成settle前，frame不能从Queue或Backlog启动下一batch。

**I7：恢复和retry不能重复执行已确认阶段。** actor/SubRt和Router按Progress记录的阶段边界继续；Router失败后不得重新执行已经确认成功的前置阶段，ResumeInput也不能令Progress倒退。

**I8：状态作用域不能隐式穿透frame边界。** output、cargo、Promise、mailbox和task buffer按frame或task隔离；跨frame结果通过Promise、mail或显式shared操作传递，background output不隐式并入parent output。

**I9：async frame不是detached job。** 同步child进入parent Awaiting；async child不阻塞parent继续调度，但仍属于当前Run并完整写入稳定态checkpoint，main END和idle必须等待live async frame进入终态。

**I10：checkpoint身份只在完整写入后发布。** 新CheckpointId只有在State、Shared编码和Storer.Write全部成功后才成为当前身份；写入失败必须清空本次身份，后续事件不能引用未成功保存或先前加载的旧checkpoint。

**I11：逻辑操作身份与attempt身份分离。** `task.Id`只标识当前attempt；`task.OpId`在retry、suspend/resume和checkpoint恢复中保持不变，新的逻辑task必须生成新的OpId。

---

## 语义概览

当前runtime具备以下能力：

- graph只有一个主结果流。
- `__END__`是主结果流唯一正常终点。
- 节点可以被并发触发，具备独立入口资质的dock节点通过background frame承载并发执行。
- 同一 ordinary target 的 ready commands 只有来源不同才可共同进入一次 task；同来源时普通 command优先，Await重入延后，普通 command清空后Await才逐轮串行。
- 自动点火补齐确定性依赖。
- shared承载全局共享状态，`SetShared` 按 key 直接替换字段。
- suspend/resume、idle/resume、Run cancellation、子图、运行时事件和checkpoint使用同一套frame/task状态模型。

核心语义：

```text
单主 frame 负责最终 output。
dock 节点负责结构化 background 并发。
默认 dock child 是同步 frame，进入父 frame `Awaiting`；`asyncBook` 命中的 child 不进入 `Awaiting`，父 frame 可以继续调度。
async frame 不是 detached job：整图 END、completed和idle仍受live async约束；checkpoint可以保存没有Active/Done batch的live async现场。节点失败沿同步父链传播到最近async frame后局部收敛，不会直接失败整图。
background output 不隐式回流父 frame 的 output store；frame Name 由当前 frame 的 Spirit 显式设置。shared 继续承载全局共享状态。
节点 input 和 END input 按确定顺序应用 keymap 后赋值，同 key 后写覆盖。
shared 只通过 `SetShared` 按 key 直接替换。
节点 output store 只覆盖。
runtime `State.Mails[FrameId]` 是各 frame 的 mailbox，main 使用 `Mails[MainFrameId]`。节点用 `TakeMails` 按 type 取走信。
```

---

## 名词

### Main frame

每次 graph run 只有一个 main frame。

main frame 承载主结果流：

```text
__START__ -> ... -> __END__
```

main frame 必须到达 `__END__` 才算正常完成。最终 graph output 是 main frame 到 `__END__` 时构建出的 output map。

### Background frame

background frame 是 runtime 内部为 dock 节点创建的执行空间。

background frame 用于并发执行独立分支，通常负责：

- 写 shared。
- 发事件。
- 调工具、子 agent、检索、分析。
- 预热缓存或补充上下文。

background frame 不参与主 output，不进入父图 `__END__`。background frame 自然无后续可运行时算 completed。

### Mail

`Mail` 是 frame mailbox 里的一封信，字段是 `id`、`type` 和 `body`。调用方可以设置 ID 来关联投递与消费。`State.Mails[frameId]` 是这个 frame 的 mailbox，main 使用 `Mails[MainFrameId]`。

投递：

- `Run.Post(runId, target, mails...)` 和 `Spirit.PostMail(runId, target, mails...)` 把信投进一个 runtime。`runId` 为空表示收到调用的这一层。非空值是从这一层往下找的、仍保留的子图 `RunId`。等于当前 `RunId` 时也是这一层。`target` 先和该 runtime 里每个 frame 当前显式设置的非空 `Name` 精确匹配，包括已完成的 frame。名称在一个 runtime 内唯一。别的 runtime 可以用同一个名称。更新名称会释放该 frame 的原名称，空字符串表示无名称。名称没有命中时，`target` 是这个 runtime 里的 frame ID。目标 frame 必须处于 running。调用方这个 runtime 必须处于 running。已经释放的子图没有可投的 runtime。dock 尚未创建 frame 时没有可供投递的名称或 frame ID。
- 没人取的信留在 mailbox。它不触发节点，也不挡住 `__END__`。

消费：

- 正在执行的节点调用 `TakeMails(types, wait)`，从当前 frame 取走所选 types 的全部信。一次可以选多个 type。没选到的 type 留在 mailbox。
- `wait` 为 false 且没有这些信时，立刻返回空，task 正常完成。
- `wait` 为 true 且没有这些信时，当前 task 进入 idle 并立刻返回。它不堵在 `Perform` 里，也不产生下游。节点下次从头执行，所以等待的 `TakeMails` 要放在有副作用的逻辑之前。
- 拿到信之后，这个 task 正常完成，下游只接这一批。同时发送 `TakeMailsEvent`，`types` 是这次取走的 mail type，按邮箱中的出现顺序，同一个 type 只出现一次；`ids` 按邮箱顺序列出对应 mail 的 ID，未设置 ID 时为空字符串。没取到信不发送。
- `runtime.TakeMails` 节点调用这个方法。`types` 至少要有一个非空 type。

idle：

- 等待且没有信时，`Response.Code` 是 idle，task 的 `MailNeeds` 记下这次要等的 type。结算不把这个 task 放进完成列表，也不 suspend frame。`Tasks` 清空后，task 放在 frame 的 `Lobby`。frame 保持 running，批次 `taskState` 回到 Empty。
- 只有邮箱里已经有 `MailNeeds` 中的 type，`recallLobby` 才把 task 放回 `Tasks`。这一轮还有别的 task，本身不会把它拉回来。
- 只剩 `Lobby` 里的 task，而且它们的 `MailNeeds` 都没有信时，Run 进入 idle，发送 `IdleEvent`，再发送 `EofEvent`，`status` 是 `idle`，这次 `drive` 结束。`IdleEvent` 的 `Data` 按 frame id 索引，值是这个 frame 正在等的 mail type。同 frame 多个 task 的 type 合并，重复的只留一次。恢复后如果仍然没有 task 被放回 `Tasks`，再次 idle 并结束。
- idle task 仍算未完成，Run 不会在这时走到 `__END__`。live async frame 同样挡住 `__END__`。
- 子图 idle 结束这次子图 drive。父 task 按 suspend 处理。
- 每次 Launch 的 `Config.Mails` 都在 `prepare` 时追加到这个 runtime 的 main mailbox，任何状态都如此。checkpoint 里已有的信保留。`prepare` 不移动 `Lobby`。随后 `fillTasks` 调用 `recallLobby`，对得上的 task 才回到 `Tasks`。

Sleep：

- 正在执行的节点调用 `Sleep(duration)`。`duration` 是最早可继续的间隔，实际等待不会更短。不返回错误。
- `duration` 小于等于 0、当前 task 不在执行，或 runtime 不在 running 时直接返回，不停住。
- `ReadyAt` 还是零值且 `duration` 大于 0 时，写入 `now + duration` 并停住。不提交输出，不产生下游，不发送 `TaskEnd`，不释放 task buffer。`Response.Code` 是 sleep。结算不把这个 task 放进完成列表，也不放进 `Lobby`。`Tasks` 清空后，同一个 task 留在 frame 的 `Queue`。frame 保持 running，批次 `taskState` 回到 Empty。
- 这不是失败，不走 retry，不更换 task ID，不增加 `Epoch`，不发送 `RetryEvent`。
- `Queue` 非空时，这个 frame 不从 backlog 生成下一轮普通 task。其他 frame 继续调度。这个 task 不是 active，不占节点超时，也不占并行额度。
- `fillTasks` 只在 `ReadyAt` 到点后把这个 task 放回 `Tasks`。mail、其他 frame 完成或提前 `wake` 都不会提前放回。重试的 `ReadyAt` 在这次 attempt 开始时清掉。停住的 `Sleep` 把 `ReadyAt` 留到那一次调用返回。到点后节点从头再执行一次。`Sleep` 自己数当前阶段里的第几次：已经返回的调用直接返回，上次停住的调用返回，更后面的 `Sleep` 会再次停住。阶段就是 task 的 progress。进入 Router 后不再重放 actor 里的 Sleep，已返回次数清掉。新的重试 attempt 不继承已经返回的次数，它自己的 `Sleep` 按自己的 duration 等待。
- 恢复时认 checkpoint 里原来的 `ReadyAt` 和已经返回的次数，不重新计算 `duration`。
- `runtime.Sleep` 节点调用这个方法。`duration` 是秒数。小数向 0 取整，负数当 `0`。`0` 不停住。
- `runtime.SleepUntil` 节点也调用这个方法。`at` 是 RFC3339 时间，必须带数字时区偏移。偏移决定时刻。去掉空白后为空、现在或过去的时间不停住。间隔超出 `time.Duration` 能表示的范围则失败。

普通 workflow 与永久循环图都必须保留 main frame 从公开入口节点到显式出口节点的静态终止出口。Builder 内部再连接 `__START__ -> entry` 和 `exit -> __END__`。没有下一节点且未到 `__END__`，也没有 idle task、未到期的 `Queue` task 或 live async frame 时，Run 失败。

### Dock node

dock 是节点属性，表示该节点具备类似 `__START__` 的独立工作域接入口资质，可以被 command 启动为 background frame。

对用户/IR 来说，应该表达为“节点是否可作为独立工作域接入口”，而不是“是否 fork”或“是否并发”：

```json
{
  "name": "agent",
  "nodeId": "Agent",
  "dock": true
}
```

Go builder 不应为 dock 另开一套节点添加 API。当前已有 `AddActor` / `AddFuncActor` / `AddGraphActor` 三类 actor 入口，对应 `Actor` / `ActorFunc` / `Graph` 都是 actor 节点形态；dock 应作为统一的节点元数据写入内部 `node` 定义，并让三类入口都能设置同一个 bool 字段。三类入口传入 nil 时统一创建透传节点：runtime 复制本次 task input 作为 output，仍可在该节点配置 keymap、dock 和普通边；路由逻辑通过独立 `AddRouter` / `AddFuncRouter` 节点表达。

`fork`、`background frame` 都是 runtime 内部概念，不应成为 route 语义。节点的 `dock` 只声明入口资质；某条 source 到 dock 的触发是否异步，由 graph/IR 顶层 `asyncBook` 单独配置。

### Command

command 表示一次节点触发请求，至少包含：

- target：目标节点。
- payload：本次触发输入。
- source：来源节点。

普通边和 router 节点都只是产生 command 的不同方式。

route 只表达：

```text
去哪里，带什么 payload
```

route 不表达是否开 background frame；dock 属性和 asyncBook仍决定 frame调度。route 可以通过 `As` 声明结果绑定，并通过 `Await` 声明当前 command 的 Promise依赖。

### Router node

Router 是独立 graph node。

Go builder 使用 `AddRouter` / `AddFuncRouter` 添加 router node。router node 的 `NodeOptions.Next` 是 route target 白名单：Builder 将这些目标登记为 `CONDITIONEDGE`，runtime 只接纳 `Router.Select` 返回且命中该白名单的 `Route.Target`。actor node 的 `NodeOptions.Next` 是普通 `COMMONEDGE`。`COMMONEDGE` 和 `CONDITIONEDGE` 都会把发起节点 output 作为目标输入；`Route.Payload` 非 nil 时替换 router output 作为目标输入。

需要静态路由时，显式拆成 actor node + router node：actor node 产出可供 router 判断的数据，router node 通过 `Next` 声明允许目标，并按 route 决定目标输入。

### Shared

shared 是 graph run 内的全局共享状态。

所有 frame 都读写同一个 shared。shared 不按 frame 隔离。

shared 是所有 frame 都可直接读写的全局共享通道。Route.As 另提供定向的 child 结果绑定：runtime只把声明过的结果保存到发起 frame Promise，不改变 cargo、shared 或父 frame output store。

### Input assignment

edge 同时表示控制和数据：满足依赖后，来源 output 进入目标输入；router route 的 `Payload` 非 nil 时替换 router output。keymap 按来源节点声明字段映射和额外依赖；keymap 为 nil 或空 map 时表示整源依赖，来源全部字段按原名输入；非空 keymap 映射所列字段，未列字段按原名输入。目标字段为空字符串时丢掉该来源字段。

节点 input 是一个 map。多个来源或字段最终写到同一 key 时，runtime 按已确定的输入顺序赋值，后写覆盖前写；需要追加、求和或对象组合时，必须在图中显式使用普通节点表达。

### Go callback error

Go Builder 的执行回调统一显式返回 error：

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

Node/Func 返回非 nil error 时，本次 output 不提交且不再调用 router；Router 返回非 nil error 时不提交 node output，也不调度同时返回的 routes。两类执行错误都沿现有 task/frame 失败路径收敛。

`Spirit.Suspend`、`Spirit.Sleep` 和子 runtime Suspend/Idle 仍使用 runtime 内部 panic 控制信号；意外 panic 继续由 executor recover 转为失败。单次工具调用的结果和 Agent 协议中已有的数据级失败仍按各自 output 协议流转，不因 callback 支持 error 而升级为 graph failure。

### Value 所有权

`objects.Value` 是一次初始化的不可变值容器。业务侧使用 `objects.NewValue` 创建值；构造时复制输入，`objects.ValueTo[T]` 读取时再次复制，因此调用方不能通过原始对象或转换结果修改Value内部状态。`NewValue(nil)`也是已初始化值。

`Value.UnmarshalJSON`只允许初始化fresh zero Value，用于checkpoint等JSON恢复；完成一次解码或由 `NewValue` 构造后，再次Unmarshal会返回错误且不改变原值。Value的JSON形态仍是其包装值，不包含内部初始化标记。

runtime中的 `*objects.Value` 可以安全共享，承载它的input、output、shared、Promise和event map仍按所有权边界浅复制。`Run.History`、`Run.Range`和`Spirit.ListEventHistory`返回独立的event Data/Meta map。

---

## 整体执行模型

### 单主 frame

每次 graph run 创建一个 main frame：

```text
f0
```

公开 Builder 通过 `SetEntry(entry)` / `SetExit(exit)` 设置单一入口和出口；内部 `__START__` 只负责把 graph input 通过普通边传给 entry，不允许公开 API 直接引用或绑定 router。需要启动分支时必须显式增加 entry/lifecycle 节点。main island 可以只包含 START、END 等保留节点，业务 flow 从 dock child frame 启动。

main frame 内同一个普通节点可以顺序重复执行，例如由 condition edge / router route 产生的 self-loop：

```text
LLM@f0 -> LLM@f0
```

同一 frame 的同一个普通节点可以顺序重复执行。重复执行时，该节点在 frame 中的 output 被新输出覆盖。不同来源的 ready commands 可以进入同一 task，并按确定顺序构造输入；同来源时先调度全部无 Await command，Await重入等待后续轮次。

### ordinary node

默认节点是 ordinary node。

command 指向 ordinary node 时，该 command 属于当前调度流，在当前 frame 中执行。同一 target 的 commands 先按各自的 `Await` 状态拆成 ready 与 pending；只有 ready commands 进入本轮 task，pending commands 原样留在 backlog。

### dock node

command 指向 dock node 时，runtime 先判断当前 frame 是否已经属于该 dock node 对应的 island。

- 当前 frame 不属于该 island：这是从外部进入 dock 入口，runtime 创建 background frame 执行该 command。
- 当前 frame 已经属于该 island：这是 island 内部回到自己的入口节点，按当前 frame 内的顺序重入执行，不创建新 background frame。

这与 command 来源无关：

- 普通边到 dock node：以前一节点 output 作为 payload。
- router route 到 dock node：按 route payload 规则。
- 绑定 router 到 dock node：按 route payload 规则。

dock 的语义是“可以作为独立工作域接入口”，不是“任何时候被指向都重新开 frame”。

### background 等待规则

外部 command 进入发起 frame backlog并满足自身 `Await` 后才创建 child frame；是否阻塞父 frame由 `asyncBook[source]` 是否包含该 dock决定。

同步 child（默认）：

- child ID 加入父 frame `Awaiting`。
- 父 frame 的 ordinary/reentry commands 留在 backlog；`Awaiting` 清空后再继续。
- 适合“先完成子 agent，再让父流程读取 shared”的结构化 join。

异步 child（命中 `asyncBook`）：

- child 不加入父 frame `Awaiting`。
- 父 frame 可以继续调度 ordinary/reentry task。mail 只有节点调用 `TakeMails` 才会取走。
- 异步边不是当前 frame 的依赖，也不参与当前 frame 的环。它只打开子 frame。留在当前 frame 里的条件边仍然参与该 frame 的依赖。
- async frame 仍保留在当前 run 的 frame tree；失败在最近 async 边界内收敛，外部 Suspend 会等待 active task 收尾。
- live async 是 END 和 idle 的全局 barrier：所有 async frame 进入completed或failed终态前，main 不能执行 `__END__` 或进入 idle。

示例：

```text
A@f0
├── Agent@f0/0      // asyncBook[A] 包含 Agent，异步执行
└── B@f0            // 不等待 Agent，可以继续

...                 // main 可继续处理 mail/ordinary task
Agent@f0/0 completed
__END__@f0          // live async 清空后才允许执行
```

shared 写入本身不承诺并发 task 之间的顺序；每次 `SetShared` 只写一个 key，event updates只记录本次 key/value。需要稳定顺序时，节点应把 `frameId`、业务 `index`、`order` 等写入 shared，消费者自行排序。

---

## Command 分类规则

同一个 task 完成后产生一批 outgoing commands，包括：

- 普通边自动补出的 command。
- 绑定在节点上的 router 返回的 command。

runtime 按 target node、当前 frame 的 `dock` 和 asyncBook 分类：

```text
command.target.dock == false
  -> 当前 island/main 内 ordinary command

command.target == currentFrame.dock
  && asyncBook 未命中
  -> 当前 frame 内 dock 顺序重入

command.target.dock == true
  && (command.target != currentFrame.dock || asyncBook 命中)
  -> 创建 child frame；多个 frame 可以复用同一个 island template
```

规则：

1. 所有合法 command先进入发起 frame backlog；只有 Await已满足的 command才进入本轮分类。
2. ready command指向其他 dock，或asyncBook显式命中本island自己的dock时，创建child frame。
3. asyncBook命中的child标记为async且不加入父frame `Awaiting`；否则按同步child加入`Awaiting`。
4. 非async的同dock ready command作为当前frame顺序重入；ordinary ready command进入当前frame task。
5. 父 frame 有 `Awaiting` 时不生成下一轮 task；只有 async child 时，父 frame 可以继续从 backlog 生成 task。
6. 同一 target 的 commands 分别检查 `Await`；不同来源的 ready commands 可以共同进入一次 task；同来源存在无 Await command时只选择全部无 Await command，Await重入延后。
7. 同来源无 Await command消失后，ready Await command才每轮调度一条；多条无 Await command仍由执行前 guard判断是否合法。
8. async frame 没有让整图 detached：END和idle仍检查live async，checkpoint只排除Active/Done batch并保存其余live async现场；失败 frame 进入局部终态后不再计入live async。
9. 当前frame的`Queue`非空时形成frame-local task barrier：只把`task.ReadyAt`已到期的新task移入`Tasks`，不从command backlog生成下一轮普通task；其他running frame继续调度。

同一 `target + Author + EdgeFlag` 的 command 采用明确的两级调度：

```text
第一优先级：无 Await 的普通 command
第二优先级：Promise 已完成的 Await 重入
```

- 只要该来源仍有普通 command，本轮就只选择全部普通 command，所有 Await 重入即使已经 ready 也继续留在 backlog。
- 普通 command 全部消失后，ready Await 重入才每轮选择一条，其余保持原顺序等待后续轮次。
- 多条普通 command 会一起进入候选 task，由 `drive` 的原 task执行前 guard判断是否属于非法重复 source；`fillTasks` 只做调度选择，不在准备阶段抛错。
- 不同 `Author + EdgeFlag` 的 ready commands仍可进入同一个 target task，输入按确定顺序赋值，同 key 后写覆盖。

runtime 不凭空生成 command。比如 `LLM -> LLM` 必须来自图定义 condition edge 和绑定 router 的 route。runtime 只负责发现它、暂存它、在 background frames 完成后调度它。

---

## Background island

### 定义

从 dock node 开始，在父图结构内可达的子链路称为 background island。

background island 是嵌套结构。main 本身可以理解为根 island，dock node 会开启子 island，子 island 内还可以继续开启更深层的子 island：

```text
f0 island
└── Agent island
    └── SubAgent island
```

每个 island 都有一个 dock。main island 的 dock 是 `__START__`；background island 的 dock 是对应 dock node。frame 记录当前所属 island 的 dock，runtime 用它判断一次 command 是本 island 内顺序重入，还是从外部进入子 island。

```text
Agent@f0/0 dock = Agent
SubAgent@f0/0/0 dock = SubAgent
```

background island 可以包含：

- ordinary nodes。
- routers。
- 自循环。
- 回到本 island dock 的顺序重入。
- 触发子 island 的 dock node。
- 子图节点。

### Island 流转规则

当前 island 内允许：

- 在本 island 的节点集合内流转。
- 回到本 island 的 dock node，作为当前 frame 内的顺序 loop。
- 触发子 island 的 dock node，创建子 background frame；默认同步等待，命中 `asyncBook` 时父 frame 继续调度。
- 读写 shared。
- 自然无后续时 completed。

子 island 不能回祖先 island：

- 不能回祖先 island 的 ordinary 节点。
- 不能回祖先 island 的 dock node。
- 不能读取祖先 island ordinary 节点 output。

子 island 不会成为祖先 island 的隐式 ordinary依赖。需要返回执行结果时，由触发 Route通过 `As` 保存到发起 frame Promise；需要全局共享时继续使用 shared。

### 结构约束

build 阶段需要校验 dock node 是否具备独立工作域接入口资质。

background island 必须满足：

1. 不能到达父图 `__END__`。
2. 不能回流祖先 island 或 main frame 的 ordinary 节点。
3. 不能回流祖先 island 的 dock node。
4. 不能依赖祖先 island 或 main frame 的 ordinary 节点 output。
5. island 与任意祖先 island 节点集合不交叉，除非交叉点本身是子 island 的 dock 入口边界。
6. island 内多 command 与 main frame使用同一规则：不同来源可共同进入一次 task；同来源普通 command优先，随后Await重入逐轮执行。
7. island 内 command 指向本 island dock 时，默认是顺序重入；只有该 source -> dock 显式命中 asyncBook 时才创建复用同一 island template 的 child frame。
8. island 内 command 指向其他 dock node 时，视为子 island dock，创建下一级 background frame，并按同样规则等待。
9. dock 可以有多个触发源，也可以被跨层级触发；frame 的 `ParentId` / `Path` 负责表达实际层级。
10. 跨 island 只能触发 dock 入口，不能直达 child island 内部 ordinary 节点。
11. dock 入口不能有没有实际 edge 支撑的外部 keymap；纯外部 `#` 依赖会让 child frame 偷读外部 frame output。
12. 如果外部 source 到 dock 存在实际 edge，则该 source 到 dock 的 keymap 合法；启动 payload 固定在 child frame 的 `Trigger` 中。

这些约束的目的，是保证 dock node 真正像独立入口：它只依赖 `Trigger` 启动 payload、shared、slot、task cache、frame cargo、config 等共享或本 frame 输入，不偷读祖先 island 或 main 主链路中间节点 output。

### Runtime guard

结构合法性由 build 阶段完成。runtime 只处理运行时选择和数量问题：

- router 返回的 command 如果不属于该节点 condition edge 的 `to` 白名单，直接丢弃，保持当前行为。
- 同一 target 的 ready commands 先按 `Author + EdgeFlag` 处理：不同来源可以共同进入一次 task；同来源存在无 Await command时先只调度这些普通 command，清空后再逐轮调度 Await重入。
- 同来源多条普通 command是否非法，只由 `drive` 中节点执行前的 `SrcCmds` guard判定；`fillTasks` 不产生该错误。
- runtime guard、checkpoint/resume 结构错误等运行时失败：failed。
- checkpoint/resume 状态和 frame 信息不一致：failed。

runtime guard 是安全网，不替代 build 阶段静态校验。

---

## 节点输入、输出与 shared

### Run input

Run 启动时带两份数据。`Config.Input` 只在新 Run 中作为 `__START__` 输入进入图。`Config.Mails` 在任何状态的 Launch 中都追加到 main mailbox。这个字段本身不写入 checkpoint；写进 mailbox 之后，这些信和其他信一样随 checkpoint 保存。runtime 已经 running 时，新的 `Input` 没有协议含义，drive 只推进已有现场并忽略该 `Input`。

### Command payload

节点本次执行的直接输入来自 command payload。

route payload 语义保持：

- payload 非 nil：使用 route payload。
- payload 为 nil：继承当前 task output，由 command 创建时确定。

普通边到 dock node 时，前一节点 output 作为启动 payload 复制给 background frame；前一节点 output 仍然属于 main frame，仍可被 main 后续节点读取。

### Dock input

dock 只是具备独立工作域接入口资质，不绕过 input 构建规则。

外部 command满足Await并触发dock时，每条ready command独立启动一个frame：

- 普通边触发 dock：使用触发源节点 output 作为该 child frame 的启动 payload。
- router route 触发 dock：route payload 非 nil 时使用 route payload；route payload nil 时继承触发源节点 output。
- dock 可以被多个 source 触发，也可以被跨层级触发；每条 command 都创建自己的 child frame，不按 source 或层级聚合。
- 启动 child frame 时只使用本条 command 的 source/payload，并固定到 frame 的 `Trigger`；不等待父级 island 里其他 source 补齐，也不读取父级 frame output。

child frame 启动后，dock 节点在自己的 island 内仍按普通节点 input 规则构建输入：

- 如果存在 `source -> dock` keymap，按 keymap 映射 payload 字段；外部 source 的 keymap 必须有实际 edge 支撑，不能是纯 `#` 依赖。
- 如果 dock 节点依赖同 island 内其他节点 output，仍按当前 frame 的依赖规则补齐。
- 缺少同 island 依赖时，仍可在当前 island 内反向点火。
- 多个字段写到同一 key 时，按输入顺序后写覆盖。

也就是说，dock 不做父级多 command join；但 dock frame 内部不禁用 input 补齐和反向点火。

### Input body

节点执行前构建 input body 时，runtime 先收集并排好所有输入来源，再按该顺序应用 keymap 并写入字段，不能边收集边写入。

输入来源顺序固定为：

1. child frame 的 dock 首次入口使用 backlog 中的实际 Trigger command payload 补齐跨 frame 启动 source；这个 source 不在 child frame 的 `Resolved` 里，普通边和condition-only边的实际Trigger command都可提供本次payload。
2. 同frame重入dock时，原始`Trigger.Author`只按dock的真实静态依赖类型补齐：common edge、keymap或含common的组合依赖可以复用`Trigger.Payload`，condition-only依赖不自动补齐。
3. 其余来源按当前 frame 的 `Resolved` 顺序遍历；同节点再次执行完成时，先移除旧位置，再放到完成顺序末尾。
4. 对同一个 source，如果本次 target 已收到该 source 的 command payload，则使用这些 command payload，并保持它们进入 backlog 的顺序；不再额外补齐同 source 的 frame output。
5. 对没有 command payload、但属于必依赖且已 resolved 的 source，使用该 source 在当前 frame 的 output。

这样不同 source 的优先级始终由 frame 完成顺序决定；同 source 的多段 command payload 始终保持原始调度顺序。会把map直接转换为command或task顺序的最终边界按名称字典序排序，包括edge target、backlog/ready target、最终反向点火target和单段payload字段；仅用于构造dependency set或收集候选的中间map不排序。显式slice顺序不重排，因此checkpoint恢复后仍使用同一调度顺序。

多个来源写同一字段时，按上述输入顺序赋值，后写覆盖前写。input body 不读取节点内部策略；需要追加、求和或对象组合时，必须在图中显式使用普通节点表达。

### Node output store

节点执行完成后，output 写入当前 frame 的节点结果：

```text
result[frame][node] = output
```

同 frame 同节点重复执行时直接覆盖。

node output store 不做字段级处理。

### Mutex

`AcquireMutex` 在任务进入执行队列前取得 config `key` 对应的运行时锁。`frameLocal` 为 false 时锁属于整个 run，id 是 `run:<key>`；为 true 时只属于当前 frame，id 是 `frame:<frameId>:<key>`。同名锁已被占用时，这次调度不开始该任务，command 留在待执行队列里，直到这把锁被放开。空白 `key` 在建图时被拒绝。

`ReleaseMutex` 在自己的任务被调度时放开这把锁。`frameLocal` 必须和获取时一致，否则放的是另一把锁。锁本来就不存在时也算放开成功。

两个节点都不解释输入，输出就是输入。`key` 和 `frameLocal` 是 config，不是连线输入。锁表随 checkpoint 保存。

### Background output

background frame 的节点 output 默认只存在于 background frame 内，不会隐式成为父 frame 的普通上游 output。

Router 可以通过通用 `Route.As` 显式绑定执行结果：

```go
Route{
    Target: "queryFlow",
    As:    "queryResult",
}
```

Promise统一存放在 runtime state：

```text
State.Promises[frameId][As] = { status, result }
```

- ordinary target 成功后，把该 task output 的map快照保存到发起 frame 的 `Promise[As].Result`。
- dock target 自然完成后，把 child frame最后一个 resolved节点的最新output map快照保存到 parent frame 的 `Promise[As].Result`。
- 多终点 island 的结果稳定性由图负责；需要确定结果时，图应显式增加普通汇总节点。runtime 不在 build 阶段限制或推断。
- 同名 As 重新绑定时用新的 pending Promise替换旧 Promise；旧 Result随旧 Promise一起失效。旧执行单元迟到时因 PromiseId不匹配，不能覆盖新 Promise。
- As 为空时不登记 Promise，也不复制额外结果。

`Route.Await` 是 frame-local Promise 条件：

```go
Route{
    Target: "consume",
    Await:  []string{"queryResult"},
}
```

- Route.As 在 `State.Promises[frameId]` 登记 `pending` Promise，状态、结果和失败原因都保存在该 Promise。
- Await 中所有 Promise 都进入终态（`completed` 或 `failed`）后，该 command 才成为 ready。
- Await引用的Promise尚未在发起frame登记时，command留在backlog继续等待，登记可以晚于Await，不提前结束Run。一直无人登记时，Run随其他无后续节点的情况以 `not end but no next node to run` 结束。已经注册但仍为`pending`的Promise继续按正常等待处理。
- 不同来源的 ready commands 可以共同进入一次 task执行；同来源有普通 command时Await完成事件继续留在 backlog，普通 command清空后Await事件每轮执行一条。
- 普通task或同步child失败时Promise保持 `pending`，Run停止后可通过resume重试，最终成功后置为 `completed`并保存Result。async child在最近async边界失败时把parent Promise置为 `failed`、Result保持nil并保存Error，从而释放Await；消费节点通过 `Spirit.GetPromises` 判断成功或失败。`GetPromises` 按名字顺序一次读取，并复制每份 Result。未注册的名字在对应位置返回空状态。
- `AddAsync` 只决定 child 是否加入 parent `Awaiting`，As绑定仍属于发起frame；异步child成功时完成Promise，局部失败时失败Promise。

background output 保留在所属 frame；跨 frame 共享数据需要通过显式 shared API 或 Route.As。shared 与 Route.As 的 frame-local Promise结果是两套正交机制。

### Shared update

Resource 是 Actor 执行形态之一，可接收普通节点 input；首次成功 Load 后，input 写入 checkpoint 的 `ResourceInputs[frameId][nodeName]`，实例写入非持久化内部 Slot。Resource 实例按 runtime/frame/node 隔离，同 frame/key 并发获取只执行一次 Load；resume 后 `Spirit.GetResource(ctx, key)` 使用保存的 input 按需重建。frame 进入终态时同时释放 Resource 实例和保存的 input。

shared 是全局并发共享状态，不按 frame 隔离。节点只能通过 `Spirit.SetShared(key, value)` 写入 shared；每次按单个 key 直接替换，不做追加、求和或对象组合。

`SetShared` 只在对应Run仍为`StatusRunning`、context未取消且当前task仍active时接受写入；检查与字段更新处于同一写锁临界区，completed、failed、suspended、idle和canceled Run均不可被反向修改。

shared update 不回滚。background frame 后续 failed 时，已经写入 shared 的内容不自动撤销。

---

## 点火与依赖

自动点火能力保留，但必须遵守 frame 边界。

依赖按当前 frame 所属 island 内的 `traceDepend(target)` 得到的依赖 path 判断：

- 只有整条 path 上不存在 condition-only edge 时，这条 path 才提供必依赖。
- path 上只要出现 condition-only edge，说明后续节点可能永远不会执行，整条 path 都不能阻塞当前 target，也不能触发反向点火。
- keymap 是显式数据依赖；只要它所在 path 没有 condition-only，同样是必依赖。

runtime 不为缺失 source 凭空生成 command。target 缺少必依赖时，runtime 沿同一次 island-scoped `traceDepend(target)` 的结果上溯，找到当前依赖已经满足的 upstream 节点，直接把这些节点作为 task 放入当前 frame 的 `Tasks`；这些点火 task 没有 `SrcCmds`，但输入仍按同一套 input body 规则构建。

已 resolved 的静态输入源会按当前 frame 所属 island 补齐：common edge source 和 keymap source 可以补齐；condition-only edge-only source 不自动补齐。child frame 的 `Trigger.Author` 可以跨 island 读取固定的`Trigger.Payload`，但首次入口后同样遵循上述依赖类型规则。

### Main frame 点火

main frame 内 ordinary 节点缺少依赖时，只能点火 main frame 合法主链路上的依赖节点。

main frame 不能点火 background island 内节点来补 ordinary input。background 不会成为 main 的隐式 ordinary依赖；需要结果时使用 Route.As绑定到 main frame Promise，或使用显式 shared API。

### Background frame 点火

background frame 内节点缺少依赖时，只能在自己的 background island 内点火依赖节点。

background frame 不能点火 main 主链路 ordinary 节点，也不能读取 main 主链路 ordinary 节点 output。

background frame 可以读取 shared、slot、task cache、当前 frame cargo、config，也可以读取自己的启动 payload 和 background island 内已经产生的 output。

---

## END 规则

### 父图 END

父图 `__END__` 只属于 main frame。

main frame 的 `__END__` 只有在以下条件同时满足时才生成 task：

- END 是 main frame 当前唯一 ready target。
- main/sync child 的 `Awaiting` 已清空。
- 没有 `StatusRunning` 的 async frame。
- 没有 frame 的 `Lobby` 里还留着 task。

END task 实际执行后，graph 正常完成，发送一次 EndEvent 和一次 EOF completed。

async frame 运行期间 main 可以继续 ordinary 工作，但不能提前执行 END。mailbox 里没人取的信不挡住 END。`Lobby` 里的 task 仍然算未完成，会挡住 END。

background island 不能到达父图 `__END__`，这应在 build 阶段通过 island 可达性校验拒绝。runtime 阶段如果出现 background command 指向父图 `__END__`，应按不属于合法 `to` 范围的 command 直接丢弃。

### END output

EndEvent output 是 main frame 到 `__END__` 时构建出的 output map。

END input 使用普通 input body 规则构建：按确定输入顺序应用 keymap 并赋值，同 key 后写覆盖。因此 END 不需要特殊输入策略。

### 子图 END

子图有自己的 `__START__` / `__END__`。

如果 dock node 本身是一个子图节点，子图内部仍按子图自己的规则运行：子图 main frame 必须到达子图自己的 `__END__` 才算子图成功。

禁止的是 background island 到达父图 `__END__`，不是禁止子图内部到达子图 `__END__`。

---

## 完成、失败、暂停

### Main frame completed / idle

main frame 实际执行父图 `__END__`，且没有 live async 后，graph completed。

如果 main frame 当前没有 runnable task且没有到达 `__END__`：

- 有 live async：保持 running，通过 wake channel 等待 async completion。Run 仍是 running 时，`Run.Post` 可以投信。不忙循环。
- 没有 live async，也没有 `Lobby` task，并且没有到达 `__END__`：graph failed。不达到 END 不算正常结束。mailbox 里没人取的信不参与这个判定。
- 没有 live async，但 `Lobby` 里还有 task，而且它们的 `MailNeeds` 都没有信：Run 进入 idle，发送 `IdleEvent` 和 `EofEvent`，这次 `drive` 结束。

### Background frame completed

background frame 自然无后续可运行时 completed。完成结果先复制到scope外parent Promise，再清理当前frame的Resolved、调度缓存、output、Promise、cargo、mailbox和全部task buffer；只保留frame树与trigger元数据，不递归清理仍可能运行的async后代。

background completed 不发 EndEvent，不进入 graph output。main到达END并发出EndEvent后同样清理执行现场，completed checkpoint只保留终态frame树和runtime共享状态。

### Background frame failed

同步background frame的失败沿ParentId向上传播；如果父链没有async frame，当前graph仍进入 `nodeFailed`，并保留失败task供checkpoint/resume。失败frame当前批次的suspend被覆盖；其他frame无论本轮刚suspend还是此前已suspended，都保留task和恢复点。

失败传播遇到的第一个async frame是局部失败边界：该frame进入 `StatusFailed`，仍在running或suspended的同步后代一并进入failed；失败scope内的Resolved、backlog、task、Awaiting、mailbox、output、Promise、cargo和全部task buffer等执行现场统一通过frame release清理，shared写入不回滚，因此async执行域不是事务。frame树只保留身份、层级、名称、`Status/Error`等终态元数据；有Route.As时scope外parent Promise进入 `failed`并释放Await，主要失败细节通过事件观测。

嵌套async使用最近边界：内层async失败不连带外层async；async失败终态不再计入live async，因此其他frame完成后main可以继续执行END或进入idle。局部失败只等待该async边界子树中已经active或done但尚未settle的frame，确保清理前不再有worker写状态；无关active和suspended frame继续保留，失败Promise可以先释放Await。等待期间如果出现graph级失败或外部pause，等待范围立即升级为整个runtime。局部失败不发graph级NodeErrEvent或ErrEvent，也不使Run停止，不能通过原checkpoint原地resume；需要重试时由后续流程重新触发新的async frame。

### Retry/backoff

没有Graph或节点retry策略时runtime不自动重试。Graph通过`Policy`为全部非系统节点提供默认retry策略，节点的`NodePolicy.Retry`可以继承、关闭或完整覆盖：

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

// 未设置NodePolicy的节点自动使用图级retry策略；false明确关闭。
builder.AddFuncActor("nonIdempotent", fn, &graph.NodeOptions{Policy: &graph.NodePolicy{Retry: false}})

// RetryPolicy或*RetryPolicy完整覆盖图级策略，不做字段级继承。
builder.AddFuncActor("special", fn, &graph.NodeOptions{Policy: &graph.NodePolicy{Retry: graph.RetryPolicy{
    MaxAttempts: 1,
    Backoff: graph.RetryBackoff{Mode: graph.BackoffFixed, InitialDelay: 3 * time.Second},
}}})
```

`NodePolicy.Retry`使用受Builder校验的`any`：`nil`或`true`继承图级`Policy.Retry`，`false`关闭retry，`RetryPolicy`或`*RetryPolicy`使用节点自己的完整策略；其他类型构建失败。节点设置`true`但当前Graph没有retry策略时构建失败。runtime先采用图级默认策略，再按当前节点配置覆盖。

`MaxAttempts`只计算首次失败后追加的retry attempt，不包含首次正常执行且至少为1；例如1表示首次执行失败后最多再执行1次。backoff mode为空或`fixed`时每次使用`InitialDelay`；`exponential`按retry attempt递增并受非零`MaxDelay`限制，Multiplier为0时默认2。

Node、Func、nil actor和Graph task具备有效retry策略后，以下task执行失败会触发策略：

- Node/Func返回非nil error或执行panic；节点同时返回的output不提交。
- Graph子runtime以nodeFailed或failed结束，分别映射为Graph task的501或502。
- 节点绑定的Router返回error或执行panic；本次output和routes不提交。
- 非Graph task超过自己的执行时间。节点设置了 MaxDuration 时用节点的，否则用 `ExecutionPolicy.MaxDuration`。0 表示不限时。timeout只协作取消旧goroutine，忽略context的旧执行可能与新attempt重叠。

task调度层只负责buildInput和executor最终report归位；executor负责actor/SubRt、Router及覆盖两者的单task timeout，内部worker只通过局部结果channel返回，不修改task字段。executor在本地推进Progress并随最终report一次性交给调度层，因而Progress没有并发writer，不需要锁或clone。retry按runtime掌握的稳定阶段继续，而不是无条件重跑完整task：Node/Func失败或timeout时重新执行actor；Graph子runtime以501/502失败时保留`SubRt`并重新驱动原现场；Router失败时保留actor output和进入Router前的task buffer快照，只重新执行Router。Node/Router成功前的中间结果不会提交到frame output或command backlog。子图正常完成后可以释放`SubRt`，其output仍作为外层Router阶段现场保存在task中，因此后续阶段失败不重跑子图。通过ResumeInput替换失败task输入不会倒退Progress，而是作用于当前恢复阶段：actor阶段替换`Request.Input`，Router阶段替换保存的actor output并保留入口buffer。

调用方开启策略仍负责保证失败阶段可重复执行及外部副作用幂等。runtime只回滚自身可控状态：Router retry恢复Node成功后的task buffer快照，丢弃失败Router对cache的修改。Node/Router已经通过Spirit修改的shared、cargo、slot、mail或已经产生的外部副作用不自动回滚。以下结果不触发当前层retry：

- `Spirit.Suspend`、`Spirit.Sleep` 以及子 runtime suspend/idle。Suspend、idle 和 Sleep 都按原 task 继续，不创建新 attempt。
- Run context取消、`Run.Cancel()`或等待permit时取消，它们直接进入canceled收敛。
- 当前runtime自己的guard、checkpoint编解码、Storer读写等不属于task执行的runtime错误；嵌套子runtime的guard失败映射为502后可由父Graph节点策略处理。

每个task ID只表示一次policy attempt；同一逻辑执行链的`OpId`在所有attempt之间保持不变。失败task保持对应的`Response.Code=500/501/502`、发送自己的TaskEndEvent并释放当前task buffer；允许重试时runtime创建新的task对象和task ID，继承OpId并浅转移FrameId、SrcCmds、Inputs、Request.Input以及必要的阶段progress或`SubRt`，不深拷贝只读slice、map和不可变Value。新task的Response、ResumeInput、ResCmds和active使用零值。Node、timeout和SubGraph阶段retry使用空的新task buffer；Router阶段把actor成功后的buffer快照恢复到新task ID。Graph task的501/502 retry把原`SubRt`转移给新task，其内部失败task沿用子runtime现场继续执行。下一attempt继承原command和Promise绑定，但不重新消费backlog或注册Promise。suspend、idle 和 Sleep 属于原 task，不创建新 attempt。

更换ID后的task先进入frame `Queue`，其`Epoch`在原task基础上递增，`ReadyAt`记录最早可调度时间；二者是task通用的执行代次与调度状态，不引入retry专属字段。Router继续所需的actor output和Router入口buffer快照保存在task progress中，这些状态都随task写入checkpoint。backoff期间task不是active且不占`ExecutionPolicy.MaxParallelCount` permit；runtime等待全Run最近的`ReadyAt`，同时响应async完成、mail、`Run.Suspend()`和Run context取消。到期后该task从`Queue`移入同一frame的`Tasks`；只要`Queue`仍非空，已完成兄弟task产生的commands就保留在command backlog，不开启下一轮普通节点。

同frame任一task耗尽重试次数后形成最终失败，当前Run不再执行该frame Queue中的后续attempt；同批其他仍有次数的失败task仍会安排下一attempt并保存在Queue，供可恢复现场后续继续。已经active的兄弟task按原批次归位。main或同步失败导致`nodeFailed`时，Queue和最终失败task随checkpoint保留；terminal async边界失败时，整个失败scope的Tasks、Queue和buffer一起释放。只有无法再安排下一attempt的失败才进入原有async最近边界或graph级失败收敛。

每次由RetryPolicy安排的外层attempt都使用独立task ID，并各自发送一组TaskStartEvent和TaskEndEvent；TaskStart表示整个executor attempt开始，`input`固定记录task的`Request.Input`，不保证actor会再次执行，Router阶段attempt会直接跳过已完成阶段。Graph节点retry转移的子runtime及内部task身份不因父task更换而重建。失败attempt结束后，`RetryEvent`以旧task ID作为`_task_id`并携带稳定的`_op_id`，Data包含下一attempt的`nextTaskId`、`attempt`、`maxAttempts`、`stage`、`error`、`delay`和`availableAt`；其中`stage`直接取当前task progress，空值表示尚无可跳过的成功阶段，`router`表示下一attempt入口。前后attempt通过RetryEvent关联，并在checkpoint中共享同一个持久化OpId。

节点通过`Spirit.OpId()`读取该身份并交给外部系统查询或去重。恢复现场中的task缺少Id或OpId时按runtime failed处理，不从其他字段推导或补写身份。跨进程崩溃时要保证OpId不变化，包含待执行task的checkpoint必须在actor开始前成功写入；`CheckpointPolicy{StepInterval: 1, FailureMode: CheckpointStrict}`提供这一前置条件。其他checkpoint策略仍保持retry和已保存现场内的OpId稳定，但不保证尚未持久化的task在崩溃重建后沿用原身份。runtime不判断外部副作用状态，也不提供exactly-once承诺。

### Suspend

任意 main/background frame 内 task 主动 suspend 时：

- 仅该task所属frame进入 `StatusSuspended`，并保留该frame完整执行现场。
- `Resolved`、output、backlog、Awaiting、Promise、mailbox、cargo、task cache和Trigger均不清理。
- suspended frame不再生成或执行新task；其async Promise保持 `pending`，同步parent继续通过Awaiting等待。
- 其他running frame继续调度，suspend不再升级为runtime级全局等待。
- suspended frame仍是未终结frame，main不能越过它执行END。
- runtime没有runnable/active工作且仍存在suspended frame时，graph status才汇总为suspended并生成checkpoint。
- 不发EndEvent和final NodeErrEvent/ErrEvent。

SuspendEvent Data与NodeErrEvent使用相同源头结构：顶层按task ID索引，每个value包含`opId`、`executor`、`message`、`stage`和`resume`；`stage`直接取task Progress，空值表示actor/SubRt阶段，`router`表示Router恢复入口。`resume`为`input`时调用方按该task ID提供`ResumeInput`，为`mails`时提供`ResumeMails`。其中Suspend的message是节点传给`Spirit.Suspend`的payload，子图idle时为对应Graph task的idle payload。Router主动suspend时保留Router阶段、actor output以及suspend时的task buffer，resume后不重跑actor。code 22直接透传子图SuspendEvent Data，不增加父Graph task ID，因此调用方按透传出来的叶子task上的`resume`决定提供`ResumeInput`还是`ResumeMails`。

resume 后恢复完整 runtime snapshot。`ResumeInput`仍通过全局唯一taskId找到所属frame；同一frame的suspended task属于同一并发批次，整批task均具备恢复条件后该frame才回到 `StatusRunning`。未收到恢复输入的frame继续保持suspended，其他可恢复或可运行frame照常推进。code 2和code 23需要当前Graph task收到新的ResumeInput；code 22还可在递归恢复后SubRt已经具备runnable frame时重入，从而兼容run-level pause和内部taskId恢复。ResumeInput只对一次实际task执行有效；task再次suspend时必须等待新的恢复输入，再次失败时则可由下一次failed checkpoint恢复自动重试。

如果同一轮并发 task 同时出现完成、失败和 suspend：

- 已完成 task 必须先提交 output、commands、shared 写入和 frame producer 顺序；提交本身不做运行期 guard 报错。
- async子树内的最终失败先在最近async边界收敛，并丢弃该失败子树内的suspend task和Queue。
- 剩余graph级最终失败task优先收敛为failed；失败frame当前批次内的suspend task及其task cache被丢弃，只回填最终失败task，同时保留已经生成但尚未到期的Queue，等待修复后恢复。其他frame本轮产生或此前保留的suspend/queued task仍按frame写回，继续保持独立恢复点。
- 没有graph级最终失败时，失败async子树之外的suspend task分别冻结所属frame，新生成task分别进入所属frame的Queue barrier；runtime继续推进其他frame，直到自然完成、idle、只剩suspended工作或等待最近`ReadyAt`。
- command 数、frame 数、depth、ordinary 同批并发等运行期 guard 在下一轮 task 真正执行前统一判定状态；判定为 failed 时不提前退出，checkpoint 仍先保存 failed 状态和当前执行点，调度准备本身不报错。

### External suspend

外部 suspend 是 graph run 级的调度暂停请求，不是把正在执行的 task 强制中断。

外部调用 suspend 时，root和所有SubRt共享的原子pause标记置为true：

```text
pauseFlag = true
```

如果当前有 running tasks，runtime 仍等待本轮 running tasks 正常结束：

- 正常结束的 task 按普通完成流程提交 output、commands 和 shared 更新。
- runtime 准备好下一轮可执行task或保留未到期Queue后暂停，不执行下一轮task。
- 本轮running tasks全部归位且下一轮`Tasks/Queue`已可从checkpoint恢复后，graph status = suspended。
- 不发 EndEvent。
- 不发final NodeErrEvent或ErrEvent。
- checkpoint 保存完整 runtime snapshot，包括已经提交的 task 结果、待调度 commands、frame 状态和 shared。

resume外部suspend时，恢复的是整个graph run，不是某一个task。runtime从checkpoint中的frame/Tasks/Queue/backlog状态继续调度。

外部 suspend 不引入新的 task interrupted 状态，也不丢弃正在执行 task 的结果。这样可以避免同一批并行 task 因打断时机不同而产生不可预测的半提交状态。

### Run cancellation

`Graph.LaunchContext(ctx, cfg)`创建继承调用方context的Run，原有`Graph.Launch(cfg)`等价于使用`context.Background()`启动。root runtime持有cancel函数；全部frame、nested runtime和实际task共享同一Run context，subruntime结束不能反向取消root。调用方context的value、deadline和cancel会传递到Node、Func和Router。

`Run.Cancel()`可并发、重复调用。取消与suspend语义不同：

- context取消后，不再把backlog转为task，不启动ready task；等待全Run permit的task直接退出。
- active task通过派生自Run context的task context收到取消。节点级`ExecutionPolicy.MaxDuration`仍是叠加在Run context上的独立timeout，单task timeout继续按节点失败处理，不取消Run。
- runtime不再接受被取消task的迟归report，立即令task失去active权限并释放permit。忽略context继续运行的goroutine不能再通过Spirit修改shared、slot、cargo、cache、mail或event，也不阻塞Run终态收敛。
- Cancel不回滚取消前已经完成的shared写入或节点自行产生的外部副作用；具有不可逆副作用的节点仍需自行处理幂等。
- cancel优先于尚未收敛的suspend/pause；已经确认的completed、nodeFailed或failed终态不被之后的Cancel覆盖。

取消收敛时，main及全部未进入completed/failed终态的frame置为`StatusCanceled`并保存reason，随后统一释放Resolved、backlog、task、Awaiting、mailbox、output、Promise、cargo和buffer。Run发送`CancelEvent`后发送`EOF canceled`，不发送EndEvent、NodeErrEvent、ErrEvent或SuspendEvent。

配置Storer且已经执行过至少一轮时，canceled稳定终态照常保存checkpoint；成功CancelEvent携带`_checkpoint_id`。canceled checkpoint保留shared、frame树和终态信息，但不可恢复旧执行现场；显式选择它重新Launch时与completed checkpoint相同，只继承shared并从START创建新Run。Storer的Read和普通Write接收Run context；Run取消后的最终canceled checkpoint使用保留context value但不携带已取消信号的context写入，避免取消动作阻止终态落盘。

### Resume

ResumeInput 不需要携带 frame。

taskId 全局唯一：

```text
taskId -> task -> frame
```

runtime 通过taskId找到suspended task及所属frame；只有收到恢复输入的frame批次回到running，其他suspended frame继续保留。

### EOF / Event

最终事件只有 graph 级：

```text
EndEvent -> EOF completed
```

或：

```text
IdleEvent -> EOF idle
```

或：

```text
NodeErrEvent -> EOF nodeFailed
ErrEvent -> EOF failed
```

或：

```text
CancelEvent -> EOF canceled
```

main或未命中async边界的节点最终执行失败保持`nodeFailed`状态并发送NodeErrEvent；runtime guard、checkpoint读取/解码错误和checkpoint结构错误等当前runtime自身失败使用`failed`状态并发送ErrEvent，随后都发送对应status的EOF。NodeErrEvent Data直接按task ID索引，每个源头value固定包含`opId`、`executor`、`message`和`stage`；`stage`直接取task Progress，空值表示actor/SubRt阶段，`router`表示Router恢复入口。普通500和子图runtime错误502写入当前task的完整executor路径与错误字符串，子图节点错误501直接透传子图Data，不再包装`errMsg/tasks`或加入无需用户处理的父Graph task ID。重新加载failed checkpoint时，500、501和502失败task自动从checkpoint保存的input、actor/SubRt或Router阶段继续；ResumeInput仅用于可选替换当前恢复阶段的输入但不倒退Progress：actor阶段替换`Request.Input`，Router阶段替换保存的actor output；重试仍失败时重新生成对应失败映射。`runtime.init`不向调用方同步返回错误，初始化错误由随后启动的drive通过同一事件链路报告。checkpoint编码或写入失败始终通过StoreEvent报告；bestEffort不改变graph status，strict则转为failed并阻止下一轮调度。async边界内的节点只在retry耗尽后按frame局部失败处理，不改变graph status，也不发送graph级NodeErrEvent。

本地executor超时只协作取消context，不强杀goroutine。`ExecutionPolicy` 为空或 `ExecutionPolicy.MaxDuration` 为 0 时，没有单独设置 MaxDuration 的节点不限时。正值小于 30 秒时按 30 秒执行。节点显式设置的 MaxDuration 替换该节点的运行时间，0 表示该节点不限时。普通task配置retry后，timeout和其他task失败一样启动下一attempt，因此忽略context的旧goroutine可能与新attempt重叠，调用方必须保证节点幂等。`ExecutionPolicy.MaxParallelCount`为非零值时是root Run级执行预算，同一Run的全部frame和nested runtime共享permit；`ExecutionPolicy=nil`或该字段为0时不限。Graph节点本身是承载subruntime的容器，不占permit，实际Node/Func/system task占用。task先取得permit再进入active并调用executor，因此排队时间不计入`ExecutionPolicy.MaxDuration`；执行时间大于 0 时，executor 创建覆盖 actor 与 Router 的同一个 timeout context，并通过局部buffered result channel与可能迟归的worker隔离。executor返回timeout report后调度层立即令task active=false并释放permit，backoff等待同样不占runtime额度。每个retry attempt使用独立task对象；持有旧task的timeout goroutine不会看到新attempt的active或task ID。Spirit的shared、slot、cargo、cache、mail和事件写方法只接受当前active task；此前已经进入的调用和节点自行产生的外部副作用不在runtime控制范围内。

同步background最终失败且父链没有async边界时导致graph nodeFailed并发送graph级NodeErrEvent。async边界局部失败通过失败attempt自己的TaskEndEvent、失败Promise和FrameInfo观测，不发graph级NodeErrEvent或ErrEvent；background completed仍不发EndEvent。每个RetryPolicy安排的外层attempt都使用独立task ID，失败attempt先发送TaskEndEvent，再由RetryEvent指向下一attempt的task ID；Graph节点的父task更换ID时不会重建其保留的失败SubRt。

checkpoint ID 是持久化 `vessel.CheckpointId`，graph/thread/run/trigger/checkpoint等runtime身份也使用vessel强类型字段，不写入`State.Meta`。event meta由这些字段动态生成；只有 `StoreEvent` 和可恢复/诊断 terminal event（NodeErr/Err/Suspend/Idle/Cancel）携带 `_checkpoint_id`，Start、End、Launch、EOF、Retry、TaskStart/TaskEnd、Share、Rack、TakeMails 和 CustomEvent均不携带。task事件统一携带`_task_id`、`_op_id`、`_frame`和`_executor`，Share 和 Rack 事件也携带同一套 meta。retry attempt只存在于RetryEvent Data。StoreEvent除success、checkpointId或errMsg外，还携带stateBytes、sharedBytes、encodeDuration和writeDuration，用于区分编码与具体Storer写入成本。checkpoint保存成功后terminal事件引用本轮最新现场；编码或写入失败时清空当前checkpoint ID，失败StoreEvent及后续terminal event都不再引用此前加载或保存的旧现场。bestEffort继续保持原有执行结果，strict则以checkpoint写入错误结束Run。

---

## Subgraph 规则

子图运行规则与父图一致，只是层级不同。

子图内部也有：

- 一个子图 main frame。
- 若干子图 background frames。
- 子图 shared。
- 子图自己的 `__START__` / `__END__`。

父图把子图作为一个节点看待：

- 子图 main frame 到达子图 `__END__`：子图节点成功，子图 END output 作为父图该节点 output。
- 子图nodeFailed：子runtime发送以叶子task ID为key、错误字符串为value的NodeErrEvent，Graph executor映射为501并把原Data放入Response.Output；父runtime像处理code 22 suspend一样直接向上透传，不加入父Graph task ID。父Graph节点配置retry且仍有attempt时保留`SubRt`并重新驱动原子runtime，从失败现场继续而不重跑已经完成的子图节点；没有策略或attempt耗尽后才向上收敛。恢复failed checkpoint时，各层Graph task和子图失败task自动沿用原输入重试；调用方无需知道或提交父task ID，ResumeInput仅在需要替换某个失败task输入时提供。
- 子图runtime failed：子runtime发送ErrEvent，Graph executor映射为502；父Graph节点配置retry且仍有attempt时同样保留`SubRt`重新驱动，问题未消失时自然再次失败；最终失败由父runtime作为Graph节点失败进入nodeFailed或async局部失败，以当前Graph task ID写入NodeErrEvent Data，不把子runtime故障升级为父runtime failed。
- 子图 suspended：父图该 task suspended。
- 子图 idle：父图该 task suspended，并保留子图 runtime。再次 Launch 时，`ResumeMails[taskId]` 把信交给直接拥有这个 idle 子 runtime 的 Graph task。`drainFrameTasks` 写入该 task 的 `Request.Mails`，executor 把它作为子 runtime 的 `Config.Mails`，`prepare` 追加到子图 main mailbox。没有 `ResumeMails` 时，这个 suspended task 不重新进入。
- Run context取消：子图与父图共享取消域并分别收敛canceled，父图不会把子图取消误报为nodeFailed。

子图 background frames 必须在子图完成前结束；子图不会在自己的 background frames 尚未完成时返回成功。

子图进入 init 前用父路径和当前节点名算出从根到这个节点的路径，例如 `agent.review`。根 runtime 为空。它不进 checkpoint。事件输出时映射为 `_node_path`。已经带有自己的 `_node_path` 的子图事件，父层不替换。`_run_id` 是发出这条事件的 runtime。已经带有自己的 `_run_id` 的子图事件，父层不替换。子图 init 时记下直接父 runtime 的 `RunId`、frame id 和 `OpId`，发出事件时写入 `_parent_run_id`、`_parent_frame_id` 和 `_parent_op_id`。根 runtime 没有这些父字段。往外送时不替换。`__START__` 打开这份 runtime，`__END__` 关闭它。挂起、idle 和失败不发 `__END__`，恢复同一份 runtime 也不再发 `__START__`。Spirit 只暴露当前图/当前 frame 的信息，不暴露父图 frame API。

---

## Shared API

命名和职责固定为：

```text
shared 全局共享状态
```

Spirit API：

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

GetCaches、GetCargos 和 GetShareds 一次按 key 顺序读取。缺失的 key 在对应位置是 nil。`SetCargo` 写入当前 frame 的一个 key，并发出 `__RACK__`。事件数据是写完后的 `values` 和这次的 `updates`，和 shared 写入同一套格式。frame 在事件 meta 的 `_frame` 里，不在 data 里。读取 cargo 不发事件。

`sp.Invoke` 先按当前 Component 本地作用域解析节点名：Component 内部节点的 `local` 为 `ComponentName@rootLocalName`，调用名等于 root local name 时解析到 Component root，否则优先解析到 `ComponentName@name`；本地节点不存在时回退到原始图节点名。目标不能是 `__START__` 或 `__END__`。non-dock 目标按一次性函数调用语义执行：临时组成 `__START__ -> target -> __END__`，禁用目标原 keymap 和 router，只返回该 actor output；non-dock router 和 resource 不能作为 `Invoke` 目标，router 没有直接返回语义，resource 返回的运行时 key 离开 frame-local resource slot 后不可用。dock 目标按 island 调用语义执行：临时 main 通过 `Route.As` 触发 dock child frame，再用 `Await` 等待该 Promise，返回 child frame 自然完成写入 `Promise.Result` 的 island 输出；dock 内部原有边、router、resource、child frame 和返回设计均保留。调用不会在父 runtime 中保留执行现场，也不把 suspend/resume 暴露成可调用 continuation。base 高阶数组节点调用 mapper、predicate、归约节点或 Component 时，目标节点名来自对应节点的静态配置。

所有写方法都由runtime在对应锁内校验Run状态、context和当前task active状态；失败返回错误，不在Spirit入口静默丢弃。

可序列化且跨节点有意义的Spirit能力由`builtin/runtime`暴露给IR，包括运行身份、frame快照与命名、shared、frame-local cargo、Promise、frame mail、suspend/resume、自定义事件和事件历史。`SetFrameName` builtin 使用`name`输入，结构体字段`Name`作为默认值；空名称清除当前 frame 名称。`SetFrameDes` builtin 使用`des`输入，结构体字段`Des`作为默认值；空字符串清除说明。运行时不解释这段文字。说明不要求唯一。主 frame 不能设置。`SetFrameMark` builtin 使用`mark`输入，结构体字段`Mark`作为默认值；空字符串清除标记。标记不是 frame 名称，也不占用说明。标记不要求唯一。主 frame 不能设置。builtin只调用上述Spirit API，不绕过active/runtime状态检查。task-local cache不能由两个节点共享，raw slot也可能包含不可序列化Go值，因此两者不提供通用IR节点；ResumeValue只与Suspend组合在同一节点生命周期内。

---

## Task / frame事件元数据

task事件携带frame信息。shared 写入和 cargo 写入使用同一套 meta，数据只有 `values` 和 `updates`，不带 frame。graph级lifecycle事件（StartEvent、EndEvent、NodeErrEvent、ErrEvent、SuspendEvent、EOF）保持graph级语义，不伪装成某个task/frame事件：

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

`_task_id`、`_op_id`、`_frame`和`_executor`共同标识一次attempt、所属逻辑操作及frame。`_frame`只带创建后不再变化的`id`、`parentId`、`path`、`dock`和`trigger`。当前名字、说明和标记在`Run.Frames`和`Spirit.FrameInfo`上，不在事件里。frame trigger记录创建该background frame的command来源。`Run.Frames`暴露frame树和终态，内部同步等待关系保存在parent `Awaiting`中，runtime不额外发送等待事件。

---

## 典型场景

### LLM 开启多个子 agent 后再执行 LLM

图结构：

```text
LLM -> Agent   // Agent dock=true
LLM -> Agent   // Agent dock=true
LLM -> LLM     // condition self-loop command，由 router 条件产生
```

执行：

```text
LLM@f0 第一次执行
=> command 到 Agent，启动 Agent@f0/0
=> command 到 Agent，启动 Agent@f0/1
=> command 到 LLM，暂存为 main command
=> 调度 Agent@f0/0 和 Agent@f0/1
=> 两个 Agent 自循环、写 shared、自然完成
=> 释放 LLM@f0 command
=> LLM@f0 第二次执行，读取 shared 中的子 agent 结果
```

`LLM -> LLM` 不由 runtime 凭空生成，也不能是普通自边；必须来自 condition edge 和绑定 router 的 route。

### 普通边启动 background

```text
A -> Agent(dock)
A -> B(ordinary)
```

执行：

```text
A@f0 完成
=> A.output 作为 payload 启动 Agent@f0/0
=> B@f0 command 暂存
=> Agent@f0/0 完成
=> B@f0 执行
```

`A.output` 仍然属于 main frame，B 可以正常读取 A 的 output。

Agent 的 output 不回流 main frame-local output。触发 Agent 的 Route 如果声明 `As`，child完成后最后一个 resolved节点 output会保存到 main frame同名Promise；未声明As时需要使用显式shared API传递跨frame结果。

### 多个普通后继

```text
A -> Agent(dock)
A -> B(ordinary)
A -> C(ordinary)
```

B、C 都等同步 Agent完成后再调度；如果 B和C是不同 ordinary target，它们可以在 Agent完成后并发执行。

### 同一 ordinary target 的多 command

```text
A -> Worker
A -> Worker
```

runtime先按 Await把 commands分成 ready与pending，再按 `Author + EdgeFlag` 分组。不同来源的 ready commands可以共同进入一次 task；同来源存在无 Await command时，本轮只选择全部无 Await command，所有 Await重入继续留在 backlog。无 Await command清空后，ready Await重入才每轮消费一条。多个无 Await command是否非法仍由原 guard在节点执行前判断。

### Background 不到 END

```text
Agent(dock) -> Tool -> Agent
Agent(dock) -> DoneNode
```

只要 background island 自然无后续，background completed。

background 不需要也不能进入父图 END。

---

## 运行时结构

### Graph / node metadata

Graph记录默认应用于全部非系统节点的`Policy`，node记录dock属性和可选`NodePolicy`；节点可以继承或关闭图级retry，也可以提供完整覆盖策略。

build阶段校验dock node的background island结构并把islandInfo写入Graph；runtime只消费frame、backlog和awaiting等运行态，不执行island归属校验。

### Vessel / State / Shared

runtime的可持久化部分由vessel承载：graph/thread/run/trigger/checkpoint身份及status、step count使用强类型字段；`State`保存frame-local output、Promise、cargo、mailbox和task buffer等调度现场；`Shared`与State并列并独立编码。

- 主 output 只来自 main frame 到 END 的 input/output。
- background frame output 只保留在自己的 frame 内。
- shared 是跨 frame 交换数据的共享通道。

### Frame / Task / Command

调度结构表达：

- task 所属 frame。
- frame tree 和 child awaiting barrier。
- frame backlog 中尚未转为 task 的 commands。
- task -> frame 映射，用于 checkpoint / resume。
- frame当前Tasks批次按`Empty -> Ready -> Active -> Done -> Empty`流转：Empty无执行批次，Ready可调度，Active正在执行，Done已返回但尚未settle；已生成但未到期的task保存在frame `Queue`，最早调度时间由task自身的`ReadyAt`记录。
- task batch state是runtime-only原子状态；checkpoint只在没有Active/Done frame时保存，load后按是否存在Tasks重建为Empty或Ready，Queue继续按task中的绝对`ReadyAt`等待或到期提升。

反向点火不写 command；它直接生成缺失依赖链上的 runnable task。

### Checkpoint

checkpoint 保存：

- vessel保存graph/thread/run/trigger/checkpoint身份、runtime status / step count，以及Builder根据当前Graph生成的稳定结构hash。
- main和background frame状态，包括`Async`、`Tasks`、`Lobby`、`Queue`、awaiting和command backlog。
- task -> frame映射、区分逻辑执行与attempt的`OpId/Id/Epoch`、单次task response/resume input、`MailNeeds`、`ReadyAt`、Router阶段progress和子runtime snapshot。
- frame-local node output、frame cargo和按`frameId -> taskId`分层保存的task buffer。
- `AcquireMutex` / `ReleaseMutex` 使用的锁表。
- shared作为独立通用数据保存，不携带或校验Graph结构hash。

checkpoint只在没有active frame/task的稳定态写入；执行中的task不会被保存成半完成状态。`SysConfig.CheckpointPolicy=nil`时保持每个稳定调度step写入；显式策略的`StepInterval=0`时只写退出running的最终现场，非零时每隔对应step写入且最终现场始终强制写入。runtime把vessel（当前root Shared临时置空）与Shared分别编码，再通过`Checkpoint{GraphId, ThreadId, RunId, CheckpointId, Status, State, Shared}` envelope交给Storer；全部编码和`Storer.Write`成功后才发布新的checkpoint ID。成功StoreEvent携带`success=true`和`checkpointId`；编码或写入失败时清空当前checkpoint ID并发送携带`success=false`和`errMsg`的StoreEvent。`FailureMode`为空或`bestEffort`时保持当前调度结果，`strict`时把写入作为下一轮调度前的持久化屏障，失败后runtime转为failed且不再调度。显式恢复时以Storer返回的envelope身份覆盖state字节中的root身份，因此外部Storer可以原样复制State/Shared并通过新的thread/run/checkpoint身份形成独立现场，而graph不需要Fork API。显式恢复running、suspended、failed或idle state时仍先校验Graph结构hash，不一致则在执行task前按runtime failed收敛；函数实现及业务schema的不兼容变化由调用方更换graph ID。shared不参与该校验，仅继承shared的新Run以及completed/canceled checkpoint始终从START执行。canceled checkpoint只保留终态frame树和shared，重新Launch时不恢复已取消的task、backlog、Promise或mailbox。

`Storer.Read/Write`接收当前Run context并必须返回完整`Checkpoint` envelope及实际存储错误，但runtime不依赖具体实现的错误类型。读取和普通checkpoint写入可随Run取消；Run取消后的最终canceled现场使用保留context value但不携带已取消信号的context写入，避免取消动作本身阻止终态落盘。checkpoint I/O期间发生Run取消时，runtime不把该context错误按strict存储失败收敛，而是返回稳定边界后保存canceled现场。`checkpointId=""`查询latest且无历史时返回nil checkpoint和nil error，runtime按新Run启动；显式指定的state/shared checkpoint不存在时由Storer返回自己的错误，读取失败、envelope身份不一致或内容无法解码时按runtime failed收敛，不能静默reset后从START重跑。内存实现的latest checkpoint索引按graphId + threadId隔离。Fork、branch head和parent checkpoint不进入基础Storer接口；有此业务需求的外部Storer可扩展复制方法，生成新的envelope后再交给Graph正常恢复。graph包的`storer.go`只保留`Checkpoint`和`Storer`协议，内存与MySQL实现位于同级`storer`包。

### IR / Catalog

IR 和 builtin catalog JSON 表达当前实现协议：

- node dock 属性。
- shared 命名。
- asyncBook source -> dock 异步触发表。
- Graph policy中的默认retry，以及node policy对图级策略的继承、关闭或完整覆盖。

---

## 范围边界

当前runtime不提供：

- 多个隐式最终 output。
- background output 无声明自动回流 parent frame；跨 frame结果必须由 Route.As显式绑定。
- 跨 run 的 detached 长期后台任务；`asyncBook` 只让父 frame 在当前 run 内继续调度，terminal 仍等待 async 完成。
- 并发task之间的 shared 写入顺序保证。
- 自动 zip / join / group / cartesian product。
- shared 事务回滚。
- 根据 route 或 edge 自动推断节点是否为 dock。

需要多结果、业务级汇总或稳定结果顺序时，由图中的普通汇总节点显式表达；runtime只保存图实际产生的结果。

---

## 语义摘要

当前runtime模型：

```text
单主 frame，唯一 END output。
dock 是节点属性，表示可作为独立工作域接入口。
外部 command 到 dock node 会启动 background frame；island 内回到自己的 dock 是顺序重入。
默认同步 child 通过 Awaiting 阻塞父 frame；asyncBook child 不阻塞父 frame 调度，但仍阻塞 END/idle 等 terminal 收敛。
Route.As 命名 ordinary task 或 child frame Promise；dock结果取最后一个 resolved节点 output并保存在Promise Result。
Route.Await 只让对应 command 等待 frame Promise，不阻塞其他 ready command。
同一 target 的不同来源 ready commands可共同进入一次 task；同来源普通 command优先，随后Await重入逐轮执行。
shared负责全局并发共享，cargo负责普通frame-local状态，Promise负责As结果和Await完成条件。
AcquireMutex和ReleaseMutex在任务开始前取得或放开run级或frame级锁，输出就是输入。
节点 input和END input按确定顺序赋值，同 key 后写覆盖；shared通过SetShared按key替换。
节点 output store 只覆盖。
LaunchContext和Run.Cancel提供全Run协作取消，未完成frame以canceled终态收敛且不恢复旧执行现场。
```

这套模型支持动态图、自动点火、异步 frame、flow 复用和 suspend/resume；结果稳定性和业务汇总由图显式定义，runtime不施加额外业务限制。
