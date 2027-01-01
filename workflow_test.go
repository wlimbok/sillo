package sillo_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo"
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/objects"
	"github.com/wlimbok/sillo/storer"
)

type reusableAgentLLM struct {
	tools    map[string]spec.Tool
	toolDefs []spec.ToolDef
	call     func(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, error)
	count    atomic.Int64
	prompt   string
}

func (llm *reusableAgentLLM) Tools() []spec.ToolDef {
	return append([]spec.ToolDef(nil), llm.toolDefs...)
}

func (llm *reusableAgentLLM) WithTools(tools []spec.ToolDef) spec.LLM {
	llm.toolDefs = append([]spec.ToolDef(nil), tools...)
	return llm
}

func (llm *reusableAgentLLM) WithPrompt(prompt string) spec.LLM {
	llm.prompt = prompt
	return llm
}

func (llm *reusableAgentLLM) WithModel(string) spec.LLM { return llm }

func (llm *reusableAgentLLM) WithStream(bool) spec.LLM { return llm }

func (llm *reusableAgentLLM) WithFormat(jsonschema.Value) spec.LLM { return llm }

func (llm *reusableAgentLLM) WithMaxTokens(*int) spec.LLM { return llm }

func (llm *reusableAgentLLM) WithTopP(*float64) spec.LLM { return llm }

func (llm *reusableAgentLLM) WithTemperature(*float64) spec.LLM { return llm }

func (llm *reusableAgentLLM) WithThinking(string) spec.LLM { return llm }

func (llm *reusableAgentLLM) Prompt() string { return llm.prompt }

func (llm *reusableAgentLLM) Model() string { return "" }

func (llm *reusableAgentLLM) Stream() bool { return false }

func (llm *reusableAgentLLM) Format() jsonschema.Value { return nil }

func (llm *reusableAgentLLM) MaxTokens() *int { return nil }

func (llm *reusableAgentLLM) TopP() *float64 { return nil }

func (llm *reusableAgentLLM) Temperature() *float64 { return nil }

func (llm *reusableAgentLLM) Thinking() string { return "" }

func (llm *reusableAgentLLM) Call(ctx context.Context, messages []spec.Message, emitter spec.StreamEmitter) (spec.Message, spec.Usage, map[string]any, error) {
	llm.count.Add(1)
	message, err := llm.call(ctx, append([]spec.Message{}, messages...), emitter)
	return message, spec.Usage{}, nil, err
}

type reusableAgentTool struct {
	name  string
	calls atomic.Int64
}

func (tool *reusableAgentTool) Name() string { return tool.name }
func (tool *reusableAgentTool) Def() spec.ToolDef {
	return spec.ToolDef{Name: tool.name, Description: "test tool"}
}
func (tool *reusableAgentTool) Call(context.Context, string) []spec.Part {
	tool.calls.Add(1)
	return []spec.Part{{Type: spec.TextMessage, Content: "tool result"}}
}

func TestNewAgentValidatesLLM(t *testing.T) {
	if _, err := sillo.NewAgent(sillo.AgentConfig{}); err == nil || !strings.Contains(err.Error(), "requires LLM") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNewAgentLoopPromiseFailureReturnsError(t *testing.T) {
	failed := &reusableAgentLLM{}
	failed.call = func(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, error) {
		return spec.Message{}, fmt.Errorf("model failed")
	}
	failedGraph, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return failed }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	failedStatus, failedOutput := runAgentOutput(t, failedGraph)
	if failedStatus != graph.RuntimeStatusCompleted || failedOutput["message"] != nil || !strings.Contains(objects.ValueTo[string](failedOutput["error"]), "model failed") {
		t.Fatalf("failed loop status=%s output=%#v", failedStatus, failedOutput)
	}

	succeeded := &reusableAgentLLM{}
	succeeded.call = func(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, error) {
		return agentText("final", "done"), nil
	}
	succeededGraph, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return succeeded }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	succeededStatus, succeededOutput := runAgentOutput(t, succeededGraph)
	message := objects.ValueTo[spec.Message](succeededOutput["message"])
	if succeededStatus != graph.RuntimeStatusCompleted || message.Parts[0].Content != "done" || succeededOutput["error"] != nil {
		t.Fatalf("completed loop status=%s output=%#v", succeededStatus, succeededOutput)
	}
}

func runAgentOutput(t *testing.T, g *graph.Graph) (string, map[string]*objects.Value) {
	t.Helper()
	var status string
	var output map[string]*objects.Value
	if err := g.Launch(graph.Config{Input: map[string]*objects.Value{
		"messages": objects.NewValue([]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}}),
	}}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run agent: %v", err)
	}
	return status, output
}

func TestNewAgentJoinsPromptAndPwd(t *testing.T) {
	llm := &reusableAgentLLM{prompt: "Stay brief."}
	llm.call = func(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, error) {
		return agentText("final", "done"), nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, _, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}}, map[string]*objects.Value{"pwd": objects.NewValue("/work/app")})
	if status != graph.RuntimeStatusCompleted || llm.prompt != "Stay brief.\n\nWorking directory: /work/app\n\n\n\nRunning agents\nYou are mainAgent. Task: \nParent: none\nSiblings: none\nChildren: none\n" {
		t.Fatalf("status=%q prompt=%q", status, llm.prompt)
	}
}

