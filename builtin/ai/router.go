package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// MessagePartsRouter 按 part 类型把一条消息拆开。同一类型的 parts 组成一条消息，交给该类型的分支。
// MessagePartsRouter splits one message by part type. Parts of one type become one message for that type's branch.
//
// message 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// message is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 分支名是段类型，可以同时命中多个。没有对应分支的段不单独送出。只有没有任何段类型命中时才走 _，这时 _ 拿到的是原来的整条消息。某一类型的分支存在时，即使路由列表是空的，也不再改走 _。具名分支和 _ 不会在同一次执行里一起发出。没有 _ 时这一步没有后继。分支表不是 config。
// Branch names are part types, and more than one can match. Parts with no branch are not routed on their own. _ runs only when no part type matched, and then it receives the original message. When a type has a branch, an empty route list does not fall through to _. A named branch and _ are never both emitted in one step. When _ is absent, this step has no successor. The branch table is not config.
type MessagePartsRouter struct {
	Branches map[string][]graph.Route
	Message  spec.Message `json:"message,omitempty"`
}

func (r MessagePartsRouter) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"message": objects.NewValue(r.Message),
	})
	message, err := validation.RequireInputType[spec.Message](input, messageKey, "spec.Message")
	if err != nil {
		return nil, err
	}
	grouped := map[string][]spec.Part{}
	order := make([]string, 0, len(message.Parts))
	for _, part := range message.Parts {
		if _, exist := r.Branches[part.Type]; !exist {
			continue
		}
		if len(grouped[part.Type]) == 0 {
			order = append(order, part.Type)
		}
		grouped[part.Type] = append(grouped[part.Type], part)
	}
	next := make([]graph.Route, 0)
	for _, typ := range order {
		routed := spec.Message{Id: message.Id, Role: message.Role, Parts: grouped[typ]}
		for _, route := range r.Branches[typ] {
			payload := map[string]*objects.Value{messageKey: objects.NewValue(routed)}
			for key, value := range route.Payload {
				if key != messageKey {
					payload[key] = value
				}
			}
			route.Payload = payload
			next = append(next, route)
		}
	}
	if len(order) == 0 {
		for _, route := range r.Branches["_"] {
			payload := map[string]*objects.Value{messageKey: objects.NewValue(message)}
			for key, value := range route.Payload {
				if key != messageKey {
					payload[key] = value
				}
			}
			route.Payload = payload
			next = append(next, route)
		}
	}
	return graph.CloneRoutes(next), nil
}

// ToolValve 读取一份 parts。里面有 toolCall 时，全部调用按原来的顺序进入 call，collect 等待每个 toolCall:<id>。没有 toolCall 时，这些 parts 就是已经到齐的结果，走 result。
// ToolValve reads one parts array. When any part is a toolCall, every call goes to call in the original order, and collect awaits each toolCall:<id>. When no part is a toolCall, the parts are the completed results and take result.
//
// parts 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。分支表不是 config。
// parts is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. The branch table is not config.
//
// 分支只有 call、result、collect 和 _。_ 只在这三条都没有发出路由时走，空列表也算没发出。一旦发出了其中任意一条，就不再加 _。没有 _ 时这一步没有后继。collect 的 parts 保持调用原来的顺序，Await 再附上每个 toolCall:<id>。
// The only branches are call, result, collect, and _. _ runs only when those three emit no route, and an empty list counts as emitting nothing. Once any of them emits a route, _ is not added. When _ is absent, this step has no successor. The collect route keeps the calls in their original order and appends toolCall:<id> for each call to Await.
//
// 可配合 ToolRouter 使用。
// Can be used with ToolRouter.
type ToolValve struct {
	Branches map[string][]graph.Route
	Parts    []spec.Part `json:"parts,omitempty"`
}

