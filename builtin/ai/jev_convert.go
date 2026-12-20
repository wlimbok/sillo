package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/ai/jev"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// JevQuestionFromFields 按 type、instructions、criteria 做出一道 jev.Question。
// JevQuestionFromFields builds one jev.Question from type, instructions, and criteria.
//
// 输入 type，可选 instructions、criteria。输出 question。
// Input type, optional instructions and criteria. Output question.
//
// type、instructions、criteria 是 config 默认值。输入没有这个字段或值是 nil 时用字段值。非 nil 输入覆盖字段，空字符串也算已经给出。type 是 choice、score、noul 或 box。choice 和 noul 的 criteria 是对象，score 的是数组，box 没有 criteria。它不发请求。
// type, instructions, and criteria are config defaults. An omitted input or a nil value uses the field. A non-nil input overrides the field, and an empty string counts as given. type is choice, score, noul, or box. criteria is an object for choice and noul, an array for score, and absent for box. It does not make a request.
type JevQuestionFromFields struct {
	Type         string `json:"type,omitempty"`
	Instructions any    `json:"instructions,omitempty"`
	Criteria     any    `json:"criteria,omitempty"`
}

func (node JevQuestionFromFields) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"type":         objects.NewValue(node.Type),
		"instructions": objects.NewValue(node.Instructions),
		"criteria":     objects.NewValue(node.Criteria),
	})
	questionType, err := validation.RequireInputType[string](input, "type", "string")
	if err != nil {
		return nil, err
	}
	question := jev.Question{Type: questionType}
	instructions, err := validation.RequireInput(input, "instructions")
	if err != nil {
		return nil, err
	}
	if !instructions.IsNil() {
		question.Instructions = objects.ValueTo[any](instructions)
	}
	if question.Instructions != nil {
		if err := jev.ValidateContent(question.Instructions); err != nil {
			return nil, fmt.Errorf("input %q %w", "instructions", err)
		}
	}
	criteriaValue, err := validation.RequireInput(input, "criteria")
	if err != nil {
		return nil, err
	}
	var criteria any
	if !criteriaValue.IsNil() {
		criteria = objects.ValueTo[any](criteriaValue)
	}
	if criteria != nil {
		if converted, ok := jev.CriteriaMap(criteria); ok {
			question.Criteria = converted
		} else if converted, ok := jev.CriteriaList(criteria); ok {
			question.Criteria = converted
		} else {
			return nil, fmt.Errorf("input %q must be an object or array", "criteria")
		}
	}
	if err := jev.ValidateQuestion(question); err != nil {
		return nil, fmt.Errorf("input %q %w", "type", err)
	}
	return map[string]*objects.Value{"question": objects.NewValue(question)}, nil
}

// JevQuestionFromObject 把一个 object 转成 jev.Question。
// JevQuestionFromObject converts one object into a jev.Question.
//
// 输入 object。输出 question。object 要有 type，其余字段按题目规则检查。它不发请求。
// Input object. Output question. object must contain type, and the other fields are checked as a question. It does not make a request.
type JevQuestionFromObject struct {
	Object map[string]any `json:"object,omitempty"`
}

func (node JevQuestionFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"object": objects.NewValue(node.Object)})
	value, err := validation.RequireInput(input, "object")
	if err != nil {
		return nil, err
	}
	question := objects.ValueTo[jev.Question](value)
	if err := jev.ValidateQuestion(question); err != nil {
		return nil, fmt.Errorf("input %q %w", "object", err)
	}
	return map[string]*objects.Value{"question": objects.NewValue(question)}, nil
}

// ObjectFromJevQuestion 把 jev.Question 转成 object。
// ObjectFromJevQuestion converts a jev.Question into an object.
//
// 输入 question。输出 object。
// Input question. Output object.
type ObjectFromJevQuestion struct {
	Question jev.Question `json:"question,omitempty"`
}

func (node ObjectFromJevQuestion) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"question": objects.NewValue(node.Question)})
	value, err := validation.RequireInput(input, "question")
	if err != nil {
		return nil, err
	}
	object := objects.ValueTo[map[string]any](value)
	return map[string]*objects.Value{"object": objects.NewValue(object)}, nil
}