func TestNewAgentUsesProcessDirWhenPwdEmpty(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	wd, err := filepath.Abs("")
	if err != nil {
		t.Fatal(err)
	}
	var prompt string
	var result string
	llm := &reusableAgentLLM{prompt: "Stay brief."}
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		if prompt == "" {
			prompt = llm.prompt
		}
		for _, message := range messages {
			if message.Role != spec.RoleTool {
				continue
			}
			for _, part := range message.Parts {
				if part.ToolCall.Name == "localBash" {
					result = part.Content
					return agentText("final", "done"), nil
				}
			}
		}
		return spec.Message{
			Id: "pwd-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "pwd-call", Name: "localBash", Arguments: `{"command":"pwd -P"}`},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, _, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}})
	wantPrompt := "Stay brief.\n\nWorking directory: " + wd + "\n\n\n\nRunning agents\nYou are mainAgent. Task: \nParent: none\nSiblings: none\nChildren: none\n"
	if status != graph.RuntimeStatusCompleted || prompt != wantPrompt || !strings.Contains(result, wd) {
		t.Fatalf("status=%q prompt=%q result=%q", status, prompt, result)
	}
}

func TestNewAgentUsesSkillCatalogAndTool(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "lookup")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: lookup\ndescription: Look up a record\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var result string
	var prompt string
	llm := &reusableAgentLLM{prompt: "Stay brief."}
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		if prompt == "" {
			prompt = llm.prompt
		}
		for _, message := range messages {
			if message.Role != spec.RoleTool {
				continue
			}
			for _, part := range message.Parts {
				if part.ToolCall.Name == "skill" {
					result = part.Content
					return agentText("final", "done"), nil
				}
			}
		}
		return spec.Message{
			Id: "skill-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "skill-call", Name: "skill", Arguments: `{"name":"lookup"}`},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{
		LLM:        func() spec.LLM { return llm },
		SkillRoots: []string{root},
	})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, _, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}}, map[string]*objects.Value{"pwd": objects.NewValue("/work/app")})
	wantPrompt := "Stay brief.\n\nWorking directory: /work/app\n\nSkills:\nlookup: Look up a record\n\nRunning agents\nYou are mainAgent. Task: \nParent: none\nSiblings: none\nChildren: none\n"
	if status != graph.RuntimeStatusCompleted || prompt != wantPrompt || !strings.Contains(result, "Base directory for this skill: "+dir) || !strings.Contains(result, "body") {
		t.Fatalf("status=%q prompt=%q result=%q", status, prompt, result)
	}
}

func TestNewAgentAppendsMailboxMessagesBeforeNextTurn(t *testing.T) {
	tool := &mailboxMessageTool{name: "normal"}
	var sawUser atomic.Bool
	llm := &reusableAgentLLM{tools: map[string]spec.Tool{tool.Name(): tool}}
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		if hasAgentToolResult(messages, tool.Name(), "tool result") {
			for _, message := range messages {
				if message.Id == "live-user" && message.Role == spec.RoleUser && len(message.Parts) == 1 && message.Parts[0].Content == "while you work" {
					sawUser.Store(true)
				}
			}
			return agentText("final", "done"), nil
		}
		return spec.Message{
			Id: "call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "call", Name: tool.Name(), Arguments: `{}`},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }, FunctionTools: func() map[string]spec.Tool { return llm.tools }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, output, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "run tool"}}}})
	if status != graph.RuntimeStatusCompleted || !sawUser.Load() || output.Parts[0].Content != "done" {
		t.Fatalf("mailbox message was not appended: status=%q saw=%v output=%#v", status, sawUser.Load(), output)
	}
}

func TestNewAgentAppendsMailboxMessagesBeforeFinalOutput(t *testing.T) {
	var sawUser atomic.Bool
	llm := &reusableAgentLLM{}
	llm.call = func(ctx context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		for _, message := range messages {
			if message.Id == "live-user" && message.Role == spec.RoleUser && len(message.Parts) == 1 && message.Parts[0].Content == "while you answer" {
				sawUser.Store(true)
				return agentText("final", "acknowledged"), nil
			}
		}
		sp := graph.GetSpirit(ctx)
		if err := sp.PostMail("", sp.FrameInfo().Id, graph.Mail{
			Type: "message",
			Body: map[string]*objects.Value{
				"message": objects.NewValue(spec.Message{
					Id: "live-user", Role: spec.RoleUser,
					Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "while you answer"}},
				}),
			},
		}); err != nil {
			return spec.Message{}, err
		}
		return agentText("intermediate-final", "stale answer"), nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, output, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "answer"}}}})
	if status != graph.RuntimeStatusCompleted || !sawUser.Load() || llm.count.Load() != 2 || output.Parts[0].Content != "acknowledged" {
		t.Fatalf("final mail was not consumed: status=%q saw=%v llm=%d output=%#v", status, sawUser.Load(), llm.count.Load(), output)
	}
}

