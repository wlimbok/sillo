package tools

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/ai/skill"
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/internal/jsonschema"
)

// Skill 把 skill 暴露成工具。Roots 交给 skill.Reader。Def 和 Call 只处理工具参数和文本结果。
// Skill exposes skills as a tool. Roots are passed to skill.Reader. Def and Call only handle tool arguments and the text result.
//
// Call 的参数不合法、name 为空、没有这个 skill，或读取失败时，结果是一段文本错误。
// Invalid arguments, an empty name, an unknown skill, or a failed read is one text error.
type Skill struct {
	Roots []string
}

// Prompt 返回这批 skill 的目录。
// Prompt returns the catalog of these skills.
func (tool Skill) Prompt() string {
	return skill.Reader{Roots: tool.Roots}.Catalog()
}

func (tool Skill) Def() spec.ToolDef {
	return spec.ToolDef{
		Name:        "skill",
		Description: "Load a skill by name. The first line of the result is \"Base directory for this skill: \" followed by that skill's directory path, then its SKILL.md body. Read files inside that directory by their paths. Do not assume their contents.",
		InputSchema: jsonschema.Object("", map[string]jsonschema.Value{
			"name": jsonschema.String("skill name").Value(),
		}).WithRequired([]string{"name"}).WithAdditionalBool(false).Value(),
	}
}

func (tool Skill) Call(ctx context.Context, input string) []spec.Part {
	var args struct {
		Name string `json:"name"`
	}
	if err := decodeToolArgs(input, &args); err != nil {
		return toolError(err)
	}
	if args.Name == "" {
		return toolError(fmt.Errorf("name is required"))
	}
	text, err := skill.Reader{Roots: tool.Roots}.Read(args.Name)
	if err != nil {
		return toolError(err)
	}
	return []spec.Part{{Type: spec.TextMessage, Content: text}}
}
