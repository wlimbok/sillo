package ir

import (
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/ai"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/utils"
)

func registerAIBuiltins(compiler *Compiler) {
	registerActor[ai.ToolDefFromObject](compiler, "ToolDefFromObject", allow("object"))
	registerActor[ai.ToolDefsFromObjects](compiler, "ToolDefsFromObjects", allow("objects"))
	registerActor[ai.MessageFromObject](compiler, "MessageFromObject", allow("object"))
	registerActor[ai.FieldsFromMessage](compiler, "FieldsFromMessage", allow("message"))
	registerActor[ai.MessageFromFields](compiler, "MessageFromFields", allow("id", "role", "parts"))
	registerActor[ai.ObjectFromMessage](compiler, "ObjectFromMessage", allow("message"))
	registerActor[ai.MessagesFromObjects](compiler, "MessagesFromObjects", allow("objects"))
	registerActor[ai.ObjectsFromMessages](compiler, "ObjectsFromMessages", allow("messages"))
	registerActor[ai.PartFromObject](compiler, "PartFromObject", allow("object"))
	registerActor[ai.PartsFromObjects](compiler, "PartsFromObjects", allow("objects"))
	registerActor[ai.ObjectFromPart](compiler, "ObjectFromPart", allow("part"))
	registerActor[ai.ObjectsFromParts](compiler, "ObjectsFromParts", allow("parts"))
	registerActor[ai.PartFromFields](compiler, "PartFromFields", allow("type", "content", "class", "signature", "status", "cache", "curContPatch", "curReasonPatch", "toolCall"))
	registerActor[ai.FieldsFromPart](compiler, "FieldsFromPart", allow("part"))
	registerActor[ai.ToolCallFromObject](compiler, "ToolCallFromObject", allow("object"))
	registerActor[ai.ToolCallsFromObjects](compiler, "ToolCallsFromObjects", allow("objects"))
	registerActor[ai.ObjectFromToolCall](compiler, "ObjectFromToolCall", allow("toolCall"))
	registerActor[ai.ObjectsFromToolCalls](compiler, "ObjectsFromToolCalls", allow("toolCalls"))
	registerActor[ai.ToolCallFromFields](compiler, "ToolCallFromFields", allow("id", "type", "name", "arguments", "curArgPatch"))
	registerActor[ai.FieldsFromToolCall](compiler, "FieldsFromToolCall", allow("toolCall"))
	registerActor[ai.ToolResultsCollector](compiler, "ToolResultsCollector", allow("parts"))
	registerActor[ai.TavilySearchToolDef](compiler, "TavilySearchToolDef", allow("name"))
	registerActor[ai.TavilySearch](compiler, "TavilySearch", allow("apiKey", "arguments"))
	registerActor[ai.ReadFileToolDef](compiler, "ReadFileToolDef", allow("name"))
	registerActor[ai.ReadFile](compiler, "ReadFile", allow("arguments", "roots"))
	registerActor[ai.WriteFileToolDef](compiler, "WriteFileToolDef", allow("name"))
	registerActor[ai.WriteFile](compiler, "WriteFile", allow("arguments", "roots"))
	registerActor[ai.EditFileToolDef](compiler, "EditFileToolDef", allow("name"))
	registerActor[ai.EditFile](compiler, "EditFile", allow("arguments", "roots"))
	registerActor[ai.LocalBashToolDef](compiler, "LocalBashToolDef", allow("name"))
	registerActor[ai.LocalBash](compiler, "LocalBash", allow("arguments", "dir"))
	registerActor[ai.SkillToolDef](compiler, "SkillToolDef", allow("name"))
	registerActor[ai.Skill](compiler, "Skill", allow("arguments", "roots"))
	registerActor[ai.SkillCatalog](compiler, "SkillCatalog", allow("roots"))
	registerActor[ai.AskUserQuestionsToolDef](compiler, "AskUserQuestionsToolDef", allow("name"))
	registerActor[ai.AskUserQuestions](compiler, "AskUserQuestions", allow("arguments"))
	registerActor[ai.WebFetchToolDef](compiler, "WebFetchToolDef", allow("name"))
	registerActor[ai.WebFetch](compiler, "WebFetch", allow("arguments"))
	registerActor[ai.SpawnAgentToolDef](compiler, "SpawnAgentToolDef", allow("name"))
	compiler.RegisterResource(builtinResourceDefinitions["LLM"], func(resourceSpec ResourceSpec) (graph.Resource, error) {
		return decodeConfig[ai.LLM]("LLM", resourceSpec.Config, allow("provider", "addr", "apiKey", "version", "autoBase64", "cacheTTL", "extraHeader", "betaFlags"))
	})

	registerActor[ai.Claude](compiler, "Claude", allow("task", "dir", "outputFormat", "includePartialMessages", "allowedTools", "permissionMode", "resume", "continue", "eventName"))
	registerActor[ai.Codex](compiler, "Codex", allow("task", "dir", "json", "sandbox", "approveForMe", "resume", "resumeLast", "skipGitRepoCheck", "ephemeral", "eventName"))
	registerActor[ai.OpenCode](compiler, "OpenCode", allow("task", "dir", "format", "model", "agent", "continue", "session", "fork", "worktree", "worktreeName", "file", "title", "archived", "thinking", "auto", "eventName"))
	registerActor[ai.Pi](compiler, "Pi", allow("task", "dir", "mode", "model", "provider", "thinking", "continue", "session", "sessionId", "fork", "noSession", "tools", "appendSystemPrompt", "file", "eventName"))
	registerActor[ai.LLMCaller](compiler, "LLMCaller", allow("llmKey", "toolDefsKey", "eventName", "messages", "model", "stream", "prompt", "format", "maxTokens", "topP", "temperature", "thinking", "tools", "allowedTools"))
	registerActor[ai.ContextCompactor](compiler, "ContextCompactor", allow("llmKey", "messages", "threshold", "latest", "prompt"))
	registerActor[ai.Jev](compiler, "Jev", allow("apiKey", "longContext", "state", "questions", "assets"))
	registerActor[ai.JevQuestionFromFields](compiler, "JevQuestionFromFields", allow("type", "instructions", "criteria"))
	registerActor[ai.JevQuestionFromObject](compiler, "JevQuestionFromObject", allow("object"))
	registerActor[ai.ObjectFromJevQuestion](compiler, "ObjectFromJevQuestion", allow("question"))
	registerActor[ai.FieldsFromJevQuestion](compiler, "FieldsFromJevQuestion", allow("question"))
	registerActor[ai.JevAnswerFromFields](compiler, "JevAnswerFromFields", allow("type", "choice", "score", "noul", "confidence", "probabilities", "legend", "box"))
	registerActor[ai.JevAnswerFromObject](compiler, "JevAnswerFromObject", allow("object"))
	registerActor[ai.ObjectFromJevAnswer](compiler, "ObjectFromJevAnswer", allow("answer"))
	registerActor[ai.FieldsFromJevAnswer](compiler, "FieldsFromJevAnswer", allow("answer"))
	registerActor[ai.JevAssetFromFields](compiler, "JevAssetFromFields", allow("type", "dataBase64", "format"))
	registerActor[ai.JevAssetFromObject](compiler, "JevAssetFromObject", allow("object"))
	registerActor[ai.ObjectFromJevAsset](compiler, "ObjectFromJevAsset", allow("asset"))
	registerActor[ai.FieldsFromJevAsset](compiler, "FieldsFromJevAsset", allow("asset"))
	registerActor[ai.JevQuestionsFromQuestion](compiler, "JevQuestionsFromQuestion", allow())
	registerActor[ai.JevQuestionFromQuestions](compiler, "JevQuestionFromQuestions", allow("questions"))
	registerActor[ai.JevQuestionsFromObject](compiler, "JevQuestionsFromObject", allow("object"))
	registerActor[ai.ObjectFromJevQuestions](compiler, "ObjectFromJevQuestions", allow("questions"))
	registerActor[ai.JevAnswersFromAnswer](compiler, "JevAnswersFromAnswer", allow())
	registerActor[ai.JevAnswerFromAnswers](compiler, "JevAnswerFromAnswers", allow("answers"))
	registerActor[ai.JevAnswersFromObject](compiler, "JevAnswersFromObject", allow("object"))
	registerActor[ai.ObjectFromJevAnswers](compiler, "ObjectFromJevAnswers", allow("answers"))
	registerActor[ai.JevAssetsFromAsset](compiler, "JevAssetsFromAsset", allow())
	registerActor[ai.JevAssetFromAssets](compiler, "JevAssetFromAssets", allow("assets"))
	registerActor[ai.JevAssetsFromObject](compiler, "JevAssetsFromObject", allow("object"))
	registerActor[ai.ObjectFromJevAssets](compiler, "ObjectFromJevAssets", allow("assets"))

	compiler.RegisterActor(builtinActorDefinitions["ToolCaller"], func(actorSpec ActorSpec) (graph.Actor, error) {
		if err := utils.RejectUnknownKeysMap(actorSpec.Config,
			"ToolCaller config only accepts 'toolKey' and 'toolCall' keys",
			"toolKey", "toolCall"); err != nil {
			return nil, err
		}
		config, err := utils.ConvertByJSON[struct {
			ToolKey  string        `json:"toolKey"`
			ToolCall spec.ToolCall `json:"toolCall"`
		}](actorSpec.Config)
		if err != nil {
			return nil, err
		}
		return ai.ToolCaller{
			ToolKey:  config.ToolKey,
			ToolCall: config.ToolCall,
		}, nil
	})

	registerRouter[ai.MessagePartsRouter](compiler, "MessagePartsRouter", allow("message"), branches("_"))
	registerRouter[ai.ToolValve](compiler, "ToolValve", allow("parts"), branches())
	registerRouter[ai.ToolRouter](compiler, "ToolRouter", allow("parts", "async"), branches("_"))
}
