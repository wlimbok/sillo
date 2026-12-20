package ai

import (
	"context"

	"github.com/wlimbok/sillo/ai/jev"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// Jev 把 state、questions 和 assets 发给 System One，返回 answers、model 和 usage。
// Jev sends state, questions, and assets to System One and returns answers, model, and usage.
//
// 请求固定发到官方 System One 地址，模型固定是 jev-latest。apiKey 和 longContext 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。空的 apiKey 不写 Authorization，接口通常会拒绝。longContext 为 true 时请求带 TypeSafe-Danger-Zone-Long-Context: true。
// The request always uses the official System One endpoint and jev-latest. apiKey and longContext are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. An empty apiKey omits Authorization, and the endpoint usually rejects the request. longContext true sends TypeSafe-Danger-Zone-Long-Context: true.
//
// state、questions 和 assets 是 config 默认值，和 apiKey 一样。输入没有这个字段或值是 nil 时用字段值。非 nil 输入覆盖字段，空字符串和空表也算已经给出。state 必须是字符串、对象或数组。questions 是 jev.Questions，assets 是 jev.Assets。输出 answers 是 jev.Answers。题目 id 可以和这些字段同名。有 assets 或有 box 题时，请求带 TypeSafe-Danger-Zone-Images: true。至少要有一道题。
// state, questions, and assets are config defaults, the same as apiKey. An omitted input or a nil value uses the field. A non-nil input overrides the field, and an empty string or an empty table counts as given. state must be a string, an object, or an array. questions is a jev.Questions and assets is a jev.Assets. The output answers is a jev.Answers. A question id can match these field names. A request with assets or a box question sends TypeSafe-Danger-Zone-Images: true. At least one question is required.
//
// questions 是题目 id 到题目的 map。空表失败。每道题按 type 检查。choice 和 noul 的 criteria 是对象，score 的是数组，box 没有 criteria。instructions 和 criteria 里的值可以是字符串、对象、数组或 null。
// questions maps a question id to a question. An empty table fails. Each question is checked by type. criteria is an object for choice and noul, an array for score, and absent for box. instructions and the values inside criteria may be a string, an object, an array, or null.
//
// assets 是占位符到 jev asset 的 map。空表不发送。每个值的 type 可以不写，写了必须是 image。data_base64 是标准 base64，format 是 png、jpg 或 jpeg。part 不接受，因为这次请求是 JSON。
// assets maps a placeholder to a jev asset. An empty table sends nothing. type may be omitted, and if present it must be image. data_base64 is standard base64, and format is png, jpg, or jpeg. part is rejected because this request is JSON.
//
// 这是一次真实的网络请求。非 200 响应，或响应里缺少 model、usage 或某道题的答案，都是节点失败。它不重试。
// This is one real network request. A non-200 response, or a response missing model, usage, or one question's answer, fails the node. It does not retry.
//
// 可配合 JevQuestionsFromQuestion、JevAnswerFromAnswers 使用。
// Can be used with JevQuestionsFromQuestion and JevAnswerFromAnswers.
type Jev struct {
	ApiKey      string        `json:"apiKey,omitempty"`
	LongContext bool          `json:"longContext,omitempty"`
	State       any           `json:"state,omitempty"`
	Questions   jev.Questions `json:"questions,omitempty"`
	Assets      jev.Assets    `json:"assets,omitempty"`
}

func (node Jev) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"apiKey":      objects.NewValue(node.ApiKey),
		"longContext": objects.NewValue(node.LongContext),
		"state":       objects.NewValue(node.State),
		"questions":   objects.NewValue(node.Questions),
		"assets":      objects.NewValue(node.Assets),
	})
	apiKey, err := validation.RequireInputType[string](input, "apiKey", "string")
	if err != nil {
		return nil, err
	}
	longContext, err := validation.RequireInputType[bool](input, "longContext", "boolean")
	if err != nil {
		return nil, err
	}
	state, err := validation.RequireInputType[any](input, "state", "any")
	if err != nil {
		return nil, err
	}
	questions, err := validation.RequireInputType[jev.Questions](input, "questions", "object")
	if err != nil {
		return nil, err
	}
	assets, err := validation.RequireInputType[jev.Assets](input, "assets", "object")
	if err != nil {
		return nil, err
	}
	answeredModel, answered, usage, err := (jev.Client{ApiKey: apiKey, LongContext: longContext}).Call(ctx, state, questions, assets)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{
		"model":   objects.NewValue(answeredModel),
		"usage":   objects.NewValue(usage),
		"answers": objects.NewValue(answered),
	}, nil
}
