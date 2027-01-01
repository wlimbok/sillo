package ai

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/ai/tools"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
)

func namedToolDef(ctx context.Context, node, name string, definition spec.ToolDef) (map[string]*objects.Value, error) {
	if name == "" {
		sp := graph.GetSpirit(ctx)
		if sp == nil {
			return nil, fmt.Errorf("%s requires name outside runtime", node)
		}
		name = sp.NodeName()
	}
	definition.Name = name
	return map[string]*objects.Value{"toolDef": objects.NewValue(definition)}, nil
}

// TavilySearchToolDef 返回 Tavily 搜索工具的 toolDef，描述 query 和 topic。
// TavilySearchToolDef returns the Tavily search toolDef, describing query and topic.
//
// name 是 config，不是输入。name 为空时用节点名，这样图上不需要再接一条常量。
// name is config, not an input. An empty name uses the node name, so the graph does not need an extra constant.
//
// 它不执行搜索，只提供定义。
// It does not run a search. It only provides the definition.
//
// 可配合 TavilySearch 使用。
// Can be used with TavilySearch.
type TavilySearchToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node TavilySearchToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	return namedToolDef(ctx, "TavilySearchToolDef", node.Name, tools.TavilySearch{}.Def())
}

// TavilySearch 读取 arguments 里的 query 和 topic，交给 Tavily 搜索，把命中列表作为一段 JSON 数组放进 parts。搜索失败时，这段文本是错误。
// TavilySearch reads query and topic from arguments, sends them to Tavily search, and puts the hits in parts as one JSON array. A failed search leaves that text as the error.
//
// apiKey 和 arguments 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 空的 apiKey 也会被放进请求，通常会得到鉴权失败。
// apiKey and arguments are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. An empty apiKey is still placed on the request and usually fails authentication.
//
// 这是真实的网络调用。arguments 必须是包含 query 的 JSON 字符串。
// This is a real network call. arguments must be a JSON string that contains query.
//
// 可配合 TavilySearchToolDef 使用。
// Can be used with TavilySearchToolDef.
type TavilySearch struct {
	ApiKey    string `json:"apiKey,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

func (node TavilySearch) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"apiKey":    objects.NewValue(node.ApiKey),
		"arguments": objects.NewValue(node.Arguments),
	})
	apiKey, err := validation.InputOrZero[string](input, "apiKey")
	if err != nil {
		return nil, err
	}
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(tools.TavilySearch{ApiKey: apiKey}.Call(ctx, arguments))}, nil
}

// WebFetchToolDef 返回读取网页的 toolDef。参数是对象，url 是要读取的地址。
// WebFetchToolDef returns the toolDef that fetches a web page. The argument is an object, and url is the address to read.
//
// name 是 config，不是输入。name 为空时用节点名。
// name is config, not an input. An empty name uses the node name.
//
// 它不发出请求，只提供定义。
// It does not perform the request. It only provides the definition.
//
// 可配合 WebFetch 使用。
// Can be used with WebFetch.
type WebFetchToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node WebFetchToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	return namedToolDef(ctx, "WebFetchToolDef", node.Name, tools.WebFetch{}.Def())
}

// WebFetch 以 GET 读取 arguments 里的 url，把状态码和响应正文作为一段文本放进 parts。
// WebFetch reads the url in arguments with GET and returns the status code and response body as one text part in parts.
//
// arguments 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// arguments is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// arguments 是工具参数 JSON，必须含有字符串字段 url。缺字段、类型不对、不是 JSON、空白 url 和网络错误都写在返回文本里，不成为节点错误。文本第一行是状态码，后面是正文。HTTP 错误状态码仍是这段文本，不是失败。它不重试。
// arguments is the tool-argument JSON and must contain a string field url. A missing field, a wrong type, invalid JSON, a blank url, and a network error are written into the returned text and are not a node error. The first line of the text is the status code, and the body follows. An HTTP error status stays in that text and is not a failure. It does not retry.
//
// 可配合 WebFetchToolDef 使用。
// Can be used with WebFetchToolDef.
type WebFetch struct {
	Arguments string `json:"arguments,omitempty"`
}

func (node WebFetch) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"arguments": objects.NewValue(node.Arguments),
	})
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(tools.WebFetch{}.Call(ctx, arguments))}, nil
}

// ReadFileToolDef 返回读取工作区文件的 toolDef。参数是 file_path，文本还可以带 offset 和 limit，PDF 用 pages。
// ReadFileToolDef returns the toolDef that reads a workspace file. The argument is file_path. Text may also set offset and limit. PDFs use pages.
//
// name 是 config，不是输入。name 为空时用节点名。
// name is config, not an input. An empty name uses the node name.
//
// 它不读文件，只提供定义。
// It does not read a file. It only provides the definition.
//
// 可配合 ReadFile 使用。
// Can be used with ReadFile.
type ReadFileToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node ReadFileToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	return namedToolDef(ctx, "ReadFileToolDef", node.Name, tools.ReadFile{}.Def())
}

// ReadFile 读取文件，把结果放进 parts。Roots 是允许的目录。为空时不限制路径。路径必须落在其中一个目录里。工具说明不写这个限制。
// ReadFile reads a file and returns the result in parts. Roots lists the allowed directories. An empty list does not restrict paths. A path must stay inside one of them. The tool description does not state this limit.
//
// arguments 和 roots 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// arguments and roots are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// arguments 是工具参数 JSON。file_path 必须是绝对路径。文本用 offset 和 limit，PDF 用 pages。失败写在返回文本里，不成为节点错误。它不重试。
// arguments is the tool-argument JSON. file_path must be absolute. Text uses offset and limit. PDFs use pages. A failure is written into the returned text and is not a node error. It does not retry.
//
// 可配合 ReadFileToolDef 使用。
// Can be used with ReadFileToolDef.
type ReadFile struct {
	Arguments string   `json:"arguments,omitempty"`
	Roots     []string `json:"roots,omitempty"`
}

func (node ReadFile) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	roots := node.Roots
	if roots == nil {
		roots = []string{}
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"arguments": objects.NewValue(node.Arguments),
		"roots":     objects.NewValue(roots),
	})
	roots, err := validation.InputOrZero[[]string](input, "roots")
	if err != nil {
		return nil, err
	}
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(tools.ReadFile{Roots: roots}.Call(ctx, arguments))}, nil
}

// WriteFileToolDef 返回创建或完整替换工作区文件的 toolDef。参数是 file_path 和 content。
// WriteFileToolDef returns the toolDef that creates or fully replaces a workspace file. The arguments are file_path and content.
//
// name 是 config，不是输入。name 为空时用节点名。
// name is config, not an input. An empty name uses the node name.
//
// 它不写文件，只提供定义。
// It does not write a file. It only provides the definition.
//
// 可配合 WriteFile 使用。
// Can be used with WriteFile.
type WriteFileToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node WriteFileToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	return namedToolDef(ctx, "WriteFileToolDef", node.Name, tools.WriteFile{}.Def())
}

// WriteFile 创建或完整替换文件，把结果放进 parts。Roots 是允许的目录。为空时不限制路径。路径必须落在其中一个目录里。工具说明不写这个限制。
// WriteFile creates or fully replaces a file and returns the result in parts. Roots lists the allowed directories. An empty list does not restrict paths. A path must stay inside one of them. The tool description does not state this limit.
//
// arguments 和 roots 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// arguments and roots are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// arguments 是工具参数 JSON。file_path 必须是绝对路径。缺少的父目录会创建。失败写在返回文本里，不成为节点错误。它不重试。
// arguments is the tool-argument JSON. file_path must be absolute. Missing parent directories are created. A failure is written into the returned text and is not a node error. It does not retry.
//
// 可配合 WriteFileToolDef 使用。
// Can be used with WriteFileToolDef.
type WriteFile struct {
	Arguments string   `json:"arguments,omitempty"`
	Roots     []string `json:"roots,omitempty"`
}

func (node WriteFile) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	roots := node.Roots
	if roots == nil {
		roots = []string{}
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"arguments": objects.NewValue(node.Arguments),
		"roots":     objects.NewValue(roots),
	})
	roots, err := validation.InputOrZero[[]string](input, "roots")
	if err != nil {
		return nil, err
	}
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(tools.WriteFile{Roots: roots}.Call(ctx, arguments))}, nil
}

// EditFileToolDef 返回精确替换工作区文件文本的 toolDef。参数是 file_path、old_string 和 new_string，可以带 replace_all。
// EditFileToolDef returns the toolDef that replaces exact text in a workspace file. The arguments are file_path, old_string, and new_string, with optional replace_all.
//
// name 是 config，不是输入。name 为空时用节点名。
// name is config, not an input. An empty name uses the node name.
//
// 它不改文件，只提供定义。
// It does not change a file. It only provides the definition.
//
// 可配合 EditFile 使用。
// Can be used with EditFile.
type EditFileToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node EditFileToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	return namedToolDef(ctx, "EditFileToolDef", node.Name, tools.EditFile{}.Def())
}

// EditFile 替换现有文本文件的一段原文，把结果放进 parts。Roots 是允许的目录。为空时不限制路径。路径必须落在其中一个目录里。工具说明不写这个限制。
// EditFile replaces a span in an existing text file and returns the result in parts. Roots lists the allowed directories. An empty list does not restrict paths. A path must stay inside one of them. The tool description does not state this limit.
//
// arguments 和 roots 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// arguments and roots are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// arguments 是工具参数 JSON。old_string 必须和文件里的文本完全一致。replace_all 为 false 时必须恰好出现一次，否则失败且文件不变。失败写在返回文本里，不成为节点错误。它不重试。
// arguments is the tool-argument JSON. old_string must match the file exactly. When replace_all is false it must occur exactly once, or the call fails and the file stays unchanged. A failure is written into the returned text and is not a node error. It does not retry.
//
// 可配合 EditFileToolDef 使用。
// Can be used with EditFileToolDef.
type EditFile struct {
	Arguments string   `json:"arguments,omitempty"`
	Roots     []string `json:"roots,omitempty"`
}

func (node EditFile) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	roots := node.Roots
	if roots == nil {
		roots = []string{}
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"arguments": objects.NewValue(node.Arguments),
		"roots":     objects.NewValue(roots),
	})
	roots, err := validation.InputOrZero[[]string](input, "roots")
	if err != nil {
		return nil, err
	}
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(tools.EditFile{Roots: roots}.Call(ctx, arguments))}, nil
}

// LocalBashToolDef 返回执行一条 bash 命令的 toolDef。参数是 command，可以带 timeout 和 run_in_background。
// LocalBashToolDef returns the toolDef that runs one bash command. The argument is command, with optional timeout and run_in_background.
//
// name 是 config，不是输入。name 为空时用节点名。
// name is config, not an input. An empty name uses the node name.
//
// 它不执行命令，只提供定义。
// It does not run a command. It only provides the definition.
//
// 可配合 LocalBash 使用。
// Can be used with LocalBash.
type LocalBashToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node LocalBashToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	return namedToolDef(ctx, "LocalBashToolDef", node.Name, tools.LocalBash{}.Def())
}

// LocalBash 执行 bash -c，把命令输出放进 parts。Dir 是启动目录。为空时从进程工作目录启动。每次调用都不保留上一次的工作目录。Dir 不限制路径。
// LocalBash runs bash -c and returns the command output in parts. Dir is the start directory. An empty Dir starts in the process working directory. Each call does not keep the previous working directory. Dir does not restrict paths.
//
// arguments 和 dir 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// arguments and dir are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// arguments 是工具参数 JSON。timeout 是毫秒，不传或不是正数就不限时。结果是一段文本：exit:<code>、stdout:<内容>、stderr:<内容>。每个标签单独起一行，内容紧跟冒号。0 和非零退出码都写在这段文本里。取消或超时会杀掉命令及其子进程。失败写在返回文本里，不成为节点错误。它不重试，也不是 sandbox。Windows 上同样是 bash -c，PATH 里需要有 bash.exe。
// arguments is the tool-argument JSON. timeout is milliseconds. Omitting it or passing a non-positive value does not apply a time limit. The result is one text: exit:<code>, stdout:<bytes>, and stderr:<bytes>. Each label starts a line and the bytes follow the colon. Both 0 and a non-zero exit stay in that text. Cancel or timeout kills the command and its child processes. A failure is written into the returned text and is not a node error. It does not retry, and it is not a sandbox. Windows runs the same bash -c and needs bash.exe on PATH.
//
// 可配合 LocalBashToolDef 使用。
// Can be used with LocalBashToolDef.
type LocalBash struct {
	Arguments string `json:"arguments,omitempty"`
	Dir       string `json:"dir,omitempty"`
}

func (node LocalBash) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"arguments": objects.NewValue(node.Arguments),
		"dir":       objects.NewValue(node.Dir),
	})
	dir, err := validation.InputOrZero[string](input, "dir")
	if err != nil {
		return nil, err
	}
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(tools.LocalBash{Dir: dir}.Call(ctx, arguments))}, nil
}

// SkillToolDef 返回按名字加载 skill 的 toolDef。参数是 name。
// SkillToolDef returns the toolDef that loads a skill by name. The argument is name.
//
// name 是 config，不是输入。name 为空时用节点名。
// name is config, not an input. An empty name uses the node name.
//
// 它不读 skill，只提供定义。工具说明里没有目录。
// It does not read a skill. It only provides the definition. The tool description has no catalog.
//
// 可配合 Skill 使用。
// Can be used with Skill.
type SkillToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node SkillToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	return namedToolDef(ctx, "SkillToolDef", node.Name, tools.Skill{}.Def())
}

// Skill 按名字加载 skill，把结果放进 parts。Roots 是存放 skill 的根目录。每个目录下的每个子目录是一份 skill。空字符串的根目录由工具跳过。
// Skill loads a skill by name and returns the result in parts. Roots lists root directories that contain skills. Each subdirectory of each root is one skill. The tool skips an empty root.
//
// arguments 和 roots 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// arguments and roots are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// arguments 是工具参数 JSON，字段 name 是要加载的名字。结果第一行是 Base directory for this skill: 加上目录路径，后面是 SKILL.md 去掉 frontmatter 的正文。失败写在返回文本里，不成为节点错误。它不重试。
// arguments is the tool-argument JSON. Its name field is the skill to load. The first line is "Base directory for this skill: " followed by the directory path, then the SKILL.md body without its frontmatter. A failure is written into the returned text and is not a node error. It does not retry.
//
// 可配合 SkillToolDef 使用。
// Can be used with SkillToolDef.
type Skill struct {
	Arguments string   `json:"arguments,omitempty"`
	Roots     []string `json:"roots,omitempty"`
}

func (node Skill) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	roots := node.Roots
	if roots == nil {
		roots = []string{}
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"arguments": objects.NewValue(node.Arguments),
		"roots":     objects.NewValue(roots),
	})
	roots, err := validation.InputOrZero[[]string](input, "roots")
	if err != nil {
		return nil, err
	}
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(tools.Skill{Roots: roots}.Call(ctx, arguments))}, nil
}

// SkillCatalog 读取根目录下的 skill 目录，输出目录文本。Roots 是存放 skill 的根目录。每个子目录是一份 skill，名字是子目录名。空字符串的根目录由工具跳过。description 为空的不出现。一份都没有时 catalog 是空字符串。
// SkillCatalog reads the skill catalog under the root directories and outputs that text. Roots lists root directories that contain skills. Each subdirectory is one skill, and its name is the directory name. The tool skips an empty root. A skill with an empty description is absent. No skills leaves catalog empty.
//
// roots 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// roots is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
type SkillCatalog struct {
	Roots []string `json:"roots,omitempty"`
}

func (node SkillCatalog) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	roots := node.Roots
	if roots == nil {
		roots = []string{}
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"roots": objects.NewValue(roots),
	})
	roots, err := validation.InputOrZero[[]string](input, "roots")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"catalog": objects.NewValue(tools.Skill{Roots: roots}.Prompt())}, nil
}