type mailboxMessageTool struct {
	name  string
	calls atomic.Int64
}

func (tool *mailboxMessageTool) Name() string { return tool.name }
func (tool *mailboxMessageTool) Def() spec.ToolDef {
	return spec.ToolDef{Name: tool.name, Description: "test tool"}
}
func (tool *mailboxMessageTool) Call(ctx context.Context, _ string) []spec.Part {
	tool.calls.Add(1)
	sp := graph.GetSpirit(ctx)
	frames, err := sp.Frames("")
	if err != nil {
		panic(err)
	}
	parent := ""
	for _, frame := range frames {
		if frame.Id == sp.FrameInfo().Id {
			parent = frame.ParentId
			break
		}
	}
	if err := sp.PostMail("", parent, graph.Mail{
		Type: "message",
		Body: map[string]*objects.Value{
			"message": objects.NewValue(spec.Message{
				Id: "live-user", Role: spec.RoleUser,
				Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "while you work"}},
			}),
		},
	}); err != nil {
		panic(err)
	}
	return []spec.Part{{Type: spec.TextMessage, Content: "tool result"}}
}

func TestNewAgentRunsFunctionTool(t *testing.T) {
	normal := &reusableAgentTool{name: "normal"}
	llm := newToolLoopLLM(normal)
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }, FunctionTools: func() map[string]spec.Tool { return llm.tools }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, output, frameDocks := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "run tool"}}}})
	if status != graph.RuntimeStatusCompleted || normal.calls.Load() != 1 || llm.count.Load() != 2 {
		t.Fatalf("unexpected agent result: status=%q tool=%d llm=%d", status, normal.calls.Load(), llm.count.Load())
	}
	assertAgentToolNames(t, llm.toolDefs, "normal", "askUserQuestions", "editFile", "localBash", "readFile", "sendAgent", "skill", "tavilySearch", "spawnAgent", "webFetch", "writeFile")
	if !slices.Contains(frameDocks, "loop") {
		t.Fatalf("agent did not run in loop island: %#v", frameDocks)
	}
	assertCompletedAgentMessage(t, output)
}

func TestNewAgentReadsToolsGetterAtCall(t *testing.T) {
	llm := &reusableAgentLLM{}
	llm.call = func(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, error) {
		return agentText("final", "done"), nil
	}
	tools := map[string]spec.Tool{}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }, FunctionTools: func() map[string]spec.Tool { return tools }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	tools["normal"] = &reusableAgentTool{name: "normal"}
	status, _, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	assertAgentToolNames(t, llm.toolDefs, "normal", "askUserQuestions", "editFile", "localBash", "readFile", "sendAgent", "skill", "tavilySearch", "spawnAgent", "webFetch", "writeFile")
}

