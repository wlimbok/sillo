# workflow IR 使用说明

## 定位

`github.com/wlimbok/sillo/ir` 提供可序列化的 Graph 描述、严格 JSON 解码、结构与类型校验、builtin catalog，以及到 `workflow/graph.Builder` 的编译入口。

IR 只描述构图信息，不描述 Launch 时的 `Slot`、`Storer`、`ThreadId`、checkpoint 或 runtime input。

## 入口

```go
compiler := ir.New()
compiler.RegisterActor(definition, factory)
compiler.RegisterRouter(definition, factory)
compiler.RegisterGraph(definition, factory)
compiler.RegisterComponent(definition, factory)

graph, err := compiler.Compile(spec)
```

使用内置 Actor 和 Router：

```go
compiler := ir.NewBuiltin()
graph, err := compiler.CompileJSON(data)
```

可用定义通过以下 catalog 查询：

```go
catalog := compiler.Catalog()
```

内置 catalog 文件位于：

- `catalog/actors.json`
- `catalog/routers.json`
- `catalog/resources.json`

## 顶层结构

```json
{
  "version": "v1",
  "id": "example",
  "name": "Example",
  "entry": "input",
  "exit": "output",
  "policy": {},
  "contract": {
    "inputs": {},
    "outputs": {}
  },
  "nodes": [],
  "asyncBook": {}
}
```

- `entry`、`exit` 是已声明节点名，分别映射 `Builder.SetEntry` 和 `Builder.SetExit`。
- `contract` 定义 Graph 的公开输入输出字段。
- `nodes` 定义 Actor、Router、Graph 或 Component 节点。
- `asyncBook` 定义 source 到 dock target 的异步触发关系。

## 类型与 Contract

字段类型只用于 IR 构图时的顶层字段兼容检查，不深入业务 object 内部。

JSON 基本类型：

- `null`
- `boolean`
- `string`
- `number`
- `array`
- `object`

`any` 表示 Go 任意类型/IR 通配类型，不属于 JSON 基本类型。

其他非空字符串是无需注册的不透明名义类型，例如 `ai.Message`。

```json
{
  "inputs": {
    "messages": {
      "type": "array",
      "element": {"type": "ai.Message"},
      "description": "conversation messages",
      "required": true
    }
  },
  "outputs": {
    "reply": {
      "type": "ai.Message",
      "required": true
    }
  }
}
```

规则：

- `array` 必须声明 `element`，其他类型不能声明 `element`。
- 非 nullable 可以赋给 nullable，反向不可以。
- `T -> any` 合法，`any -> T` 不提供静态保证并被拒绝。
- array 递归比较 element。
- object 不分析内部字段。
- 自定义类型按完整名称匹配。

AI 节点的消息字段固定使用 `ai.Message` 或 `array<ai.Message>`，不与 `object` / `array<object>` 隐式兼容。单体对象与消息之间使用 `MessageFromObject` / `ObjectFromMessage`，数组形式使用 `MessagesFromObjects` / `ObjectsFromMessages`。段使用 `ai.Part`。单体对象与段之间使用 `PartFromObject` / `ObjectFromPart`，数组形式使用 `PartsFromObjects` / `ObjectsFromParts`。空的 `toolCall` 不写入对象。工具调用使用 `ai.ToolCall`。单体对象与工具调用之间使用 `ToolCallFromObject` / `ObjectFromToolCall`，数组形式使用 `ToolCallsFromObjects` / `ObjectsFromToolCalls`。对象始终写入 `id`、`type`、`name`、`arguments` 和 `curArgPatch`。`ToolDefFromObject` 将包含 `name`、`description`、`inputSchema` 和可选 `cache` 的 object 转为 `ai.ToolDef`。runtime mail 固定使用 `graph.Mail` 或 `array<graph.Mail>`，与 object 之间分别使用 `MailFromObject` / `ObjectFromMail` 和 `MailsFromObjects` / `ObjectsFromMails`。转换 Actor 负责显式改变 IR 名义类型。