// FieldsFromJevQuestion 把 jev.Question 拆成 type、instructions 和 criteria。
// FieldsFromJevQuestion splits a jev.Question into type, instructions, and criteria.
//
// 输入 question。输出 type。有 instructions 或 criteria 时也输出。
// Input question. Output type, and instructions or criteria when they are present.
type FieldsFromJevQuestion struct {
	Question jev.Question `json:"question,omitempty"`
}

func (node FieldsFromJevQuestion) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"question": objects.NewValue(node.Question)})
	value, err := validation.RequireInput(input, "question")
	if err != nil {
		return nil, err
	}
	question := objects.ValueTo[jev.Question](value)
	output := map[string]*objects.Value{}
	if question.Type != "" {
		output["type"] = objects.NewValue(question.Type)
	}
	if question.Instructions != nil {
		output["instructions"] = objects.NewValue(question.Instructions)
	}
	if question.Criteria != nil {
		output["criteria"] = objects.NewValue(question.Criteria)
	}
	return output, nil
}

// JevAnswerFromObject 把一个 object 转成 jev.Answer。
// JevAnswerFromObject converts one object into a jev.Answer.
type JevAnswerFromObject struct {
	Object map[string]any `json:"object,omitempty"`
}

func (node JevAnswerFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"object": objects.NewValue(node.Object)})
	value, err := validation.RequireInput(input, "object")
	if err != nil {
		return nil, err
	}
	answer := objects.ValueTo[jev.Answer](value)
	switch answer.Type {
	case "", "choice", "score", "noul", "box":
	default:
		return nil, fmt.Errorf("input %q type is %s", "object", answer.Type)
	}
	return map[string]*objects.Value{"answer": objects.NewValue(answer)}, nil
}

// ObjectFromJevAnswer 把 jev.Answer 转成 object。
// ObjectFromJevAnswer converts a jev.Answer into an object.
type ObjectFromJevAnswer struct {
	Answer jev.Answer `json:"answer,omitempty"`
}

func (node ObjectFromJevAnswer) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"answer": objects.NewValue(node.Answer)})
	value, err := validation.RequireInput(input, "answer")
	if err != nil {
		return nil, err
	}
	object := objects.ValueTo[map[string]any](value)
	return map[string]*objects.Value{"object": objects.NewValue(object)}, nil
}

