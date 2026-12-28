# Workflow IR guide

## Role

`github.com/wlimbok/sillo/ir` provides a serializable Graph description, strict JSON decoding, structural and type checks, the builtin catalog, and the compile entry to `workflow/graph.Builder`.

IR describes only how the graph is built. It does not describe Launch-time `Slot`, `Storer`, `ThreadId`, checkpoint, or runtime input.

## Entry

```go
compiler := ir.New()
compiler.RegisterActor(definition, factory)
compiler.RegisterRouter(definition, factory)
compiler.RegisterGraph(definition, factory)
compiler.RegisterComponent(definition, factory)

graph, err := compiler.Compile(spec)
```

Use the builtin Actors and Routers:

```go
compiler := ir.NewBuiltin()
graph, err := compiler.CompileJSON(data)
```

Available definitions are queried from the catalog:

```go
catalog := compiler.Catalog()
```

Builtin catalog files:

- `catalog/actors.json`
- `catalog/routers.json`
- `catalog/resources.json`

## Top-level shape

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

- `entry` and `exit` are declared node names. They map to `Builder.SetEntry` and `Builder.SetExit`.
- `contract` defines the Graph's public input and output fields.
- `nodes` defines Actor, Router, Graph, or Component nodes.
- `asyncBook` defines asynchronous triggers from a source to dock targets.

## Types and contracts

Field types are used only for top-level field compatibility checks while building an IR graph. They do not inspect the inside of a business object.

JSON primitive types:

- `null`
- `boolean`
- `string`
- `number`
- `array`
- `object`

`any` means any Go type, or the IR wildcard type. It is not a JSON primitive.

Any other non-empty string is an opaque nominal type that does not need registration, for example `ai.Message`.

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

Rules:

- `array` must declare `element`. Other types cannot declare `element`.
- A non-nullable value can be assigned to a nullable field. The reverse is not allowed.
- `T -> any` is legal. `any -> T` has no static guarantee and is rejected.
- Arrays compare their element types recursively.
- Objects are not inspected field by field.
- A custom type matches by its full name.

Message fields of AI nodes use `ai.Message` or `array<ai.Message>`. They are not implicitly compatible with `object` or `array<object>`. Convert one object and one message with `MessageFromObject` or `ObjectFromMessage`. Convert arrays with `MessagesFromObjects` or `ObjectsFromMessages`. A part uses `ai.Part`. Convert one object and one part with `PartFromObject` or `ObjectFromPart`, and arrays with `PartsFromObjects` or `ObjectsFromParts`. An empty `toolCall` is omitted from the object. A tool call uses `ai.ToolCall`. Convert one object and one tool call with `ToolCallFromObject` or `ObjectFromToolCall`, and arrays with `ToolCallsFromObjects` or `ObjectsFromToolCalls`. The object always writes `id`, `type`, `name`, `arguments`, and `curArgPatch`. `ToolDefFromObject` converts an object that contains `name`, `description`, `inputSchema`, and optional `cache` into `ai.ToolDef`. Runtime mail uses `graph.Mail` or `array<graph.Mail>`. Convert it with `MailFromObject` or `ObjectFromMail`, and arrays with `MailsFromObjects` or `ObjectsFromMails`. A conversion Actor is what explicitly changes an IR nominal type.

`RequireString`, `RequireNumber`, `RequireBoolean`, `RequireObject`, and `RequireNull` assert an `any` input as a concrete basic type and output that static type. `RequireArray` asserts only the outer array and outputs `array<any>`. `RequireStringArray`, `RequireNumberArray`, `RequireBooleanArray`, `RequireObjectArray`, and `RequireNullArray` assert each element and output an array of that basic type. They only check types at runtime. They do not convert among string, number, and boolean, and they do not turn an object into a nominal type. A multidimensional array uses `RequireArray` together with `ArrayMap`, and each mapper layer continues with a basic-array assertion node.