`RequireString`、`RequireNumber`、`RequireBoolean`、`RequireObject` 和 `RequireNull` 用于把 `any` 输入断言为具体基础类型并输出对应静态类型；`RequireArray` 只断言外层数组并输出 `array<any>`。`RequireStringArray`、`RequireNumberArray`、`RequireBooleanArray`、`RequireObjectArray` 和 `RequireNullArray` 会逐元素断言基础类型并输出对应基础类型数组。它们只做运行时类型检查，不做字符串、数字、布尔之间的转换，也不把 object 转为名义类型。多维数组通过 `RequireArray` 搭配 `ArrayMap` 在每层 mapper 内继续使用基础数组断言节点。

Contract 可声明类型参数，字段类型用 `$T` 引用，节点实例通过 `contract.typeArgs` 绑定具体类型。Compiler 合并节点 contract 时会先替换所有类型参数，再执行连线类型校验。catalog definition 可以声明 `typeParams`，节点实例不能声明新的类型参数，只能提供已声明参数的 `typeArgs`。保留元素类型的数组节点使用同一个类型参数，例如 `ArraySlice<T>`、`ArrayFilter<T>` 和 `ArrayFind<T>`；改变元素类型或累计状态的节点使用多个类型参数，例如 `ArrayMap<T,U>` 和 `ArrayReduce<T,S>`。`ArrayMap`、`ArrayFilter`、`ArrayFind`、`ArraySome`、`ArrayEvery` 和 `ArrayReduce` 通过静态 config 引用 mapper、predicate 或 reducer target；这些 target 是可被 `Invoke` 调用的节点或子图，Compiler 会校验其 `item`、`index`、`state` 输入和 `result` 输出是否满足对应数组节点的类型参数。

```json
{
  "name": "choose",
  "actor": {"id": "Select"},
  "contract": {
    "typeArgs": {
      "T": {"type": "string"}
    }
  }
}
```

内置 Actor catalog 不使用由 config 改变输入输出类型的 contract。数值计算、逻辑比较、类型转换和长度读取使用固定 ID，例如 `Add`、`NumberGreaterThan`、`StringFromNumber`、`StringLength`、`ArrayLength` 和 `ObjectLength`。

`LLMCaller` 的 config 包括 `llmKey`、`toolDefsKey`、`eventName`、`messages`，以及 `model`、`stream`、`prompt`、`format`、`maxTokens`、`topP`、`temperature`、`tools`、`allowedTools`。`eventName` 是模型增量事件的业务名。空字符串使用 `message`。覆盖字段没写就沿用资源上的值。写在节点上的空字符串、`false`、`0` 和空列表是这次的值。键不存在或显式 nil 都是没传，用字段。字段也是 nil 时不覆盖资源上的值。非 nil 的输入只替换这一次调用，包括空字符串、`false`、`0` 和空列表，并且不写回资源。`prompt` 接在模型原来的 prompt 后面。两边都不是空字符串时用空行隔开。空的 prompt 不另加内容。没传的 prompt 用字段，字段也是 nil 时不改变原来的 prompt。这次的工具列表是模型上的，再附上 `toolDefsKey` 取到的，再附上这次的 `tools`，同名保留后出现的。`tools` 没传不替换模型上的列表，空列表不附加。`allowedTools` 没传表示不过滤，空列表表示一个工具都不给。`allowedTools` 过滤合并后的列表。空的 `toolDefsKey` 不取资源。非空的 `toolDefsKey` 取 `spec.ToolDefsGetter` 资源，每次调用都执行它。函数是 nil 是节点错误。返回空列表时不附加。`toolDefsKey` 非空但资源取不到，或资源值不是 `spec.ToolDefsGetter`，是节点错误。`llmKey` 通常来自 `LLM` Resource 节点输出。Caller 通过当前 frame 的 Resource 机制取 `spec.LLMGetter`，每次调用都执行它，得到这次的 `spec.LLM`。函数是 nil 或返回 nil 是节点错误。provider、地址和 api key 仍属于 `LLM` Resource。