func TestNewAgentRunsSpawnAgent(t *testing.T) {
	llm := &reusableAgentLLM{}
	var childNamed atomic.Bool
	var mainNamed atomic.Bool
	llm.call = func(ctx context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		sp := graph.GetSpirit(ctx)
		mainNamed.Store(sp != nil && sp.FrameInfo().Name == "mainAgent")
		if len(messages) == 1 && len(messages[0].Parts) > 0 && messages[0].Parts[0].Content == "child task" {
			sp := graph.GetSpirit(ctx)
			childNamed.Store(sp != nil && sp.FrameInfo().Name == "worker")
			return agentText("child", "child done"), nil
		}
		if hasAgentUserText(messages, "child done") {
			return agentText("final", "done"), nil
		}
		if hasAgentToolResult(messages, "spawnAgent", "task started: task:spawn-call") {
			return agentText("wait", "waiting"), nil
		}
		return spec.Message{
			Id: "spawn-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "spawn-call", Name: "spawnAgent", Arguments: `{"name":"worker","messages":[{"id":"child-user","role":"user","parts":[{"type":"text","status":0,"content":"child task"}]}]}`},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, output, frameDocks := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "run spawn"}}}}, map[string]*objects.Value{"name": objects.NewValue("userChosen")})
	if status != graph.RuntimeStatusCompleted || llm.count.Load() != 4 || !mainNamed.Load() || !childNamed.Load() {
		t.Fatalf("unexpected spawn agent result: status=%q llm=%d output=%#v", status, llm.count.Load(), output)
	}
	assertAgentToolNames(t, llm.toolDefs, "askUserQuestions", "editFile", "localBash", "readFile", "sendAgent", "skill", "tavilySearch", "spawnAgent", "webFetch", "writeFile")
	if llm.toolDefs[0].InputSchema["type"] != "object" || llm.toolDefs[5].Name != "skill" || llm.toolDefs[6].Name != "tavilySearch" || llm.toolDefs[7].InputSchema == nil {
		t.Fatalf("unexpected spawn agent tool definition: %#v", llm.toolDefs)
	}
	if !slices.Contains(frameDocks, "loop") {
		t.Fatalf("spawn agent did not run in loop island: %#v", frameDocks)
	}
	assertCompletedAgentMessage(t, output)
}

func TestNewAgentAppendsLaunchMessagesToSharedHistory(t *testing.T) {
	store := storer.NewMemory()
	var calls [][]string
	llm := &reusableAgentLLM{}
	llm.call = func(ctx context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		name := ""
		if sp := graph.GetSpirit(ctx); sp != nil {
			name = sp.FrameInfo().Name
		}
		line := []string{name}
		for _, message := range messages {
			content := ""
			if len(message.Parts) > 0 {
				content = message.Parts[0].Content
			}
			line = append(line, message.Role+":"+content)
		}
		calls = append(calls, line)
		if name == "worker" {
			return agentText("child", "child done"), nil
		}
		if hasAgentUserText(messages, "next") {
			return agentText("next-final", "next done"), nil
		}
		if hasAgentUserText(messages, "child done") {
			return agentText("final", "done"), nil
		}
		if hasAgentToolResult(messages, "spawnAgent", "task started: task:spawn-call") {
			return agentText("wait", "waiting"), nil
		}
		if len(messages) == 1 {
			return spec.Message{
				Id: "spawn-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
					Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
					ToolCall: spec.ToolCall{Id: "spawn-call", Name: "spawnAgent", Arguments: `{"name":"worker","messages":[{"id":"child-user","role":"user","parts":[{"type":"text","status":0,"content":"child task"}]}]}`},
				}},
			}, nil
		}
		return agentText("next-final", "next done"), nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{GraphId: "agent-messages", LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	launch := func(content string) string {
		t.Helper()
		status := ""
		if err := g.Launch(graph.Config{
			Storer:   store,
			ThreadId: "thread",
			Input: map[string]*objects.Value{
				"messages": objects.NewValue([]spec.Message{{Id: content, Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: content}}}}),
			},
		}).Range(func(event graph.Event) {
			if event.Name == graph.EofEvent {
				status = objects.ValueTo[string](event.Data["status"])
			}
		}); err != nil {
			t.Fatalf("run agent: %v", err)
		}
		return status
	}
	if status := launch("run spawn"); status != graph.RuntimeStatusCompleted {
		t.Fatalf("first status=%q calls=%#v", status, calls)
	}
	if status := launch("next"); status != graph.RuntimeStatusCompleted {
		t.Fatalf("second status=%q calls=%#v", status, calls)
	}
	var resumed []string
	for _, call := range calls {
		if len(call) > 0 && call[0] == "mainAgent" && strings.Contains(strings.Join(call, "\n"), "user:next") {
			resumed = call
		}
	}
	joined := strings.Join(resumed, "\n")
	if !strings.Contains(joined, "user:run spawn") || !strings.Contains(joined, "assistant:done") || !strings.Contains(joined, "user:next") {
		t.Fatalf("shared history = %#v", calls)
	}
}

func newToolLoopLLM(tool *reusableAgentTool) *reusableAgentLLM {
	llm := &reusableAgentLLM{tools: map[string]spec.Tool{tool.Name(): tool}}
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		if hasAgentToolResult(messages, tool.Name(), "tool result") {
			return agentText("final", "done"), nil
		}
		return spec.Message{
			Id: "call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "call", Name: tool.Name(), Arguments: `{}`},
			}},
		}, nil
	}
	return llm
}

func runMessagesGraph(t *testing.T, g *graph.Graph, key string, messages []spec.Message) (string, spec.Message) {
	t.Helper()
	status, output, _ := runMessagesGraphWithFrameDocks(t, g, key, messages)
	return status, output
}