A contract may declare type parameters. A field type refers to one with `$T`. A node instance binds concrete types through `contract.typeArgs`. When the compiler merges a node contract, it substitutes every type parameter before checking edge types. A catalog definition may declare `typeParams`. A node instance cannot declare new type parameters. It can only provide `typeArgs` for parameters that were already declared. An array node that keeps the element type uses one type parameter, for example `ArraySlice<T>`, `ArrayFilter<T>`, and `ArrayFind<T>`. A node that changes the element type or accumulated state uses several type parameters, for example `ArrayMap<T,U>` and `ArrayReduce<T,S>`. `ArrayMap`, `ArrayFilter`, `ArrayFind`, `ArraySome`, `ArrayEvery`, and `ArrayReduce` refer to a mapper, predicate, or reducer target through static config. Those targets are nodes or subgraphs that `Invoke` can call. The compiler checks that their `item`, `index`, and `state` inputs and `result` output satisfy the array node's type parameters.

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

The builtin Actor catalog does not use a contract whose config changes input or output types. Numeric calculation, logic comparison, type conversion, and length use fixed IDs, for example `Add`, `NumberGreaterThan`, `StringFromNumber`, `StringLength`, `ArrayLength`, and `ObjectLength`.

`LLMCaller` config is `llmKey`, `toolDefsKey`, `eventName`, `messages`, and the override fields `model`, `stream`, `prompt`, `format`, `maxTokens`, `topP`, `temperature`, `tools`, and `allowedTools`. `eventName` is the business name of model part increments. An empty string uses `message`. An unset override field keeps the resource value. An empty string, false, 0, or empty list written on the node is a real value. A missing key and an explicit nil both count as omitted and use the field. A nil field keeps the resource value. A present non-nil value replaces that field for this call only, including an empty string, false, 0, or an empty list, and is not written back. `prompt` is appended after the model's prompt. When both are non-empty, a blank line separates them. An empty prompt adds nothing. An omitted prompt uses the field, and a nil field leaves the model's prompt unchanged. The call's tools are the model's tools, then the definitions fetched by `toolDefsKey`, then `tools`. The same name keeps the later definition. An omitted `tools` value does not replace the model's list, and an empty list adds nothing. An omitted `allowedTools` does not filter; an empty list exposes no tools. `allowedTools` filters the combined list. An empty `toolDefsKey` does not select a resource. A non-empty `toolDefsKey` selects a `spec.ToolDefsGetter` resource. Each call runs that function. A nil function is a node error. An empty list adds nothing. A non-empty `toolDefsKey` whose resource cannot be fetched, or whose value is not `spec.ToolDefsGetter`, is a node error. `llmKey` usually comes from an `LLM` Resource node output. The caller resolves a `spec.LLMGetter` through the current frame's Resource mechanism and runs it on each call to get that call's `spec.LLM`. A nil function or a nil model is a node error. Provider, address, and api key stay on the `LLM` Resource.

When connecting `A -> B`, the compiler reads A's outputs and B's inputs. If a keymap exists, it compares the mapped field names. Otherwise it compares fields with the same name. Every required input of B must be provided by the corresponding execution path.

## Node

Each node must set exactly one of `actor`, `router`, `graph`, `component`, or `resource`.

A catalog contract can allow a node instance to extend inputs or outputs with `allowCustomInputs` and `allowCustomOutputs`. The frontend stores fields added by the user, or fields narrowed from `any`, in `node.contract`. The compiler merges that with the catalog base contract before checking edges. A node contract cannot grant itself custom permission. A fixed required field cannot be removed. A fixed type can only be narrowed compatibly.

A custom field type can be a builtin type or an opaque type name that does not need registration. The frontend should autocomplete types that already appear in the current catalog or graph, but that list is not an allowlist.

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

`id` is looked up in `Catalog.Actors`. `config` is checked by the corresponding `configSchema` and factory.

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

A Router is an independent graph node. Router input is formed by upstream keymaps. There is no `sourceKeys`. Every target in a static branch must appear in `options.next`. A dynamic Router must also declare its allowed targets through `options.next`.

### Graph

Inline Graph:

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

Registered Graph:

```json
{
  "name": "agent",
  "graph": {
    "id": "AgentGraph",
    "config": {}
  }
}
```

Exactly one of `id` and `inline` must be set. A registered Graph is looked up in `Catalog.Graphs` and uses `graph.GraphFactory` to build an isolated subgraph for each call.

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