连接 `A -> B` 时，Compiler 读取 A 的 outputs 和 B 的 inputs；存在 keymap 时按映射后的字段名比较，否则按同名字段比较。B 的 required 输入必须由对应执行路径保证提供。

## Node

每个节点必须且只能设置 `actor`、`router`、`graph`、`component`、`resource` 中的一项。

Catalog contract 可通过 `allowCustomInputs`、`allowCustomOutputs` 声明允许节点实例扩展的方向。前端把用户新增或对 `any` 字段收窄后的字段保存在 `node.contract`；Compiler 将其与 Catalog 基础 contract 合并后进行连线校验。节点 contract 不能自行授予 custom 权限，固定 required 字段不能删除，固定类型只能兼容收窄。

自定义字段类型可选择内建类型，也可填写无需注册的不透明类型名；前端应提供当前 Catalog/Graph 已出现类型的自动补全，但不作为白名单。

### Actor

```json
{
  "name": "sum",
  "actor": {
    "id": "Add"
  },
  "options": {
    "next": ["check"]
  }
}
```

`id` 从 `Catalog.Actors` 查询，`config` 由对应 `configSchema` 和 factory 校验。

### Router

```json
{
  "name": "route",
  "router": {
    "id": "BoolRouter",
    "branches": {
      "true": [{"target": "pass"}],
      "false": [{"target": "fail"}]
    }
  },
  "options": {
    "next": ["pass", "fail"]
  }
}
```

Router 是独立 graph node。Router 输入由上游 keymap 形成，不存在 `sourceKeys`。静态 branch 中每个 target 必须出现在 `options.next` 中；动态 Router 也必须通过 `options.next` 声明允许目标。

### Graph

Inline Graph：

```json
{
  "name": "subflow",
  "graph": {
    "inline": {
      "entry": "start",
      "exit": "finish",
      "contract": {},
      "nodes": []
    }
  }
}
```

注册 Graph：

```json
{
  "name": "agent",
  "graph": {
    "id": "AgentGraph",
    "config": {}
  }
}
```

`id` 与 `inline` 必须且只能设置一个。注册 Graph 从 `Catalog.Graphs` 查询，并通过 `graph.GraphFactory` 为每次调用构造隔离子图。

### Resource

```json
{
  "name": "mainLLM",
  "resource": {
    "id": "LLM"
  },
  "options": {
    "keymaps": {
      "caller": {
        "llmKey": "llmKey"
      }
    }
  }
}
```

Resource 是可接收普通 input 的 Actor 形态。LLM Resource 的 `provider`、`addr`、`model`、`apiKey`、`version`、`stream`、`autoBase64`、`prompt`、`cacheTTL` 可以写在 config 里作为默认值。键不存在或显式 nil 都是没传，用 config。键存在且值不是 nil 时用输入。`extraHeader` 和 `betaFlags` 是 config。nil 表示没写，不注入。非 nil 的空对象或空数组是写下的值。键不存在或显式 nil 用非 nil 字段。键存在且值不是 nil 时用输入。它们在构造客户端时使用。`betaFlags` 只用于 Anthropic。`llmSlot` 指向这次运行的 slot 里的一项，类型是 `spec.LLMGetter`。它的优先级最低，只在合并后的 provider 为空白时使用。Load 读取这项一次并保留这个函数。项不存在、值是别的类型或函数是 nil 时 Load 失败。每次调用执行保留的函数，得到这次的 `spec.LLM`。返回 nil 是这次调用的节点错误。provider 不是空白时按输入构造客户端，返回的函数交出这个客户端，不读 slot。`llmSlot` 不能为空。provider 的 config 和输入优先于它。`Load` 成功后把 input 保存到 frame-local checkpoint state，把实际资源放入非持久化 frame-local Slot，并输出实现返回的 key 字段。resume 后 Slot 缺失时，`Spirit.GetResource` 使用保存的 input 重建资源；同 frame/key 的并发获取只执行一次 Load。Resource 可作为 dock，也可封装进 Component。