func (r ToolValve) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	for name := range r.Branches {
		switch name {
		case "call", "result", "collect", "_":
		default:
			return nil, fmt.Errorf("ToolValve err: branch %q is not call, result, collect, or _", name)
		}
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"parts": objects.NewValue(r.Parts),
	})
	parts, err := validation.RequireInputType[[]spec.Part](input, partsKey, "[]spec.Part")
	if err != nil {
		return nil, err
	}
	calls := make([]spec.Part, 0, len(parts))
	results := make([]spec.Part, 0, len(parts))
	for _, part := range parts {
		if part.Type == spec.ToolCallMessage {
			calls = append(calls, part)
			continue
		}
		results = append(results, part)
	}
	next := make([]graph.Route, 0)
	if len(calls) > 0 {
		for _, route := range r.Branches["call"] {
			route.Payload = map[string]*objects.Value{partsKey: objects.NewValue(calls)}
			next = append(next, route)
		}
		awaits := make([]string, 0, len(calls))
		for _, part := range calls {
			awaits = append(awaits, "toolCall:"+part.ToolCall.Id)
		}
		for _, route := range r.Branches["collect"] {
			route.Payload = map[string]*objects.Value{partsKey: objects.NewValue(calls)}
			route.Await = append(append([]string{}, route.Await...), awaits...)
			next = append(next, route)
		}
	} else if len(results) > 0 {
		for _, route := range r.Branches["result"] {
			route.Payload = map[string]*objects.Value{partsKey: objects.NewValue(results)}
			next = append(next, route)
		}
	}
	if len(next) == 0 {
		next = r.Branches["_"]
	}
	return graph.CloneRoutes(next), nil
}

// ToolRouter 按工具名把 tool-call 送到对应分支。有同名分支就用它，空的分支列表也不再改走 _。没有同名分支才走 _。每条调用单独判断，所以同一次执行可以既有具名路由又有 _ 路由。同一条调用不会两条都走。receipt、register、complete 是路由目标，不是工具名。
// ToolRouter routes each tool call by its tool name. A name with a branch uses that branch, and an empty branch list does not fall through to _. A name without a branch uses _. Each call is judged on its own, so one step can emit both a named route and _. The same call never takes both. receipt, register, and complete are route targets, not tool names.
//
// parts 和 async 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。每条输入必须是 tool-call，arguments 必须是 JSON object。工具路由的 payload 包含完整 toolCall、原始 arguments 字符串，以及解析出的每个参数字段。toolCall 和 arguments 是保留参数名。async 列出异步工具名，空列表表示全部同步。空白名字会失败，receipt、register、complete 和 _ 也不能作为异步工具名。分支表不是 config。
// parts and async are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. Each input part must be a tool-call with object-shaped JSON arguments. A tool route's payload has the complete toolCall, the original arguments string, and each decoded argument as its own field. toolCall and arguments are reserved argument names. async lists asynchronous tool names, and an empty list keeps every call synchronous. A blank name fails, and receipt, register, complete, and _ cannot be asynchronous tool names. The branch table is not config.
//
// 同步调用的 As 是 toolCall:<id>。异步调用在工具路由之外再发 receipt 和 complete。工具路由的 As 是 task:<id>，receipt 的 As 是 toolCall:<id>，payload 只有 parts：一条文本，内容是任务已开始和这个 task id。complete 的 Await 是自己的 task:<id>，再加上本批全部 task:<id> 按调用顺序组成的 JSON 数组的 SHA-256 十六进制；payload 的 name 是这个 task id，toolCall 是这次调用。空的工具分支不发工具路由，也不发 receipt 和 complete。发出过异步任务时，再按调用顺序发 register。register 没有 Await，As 是同一个摘要，names 是这些 task:<id>。没有异步任务时不发 register。async 非空，但 receipt、register、complete 任一缺失或为空，会失败。工具名没有分支、也没有 _ 时失败。
// A synchronous call's As is toolCall:<id>. An asynchronous call also emits receipt and complete. The tool route's As is task:<id>, the receipt's As is toolCall:<id>, and its payload is only parts: one text part saying the task has started and giving that task id. complete's Await is its own task:<id> plus the SHA-256 hex of the JSON array of every task:<id> in this batch, in call order. Its payload name is that task id, and toolCall is this call. An empty tool branch emits neither a tool route nor a receipt nor a complete. After any asynchronous task is emitted, register follows in call order. register has no Await. Its As is that same digest, and its names are those task:<id> values. register is not emitted when no asynchronous task was emitted. A non-empty async list fails when receipt, register, or complete is missing or empty. A tool name with neither its own branch nor _ fails.
//
// 可配合 ToolValve 使用。
// Can be used with ToolValve.
type ToolRouter struct {
	Branches map[string][]graph.Route
	Parts    []spec.Part `json:"parts,omitempty"`
	Async    []string    `json:"async,omitempty"`
}