func runMessagesGraphWithFrameDocks(t *testing.T, g *graph.Graph, key string, messages []spec.Message, extra ...map[string]*objects.Value) (string, spec.Message, []string) {
	t.Helper()
	status := ""
	var output spec.Message
	frameDocks := []string{}
	input := map[string]*objects.Value{
		key: objects.NewValue(messages),
	}
	for _, more := range extra {
		for name, value := range more {
			input[name] = value
		}
	}
	if err := g.Launch(graph.Config{Input: input}).Range(func(event graph.Event) {
		if event.Name == graph.TaskStartEvent {
			frame := objects.ValueTo[map[string]any](event.Meta["_frame"])
			if dock, ok := frame["dock"].(string); ok {
				frameDocks = append(frameDocks, dock)
			}
		}
		if event.Name == graph.EndEvent {
			data := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			output = objects.ValueTo[spec.Message](data["message"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run graph: %v", err)
	}
	return status, output, frameDocks
}

func assertCompletedAgentMessage(t *testing.T, message spec.Message) {
	t.Helper()
	if len(message.Parts) != 1 || message.Parts[0].Content != "done" {
		t.Fatalf("unexpected completed message: %#v", message)
	}
}

func agentText(id, content string) spec.Message {
	return spec.Message{Id: id, Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: content}}}
}

func hasAgentUserText(messages []spec.Message, content string) bool {
	for _, message := range messages {
		if message.Role != spec.RoleUser {
			continue
		}
		for _, part := range message.Parts {
			if strings.Contains(part.Content, content) {
				return true
			}
		}
	}
	return false
}

func hasAgentToolResult(messages []spec.Message, name, content string) bool {
	for _, message := range messages {
		if message.Role != spec.RoleTool {
			continue
		}
		for _, part := range message.Parts {
			if part.ToolCall.Name == name && part.Content == content {
				return true
			}
		}
	}
	return false
}

func TestNewAgentAllowedToolsFiltersConnectedTools(t *testing.T) {
	newLLM := func() *reusableAgentLLM {
		llm := &reusableAgentLLM{}
		llm.call = func(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, error) {
			return agentText("final", "done"), nil
		}
		return llm
	}
	tools := map[string]spec.Tool{
		"normal": &reusableAgentTool{name: "normal"},
		"other":  &reusableAgentTool{name: "other"},
	}
	filtered := newLLM()
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return filtered }, FunctionTools: func() map[string]spec.Tool { return tools }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, _, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("filtered status: %q", status)
	}
	// allowedTools is not on this launch; the full set remains. Re-launch below uses a new graph.
	assertAgentToolNames(t, filtered.toolDefs, "normal", "other", "askUserQuestions", "editFile", "localBash", "readFile", "sendAgent", "skill", "tavilySearch", "spawnAgent", "webFetch", "writeFile")

	limited := newLLM()
	limitedGraph, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return limited }, FunctionTools: func() map[string]spec.Tool { return tools }})
	if err != nil {
		t.Fatalf("build limited agent: %v", err)
	}
	status = ""
	if err := limitedGraph.Launch(graph.Config{Input: map[string]*objects.Value{
		"messages":     objects.NewValue([]spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}}),
		"allowedTools": objects.NewValue([]string{"other"}),
	}}).Range(func(event graph.Event) {
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run limited agent: %v", err)
	}
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("limited status: %q", status)
	}
	assertAgentToolNames(t, limited.toolDefs, "other")

	none := newLLM()
	noneGraph, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return none }, FunctionTools: func() map[string]spec.Tool { return tools }})
	if err != nil {
		t.Fatalf("build empty-allow agent: %v", err)
	}
	status = ""
	if err := noneGraph.Launch(graph.Config{Input: map[string]*objects.Value{
		"messages":     objects.NewValue([]spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}}),
		"allowedTools": objects.NewValue([]string{}),
	}}).Range(func(event graph.Event) {
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run empty-allow agent: %v", err)
	}
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("empty-allow status: %q", status)
	}
	assertAgentToolNames(t, none.toolDefs)
}

func TestNewAgentGraphToolOverridesFunctionTool(t *testing.T) {
	llm := &reusableAgentLLM{}
	llm.call = func(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, error) {
		return agentText("final", "done"), nil
	}
	tool := &reusableAgentTool{name: "spawnAgent"}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }, FunctionTools: func() map[string]spec.Tool { return map[string]spec.Tool{tool.Name(): tool} }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, _ := runMessagesGraph(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hi"}}}})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	assertAgentToolNames(t, llm.toolDefs, "spawnAgent", "askUserQuestions", "editFile", "localBash", "readFile", "sendAgent", "skill", "tavilySearch", "webFetch", "writeFile")
	if llm.toolDefs[0].Description == "test tool" {
		t.Fatalf("function tool was not overridden: %#v", llm.toolDefs)
	}
}

func TestNewAgentRunsWorkspaceToolsAndWebFetch(t *testing.T) {
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolve workspace: %v", err)
	}
	path := filepath.Join(resolved, "note.txt")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("page"))
	}))
	defer server.Close()
	writeArgs, err := json.Marshal(map[string]string{"file_path": path, "content": "hello\n"})
	if err != nil {
		t.Fatalf("marshal write args: %v", err)
	}
	editArgs, err := json.Marshal(map[string]string{"file_path": path, "old_string": "hello", "new_string": "bye"})
	if err != nil {
		t.Fatalf("marshal edit args: %v", err)
	}
	readArgs, err := json.Marshal(map[string]string{"file_path": path})
	if err != nil {
		t.Fatalf("marshal read args: %v", err)
	}
	fetchArgs, err := json.Marshal(map[string]string{"url": server.URL})
	if err != nil {
		t.Fatalf("marshal fetch args: %v", err)
	}
	steps := []struct {
		name, arguments, want string
	}{
		{"writeFile", string(writeArgs), "Wrote " + path},
		{"editFile", string(editArgs), "Updated " + path},
		{"readFile", string(readArgs), "     1\tbye\n"},
		{"localBash", `{"command":"echo pong"}`, "exit:0\nstdout:pong\nstderr:"},
		{"webFetch", string(fetchArgs), "200\npage"},
	}
	var step atomic.Int64
	var mismatch string
	llm := &reusableAgentLLM{}
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		at := int(step.Add(1)) - 1
		if at > 0 {
			prev := steps[at-1]
			if !hasAgentToolResult(messages, prev.name, prev.want) {
				mismatch = fmt.Sprintf("missing %s result %q in %#v", prev.name, prev.want, messages)
				return agentText("final", "done"), nil
			}
		}
		if at == len(steps) {
			return agentText("final", "done"), nil
		}
		call := steps[at]
		return spec.Message{
			Id: call.name, Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: call.name, Name: call.name, Arguments: call.arguments},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, output, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "use tools"}}}}, map[string]*objects.Value{"pwd": objects.NewValue(resolved)})
	if status != graph.RuntimeStatusCompleted || llm.count.Load() != int64(len(steps)+1) || mismatch != "" {
		t.Fatalf("unexpected workspace tools: status=%q llm=%d mismatch=%s output=%#v", status, llm.count.Load(), mismatch, output)
	}
	assertCompletedAgentMessage(t, output)
}

