package ai

import (
	"context"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/internal/objects"
)

// SpawnAgentToolDef 返回启动子 agent 的 toolDef。name 和 task 必填。messages 每项是 role 和 parts。allowedTools 里的每个名字都从调用方当前已有的工具里选。
// SpawnAgentToolDef returns the toolDef that starts a worker agent. name and task are required. Each message is a role plus parts. Every allowedTools name is chosen from the tools the caller already has.
//
// tool name 是 config，不是输入。name 为空时用节点名，这样图上不需要再接一条常量。
// The tool name is config, not an input. An empty name uses the node name, so the graph does not need an extra constant.
//
// 它不启动子 agent，只提供定义。
// It does not start a worker agent. It only provides the definition.
type SpawnAgentToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node SpawnAgentToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	part := jsonschema.Object(
		"One piece of a turn. A text piece uses type text and puts the text in content. A tool call uses type toolCall and fills toolCall.",
		map[string]jsonschema.Value{
			"type": jsonschema.String("Part type").WithEnum([]string{
				spec.TextMessage, spec.ToolCallMessage, spec.ImageMessage, spec.AudioMessage, spec.VideoMessage, spec.FileMessage,
			}).Value(),
			"content": jsonschema.String("Text of this part. Use an empty string when the part is only a tool call.").Value(),
			"toolCall": jsonschema.Object(
				"The tool call this part makes or answers",
				map[string]jsonschema.Value{
					"id":        jsonschema.String("Call id").Value(),
					"name":      jsonschema.String("Tool name").Value(),
					"arguments": jsonschema.String("JSON object encoded as a string").Value(),
				},
			).WithRequired([]string{"name", "arguments"}).WithAdditionalBool(false).Value(),
		},
	).WithRequired([]string{"type", "content"}).WithAdditionalBool(false).Value()
	message := jsonschema.Object(
		"One turn. The text lives only in parts, not on this object.",
		map[string]jsonschema.Value{
			"id": jsonschema.String("Optional message id").Value(),
			"role": jsonschema.String("Who spoke").WithEnum([]string{
				spec.RoleUser, spec.RoleAssistant, spec.RoleSystem, spec.RoleDeveloper, spec.RoleTool,
			}).Value(),
			"parts": jsonschema.Array("Pieces of this turn, in order", part).WithMinItems(1).Value(),
		},
	).WithRequired([]string{"role", "parts"}).WithAdditionalBool(false).Value()
	return namedToolDef(ctx, "SpawnAgentToolDef", node.Name, spec.ToolDef{
		Description: "Start a worker agent. name and task are required. It sees only the messages you pass, then runs on its own. task says what the worker is doing and is shown to the agents that can see it.",
		InputSchema: jsonschema.Object(
			"A worker agent request",
			map[string]jsonschema.Value{
				"name": jsonschema.String("Unique name for the worker agent").Value(),
				"task": jsonschema.String("What the worker is doing").Value(),
				"messages": jsonschema.Array(
					"The worker's whole conversation, not a delta of yours.",
					message,
				).WithMinItems(1).Value(),
				"allowedTools": jsonschema.Array(
					"Tool names the worker may call. Copy each name from the tools available to you in this request. Do not invent a name. Omit this field to leave the worker unfiltered. An empty array gives the worker no tools.",
					jsonschema.String("One tool name from your current tool list").Value(),
				).Value(),
			},
		).WithRequired([]string{"name", "task", "messages"}).WithAdditionalBool(false).Value(),
	})
}
