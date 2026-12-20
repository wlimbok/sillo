package base

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// BoolRouter 按布尔 value 选择 true 或 false 分支，并返回该分支上的路由。
// BoolRouter selects the true or false branch from boolean value and returns the routes on that branch.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 分支表由 IR 或 Go 单独装配，不是这个结构体的输入默认值。除了下面点名的输入，其余字段是开放的分支或载荷，不能做成 config。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. The branch table is assembled separately from IR or Go and is not an input default on this struct. Apart from the inputs named below, the remaining fields are open branch or payload inputs and cannot be config.
//
// 没传 value 和显式 false 都走 false。value 不是布尔值时失败。选中的分支没有路由时，这一步不调度后续节点。
// An omitted value and an explicit false both take false. A non-boolean value fails. When the selected branch has no routes, this step schedules no successor.
type BoolRouter struct {
	Branches map[string][]graph.Route
	Value    bool `json:"value,omitempty"`
}

func (r BoolRouter) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(r.Value),
	})
	matched, err := validation.RequireInputType[bool](input, "value", "boolean")
	if err != nil {
		return nil, fmt.Errorf("bool router input %q: %w", "value", err)
	}
	branch := "false"
	if matched {
		branch = "true"
	}
	return graph.CloneRoutes(r.Branches[branch]), nil
}

// NullRouter 按 value 是否为 null 选择 null 或 nonNull 分支。
// NullRouter selects the null or nonNull branch according to whether value is null.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 没传时值是 nil，会走 null 分支。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. An omitted value is nil and takes the null branch.
//
// 它不检查非 null 值的类型。分支表不是 config。
// It does not check the type of a non-null value. The branch table is not config.
type NullRouter struct {
	Branches map[string][]graph.Route
	Value    any `json:"value,omitempty"`
}

func (r NullRouter) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(r.Value),
	})
	branch := "nonNull"
	if value := input["value"]; value == nil || value.IsNil() {
		branch = "null"
	}
	return graph.CloneRoutes(r.Branches[branch]), nil
}

// EmptyRouter 按 value 是否为空选择 empty 或 nonEmpty。空指 null、空字符串、空数组或空对象。
// EmptyRouter selects empty or nonEmpty according to whether value is empty. Empty means null, an empty string, an empty array, or an empty object.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 数字和布尔值不能判断空，会失败。分支表不是 config。
// Numbers and booleans cannot be tested for emptiness and fail. The branch table is not config.
type EmptyRouter struct {
	Branches map[string][]graph.Route
	Value    any `json:"value,omitempty"`
}

func (r EmptyRouter) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(r.Value),
	})
	empty, ok := validation.ValueEmpty(objects.ValueTo[any](input["value"]))
	if !ok {
		return nil, fmt.Errorf("empty router input %q must be null, string, array, or object", "value")
	}
	branch := "nonEmpty"
	if empty {
		branch = "empty"
	}
	return graph.CloneRoutes(r.Branches[branch]), nil
}

// SwitchRouter 把 value 转成文本，匹配同名分支。没有同名分支，或这一步没有可用的 value，走 _。一次只走一条，具名分支和 _ 不会一起发出。具名分支存在时，空的路由列表也不改走 _。
// SwitchRouter turns value into text and matches the branch of that name. It uses _ when that name is absent or this step has no value. One step takes one branch: the named branch and _ are never both emitted. A present named branch with an empty route list does not fall through to _.
//
// value 是 config。字段为 nil 表示没写，不会先变成零值。键不存在或显式 nil 都是没传，用字段；字段也是 nil 时走 _。非 nil 的 0 或空字符串是写下的值，按这个值的文本匹配分支。键存在且值不是 nil 时用输入。sourceValueType 只决定按字符串还是数字解读，写下的值必须和它一致。它是配置不是输入。
// value is config. A nil field is unset and does not first become a zero value. A missing key and an explicit nil both count as omitted and use the field. A nil field selects _. A non-nil 0 or empty string is written and matches the branch named by that text. A present non-nil value uses the input. sourceValueType only chooses string or number interpretation, and the written value must match it. It is config, not an input.
//
// 分支表不是输入默认值。没有命中也没有 _ 时，这一步没有后继。
// The branch table is not an input default. When nothing matches and _ is absent, this step has no successor.
type SwitchRouter[T comparable] struct {
	Branches map[string][]graph.Route
	Value    any
}

func (r SwitchRouter[T]) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(r.Value),
	})
	value := input["value"]
	if value == nil || value.IsNil() {
		return graph.CloneRoutes(r.Branches["_"]), nil
	}
	match, err := objects.RequireValue[T](value)
	if err != nil {
		return nil, fmt.Errorf("switch input %q: %w", "value", err)
	}
	// 数字分支用十进制查找，和分支名里写下的数字一致，也和编译时收成的键一致。
	// A numeric branch is looked up in decimal form, matching the digits written as the branch name and the key stored at compile time.
	key := fmt.Sprint(match)
	if number, ok := any(match).(float64); ok {
		key = strconv.FormatFloat(number, 'f', -1, 64)
	}
	routes, exist := r.Branches[key]
	if !exist {
		routes = r.Branches["_"]
	}
	return graph.CloneRoutes(routes), nil
}