func TestNewAgentRootsRestrictLocalPaths(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret")
	if err := os.WriteFile(secret, []byte("nope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolve workspace: %v", err)
	}
	run := func(roots []string, path, want string) {
		t.Helper()
		readArgs, err := json.Marshal(map[string]string{"file_path": path})
		if err != nil {
			t.Fatalf("marshal read args: %v", err)
		}
		var mismatch string
		var calls atomic.Int64
		llm := &reusableAgentLLM{}
		llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
			n := calls.Add(1)
			for _, message := range messages {
				if message.Role != spec.RoleTool {
					continue
				}
				for _, part := range message.Parts {
					if part.ToolCall.Name == "readFile" && strings.Contains(part.Content, want) {
						return agentText("final", "done"), nil
					}
				}
			}
			if n == 1 {
				return spec.Message{
					Id: "read-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
						Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
						ToolCall: spec.ToolCall{Id: "read-call", Name: "readFile", Arguments: string(readArgs)},
					}},
				}, nil
			}
			mismatch = fmt.Sprintf("missing read result %q", want)
			return agentText("final", "done"), nil
		}
		g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }, SkillRoots: roots})
		if err != nil {
			t.Fatalf("build agent: %v", err)
		}
		status, _, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "read"}}}})
		if status != graph.RuntimeStatusCompleted || mismatch != "" {
			t.Fatalf("roots read: status=%q mismatch=%s", status, mismatch)
		}
	}
	run([]string{resolved}, secret, "not allowed")
	run(nil, secret, "not allowed")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(wd, "agent_pwd_root_note.txt")
	if err := os.WriteFile(note, []byte("inside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(note) })
	run(nil, note, "inside")
}

func TestNewAgentChildKeepsRoots(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret")
	if err := os.WriteFile(secret, []byte("nope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolve workspace: %v", err)
	}
	readArgs, err := json.Marshal(map[string]string{"file_path": secret})
	if err != nil {
		t.Fatalf("marshal read args: %v", err)
	}
	var mismatch string
	llm := &reusableAgentLLM{}
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		if hasAgentUserText(messages, "child done") {
			return agentText("final", "done"), nil
		}
		if hasAgentToolResult(messages, "spawnAgent", "task started: task:spawn-call") {
			return agentText("wait", "waiting"), nil
		}
		for _, message := range messages {
			if message.Role != spec.RoleTool {
				continue
			}
			for _, part := range message.Parts {
				if part.ToolCall.Name != "readFile" {
					continue
				}
				if !strings.Contains(part.Content, "not allowed") || strings.Contains(part.Content, "nope") {
					mismatch = part.Content
				}
				return agentText("child", "child done"), nil
			}
		}
		if len(messages) == 1 && len(messages[0].Parts) > 0 && messages[0].Parts[0].Content == "child read" {
			return spec.Message{
				Id: "read-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
					Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
					ToolCall: spec.ToolCall{Id: "read-call", Name: "readFile", Arguments: string(readArgs)},
				}},
			}, nil
		}
		return spec.Message{
			Id: "spawn-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "spawn-call", Name: "spawnAgent", Arguments: `{"messages":[{"id":"child-user","role":"user","parts":[{"type":"text","status":0,"content":"child read"}]}]}`},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }, SkillRoots: []string{resolved}})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, output, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "spawn"}}}})
	if status != graph.RuntimeStatusCompleted || mismatch != "" {
		t.Fatalf("child roots: status=%q mismatch=%s output=%#v", status, mismatch, output)
	}
	assertCompletedAgentMessage(t, output)
}

