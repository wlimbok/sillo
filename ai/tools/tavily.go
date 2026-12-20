package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/ai/tavily"
	"github.com/wlimbok/sillo/internal/jsonschema"
)

// TavilySearch 把 Tavily 搜索暴露成工具。ApiKey 交给 tavily.Client。Def 和 Call 只处理工具参数和文本结果。
// TavilySearch exposes Tavily search as a tool. ApiKey is passed to tavily.Client. Def and Call only handle tool arguments and the text result.
//
// Call 的参数不合法、query 为空或搜索失败时，结果是一段文本错误。
// Invalid arguments, an empty query, or a failed search is one text error.
type TavilySearch struct {
	ApiKey string
}

func (TavilySearch) Def() spec.ToolDef {
	return spec.ToolDef{
		Name:        "tavilySearch",
		Description: "Search with Tavily. The result text is a JSON array of hits.",
		InputSchema: jsonschema.Object(
			"",
			map[string]jsonschema.Value{
				"query": jsonschema.String(
					"Search query",
				).Value(),
				"topic": jsonschema.String(
					"general covers a broad range of sources. news is for current events. finance is for markets. Defaults to general.",
				).WithEnum([]string{"general", "news", "finance"}).WithDefault("general").Value(),
			},
		).WithRequired([]string{"query"}).WithAdditionalBool(false).Value(),
	}
}

func (tool TavilySearch) Call(ctx context.Context, input string) []spec.Part {
	var args struct {
		Query string `json:"query"`
		Topic string `json:"topic"`
	}
	if err := decodeToolArgs(input, &args); err != nil {
		return toolError(err)
	}
	if args.Query == "" {
		return toolError(fmt.Errorf("query is required"))
	}
	results, err := (tavily.Client{ApiKey: tool.ApiKey}).Search(ctx, args.Query, args.Topic)
	if err != nil {
		return toolError(err)
	}
	encoded, err := json.Marshal(results)
	if err != nil {
		return toolError(err)
	}
	return textResult(string(encoded))
}
