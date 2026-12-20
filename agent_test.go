//go:build manual
// +build manual

package sillo_test

import (
	"github.com/wlimbok/sillo"
	"github.com/wlimbok/sillo/ai/llms"
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/ai/tools"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"

	"log"
	"os"
	"testing"
)

func Test(t *testing.T) {
	tavilyKey := os.Getenv("TAVILY_API_KEY")
	openAIKey := os.Getenv("OPENAI_API_KEY")
	if tavilyKey == "" || openAIKey == "" {
		t.Skip("TAVILY_API_KEY and OPENAI_API_KEY are required")
	}
	tool := tools.TavilySearch{ApiKey: tavilyKey}
	bot, err := sillo.NewAgent(sillo.AgentConfig{
		LLM: func() spec.LLM {
			return llms.OpenAI{
				ApiKey: openAIKey,
			}.WithModel("gpt-4o").WithTools([]spec.ToolDef{tool.Def()})
		},
		FunctionTools: func() map[string]spec.Tool { return map[string]spec.Tool{tool.Def().Name: tool} },
	})
	if err != nil {
		t.Fatal(err)
	}
	ep := bot.Launch(graph.Config{
		Input: map[string]*objects.Value{
			"messages": objects.NewValue([]spec.Message{{
				Role: spec.RoleUser,
				Parts: []spec.Part{{
					Type:    spec.TextMessage,
					Content: "search who is lili",
				}},
			}}),
		},
	})
	ep.Range(func(e graph.Event) {
		t.Log(e)
	})
}
func Test2(t *testing.T) {
	m := spec.Message{
		Role: spec.RoleUser,
		Parts: []spec.Part{{
			Type:    spec.TextMessage,
			Content: "hello",
		}},
	}
	mm := objects.NewValue(m)
	log.Println(m, mm, objects.ValueTo[spec.Message](mm))
}