func TestNewAgentAsksUserQuestions(t *testing.T) {
	arguments := `{"questions":[{"question":"Continue?"}]}`
	llm := &reusableAgentLLM{}
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		if hasAgentToolResult(messages, "askUserQuestions", "yes") {
			return agentText("final", "done"), nil
		}
		return spec.Message{
			Id: "ask-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "ask-call", Name: "askUserQuestions", Arguments: arguments},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{GraphId: "ask-user-agent", LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	store := storer.NewMemory()
	var taskId, checkpointId, firstStatus string
	var message map[string]*objects.Value
	if err := g.Launch(graph.Config{
		Storer:   store,
		ThreadId: "ask-user-agent",
		Input: map[string]*objects.Value{
			"messages": objects.NewValue([]spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "ask"}}}}),
		},
	}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.SuspendEvent:
			checkpointId = objects.ValueTo[string](event.Meta["_checkpoint_id"])
			for id, value := range event.Data {
				taskId = id
				details := objects.ValueTo[map[string]*objects.Value](value)
				message = objects.ValueTo[map[string]*objects.Value](details["message"])
			}
		case graph.EofEvent:
			firstStatus = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range first run: %v", err)
	}
	if message == nil {
		t.Fatalf("missing suspend message: status=%q", firstStatus)
	}
	hint := objects.ValueTo[map[string]any](message["responseHint"])
	if firstStatus != graph.RuntimeStatusSuspended || taskId == "" || checkpointId == "" || objects.ValueTo[string](message["questions"]) != arguments || hint["key"] != "answers" {
		t.Fatalf("unexpected suspend: status=%q task=%q checkpoint=%q message=%#v", firstStatus, taskId, checkpointId, message)
	}

	var output spec.Message
	var status string
	if err := g.Launch(graph.Config{
		Storer:       store,
		ThreadId:     "ask-user-agent",
		CheckpointId: checkpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			taskId: {"answers": objects.NewValue("yes")},
		},
	}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			data := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			output = objects.ValueTo[spec.Message](data["message"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("resume agent: %v", err)
	}
	if status != graph.RuntimeStatusCompleted || llm.count.Load() != 2 {
		t.Fatalf("unexpected ask result: status=%q llm=%d output=%#v", status, llm.count.Load(), output)
	}
	assertCompletedAgentMessage(t, output)
}

func assertAgentToolNames(t *testing.T, defs []spec.ToolDef, names ...string) {
	t.Helper()
	got := make([]string, 0, len(defs))
	for _, def := range defs {
		got = append(got, def.Name)
	}
	if !slices.Equal(got, names) {
		t.Fatalf("tool defs = %#v, want %#v", got, names)
	}
}

type failingAgentTool struct {
	name string
}

func (tool *failingAgentTool) Name() string { return tool.name }
func (tool *failingAgentTool) Def() spec.ToolDef {
	return spec.ToolDef{Name: tool.name, Description: "failing tool"}
}
func (tool *failingAgentTool) Call(context.Context, string) []spec.Part {
	panic("tool broke")
}

func TestNewAgentAssemblesAsyncTaskParts(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		tool := &reusableAgentTool{name: "normal"}
		status, parts, posted := runAsyncTaskParts(t, "normal", tool, "call-1")
		if status != graph.RuntimeStatusCompleted {
			t.Fatalf("status = %s", status)
		}
		if len(parts) != 2 || parts[0] != (spec.Part{Type: spec.TextMessage, Content: "task succeeded: task:call-1"}) || parts[1] != (spec.Part{Type: spec.TextMessage, Content: "tool result", ToolCall: spec.ToolCall{Id: "call-1", Name: "normal", Arguments: "{}"}}) {
			t.Fatalf("status=%s parts=%#v", status, parts)
		}
		if posted.Role != spec.RoleUser || len(posted.Parts) != len(parts) || posted.Parts[0].Content != parts[0].Content || posted.Parts[1].Content != parts[1].Content {
			t.Fatalf("posted=%#v", posted)
		}
		if tool.calls.Load() != 1 {
			t.Fatalf("tool calls = %d", tool.calls.Load())
		}
	})
	t.Run("failure", func(t *testing.T) {
		status, parts, posted := runAsyncTaskParts(t, "normal", &failingAgentTool{name: "normal"}, "call-1")
		if status != graph.RuntimeStatusCompleted {
			t.Fatalf("status = %s", status)
		}
		if len(parts) != 1 || parts[0].Type != spec.TextMessage || parts[0].ToolCall != (spec.ToolCall{}) || !strings.HasPrefix(parts[0].Content, "task failed: task:call-1: ") || !strings.Contains(parts[0].Content, "tool broke") {
			t.Fatalf("status=%s parts=%#v", status, parts)
		}
		if posted.Role != spec.RoleUser || len(posted.Parts) != 1 || posted.Parts[0].Content != parts[0].Content {
			t.Fatalf("posted=%#v", posted)
		}
	})
}

