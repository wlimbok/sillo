package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/ai/llms"
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
)

const (
	// LLMProviderOpenAI 选择 OpenAI 实现。
	// LLMProviderOpenAI selects the OpenAI provider implementation.
	LLMProviderOpenAI = "openai"
	// LLMProviderAnthropic 选择 Anthropic 实现。
	// LLMProviderAnthropic selects the Anthropic provider implementation.
	LLMProviderAnthropic = "anthropic"
)

// LLM 是资源节点。它交出一个 spec.LLMGetter，输出 llmKey。它不自己发起对话。
// LLM is a resource node. It returns a spec.LLMGetter and outputs llmKey. It does not start a conversation.
//
// 合并后的 provider 为空白且 Spare 不是 nil 时，用 Load 上下文里 spirit 的当前 slot 调用 Spare。得不到 spec.LLMGetter 时 Load 返回错误。没有 spirit 时不调用 Spare。Load 直接返回这个函数。函数返回 nil 由 LLMCaller 报成节点错误，不是 Load 失败。provider 不是空白时按输入构造当前 frame 的 OpenAI 或 Anthropic 客户端，返回的函数交出这个客户端，不调用 Spare。
// When the merged provider is blank and Spare is not nil, Load calls Spare with the current slot from the spirit on its context. Load returns an error when it does not get a spec.LLMGetter. No spirit does not call Spare. Load returns that function. A nil model from that function is a node error in LLMCaller, not a Load failure. A non-blank provider builds the current frame's OpenAI or Anthropic client from the inputs. The returned function hands back that client and does not call Spare.
//
// provider、addr、apiKey、version、autoBase64、cacheTTL、extraHeader、betaFlags 是 config 默认值。键不存在或显式 nil 都是没传，用字段值。字段上的 0、false 和空字符串都算已经给出。extraHeader 和 betaFlags 的 nil 表示没写，不注入；非 nil 的空 map 或空 slice 是写下的空值。键存在且值不是 nil 时用输入。类型检查和业务检查都针对合并后的值。provider 只能是 openai 或 anthropic，addr 不能为空白。extraHeader 在构造客户端时使用，betaFlags 只用于 Anthropic。model、stream、prompt、format、maxTokens、topP、temperature、thinking、tools 由 LLMCaller 接收。
// provider, addr, apiKey, version, autoBase64, cacheTTL, extraHeader, and betaFlags are config defaults. A missing key and an explicit nil both count as omitted and use the field. 0, false, and an empty string on the field all count as given. A nil extraHeader or betaFlags is unset and is not injected. A non-nil empty map or slice is a written empty value. A present non-nil value uses the input. Type checks and business checks use the merged value. provider must be openai or anthropic, and addr cannot be blank. extraHeader is used while building the client, and betaFlags applies only to Anthropic. model, stream, prompt, format, maxTokens, topP, temperature, thinking, and tools belong to LLMCaller.
//
// 可配合 LLMCaller 使用。
// Can be used with LLMCaller.
type LLM struct {
	Provider    string            `json:"provider,omitempty"`
	Addr        string            `json:"addr,omitempty"`
	ApiKey      string            `json:"apiKey,omitempty"`
	Version     string            `json:"version,omitempty"`
	AutoBase64  bool              `json:"autoBase64,omitempty"`
	CacheTTL    string            `json:"cacheTTL,omitempty"`
	ExtraHeader map[string]string `json:"extraHeader,omitempty"`
	BetaFlags   []string          `json:"betaFlags,omitempty"`
	Spare       func(slot map[string]any) spec.LLMGetter
}

// Load 先把没传的 config 键补上字段值。没传包括键不存在和显式 nil。合并后的 provider 为空白且 Spare 不是 nil 时，用当前 slot 调用 Spare，得不到 spec.LLMGetter 就返回错误，得到了就直接返回这个函数。否则按 provider 构造客户端，返回的函数交出这个客户端。键存在且值不是 nil 时保留输入。
// Load fills omitted config keys from the field values. Omitted means a missing key or an explicit nil. When the merged provider is blank and Spare is not nil, it calls Spare with the current slot and returns that spec.LLMGetter, or an error when it does not get one. Otherwise it builds the provider client, and the returned function hands back that client. A present non-nil value keeps the input.
func (node LLM) Load(ctx context.Context, input map[string]*objects.Value) (any, string, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"provider":    objects.NewValue(node.Provider),
		"addr":        objects.NewValue(node.Addr),
		"apiKey":      objects.NewValue(node.ApiKey),
		"version":     objects.NewValue(node.Version),
		"autoBase64":  objects.NewValue(node.AutoBase64),
		"cacheTTL":    objects.NewValue(node.CacheTTL),
		"extraHeader": objects.NewValue(node.ExtraHeader),
		"betaFlags":   objects.NewValue(node.BetaFlags),
	})
	provider, err := validation.RequireInputType[string](input, "provider", "string")
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(provider) == "" && node.Spare != nil {
		var fn spec.LLMGetter
		if sp := graph.GetSpirit(ctx); sp != nil {
			fn = node.Spare(sp.GetSlot())
		}
		if fn == nil {
			return nil, "", fmt.Errorf("resource LLM: cannot load spec.LLMGetter")
		}
		return fn, "llmKey", nil
	}
	client, err := providerClient(input)
	if err != nil {
		return nil, "", err
	}
	return spec.LLMGetter(func() spec.LLM { return client }), "llmKey", nil
}

func providerClient(input map[string]*objects.Value) (spec.LLM, error) {
	provider, err := validation.RequireNonBlankStringInput(input, "provider")
	if err != nil {
		return nil, err
	}
	addr, err := validation.RequireNonBlankStringInput(input, "addr")
	if err != nil {
		return nil, err
	}
	apiKey, err := validation.RequireInputType[string](input, "apiKey", "string")
	if err != nil {
		return nil, err
	}
	version, err := validation.RequireInputType[string](input, "version", "string")
	if err != nil {
		return nil, err
	}
	autoBase64, err := validation.RequireInputType[bool](input, "autoBase64", "boolean")
	if err != nil {
		return nil, err
	}
	extraHeader, err := validation.RequireInputType[map[string]string](input, "extraHeader", "object")
	if err != nil {
		return nil, err
	}
	switch provider {
	case LLMProviderOpenAI:
		return llms.OpenAI{
			Addr:        addr,
			ApiKey:      apiKey,
			Version:     version,
			AutoBase64:  autoBase64,
			ExtraHeader: extraHeader,
		}, nil
	case LLMProviderAnthropic:
		cacheTTL, err := validation.RequireInputType[string](input, "cacheTTL", "string")
		if err != nil {
			return nil, err
		}
		betaFlags, err := validation.RequireInputType[[]string](input, "betaFlags", "array<string>")
		if err != nil {
			return nil, err
		}
		return llms.Anthropic{
			Addr:        addr,
			ApiKey:      apiKey,
			Version:     version,
			CacheTTL:    cacheTTL,
			AutoBase64:  autoBase64,
			ExtraHeader: extraHeader,
			BetaFlags:   betaFlags,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported LLM provider: %s", provider)
	}
}