// PassRouter 按分支名顺序返回全部分支上的路由。它不读输入。_ 不是兜底，只是其中一个分支名，和其他名字一样发出。
// PassRouter returns the routes of every branch in branch-name order. It does not read an input. _ is not a fallback; it is just one branch name and is returned like any other.
//
// 没有 config，也没有具名输入。分支表就是它的全部内容。
// It has no config and no named input. The branch table is its entire content.
//
// 同一步会调度多条后继。后继之间的并发和汇合遵循图运行时的规则。
// One step schedules several successors. Concurrency and joining among them follow the graph runtime rules.
type PassRouter struct {
	Branches map[string][]graph.Route
}

func (r PassRouter) Select(_ context.Context, _ map[string]*objects.Value) ([]graph.Route, error) {
	branchNames := make([]string, 0, len(r.Branches))
	for branch := range r.Branches {
		branchNames = append(branchNames, branch)
	}
	sort.Strings(branchNames)

	routes := make([]graph.Route, 0)
	for _, branch := range branchNames {
		routes = append(routes, graph.CloneRoutes(r.Branches[branch])...)
	}
	return routes, nil
}

// RoutesRouter 把 routes 里的路由列表原样作为这一步的后继。
// RoutesRouter uses the route list in routes as the successors of this step.
//
// routes 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 没传或为空时不调度后续节点。
// routes are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. Omission or an empty list schedules no successor.
//
// 它不接受分支表。routes 的内容必须已经是路由，而不是普通 JSON。
// It does not accept a branch table. The contents of routes must already be routes, not ordinary JSON.
type RoutesRouter struct {
	Routes any `json:"routes,omitempty"`
}

func (r RoutesRouter) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"routes": objects.NewValue(r.Routes),
	})
	value := input["routes"]
	if value == nil || value.IsNil() {
		return nil, nil
	}
	routes, err := objects.RequireValue[[]graph.Route](value)
	if err != nil {
		return nil, fmt.Errorf("routes input %q: %w", "routes", err)
	}
	return graph.CloneRoutes(routes), nil
}

// MapRoutesRouter 读取 routes 这个分支名到 payload 列表的映射，按分支表展开成实际路由。_ 只在整份 routes 没有任何源 key 命中已定义分支时使用，包括 routes 为空。只要有一个源 key 的分支存在就算命中：空的路由列表也不改走 _，其余对不上的源 key 丢掉，不再补 _。没有 _ 时这一步没有后继。
// MapRoutesRouter reads routes as a map from branch names to payload lists and expands them through the branch table. _ runs only when no source key hits a defined branch, including when routes is empty. One existing branch counts as a hit: an empty route list does not fall through to _, unmatched source keys are dropped, and _ is not added. When _ is absent, this step has no successor.
//
// routes 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// routes are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 分支表决定每个名字对应哪些目标。payload 会写到目标输入上。
// The branch table decides which targets each name has. Payloads are written onto the target inputs.
type MapRoutesRouter struct {
	Branches map[string][]graph.Route
	Routes   any `json:"routes,omitempty"`
}

func (r MapRoutesRouter) Select(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"routes": objects.NewValue(r.Routes),
	})
	value := input["routes"]
	if value == nil || value.IsNil() {
		return graph.CloneRoutes(r.Branches["_"]), nil
	}
	branchPayloads, err := objects.RequireValue[map[string][]map[string]*objects.Value](value)
	if err != nil {
		return nil, fmt.Errorf("map routes input %q: %w", "routes", err)
	}
	branchNames := make([]string, 0, len(branchPayloads))
	for branch := range branchPayloads {
		branchNames = append(branchNames, branch)
	}
	sort.Strings(branchNames)

	routes := make([]graph.Route, 0)
	matched := false
	for _, branch := range branchNames {
		payloads := branchPayloads[branch]
		templates, exist := r.Branches[branch]
		if !exist {
			continue
		}
		matched = true
		for _, payload := range payloads {
			for _, template := range templates {
				route := graph.Route{
					Target:  template.Target,
					Payload: maps.Clone(template.Payload),
					As:      template.As,
					Await:   slices.Clone(template.Await),
				}
				if payload == nil {
					routes = append(routes, route)
					continue
				}
				if value, exists := payload["as"]; exists {
					as, err := objects.RequireValue[string](value)
					if err != nil {
						return nil, fmt.Errorf("map routes input %q as: %w", "routes", err)
					}
					route.As = as
				}
				if value, exists := payload["await"]; exists {
					await, err := objects.RequireValue[[]string](value)
					if err != nil {
						return nil, fmt.Errorf("map routes input %q await: %w", "routes", err)
					}
					route.Await = await
				}
				var routePayload map[string]*objects.Value
				if value, exists := payload["payload"]; exists {
					routePayload, err = objects.RequireValue[map[string]*objects.Value](value)
					if err != nil {
						return nil, fmt.Errorf("map routes input %q payload: %w", "routes", err)
					}
				} else {
					routePayload = maps.Clone(payload)
					delete(routePayload, "as")
					delete(routePayload, "await")
					delete(routePayload, "target")
				}
				if len(routePayload) > 0 {
					if route.Payload == nil {
						route.Payload = map[string]*objects.Value{}
					}
					maps.Copy(route.Payload, routePayload)
				}
				routes = append(routes, route)
			}
		}
	}
	if !matched {
		return graph.CloneRoutes(r.Branches["_"]), nil
	}
	return routes, nil
}