func runAsyncTaskParts(t *testing.T, name string, tool spec.Tool, callID string) (string, []spec.Part, spec.Message) {
	t.Helper()
	llm := &reusableAgentLLM{tools: map[string]spec.Tool{name: tool}}
	var sawPosted atomic.Bool
	var calls atomic.Int32
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		calls.Add(1)
		for _, message := range messages {
			if message.Role == spec.RoleUser {
				for _, part := range message.Parts {
					if strings.Contains(part.Content, "task succeeded: ") || strings.Contains(part.Content, "task failed: ") {
						sawPosted.Store(true)
					}
				}
			}
		}
		if hasAgentToolResult(messages, name, "task started: task:"+callID) {
			return agentText("final", "done"), nil
		}
		return spec.Message{
			Id: "turn", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: callID, Name: name, Arguments: `{}`},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }, FunctionTools: func() map[string]spec.Tool { return llm.tools }, AsyncTools: []string{name}})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var parts []spec.Part
	var posted spec.Message
	var status string
	var problems []string
	var taken int
	if err := g.LaunchContext(ctx, graph.Config{Input: map[string]*objects.Value{
		"messages": objects.NewValue([]spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "run tool"}}}}),
	}}).Range(func(event graph.Event) {
		executor := objects.ValueTo[string](event.Meta["_executor"])
		switch event.Name {
		case graph.TaskStartEvent:
			if executor != "loopAsyncPost" && !strings.HasSuffix(executor, ".loopAsyncPost") {
				return
			}
			input := objects.ValueTo[map[string]*objects.Value](event.Data["input"])
			mails := objects.ValueTo[[]graph.Mail](input["mails"])
			if len(mails) == 1 && mails[0].Type == "message" {
				posted = objects.ValueTo[spec.Message](mails[0].Body["message"])
			}
		case graph.TaskEndEvent:
			if executor != "loopAsyncParts" && !strings.HasSuffix(executor, ".loopAsyncParts") {
				return
			}
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			parts = objects.ValueTo[[]spec.Part](output["parts"])
		case graph.TakeMailsEvent:
			taken++
		case graph.NodeErrEvent, graph.ErrEvent:
			problems = append(problems, event.Name+": "+fmt.Sprint(event.Data))
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run graph: %v", err)
	}
	if len(parts) == 0 && len(problems) > 0 {
		t.Fatalf("status=%s problems=%s", status, strings.Join(problems, "\n"))
	}
	if posted.Role == "" && len(problems) > 0 {
		t.Fatalf("status=%s problems=%s", status, strings.Join(problems, "\n"))
	}
	if !sawPosted.Load() || taken == 0 {
		t.Fatalf("posted message was not delivered: calls=%d taken=%d status=%s problems=%s", calls.Load(), taken, status, strings.Join(problems, "\n"))
	}
	return status, parts, posted
}

func TestNewAgentShowsFamilyAndDeliversSend(t *testing.T) {
	llm := &reusableAgentLLM{}
	var prompts []string
	var tasks []string
	llm.call = func(ctx context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		sp := graph.GetSpirit(ctx)
		name := sp.FrameInfo().Name
		prompts = append(prompts, name+"\n"+llm.prompt)
		tasks = append(tasks, name+"="+sp.FrameInfo().Des)
		if name == "worker" {
			if hasAgentToolResult(messages, "sendAgent", "sent") {
				return agentText("child", "child done"), nil
			}
			return spec.Message{
				Id: "send-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
					Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
					ToolCall: spec.ToolCall{Id: "send-call", Name: "sendAgent", Arguments: `{"name":"mainAgent","text":"ping","reply":false}`},
				}},
			}, nil
		}
		for _, message := range messages {
			if message.Role == spec.RoleUser {
				for _, part := range message.Parts {
					if part.Content == "ping" {
						return agentText("final", "done"), nil
					}
				}
			}
		}
		if hasAgentUserText(messages, "child done") {
			return agentText("final", "done"), nil
		}
		if hasAgentToolResult(messages, "spawnAgent", "task started: task:spawn-call") {
			return agentText("wait", "waiting"), nil
		}
		return spec.Message{
			Id: "spawn-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "spawn-call", Name: "spawnAgent", Arguments: `{"name":"worker","task":"listen","messages":[{"id":"child-user","role":"user","parts":[{"type":"text","status":0,"content":"child task"}]}]}`},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, _, _ := runMessagesGraphWithFrameDocks(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "run"}}}}, map[string]*objects.Value{"task": objects.NewValue("ship it")})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("status=%s prompts=%s", status, strings.Join(prompts, "\n---\n"))
	}
	joined := strings.Join(prompts, "\n---\n")
	if !strings.Contains(joined, "You are mainAgent. Task: ship it") || !strings.Contains(joined, "Parent: none") || !strings.Contains(joined, "You are worker. Task: listen") || !strings.Contains(joined, "Parent: mainAgent. Task: ship it") {
		t.Fatalf("prompts=%s", joined)
	}
	if !slices.Contains(tasks, "mainAgent=ship it") || !slices.Contains(tasks, "worker=listen") {
		t.Fatalf("tasks=%#v", tasks)
	}
}

func TestNewAgentReplyToSelfEndsWhenMessageArrives(t *testing.T) {
	llm := &reusableAgentLLM{}
	llm.call = func(_ context.Context, messages []spec.Message, _ spec.StreamEmitter) (spec.Message, error) {
		if hasAgentToolResult(messages, "sendAgent", "sent") {
			return agentText("final", "done"), nil
		}
		return spec.Message{
			Id: "send-call", Role: spec.RoleAssistant, Parts: []spec.Part{{
				Type: spec.ToolCallMessage, Status: spec.StatusCompleted,
				ToolCall: spec.ToolCall{Id: "send-call", Name: "sendAgent", Arguments: `{"name":"mainAgent","text":"ping","reply":true}`},
			}},
		}, nil
	}
	g, err := sillo.NewAgent(sillo.AgentConfig{LLM: func() spec.LLM { return llm }})
	if err != nil {
		t.Fatalf("build agent: %v", err)
	}
	status, output := runMessagesGraph(t, g, "messages", []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "ping yourself"}}}})
	if status != graph.RuntimeStatusCompleted || llm.count.Load() != 2 {
		t.Fatalf("status=%s llm=%d output=%#v", status, llm.count.Load(), output)
	}
}