func (r ToolRouter) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"parts": objects.NewValue(r.Parts),
		"async": objects.NewValue(r.Async),
	})
	parts, err := validation.RequireInputType[[]spec.Part](input, partsKey, "[]spec.Part")
	if err != nil {
		return nil, fmt.Errorf("ToolRouter err: %w", err)
	}
	asyncNames, err := validation.InputOrZero[[]string](input, "async")
	if err != nil {
		return nil, fmt.Errorf("ToolRouter err: %w", err)
	}
	async := make(map[string]struct{}, len(asyncNames))
	for _, name := range asyncNames {
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("ToolRouter err: async tool name is blank")
		}
		switch name {
		case "receipt", "register", "complete", "_":
			return nil, fmt.Errorf("ToolRouter err: async tool name %q is reserved", name)
		}
		async[name] = struct{}{}
	}
	if len(async) > 0 {
		for _, branch := range []string{"receipt", "register", "complete"} {
			if len(r.Branches[branch]) == 0 {
				return nil, fmt.Errorf("ToolRouter err: async tools require a %s route", branch)
			}
		}
	}
	next := make([]graph.Route, 0, len(parts))
	taskNames := make([]string, 0)
	completeAt := make([]int, 0)
	for _, part := range parts {
		if part.Type != spec.ToolCallMessage {
			return nil, fmt.Errorf("ToolRouter err: part must be a tool call")
		}
		call := part.ToolCall
		templates, named := []graph.Route(nil), false
		switch call.Name {
		case "receipt", "register", "complete":
		default:
			templates, named = r.Branches[call.Name]
		}
		if !named {
			var fallback bool
			templates, fallback = r.Branches["_"]
			if !fallback {
				return nil, fmt.Errorf("ToolRouter err: tool call %s has no branch %q", call.Id, call.Name)
			}
		}
		var arguments map[string]any
		if err := json.Unmarshal([]byte(call.Arguments), &arguments); err != nil {
			return nil, fmt.Errorf("ToolRouter err: tool call %s arguments: %w", call.Id, err)
		}
		if arguments == nil {
			return nil, fmt.Errorf("ToolRouter err: tool call %s arguments must be an object", call.Id)
		}
		for _, key := range []string{"toolCall", "arguments"} {
			if _, exists := arguments[key]; exists {
				return nil, fmt.Errorf("ToolRouter err: tool call %s arguments contain reserved field %q", call.Id, key)
			}
		}
		payload := make(map[string]*objects.Value, len(arguments)+2)
		payload["toolCall"] = objects.NewValue(call)
		payload["arguments"] = objects.NewValue(call.Arguments)
		for key, value := range arguments {
			payload[key] = objects.NewValue(value)
		}
		alias := "toolCall:" + call.Id
		started := false
		if _, isAsync := async[call.Name]; isAsync && len(templates) > 0 {
			alias = "task:" + call.Id
			started = true
		}
		for _, route := range templates {
			route.Payload = payload
			route.As = alias
			next = append(next, route)
		}
		if !started {
			continue
		}
		taskNames = append(taskNames, alias)
		receiptPayload := map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{{
			Type:     spec.TextMessage,
			Content:  "task started: " + alias,
			ToolCall: call,
		}})}
		for _, route := range r.Branches["receipt"] {
			route.Payload = receiptPayload
			route.As = "toolCall:" + call.Id
			route.Await = nil
			next = append(next, route)
		}
		namePayload := map[string]*objects.Value{
			"name":     objects.NewValue(alias),
			"toolCall": objects.NewValue(call),
		}
		for _, route := range r.Branches["complete"] {
			route.Payload = namePayload
			route.Await = []string{alias}
			completeAt = append(completeAt, len(next))
			next = append(next, route)
		}
	}
	if len(taskNames) == 0 {
		return graph.CloneRoutes(next), nil
	}
	encoded, _ := json.Marshal(taskNames)
	sum := sha256.Sum256(encoded)
	batch := hex.EncodeToString(sum[:])
	for _, index := range completeAt {
		next[index].Await = append(next[index].Await, batch)
	}
	namesPayload := map[string]*objects.Value{"names": objects.NewValue(taskNames)}
	for _, route := range r.Branches["register"] {
		route.Payload = namesPayload
		route.Await = nil
		route.As = batch
		next = append(next, route)
	}
	return graph.CloneRoutes(next), nil
}