// JevAnswerFromFields 按字段做出一个 jev.Answer。
// JevAnswerFromFields builds one jev.Answer from fields.
//
// 输入 type，以及该 type 用到的 choice、score、noul、box、confidence、probabilities、legend。输出 answer。score 只在 type 为 score 时写入，noul 只在 type 为 noul 时写入。写入的 0 会留下。其它 type 这两个字段保持为空。
// Input type and the fields that type uses. Output answer. score is set only when type is score, and noul only when type is noul. A written 0 is kept. Other types leave both fields unset.
type JevAnswerFromFields struct {
	Type          string             `json:"type,omitempty"`
	Choice        string             `json:"choice,omitempty"`
	Score         float64            `json:"score,omitempty"`
	Noul          float64            `json:"noul,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Legend        map[string]string  `json:"legend,omitempty"`
	Box           map[string]float64 `json:"box,omitempty"`
}

func (node JevAnswerFromFields) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"type":          objects.NewValue(node.Type),
		"choice":        objects.NewValue(node.Choice),
		"score":         objects.NewValue(node.Score),
		"noul":          objects.NewValue(node.Noul),
		"confidence":    objects.NewValue(node.Confidence),
		"probabilities": objects.NewValue(node.Probabilities),
		"legend":        objects.NewValue(node.Legend),
		"box":           objects.NewValue(node.Box),
	})
	answerType, err := validation.RequireInputType[string](input, "type", "string")
	if err != nil {
		return nil, err
	}
	answer := jev.Answer{Type: answerType}
	choice, err := validation.RequireInputType[string](input, "choice", "string")
	if err != nil {
		return nil, err
	}
	answer.Choice = choice
	if answerType == "score" {
		score, err := validation.RequireInputType[float64](input, "score", "number")
		if err != nil {
			return nil, err
		}
		answer.Score = &score
	}
	if answerType == "noul" {
		noul, err := validation.RequireInputType[float64](input, "noul", "number")
		if err != nil {
			return nil, err
		}
		answer.Noul = &noul
	}
	if value, exists := input["confidence"]; exists && value != nil && !value.IsNil() {
		confidence, err := validation.RequireInputType[float64](input, "confidence", "number")
		if err != nil {
			return nil, err
		}
		answer.Confidence = &confidence
	}
	probabilities, err := validation.RequireInputType[map[string]float64](input, "probabilities", "object")
	if err != nil {
		return nil, err
	}
	answer.Probabilities = probabilities
	legend, err := validation.RequireInputType[map[string]string](input, "legend", "object")
	if err != nil {
		return nil, err
	}
	answer.Legend = legend
	box, err := validation.RequireInputType[map[string]float64](input, "box", "object")
	if err != nil {
		return nil, err
	}
	answer.Box = box
	switch answer.Type {
	case "", "choice", "score", "noul", "box":
	default:
		return nil, fmt.Errorf("input %q type is %s", "type", answer.Type)
	}
	return map[string]*objects.Value{"answer": objects.NewValue(answer)}, nil
}

// JevAssetFromObject 把一个 object 转成 jev.Asset。
// JevAssetFromObject converts one object into a jev.Asset.
type JevAssetFromObject struct {
	Object map[string]any `json:"object,omitempty"`
}

func (node JevAssetFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"object": objects.NewValue(node.Object)})
	value, err := validation.RequireInput(input, "object")
	if err != nil {
		return nil, err
	}
	asset := objects.ValueTo[jev.Asset](value)
	if err := jev.ValidateAsset(asset); err != nil {
		return nil, fmt.Errorf("input %q %w", "object", err)
	}
	return map[string]*objects.Value{"asset": objects.NewValue(asset)}, nil
}

// ObjectFromJevAsset 把 jev.Asset 转成 object。
// ObjectFromJevAsset converts a jev.Asset into an object.
type ObjectFromJevAsset struct {
	Asset jev.Asset `json:"asset,omitempty"`
}

func (node ObjectFromJevAsset) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"asset": objects.NewValue(node.Asset)})
	value, err := validation.RequireInput(input, "asset")
	if err != nil {
		return nil, err
	}
	object := objects.ValueTo[map[string]any](value)
	return map[string]*objects.Value{"object": objects.NewValue(object)}, nil
}

// JevAssetFromFields 按 dataBase64 和 format 做出一个 jev.Asset。
// JevAssetFromFields builds one jev.Asset from dataBase64 and format.
type JevAssetFromFields struct {
	Type       string `json:"type,omitempty"`
	DataBase64 string `json:"dataBase64,omitempty"`
	Format     string `json:"format,omitempty"`
}

func (node JevAssetFromFields) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"type":       objects.NewValue(node.Type),
		"dataBase64": objects.NewValue(node.DataBase64),
		"format":     objects.NewValue(node.Format),
	})
	assetType, err := validation.RequireInputType[string](input, "type", "string")
	if err != nil {
		return nil, err
	}
	data, err := validation.RequireInputType[string](input, "dataBase64", "string")
	if err != nil {
		return nil, err
	}
	format, err := validation.RequireInputType[string](input, "format", "string")
	if err != nil {
		return nil, err
	}
	asset := jev.Asset{Type: assetType, DataBase64: data, Format: format}
	if err := jev.ValidateAsset(asset); err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"asset": objects.NewValue(asset)}, nil
}

// FieldsFromJevAsset 把 jev.Asset 拆成 type、dataBase64 和 format。
// FieldsFromJevAsset splits a jev.Asset into type, dataBase64, and format.
type FieldsFromJevAsset struct {
	Asset jev.Asset `json:"asset,omitempty"`
}

func (node FieldsFromJevAsset) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"asset": objects.NewValue(node.Asset)})
	value, err := validation.RequireInput(input, "asset")
	if err != nil {
		return nil, err
	}
	asset := objects.ValueTo[jev.Asset](value)
	output := map[string]*objects.Value{
		"dataBase64": objects.NewValue(asset.DataBase64),
		"format":     objects.NewValue(asset.Format),
	}
	if asset.Type != "" {
		output["type"] = objects.NewValue(asset.Type)
	}
	return output, nil
}

// FieldsFromJevAnswer 按 type 拆开一个 jev.Answer。
// FieldsFromJevAnswer splits one jev.Answer according to its type.
//
// 输入 answer。choice 输出 choice、confidence、probabilities。score 再输出 score、legend。noul 输出 noul。score 或 noul 为空时不输出该字段，不把它当成 0。box 输出 box，有 confidence 时也输出。另外都输出 type。空的 type 不输出字段。
// Input answer. choice outputs choice, confidence, and probabilities. score also outputs score and legend. noul outputs noul. A nil score or noul is not output, and it is not turned into 0. box outputs box, and confidence when it is present. Each of these also outputs type. An empty type outputs no fields.
//
// answer 是 config 默认值。没有输入时用字段值。值必须是 jev.Answer。
// answer is a config default. An omitted input uses the field. The value must be a jev.Answer.
type FieldsFromJevAnswer struct {
	Answer jev.Answer `json:"answer,omitempty"`
}

func (node FieldsFromJevAnswer) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"answer": objects.NewValue(node.Answer),
	})
	value, err := validation.RequireInput(input, "answer")
	if err != nil {
		return nil, err
	}
	result := objects.ValueTo[jev.Answer](value)
	if result.Type == "" {
		return map[string]*objects.Value{}, nil
	}
	output := map[string]*objects.Value{"type": objects.NewValue(result.Type)}
	var confidence float64
	if result.Confidence != nil {
		confidence = *result.Confidence
	}
	switch result.Type {
	case "choice":
		output["choice"] = objects.NewValue(result.Choice)
		output["confidence"] = objects.NewValue(confidence)
		output["probabilities"] = objects.NewValue(result.Probabilities)
	case "score":
		if result.Score != nil {
			output["score"] = objects.NewValue(*result.Score)
		}
		output["confidence"] = objects.NewValue(confidence)
		output["legend"] = objects.NewValue(result.Legend)
		output["probabilities"] = objects.NewValue(result.Probabilities)
	case "noul":
		if result.Noul != nil {
			output["noul"] = objects.NewValue(*result.Noul)
		}
	case "box":
		output["box"] = objects.NewValue(result.Box)
		if result.Confidence != nil {
			output["confidence"] = objects.NewValue(*result.Confidence)
		}
	default:
		return nil, fmt.Errorf("input %q type is %s", "answer", result.Type)
	}
	return output, nil
}

// JevQuestionFromQuestions 按输出字段名从 jev.Questions 取出 jev.Question。
// JevQuestionFromQuestions takes jev.Question values out of jev.Questions. The output field name is the question id.
//
// questions 是 config 默认值。输入没有这个字段或值是 nil 时用字段值。非 nil 输入整表替换。
// questions is a config default. An omitted input or a nil value uses the field. A non-nil input replaces the whole table.
type JevQuestionFromQuestions struct {
	Questions jev.Questions `json:"questions,omitempty"`
}

func (node JevQuestionFromQuestions) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"questions": objects.NewValue(node.Questions)})
	value, err := validation.RequireInput(input, "questions")
	if err != nil {
		return nil, err
	}
	questions := objects.ValueTo[jev.Questions](value)
	output := map[string]*objects.Value{}
	for id, question := range questions {
		output[id] = objects.NewValue(question)
	}
	return output, nil
}

// JevQuestionsFromQuestion 把多道 jev.Question 合成 jev.Questions。字段名是题目 id。没有 config。
// JevQuestionsFromQuestion combines jev.Question inputs into jev.Questions. The field name is the question id. It has no config.
//
// 每个输入都是一道题。显式 nil 不放进表。
// Every input is one question. An explicit nil is left out.
type JevQuestionsFromQuestion struct{}

func (node JevQuestionsFromQuestion) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	questions := jev.Questions{}
	for id, value := range input {
		if value == nil || value.IsNil() {
			continue
		}
		question := objects.ValueTo[jev.Question](value)
		if err := jev.ValidateQuestion(question); err != nil {
			return nil, fmt.Errorf("input %q %w", id, err)
		}
		questions[id] = question
	}
	return map[string]*objects.Value{"questions": objects.NewValue(questions)}, nil
}

// JevAnswersFromAnswer 把多个 jev.Answer 合成 jev.Answers。字段名是 id。没有 config。
// JevAnswersFromAnswer combines jev.Answer inputs into jev.Answers. The field name is the id. It has no config.
//
// 每个输入都是一个答案。显式 nil 不放进表。
// Every input is one answer. An explicit nil is left out.
type JevAnswersFromAnswer struct{}

func (node JevAnswersFromAnswer) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	answers := jev.Answers{}
	for id, value := range input {
		if value == nil || value.IsNil() {
			continue
		}
		answers[id] = objects.ValueTo[jev.Answer](value)
	}
	return map[string]*objects.Value{"answers": objects.NewValue(answers)}, nil
}

// JevAnswerFromAnswers 按输出字段名从 jev.Answers 取出 jev.Answer。
// JevAnswerFromAnswers takes jev.Answer values out of jev.Answers. The output field name is the question id.
//
// answers 是 config 默认值。输入没有这个字段或值是 nil 时用字段值。非 nil 输入整表替换。
// answers is a config default. An omitted input or a nil value uses the field. A non-nil input replaces the whole table.
type JevAnswerFromAnswers struct {
	Answers jev.Answers `json:"answers,omitempty"`
}

func (node JevAnswerFromAnswers) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"answers": objects.NewValue(node.Answers)})
	value, err := validation.RequireInput(input, "answers")
	if err != nil {
		return nil, err
	}
	answers := objects.ValueTo[jev.Answers](value)
	output := map[string]*objects.Value{}
	for id, answer := range answers {
		output[id] = objects.NewValue(answer)
	}
	return output, nil
}

// JevAssetsFromAsset 把多个 jev.Asset 合成 jev.Assets。字段名是占位符。没有 config。
// JevAssetsFromAsset combines jev.Asset inputs into jev.Assets. The field name is the placeholder. It has no config.
//
// 每个输入都是一张图片。显式 nil 不放进表。
// Every input is one image. An explicit nil is left out.
type JevAssetsFromAsset struct{}

func (node JevAssetsFromAsset) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	assets := jev.Assets{}
	for id, value := range input {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("asset key is empty")
		}
		if value == nil || value.IsNil() {
			continue
		}
		asset := objects.ValueTo[jev.Asset](value)
		if err := jev.ValidateAsset(asset); err != nil {
			return nil, fmt.Errorf("input %q %w", id, err)
		}
		assets[id] = asset
	}
	return map[string]*objects.Value{"assets": objects.NewValue(assets)}, nil
}

// JevAssetFromAssets 按输出字段名从 jev.Assets 取出 jev.Asset。
// JevAssetFromAssets takes jev.Asset values out of jev.Assets. The output field name is the placeholder.
//
// assets 是 config 默认值。输入没有这个字段或值是 nil 时用字段值。非 nil 输入整表替换。
// assets is a config default. An omitted input or a nil value uses the field. A non-nil input replaces the whole table.
type JevAssetFromAssets struct {
	Assets jev.Assets `json:"assets,omitempty"`
}

func (node JevAssetFromAssets) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"assets": objects.NewValue(node.Assets)})
	value, err := validation.RequireInput(input, "assets")
	if err != nil {
		return nil, err
	}
	assets := objects.ValueTo[jev.Assets](value)
	output := map[string]*objects.Value{}
	for id, asset := range assets {
		output[id] = objects.NewValue(asset)
	}
	return output, nil
}

// JevQuestionsFromObject 把一个 object 转成 jev.Questions。字段名是 id。
// JevQuestionsFromObject converts one object into jev.Questions. The field name is the id.
//
// 输入 object。输出 questions。每个值是一道题。空对象是空表。它不发请求。
// Input object. Output questions. Each value is one question. An empty object is an empty table. It does not make a request.
type JevQuestionsFromObject struct {
	Object map[string]any `json:"object,omitempty"`
}

func (node JevQuestionsFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"object": objects.NewValue(node.Object)})
	value, err := validation.RequireInput(input, "object")
	if err != nil {
		return nil, err
	}
	questions := objects.ValueTo[jev.Questions](value)
	if questions == nil {
		return nil, fmt.Errorf("input %q must be an object", "object")
	}
	for id, question := range questions {
		if err := jev.ValidateQuestion(question); err != nil {
			return nil, fmt.Errorf("input %q %w", id, err)
		}
	}
	return map[string]*objects.Value{"questions": objects.NewValue(questions)}, nil
}

// ObjectFromJevQuestions 把 jev.Questions 转成 object。
// ObjectFromJevQuestions converts jev.Questions into an object.
//
// 输入 questions。输出 object。空表是空对象。
// Input questions. Output object. An empty table is an empty object.
type ObjectFromJevQuestions struct {
	Questions jev.Questions `json:"questions,omitempty"`
}

func (node ObjectFromJevQuestions) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"questions": objects.NewValue(node.Questions)})
	value, err := validation.RequireInput(input, "questions")
	if err != nil {
		return nil, err
	}
	object := objects.ValueTo[map[string]any](value)
	if object == nil {
		object = map[string]any{}
	}
	return map[string]*objects.Value{"object": objects.NewValue(object)}, nil
}

// JevAnswersFromObject 把一个 object 转成 jev.Answers。字段名是 id。
// JevAnswersFromObject converts one object into jev.Answers. The field name is the id.
//
// 输入 object。输出 answers。每个值是一个答案。空对象是空表。它不发请求。
// Input object. Output answers. Each value is one answer. An empty object is an empty table. It does not make a request.
type JevAnswersFromObject struct {
	Object map[string]any `json:"object,omitempty"`
}

func (node JevAnswersFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"object": objects.NewValue(node.Object)})
	value, err := validation.RequireInput(input, "object")
	if err != nil {
		return nil, err
	}
	answers := objects.ValueTo[jev.Answers](value)
	if answers == nil {
		return nil, fmt.Errorf("input %q must be an object", "object")
	}
	for id, answer := range answers {
		switch answer.Type {
		case "", "choice", "score", "noul", "box":
		default:
			return nil, fmt.Errorf("input %q type is %s", id, answer.Type)
		}
	}
	return map[string]*objects.Value{"answers": objects.NewValue(answers)}, nil
}

// ObjectFromJevAnswers 把 jev.Answers 转成 object。
// ObjectFromJevAnswers converts jev.Answers into an object.
//
// 输入 answers。输出 object。空表是空对象。
// Input answers. Output object. An empty table is an empty object.
type ObjectFromJevAnswers struct {
	Answers jev.Answers `json:"answers,omitempty"`
}

func (node ObjectFromJevAnswers) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"answers": objects.NewValue(node.Answers)})
	value, err := validation.RequireInput(input, "answers")
	if err != nil {
		return nil, err
	}
	object := objects.ValueTo[map[string]any](value)
	if object == nil {
		object = map[string]any{}
	}
	return map[string]*objects.Value{"object": objects.NewValue(object)}, nil
}

// JevAssetsFromObject 把一个 object 转成 jev.Assets。字段名是占位符。
// JevAssetsFromObject converts one object into jev.Assets. The field name is the placeholder.
//
// 输入 object。输出 assets。每个值是一张图片。空对象是空表。它不发请求。
// Input object. Output assets. Each value is one asset. An empty object is an empty table. It does not make a request.
type JevAssetsFromObject struct {
	Object map[string]any `json:"object,omitempty"`
}

func (node JevAssetsFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"object": objects.NewValue(node.Object)})
	value, err := validation.RequireInput(input, "object")
	if err != nil {
		return nil, err
	}
	assets := objects.ValueTo[jev.Assets](value)
	if assets == nil {
		return nil, fmt.Errorf("input %q must be an object", "object")
	}
	for id, asset := range assets {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("asset key is empty")
		}
		if err := jev.ValidateAsset(asset); err != nil {
			return nil, fmt.Errorf("input %q %w", id, err)
		}
	}
	return map[string]*objects.Value{"assets": objects.NewValue(assets)}, nil
}

// ObjectFromJevAssets 把 jev.Assets 转成 object。
// ObjectFromJevAssets converts jev.Assets into an object.
//
// 输入 assets。输出 object。空表是空对象。
// Input assets. Output object. An empty table is an empty object.
type ObjectFromJevAssets struct {
	Assets jev.Assets `json:"assets,omitempty"`
}

func (node ObjectFromJevAssets) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{"assets": objects.NewValue(node.Assets)})
	value, err := validation.RequireInput(input, "assets")
	if err != nil {
		return nil, err
	}
	object := objects.ValueTo[map[string]any](value)
	if object == nil {
		object = map[string]any{}
	}
	return map[string]*objects.Value{"object": objects.NewValue(object)}, nil
}