### Component

```json
{
  "name": "compact",
  "component": {
    "id": "ContextCompactor",
    "config": {}
  }
}
```

内联 Component：

```json
{
  "name": "compact",
  "component": {
    "inline": {
      "root": "gate",
      "nodes": [
        {
          "name": "gate",
          "actor": {"id": "Pass"},
          "options": {"dock": true}
        }
      ]
    }
  }
}
```

`id` 与 `inline` 必须且只能设置一个。`inline` 不接受 `config`。`root` 必须是这份正文里的 dock 节点。`nodes` 与图里的节点相同，可以再包含组件。`asyncBook` 可以不写，规则与图相同。

Component 在当前 Builder 中展开，不创建子 runtime。Component root 是公开 dock，内部节点保持隐藏；Component 节点不能配置 `options`，也不能作为 Graph exit。

Component 没有普通直接输出。需要结果时由 Router 使用 `Route.as` 启动并命名 Promise，再用另一条 Route 的 `await` 等待结果。

## NodeOptions

```json
{
  "dock": false,
  "next": ["target"],
  "keymaps": {
    "target": {
      "result": "value"
    }
  },
  "policy": {
    "retry": true
  }
}
```

- `dock` 对应 `graph.NodeOptions.Dock`。
- `next` 声明普通或 Router 条件目标。
- `keymaps[to][fromKey] = toKey`，将当前节点输出或 Route payload 字段映射为目标节点输入字段。`toKey` 为空字符串时丢掉该字段。
- keymap 也是独立静态数据依赖，不要求目标同时存在于 `next`。
- `policy.retry` 可为 boolean 或完整 retry policy。

## Route

```json
{
  "target": "worker",
  "payload": {"value": 1},
  "as": "workerResult",
  "await": ["dependency"]
}
```

- `target` 是目标节点。
- `payload` 省略或为 null 时继承 Router 输出；object 是显式输入。
- 显式 `payload` 的字段与 Router 输出契约重名时，按 Router 输出契约校验类型；未声明字段按 payload 字面量推导类型，仅作用于该 Route。
- `as` 将 task 或 child frame 结果绑定为 Promise。
- `await` 要求列出的 Promise 全部进入终态后才调度该 Route。
- 同一批 Route 可重复绑定同一个 `as`，后绑定覆盖先前 Promise。

## AsyncBook

```json
{
  "asyncBook": {
    "spawn": ["worker"]
  }
}
```

Async target 必须是 dock，并且 source 到 target 已由 `next` 建立路由。

## Retry

Graph policy：

```json
{
  "policy": {
    "retry": {
      "maxAttempts": 3,
      "backoff": {
        "mode": "exponential",
        "initialDelay": "100ms",
        "maxDelay": "5s",
        "multiplier": 2
      }
    }
  }
}
```

Node policy 中：

- `retry: true` 继承 Graph retry policy。
- `retry: false` 禁用 retry。
- 完整 policy 替换 Graph retry policy。

## 校验边界

`DecodeJSON` 使用 `DisallowUnknownFields`，拒绝旧协议字段和多段 JSON。

`Validate` 负责：

- 节点形态、名称、引用、entry/exit 与可达性。
- Router branch、Route、AsyncBook 和 retry 结构。
- Contract 与 TypeDefinition 结构。

`ValidateWithCatalog` 额外负责：

- Actor、Router、Graph、Component ID 是否已注册。
- 上下游字段名、keymap、required 和类型兼容。
- Router 每条条件 Route 及 mail route 的独立输入保证。
- inline Graph 递归语义校验。

`Compiler.Compile` 始终调用 `ValidateWithCatalog` 后才构造 `graph.Builder`。