A Resource is an Actor form that can receive ordinary input. An LLM Resource can store `provider`, `addr`, `model`, `apiKey`, `version`, `stream`, `autoBase64`, `prompt`, and `cacheTTL` in config as defaults. A missing key and an explicit nil both count as omitted and use that config value. A present non-nil value uses the input. `extraHeader` and `betaFlags` are config. A nil field is unset and is not injected. A non-nil empty object or empty array is a written value. A missing key and an explicit nil use a non-nil field. A present non-nil value uses the input. They are used while building the client. `betaFlags` applies only to Anthropic. `llmSlot` names one entry in the run slot. That entry is a `spec.LLMGetter`, and it is the fallback used only when the merged provider is blank. Load reads that entry once and keeps the function. Load fails when the entry is missing, the value is another type, or the function is nil. Each call runs the kept function and uses the `spec.LLM` it returns. A nil model is a node error on that call. A non-blank provider builds the client once, and that function returns the client without reading the slot. `llmSlot` cannot be empty. Provider config and inputs win over it. After `Load` succeeds, the input is stored in frame-local checkpoint state, the actual resource is placed in the non-persistent frame-local Slot, and the key field returned by the implementation is output. After resume, if the Slot is missing, `Spirit.GetResource` rebuilds the resource from the stored input. Concurrent gets of the same frame and key run Load only once. A Resource can be a dock, and it can be wrapped in a Component.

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

Inline Component:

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

Exactly one of `id` and `inline` must be set. `inline` does not accept `config`. `root` must name a dock node in this body. `nodes` are the same kind of nodes a graph uses, and may contain components. `asyncBook` may be omitted and follows the graph rules.

A Component is expanded in the current Builder. It does not create a nested runtime. The Component root is a public dock, and its inner nodes stay hidden. A Component node cannot configure `options`, and it cannot be the Graph exit.

A Component has no ordinary direct output. When a result is needed, a Router starts it with `Route.as` and names the Promise, then another Route waits for the result with `await`.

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

- `dock` corresponds to `graph.NodeOptions.Dock`.
- `next` declares ordinary targets or Router condition targets.
- `keymaps[to][fromKey] = toKey` maps an output field of the current node, or a Route payload field, to an input field of the target node. An empty `toKey` drops that field.
- A keymap is also an independent static data dependency. The target does not also have to be in `next`.
- `policy.retry` can be a boolean or a complete retry policy.

## Route

```json
{
  "target": "worker",
  "payload": {"value": 1},
  "as": "workerResult",
  "await": ["dependency"]
}
```

- `target` is the target node.
- When `payload` is omitted or null, the Route inherits the Router output. An object is explicit input.
- When an explicit `payload` field has the same name as a field in the Router output contract, its type is checked against that contract. An undeclared field takes its type from the payload literal, and that type applies only to this Route.
- `as` binds the task or child-frame result as a Promise.
- `await` schedules the Route only after every listed Promise is terminal.
- Routes in the same batch may bind the same `as` again. The later binding replaces the previous Promise.

## AsyncBook

```json
{
  "asyncBook": {
    "spawn": ["worker"]
  }
}
```

An async target must be a dock, and a route from the source to the target must already exist through `next`.

## Retry

Graph policy:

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

In a node policy:

- `retry: true` inherits the Graph retry policy.
- `retry: false` disables retry.
- A complete policy replaces the Graph retry policy.

## Check boundaries

`DecodeJSON` uses `DisallowUnknownFields`. It rejects old-protocol fields and concatenated JSON values.

`Validate` checks:

- node form, names, references, entry and exit, and reachability
- Router branches, Routes, AsyncBook, and retry structure
- Contract and TypeDefinition structure

`ValidateWithCatalog` additionally checks:

- whether Actor, Router, Graph, and Component IDs are registered
- upstream and downstream field names, keymaps, required fields, and type compatibility
- that each conditional Route and each mail route has its own input guarantee
- recursive semantic checks of an inline Graph

`Compiler.Compile` always calls `ValidateWithCatalog` before it builds a `graph.Builder`.
