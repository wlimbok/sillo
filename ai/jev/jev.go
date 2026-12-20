// Package jev 是 System One 的客户端。不经过图也能调用。
// Package jev is the System One client. It can be called without a graph.
package jev

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/wlimbok/sillo/ai/spec"
)

const (
	// Addr 是 System One 的官方地址。
	// Addr is the official System One endpoint.
	Addr = "https://api.typesafe.ai/v1/systemone"
	// Model 是这次请求使用的模型。
	// Model is the model this request uses.
	Model = "jev-latest"
)

// Question 是一道题。type 是 choice、score、noul 或 box。
// Question is one question. type is choice, score, noul, or box.
type Question struct {
	Type         string `json:"type"`
	Instructions any    `json:"instructions,omitempty"`
	Criteria     any    `json:"criteria,omitempty"`
}

// Answer 是一道题的答案。type 与对应题目相同。Score 和 Noul 为空表示这个答案没有该字段，指向 0 表示值是 0。
// Answer is one question's answer. type matches that question. A nil Score or Noul means the answer has no such field. A pointer to 0 is the value 0.
type Answer struct {
	Type          string             `json:"type,omitempty"`
	Choice        string             `json:"choice,omitempty"`
	Score         *float64           `json:"score,omitempty"`
	Noul          *float64           `json:"noul,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Legend        map[string]string  `json:"legend,omitempty"`
	Box           map[string]float64 `json:"box,omitempty"`
}

// Asset 是一张图片。type 可以不写，写了必须是 image。
// Asset is one image. type may be omitted, and if present it must be image.
type Asset struct {
	Type       string `json:"type,omitempty"`
	DataBase64 string `json:"data_base64"`
	Format     string `json:"format"`
	Part       string `json:"part,omitempty"`
}

// Questions 是题目 id 到题目的表。
// Questions maps a question id to a question.
type Questions map[string]Question

// Answers 是题目 id 到答案的表。
// Answers maps a question id to an answer.
type Answers map[string]Answer

// Assets 是占位符到图片的表。
// Assets maps a placeholder to an image.
type Assets map[string]Asset

// Client 是 System One 客户端。ApiKey 为空则不写 Authorization。LongContext 为 true 时请求带长上下文头。
// Client is a System One client. An empty ApiKey omits Authorization. LongContext true sends the long-context header.
type Client struct {
	ApiKey      string
	LongContext bool
}

// Call 把 state、questions 和 assets 发给 System One，返回回答的模型、答案和 usage。
// Call sends state, questions, and assets to System One and returns the answering model, answers, and usage.
func (client Client) Call(ctx context.Context, state any, questions Questions, assets Assets) (string, Answers, spec.Usage, error) {
	if err := ValidateContent(state); err != nil {
		return "", nil, spec.Usage{}, err
	}
	if len(questions) == 0 {
		return "", nil, spec.Usage{}, fmt.Errorf("jev requires a question")
	}
	for id, question := range questions {
		if err := ValidateQuestion(question); err != nil {
			return "", nil, spec.Usage{}, fmt.Errorf("question %q: %w", id, err)
		}
	}
	if len(assets) > 0 {
		if err := ValidateAssets(assets); err != nil {
			return "", nil, spec.Usage{}, err
		}
	}
	payloadObject := map[string]any{
		"model":     Model,
		"state":     state,
		"questions": questions,
	}
	if len(assets) > 0 {
		payloadObject["assets"] = assets
	}
	payload, err := json.Marshal(payloadObject)
	if err != nil {
		return "", nil, spec.Usage{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, Addr, bytes.NewReader(payload))
	if err != nil {
		return "", nil, spec.Usage{}, err
	}
	request.Header.Set("content-type", "application/json")
	if client.ApiKey != "" {
		request.Header.Set("authorization", "Bearer "+client.ApiKey)
	}
	if client.LongContext {
		request.Header["TypeSafe-Danger-Zone-Long-Context"] = []string{"true"}
	}
	images := len(assets) > 0
	if !images {
		for _, question := range questions {
			if question.Type == "box" {
				images = true
				break
			}
		}
	}
	if images {
		request.Header["TypeSafe-Danger-Zone-Images"] = []string{"true"}
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", nil, spec.Usage{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", nil, spec.Usage{}, err
	}
	if response.StatusCode != http.StatusOK {
		return "", nil, spec.Usage{}, fmt.Errorf("jev request failed with HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "", nil, spec.Usage{}, fmt.Errorf("jev response is not an object: %w", err)
	}
	model, ok := decoded["model"].(string)
	if !ok || model == "" {
		return "", nil, spec.Usage{}, fmt.Errorf("jev response is missing model")
	}
	rawAnswers, ok := decoded["answers"].(map[string]any)
	if !ok || len(rawAnswers) == 0 {
		return "", nil, spec.Usage{}, fmt.Errorf("jev response is missing answers")
	}
	rawUsage, ok := decoded["usage"].(map[string]any)
	if !ok {
		return "", nil, spec.Usage{}, fmt.Errorf("jev response is missing usage")
	}
	usage := spec.Usage{}
	if number, ok := rawUsage["input_tokens"].(float64); ok {
		usage.InputTokens = int(number)
	}
	if number, ok := rawUsage["output_tokens"].(float64); ok {
		usage.OutputTokens = int(number)
	}
	if number, ok := rawUsage["cache_creation_input_tokens"].(float64); ok {
		usage.CacheCreationInputTokens = int(number)
	}
	if number, ok := rawUsage["cache_read_input_tokens"].(float64); ok {
		usage.CacheReadInputTokens = int(number)
	}
	answers := Answers{}
	for id, question := range questions {
		raw, ok := rawAnswers[id].(map[string]any)
		if !ok {
			return "", nil, spec.Usage{}, fmt.Errorf("jev response is missing answer %q", id)
		}
		answer, err := readAnswer(question, raw)
		if err != nil {
			return "", nil, spec.Usage{}, fmt.Errorf("question %q: %w", id, err)
		}
		answers[id] = answer
	}
	return model, answers, usage, nil
}

// ValidateQuestion 检查一道题的 type、instructions 和 criteria。
// ValidateQuestion checks one question's type, instructions, and criteria.
func ValidateQuestion(question Question) error {
	switch question.Type {
	case "choice":
		criteria, ok := CriteriaMap(question.Criteria)
		if !ok || len(criteria) == 0 {
			return fmt.Errorf("must contain at least one option")
		}
		for _, value := range criteria {
			if value != nil {
				if err := ValidateContent(value); err != nil {
					return err
				}
			}
		}
		if question.Instructions != nil {
			if err := ValidateContent(question.Instructions); err != nil {
				return err
			}
		}
		return nil
	case "score":
		criteria, ok := CriteriaList(question.Criteria)
		if !ok || len(criteria) < 1 || len(criteria) > 10 {
			return fmt.Errorf("must contain 1 to 10 levels")
		}
		for _, level := range criteria {
			if level != nil {
				if err := ValidateContent(level); err != nil {
					return err
				}
			}
		}
		if question.Instructions != nil {
			if err := ValidateContent(question.Instructions); err != nil {
				return err
			}
		}
		return nil
	case "noul":
		if question.Instructions != nil {
			if err := ValidateContent(question.Instructions); err != nil {
				return err
			}
		}
		instructionsPresent := question.Instructions != nil
		if text, ok := question.Instructions.(string); ok {
			instructionsPresent = strings.TrimSpace(text) != ""
		}
		if question.Criteria == nil {
			if !instructionsPresent {
				return fmt.Errorf("instructions is required")
			}
			return nil
		}
		criteria, ok := CriteriaMap(question.Criteria)
		if !ok {
			return fmt.Errorf("criteria must be an object")
		}
		for name, value := range criteria {
			if name != "true" && name != "false" {
				return fmt.Errorf("criteria key %q is not true or false", name)
			}
			if value != nil {
				if err := ValidateContent(value); err != nil {
					return err
				}
			}
		}
		if !instructionsPresent && len(criteria) == 0 {
			return fmt.Errorf("instructions is required")
		}
		return nil
	case "box":
		if question.Instructions != nil {
			if err := ValidateContent(question.Instructions); err != nil {
				return err
			}
		}
		instructionsPresent := question.Instructions != nil
		if text, ok := question.Instructions.(string); ok {
			instructionsPresent = strings.TrimSpace(text) != ""
		}
		if !instructionsPresent {
			return fmt.Errorf("instructions is required")
		}
		if question.Criteria != nil {
			return fmt.Errorf("criteria is not allowed")
		}
		return nil
	default:
		return fmt.Errorf("must be a jev choice, score, noul, or box")
	}
}

// CriteriaMap 把 criteria 读成对象。map[string]string 会转成 map[string]any。
// CriteriaMap reads criteria as an object. A map[string]string is converted to map[string]any.
func CriteriaMap(value any) (map[string]any, bool) {
	switch criteria := value.(type) {
	case map[string]any:
		return criteria, true
	case map[string]string:
		converted := make(map[string]any, len(criteria))
		for key, item := range criteria {
			converted[key] = item
		}
		return converted, true
	default:
		return nil, false
	}
}

// CriteriaList 把 criteria 读成数组。[]string 会转成 []any。
// CriteriaList reads criteria as an array. A []string is converted to []any.
func CriteriaList(value any) ([]any, bool) {
	switch criteria := value.(type) {
	case []any:
		return criteria, true
	case []string:
		converted := make([]any, len(criteria))
		for index, item := range criteria {
			converted[index] = item
		}
		return converted, true
	default:
		return nil, false
	}
}

// ValidateAsset 检查一张图片的 type、data_base64 和 format。
// ValidateAsset checks one image's type, data_base64, and format.
func ValidateAsset(asset Asset) error {
	if asset.Part != "" {
		return fmt.Errorf("uses part, this request is JSON and needs data_base64")
	}
	if asset.Type != "" && asset.Type != "image" {
		return fmt.Errorf("type must be image")
	}
	if asset.DataBase64 == "" || strings.ContainsAny(asset.DataBase64, " \t\r\n") {
		return fmt.Errorf("data_base64 must be standard base64")
	}
	if _, err := base64.StdEncoding.DecodeString(asset.DataBase64); err != nil {
		return fmt.Errorf("data_base64 must be standard base64")
	}
	switch asset.Format {
	case "png", "jpg", "jpeg":
		return nil
	default:
		return fmt.Errorf("format must be png, jpg, or jpeg")
	}
}

// ValidateAssets 检查图片表的占位符和每一张图片。
// ValidateAssets checks the placeholders and each image in an asset table.
func ValidateAssets(assets Assets) error {
	var total int
	for key, asset := range assets {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("asset key is empty")
		}
		size := len(key)
		if size > 1024 {
			return fmt.Errorf("asset key %q is longer than 1024 bytes", key)
		}
		total += size
		if total > 65536 {
			return fmt.Errorf("asset keys are longer than 65536 bytes")
		}
		if err := ValidateAsset(asset); err != nil {
			return fmt.Errorf("asset %q %w", key, err)
		}
	}
	return nil
}

// ValidateContent 检查内容是字符串、对象或数组。
// ValidateContent checks that content is a string, an object, or an array.
func ValidateContent(value any) error {
	if value == nil {
		return fmt.Errorf("must be a string, object, or array")
	}
	switch value.(type) {
	case string, map[string]any, []any:
		return nil
	default:
		return fmt.Errorf("must be a string, object, or array")
	}
}

func readAnswer(question Question, raw map[string]any) (Answer, error) {
	answered, _ := raw["type"].(string)
	if answered == "" {
		return Answer{}, fmt.Errorf("jev response is missing type")
	}
	if answered != question.Type {
		return Answer{}, fmt.Errorf("jev response type is %s", answered)
	}
	switch answered {
	case "choice":
		choice, ok := raw["choice"].(string)
		if !ok || choice == "" {
			return Answer{}, fmt.Errorf("jev response is missing choice")
		}
		confidence, err := responseNumber(raw, "confidence")
		if err != nil {
			return Answer{}, err
		}
		probabilities, err := numberMap(raw, "probabilities")
		if err != nil {
			return Answer{}, err
		}
		return Answer{Type: "choice", Choice: choice, Confidence: &confidence, Probabilities: probabilities}, nil
	case "score":
		score, err := responseNumber(raw, "score")
		if err != nil {
			return Answer{}, err
		}
		confidence, err := responseNumber(raw, "confidence")
		if err != nil {
			return Answer{}, err
		}
		rawLegend, ok := raw["legend"].(map[string]any)
		if !ok {
			return Answer{}, fmt.Errorf("jev response is missing legend")
		}
		legend := make(map[string]string, len(rawLegend))
		for name, item := range rawLegend {
			text, ok := item.(string)
			if !ok {
				return Answer{}, fmt.Errorf("jev response field %q must be a string", name)
			}
			legend[name] = text
		}
		probabilities, err := numberMap(raw, "probabilities")
		if err != nil {
			return Answer{}, err
		}
		return Answer{Type: "score", Score: &score, Confidence: &confidence, Legend: legend, Probabilities: probabilities}, nil
	case "noul":
		noul, err := responseNumber(raw, "noul")
		if err != nil {
			return Answer{}, err
		}
		return Answer{Type: "noul", Noul: &noul}, nil
	case "box":
		box, ok := raw["box"].(map[string]any)
		if !ok {
			return Answer{}, fmt.Errorf("jev response is missing box")
		}
		edges := map[string]float64{}
		for _, edge := range []string{"top", "bottom", "left", "right"} {
			number, err := responseNumber(box, edge)
			if err != nil {
				return Answer{}, err
			}
			edges[edge] = number
		}
		answer := Answer{Type: "box", Box: edges}
		if raw["confidence"] != nil {
			confidence, err := responseNumber(raw, "confidence")
			if err != nil {
				return Answer{}, err
			}
			answer.Confidence = &confidence
		}
		return answer, nil
	default:
		return Answer{}, fmt.Errorf("not a jev question")
	}
}

func responseNumber(object map[string]any, key string) (float64, error) {
	number, ok := object[key].(float64)
	if !ok {
		return 0, fmt.Errorf("jev response field %q must be a number", key)
	}
	return number, nil
}

func numberMap(object map[string]any, key string) (map[string]float64, error) {
	raw, ok := object[key].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("jev response is missing %s", key)
	}
	numbers := make(map[string]float64, len(raw))
	for name := range raw {
		number, err := responseNumber(raw, name)
		if err != nil {
			return nil, err
		}
		numbers[name] = number
	}
	return numbers, nil
}
