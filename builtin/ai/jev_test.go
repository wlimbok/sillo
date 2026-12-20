package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/jev"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestJevChoiceFromObjectAndRequest(t *testing.T) {
	converted, err := (JevQuestionFromFields{}).Perform(context.Background(), map[string]*objects.Value{
		"type":         objects.NewValue("choice"),
		"criteria":     objects.NewValue(map[string]string{"technical": "bugs", "billing": "payment"}),
		"instructions": objects.NewValue("Which team"),
	})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	choice := objects.ValueTo[jev.Question](converted["question"])
	criteria, _ := choice.Criteria.(map[string]any)
	if choice.Type != "choice" || criteria["technical"] != "bugs" || choice.Instructions != "Which team" {
		t.Fatalf("choice: %#v", choice)
	}

	var gotAuth, gotURL string
	var gotBody map[string]any
	withTavilyTransport(t, func(request *http.Request) (*http.Response, error) {
		gotAuth = request.Header.Get("Authorization")
		gotURL = request.URL.String()
		raw, _ := io.ReadAll(request.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("body: %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"model":"jev-1","answers":{"department":{"type":"choice","choice":"technical","confidence":0.9,"probabilities":{"technical":0.9}}},"usage":{"input_tokens":3,"output_tokens":1}}`)),
			Header:     make(http.Header),
		}, nil
	})

	output, err := (Jev{ApiKey: "secret"}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue(map[string]any{"ticket": "cannot log in"}),
		"questions": objects.NewValue(jev.Questions{"department": objects.ValueTo[jev.Question](converted["question"])}),
	})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if gotAuth != "Bearer secret" || gotURL != jev.Addr || gotBody["model"] != jev.Model {
		t.Fatalf("request auth=%q url=%q model=%#v", gotAuth, gotURL, gotBody["model"])
	}
	sent := gotBody["questions"].(map[string]any)["department"].(map[string]any)
	sentCriteria := sent["criteria"].(map[string]any)
	if sent["type"] != "choice" || sent["instructions"] != "Which team" || sentCriteria["technical"] != "bugs" {
		t.Fatalf("sent: %#v", sent)
	}
	result := objects.ValueTo[jev.Answers](output["answers"])["department"]
	fields, err := (FieldsFromJevAnswer{}).Perform(context.Background(), map[string]*objects.Value{
		"answer": objects.NewValue(result),
	})
	if err != nil {
		t.Fatalf("fields: %v", err)
	}
	if objects.ValueTo[string](fields["choice"]) != "technical" || objects.ValueTo[float64](fields["confidence"]) != 0.9 {
		t.Fatalf("fields: %#v", fields)
	}
	if _, exists := fields["score"]; exists {
		t.Fatalf("choice result returned score: %#v", fields)
	}
}

func TestJevRejectsPlainObject(t *testing.T) {
	_, err := (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("text"),
		"questions": objects.NewValue(map[string]any{"department": map[string]any{"type": "other"}}),
	})
	if err == nil || !strings.Contains(err.Error(), "question") {
		t.Fatalf("plain object: %v", err)
	}
	_, err = (JevQuestionFromFields{}).Perform(context.Background(), map[string]*objects.Value{
		"type":     objects.NewValue("choice"),
		"criteria": objects.NewValue(map[string]string{}),
	})
	if err == nil || !strings.Contains(err.Error(), "type") {
		t.Fatalf("empty options: %v", err)
	}
	_, err = (JevQuestionFromFields{}).Perform(context.Background(), map[string]*objects.Value{
		"type":     objects.NewValue("choice"),
		"criteria": objects.NewValue(map[string]any{"technical": 1}),
	})
	if err == nil || !strings.Contains(err.Error(), "type") {
		t.Fatalf("option value: %v", err)
	}
	_, err = (JevQuestionFromFields{}).Perform(context.Background(), map[string]*objects.Value{
		"type":     objects.NewValue("score"),
		"criteria": objects.NewValue([]string{}),
	})
	if err == nil || !strings.Contains(err.Error(), "type") {
		t.Fatalf("empty levels: %v", err)
	}
	_, err = (JevQuestionFromFields{}).Perform(context.Background(), map[string]*objects.Value{
		"type":         objects.NewValue("noul"),
		"instructions": objects.NewValue(1),
	})
	if err == nil || !strings.Contains(err.Error(), "instructions") {
		t.Fatalf("statement type: %v", err)
	}
}

func TestOtherJevQuestionsAndHTTPError(t *testing.T) {
	withTavilyTransport(t, func(request *http.Request) (*http.Response, error) {
		var got map[string]any
		raw, _ := io.ReadAll(request.Body)
		_ = json.Unmarshal(raw, &got)
		questions := got["questions"].(map[string]any)
		urgent := questions["urgent"].(map[string]any)
		if urgent["instructions"] != "It is urgent" {
			t.Errorf("noul statement: %#v", urgent["instructions"])
		}
		if _, ok := urgent["criteria"]; ok {
			t.Errorf("noul criteria should be omitted")
		}
		frustration := questions["frustration"].(map[string]any)
		if frustration["instructions"] != "How angry" {
			t.Errorf("score question: %#v", frustration["instructions"])
		}
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Body:       io.NopCloser(strings.NewReader("nope")),
			Header:     make(http.Header),
		}, nil
	})

	score, err := (JevQuestionFromFields{}).Perform(context.Background(), map[string]*objects.Value{
		"type":         objects.NewValue("score"),
		"criteria":     objects.NewValue([]string{"calm", "angry"}),
		"instructions": objects.NewValue("How angry"),
	})
	if err != nil {
		t.Fatalf("score: %v", err)
	}
	noul, err := (JevQuestionFromFields{}).Perform(context.Background(), map[string]*objects.Value{
		"type":         objects.NewValue("noul"),
		"instructions": objects.NewValue("It is urgent"),
	})
	if err != nil {
		t.Fatalf("noul: %v", err)
	}
	_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("hello"),
		"questions": objects.NewValue(jev.Questions{"frustration": objects.ValueTo[jev.Question](score["question"]), "urgent": objects.ValueTo[jev.Question](noul["question"])}),
	})
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("http: %v", err)
	}
	noulValue := 0.99
	fields, err := (FieldsFromJevAnswer{}).Perform(context.Background(), map[string]*objects.Value{
		"answer": objects.NewValue(jev.Answer{Type: "noul", Noul: &noulValue}),
	})
	if err != nil || objects.ValueTo[float64](fields["noul"]) != 0.99 {
		t.Fatalf("noul fields: %v %#v", err, fields)
	}
	boxFields, err := (FieldsFromJevAnswer{}).Perform(context.Background(), map[string]*objects.Value{
		"answer": objects.NewValue(jev.Answer{Type: "box", Box: map[string]float64{"top": 0.1, "bottom": 0.4, "left": 0.2, "right": 0.5}}),
	})
	if err != nil {
		t.Fatalf("box fields: %v", err)
	}
	if _, exists := boxFields["confidence"]; exists {
		t.Fatalf("absent confidence was returned: %#v", boxFields)
	}
}

func TestJevAnswerKeepsZeroScoreAndNoul(t *testing.T) {
	ctx := context.Background()
	scoreBuilt, err := (JevAnswerFromFields{}).Perform(ctx, map[string]*objects.Value{
		"type":  objects.NewValue("score"),
		"score": objects.NewValue(float64(0)),
	})
	if err != nil {
		t.Fatalf("score fields: %v", err)
	}
	scoreAnswer := objects.ValueTo[jev.Answer](scoreBuilt["answer"])
	if scoreAnswer.Score == nil || *scoreAnswer.Score != 0 || scoreAnswer.Noul != nil {
		t.Fatalf("score answer: %#v", scoreAnswer)
	}
	scoreObject, err := (ObjectFromJevAnswer{}).Perform(ctx, map[string]*objects.Value{"answer": scoreBuilt["answer"]})
	if err != nil {
		t.Fatalf("score object: %v", err)
	}
	scoreMap := objects.ValueTo[map[string]any](scoreObject["object"])
	if scoreMap["score"] != float64(0) {
		t.Fatalf("score 0 dropped: %#v", scoreMap)
	}
	if _, exists := scoreMap["noul"]; exists {
		t.Fatalf("score answer has noul: %#v", scoreMap)
	}
	scoreFields, err := (FieldsFromJevAnswer{}).Perform(ctx, map[string]*objects.Value{"answer": scoreBuilt["answer"]})
	if err != nil || objects.ValueTo[float64](scoreFields["score"]) != 0 {
		t.Fatalf("score field: %v %#v", err, scoreFields)
	}

	noulBuilt, err := (JevAnswerFromFields{}).Perform(ctx, map[string]*objects.Value{
		"type": objects.NewValue("noul"),
		"noul": objects.NewValue(float64(0)),
	})
	if err != nil {
		t.Fatalf("noul fields: %v", err)
	}
	noulAnswer := objects.ValueTo[jev.Answer](noulBuilt["answer"])
	if noulAnswer.Noul == nil || *noulAnswer.Noul != 0 || noulAnswer.Score != nil {
		t.Fatalf("noul answer: %#v", noulAnswer)
	}
	noulObject, err := (ObjectFromJevAnswer{}).Perform(ctx, map[string]*objects.Value{"answer": noulBuilt["answer"]})
	if err != nil {
		t.Fatalf("noul object: %v", err)
	}
	noulMap := objects.ValueTo[map[string]any](noulObject["object"])
	if noulMap["noul"] != float64(0) {
		t.Fatalf("noul 0 dropped: %#v", noulMap)
	}
	if _, exists := noulMap["score"]; exists {
		t.Fatalf("noul answer has score: %#v", noulMap)
	}

	choiceBuilt, err := (JevAnswerFromFields{}).Perform(ctx, map[string]*objects.Value{
		"type":   objects.NewValue("choice"),
		"choice": objects.NewValue("technical"),
	})
	if err != nil {
		t.Fatalf("choice fields: %v", err)
	}
	choiceObject, err := (ObjectFromJevAnswer{}).Perform(ctx, map[string]*objects.Value{"answer": choiceBuilt["answer"]})
	if err != nil {
		t.Fatalf("choice object: %v", err)
	}
	choiceMap := objects.ValueTo[map[string]any](choiceObject["object"])
	_, hasScore := choiceMap["score"]
	_, hasNoul := choiceMap["noul"]
	if hasScore || hasNoul {
		t.Fatalf("choice answer has score or noul: %#v", choiceMap)
	}
	missing, err := (FieldsFromJevAnswer{}).Perform(ctx, map[string]*objects.Value{
		"answer": objects.NewValue(jev.Answer{Type: "score"}),
	})
	if err != nil {
		t.Fatalf("nil score fields: %v", err)
	}
	if _, exists := missing["score"]; exists {
		t.Fatalf("nil score was output: %#v", missing)
	}
}

func TestOmittedJevResultDefaultsAreZero(t *testing.T) {
	fields, err := (FieldsFromJevAnswer{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("omitted result: %v", err)
	}
	if len(fields) != 0 {
		t.Fatalf("omitted result: %#v", fields)
	}
	fields, err = (FieldsFromJevAnswer{}).Perform(context.Background(), map[string]*objects.Value{
		"answer": objects.NewValue(map[string]any{"choice": "technical"}),
	})
	if err != nil || len(fields) != 0 {
		t.Fatalf("map result: %v %#v", err, fields)
	}
}

func TestJevPointerDefaults(t *testing.T) {
	criteria := map[string]string{"technical": "bugs"}
	question := "from node"
	choice, err := (JevQuestionFromFields{Type: "choice", Instructions: question, Criteria: criteria}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("question default: %v", err)
	}
	if got := objects.ValueTo[jev.Question](choice["question"]); got.Instructions != "from node" {
		t.Fatalf("question default: %#v", got)
	}
	choice, err = (JevQuestionFromFields{Type: "choice", Instructions: "", Criteria: criteria}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("empty question: %v", err)
	}
	if got := objects.ValueTo[jev.Question](choice["question"]); got.Instructions != "" {
		t.Fatalf("empty question: %#v", got)
	}
	choice, err = (JevQuestionFromFields{Type: "choice", Instructions: question, Criteria: criteria}).Perform(context.Background(), map[string]*objects.Value{
		"instructions": nil,
	})
	if err != nil {
		t.Fatalf("nil question: %v", err)
	}
	if got := objects.ValueTo[jev.Question](choice["question"]); got.Instructions != "from node" {
		t.Fatalf("nil question: %#v", got)
	}
	choice, err = (JevQuestionFromFields{Type: "choice", Instructions: question, Criteria: criteria}).Perform(context.Background(), map[string]*objects.Value{
		"instructions": objects.NewValue("from input"),
	})
	if err != nil {
		t.Fatalf("question input: %v", err)
	}
	if got := objects.ValueTo[jev.Question](choice["question"]); got.Instructions != "from input" {
		t.Fatalf("question input: %#v", got)
	}

	score, err := (JevQuestionFromFields{Type: "score", Instructions: question, Criteria: []string{"calm", "angry"}}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("score question: %v", err)
	}
	if got := objects.ValueTo[jev.Question](score["question"]); got.Instructions != "from node" {
		t.Fatalf("score question: %#v", got)
	}

	noul, err := (JevQuestionFromFields{Type: "noul", Instructions: "It is urgent", Criteria: map[string]string{"true": "holds", "false": ""}}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("noul defaults: %v", err)
	}
	got := objects.ValueTo[jev.Question](noul["question"])
	gotCriteria, _ := got.Criteria.(map[string]any)
	if gotCriteria["true"] != "holds" || gotCriteria["false"] != "" || len(gotCriteria) != 2 {
		t.Fatalf("noul defaults: %#v", got)
	}
	noul, err = (JevQuestionFromFields{Type: "noul", Instructions: "It is urgent", Criteria: map[string]string{"true": "holds"}}).Perform(context.Background(), map[string]*objects.Value{
		"criteria": nil,
	})
	if err != nil {
		t.Fatalf("nil criteria: %v", err)
	}
	got = objects.ValueTo[jev.Question](noul["question"])
	gotCriteria, _ = got.Criteria.(map[string]any)
	if gotCriteria["true"] != "holds" || len(gotCriteria) != 1 {
		t.Fatalf("nil criteria: %#v", got)
	}
}

func TestJevStateConfig(t *testing.T) {
	for _, state := range []any{"", map[string]any{}, []any{}} {
		_, err := (Jev{State: state}).Perform(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "jev requires a question") || strings.Contains(err.Error(), "state") {
			t.Fatalf("state %#v: %v", state, err)
		}
	}
	_, err := (Jev{State: 1}).Perform(context.Background(), map[string]*objects.Value{
		"state": objects.NewValue("from input"),
	})
	if err == nil || !strings.Contains(err.Error(), "jev requires a question") || strings.Contains(err.Error(), "config") {
		t.Fatalf("overridden config state: %v", err)
	}
	_, err = (Jev{State: "from node"}).Perform(context.Background(), map[string]*objects.Value{
		"state": nil,
	})
	if err == nil || !strings.Contains(err.Error(), "jev requires a question") {
		t.Fatalf("nil state uses config: %v", err)
	}
	_, err = (Jev{State: "from node"}).Perform(context.Background(), map[string]*objects.Value{
		"state": objects.NewValue(1),
	})
	if err == nil || !strings.Contains(err.Error(), "string, object, or array") {
		t.Fatalf("bad input state: %v", err)
	}
}

func TestJevQuestionsConfig(t *testing.T) {
	choice := jev.Question{Type: "choice", Criteria: map[string]string{"technical": "bugs"}}
	var called bool
	var sent map[string]any
	withTavilyTransport(t, func(request *http.Request) (*http.Response, error) {
		called = true
		raw, _ := io.ReadAll(request.Body)
		_ = json.Unmarshal(raw, &sent)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"model":"jev-1","answers":{"department":{"type":"choice","choice":"technical","confidence":0.9,"probabilities":{"technical":0.9}},"state":{"type":"choice","choice":"technical","confidence":0.9,"probabilities":{"technical":0.9}}},"usage":{"input_tokens":1,"output_tokens":1}}`)),
			Header:     make(http.Header),
		}, nil
	})

	_, err := (Jev{State: "ticket", Questions: jev.Questions{"department": choice}}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("config question: %v", err)
	}
	got := sent["questions"].(map[string]any)["department"].(map[string]any)
	if got["type"] != "choice" || got["criteria"].(map[string]any)["technical"] != "bugs" {
		t.Fatalf("config question: %#v", got)
	}

	_, err = (Jev{State: "", Questions: jev.Questions{}}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "jev requires a question") {
		t.Fatalf("empty questions: %v", err)
	}

	called = false
	_, err = (Jev{State: "ticket", Questions: jev.Questions{"department": choice}}).Perform(context.Background(), map[string]*objects.Value{
		"questions": nil,
	})
	if err != nil || !called || sent["questions"].(map[string]any)["department"].(map[string]any)["type"] != "choice" {
		t.Fatalf("nil questions use config: called=%v err=%v", called, err)
	}

	inputChoice := jev.Question{Type: "choice", Instructions: "from input", Criteria: map[string]string{"billing": "payment"}}
	_, err = (Jev{State: "ticket", Questions: jev.Questions{"department": choice}}).Perform(context.Background(), map[string]*objects.Value{
		"questions": objects.NewValue(jev.Questions{"department": inputChoice}),
	})
	if err != nil {
		t.Fatalf("input question: %v", err)
	}
	got = sent["questions"].(map[string]any)["department"].(map[string]any)
	if got["instructions"] != "from input" || got["criteria"].(map[string]any)["billing"] != "payment" {
		t.Fatalf("input question: %#v", got)
	}

	called = false
	_, err = (Jev{State: "ticket", Questions: jev.Questions{"department": {Type: "nope"}}}).Perform(context.Background(), map[string]*objects.Value{
		"questions": objects.NewValue(jev.Questions{"department": choice}),
	})
	if err != nil || !called || sent["questions"].(map[string]any)["department"].(map[string]any)["type"] != "choice" {
		t.Fatalf("overridden config question: called=%v err=%v sent=%#v", called, err, sent["questions"])
	}
	_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"state": choice, "department": choice}),
	})
	if err != nil {
		t.Fatalf("question id state: %v", err)
	}
	if sent["state"] != "ticket" || sent["questions"].(map[string]any)["state"].(map[string]any)["type"] != "choice" {
		t.Fatalf("question id state collided: %#v", sent)
	}
}

func TestJevQuestionConfigJSON(t *testing.T) {
	var node Jev
	raw := []byte(`{"questions":{"department":{"type":"choice","instructions":{"ask":"Which team"},"criteria":{"technical":{"kind":"bugs"}}},"mood":{"type":"score","criteria":["calm",{"level":"angry"}]},"urgent":{"type":"noul","criteria":{"true":"holds"}},"logo":{"type":"box","instructions":["the logo"]}}}`)
	if err := json.Unmarshal(raw, &node); err != nil {
		t.Fatalf("decode: %v", err)
	}
	choice := node.Questions["department"]
	criteria, _ := choice.Criteria.(map[string]any)
	instructions, _ := choice.Instructions.(map[string]any)
	if choice.Type != "choice" || instructions["ask"] != "Which team" || criteria["technical"].(map[string]any)["kind"] != "bugs" {
		t.Fatalf("choice: %#v", choice)
	}
	score := node.Questions["mood"]
	levels, _ := score.Criteria.([]any)
	if score.Type != "score" || len(levels) != 2 || levels[0] != "calm" {
		t.Fatalf("score: %#v", score)
	}
	if node.Questions["urgent"].Instructions != nil || node.Questions["logo"].Instructions.([]any)[0] != "the logo" {
		t.Fatalf("questions: %#v", node.Questions)
	}
	if err := json.Unmarshal([]byte(`{"questions":{"department":{"type":"choice","criteria":{"technical":"bugs"},"extra":true}}}`), &node); err != nil {
		t.Fatalf("unknown field: %v", err)
	}
	if node.Questions["department"].Type != "choice" {
		t.Fatalf("unknown field: %#v", node.Questions["department"])
	}
	if err := json.Unmarshal([]byte(`{"questions":{"department":1}}`), &node); err == nil {
		t.Fatal("number question was accepted")
	}
}

func TestJevAssetsAndHeaders(t *testing.T) {
	choice := jev.Question{Type: "choice", Criteria: map[string]any{"a": "one"}}
	box := jev.Question{Type: "box", Instructions: "the logo"}
	png := base64.StdEncoding.EncodeToString([]byte("png"))
	logo := jev.Assets{"logo": {Type: "image", DataBase64: png, Format: "png"}}
	var called bool
	var headers http.Header
	var sent map[string]any
	withTavilyTransport(t, func(request *http.Request) (*http.Response, error) {
		called = true
		headers = request.Header
		raw, _ := io.ReadAll(request.Body)
		sent = nil
		if err := json.Unmarshal(raw, &sent); err != nil {
			t.Errorf("body: %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"model":"jev-1","answers":{"department":{"type":"choice","choice":"a","confidence":1,"probabilities":{"a":1}},"logo":{"type":"box","box":{"top":0.1,"bottom":0.2,"left":0.3,"right":0.4}},"assets":{"type":"choice","choice":"a","confidence":1,"probabilities":{"a":1}},"model":{"type":"choice","choice":"a","confidence":1,"probabilities":{"a":1}},"usage":{"type":"choice","choice":"a","confidence":1,"probabilities":{"a":1}}},"usage":{"input_tokens":1,"output_tokens":1}}`)),
			Header:     make(http.Header),
		}, nil
	})
	images := "TypeSafe-Danger-Zone-Images"
	long := "TypeSafe-Danger-Zone-Long-Context"
	neither := func() {
		t.Helper()
		if len(headers[images]) != 0 || len(headers[long]) != 0 || len(headers["Typesafe-Danger-Zone-Images"]) != 0 || len(headers["Typesafe-Danger-Zone-Long-Context"]) != 0 {
			t.Fatalf("headers: %#v", headers)
		}
	}
	onlyImages := func() {
		t.Helper()
		if len(headers[images]) != 1 || headers[images][0] != "true" || len(headers[long]) != 0 {
			t.Fatalf("headers: %#v", headers)
		}
	}

	_, err := (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"department": choice}),
	})
	if err != nil {
		t.Fatalf("choice: %v", err)
	}
	if _, exists := sent["assets"]; exists {
		t.Fatalf("choice sent assets: %#v", sent["assets"])
	}
	neither()

	called = false
	_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"logo": box}),
	})
	if err != nil || !called {
		t.Fatalf("box: called=%v err=%v", called, err)
	}
	onlyImages()

	_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":       objects.NewValue("ticket"),
		"questions":   objects.NewValue(jev.Questions{"department": choice}),
		"longContext": objects.NewValue(true),
	})
	if err != nil {
		t.Fatalf("long context: %v", err)
	}
	if len(headers[long]) != 1 || headers[long][0] != "true" || len(headers[images]) != 0 {
		t.Fatalf("long context headers: %#v", headers)
	}

	_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"department": choice}),
		"assets":    objects.NewValue(logo),
	})
	if err != nil {
		t.Fatalf("assets: %v", err)
	}
	sentLogo := sent["assets"].(map[string]any)["logo"].(map[string]any)
	if sentLogo["data_base64"] != png || sentLogo["format"] != "png" {
		t.Fatalf("sent assets: %#v", sent["assets"])
	}
	onlyImages()

	_, err = (Jev{Assets: jev.Assets{"logo": {DataBase64: png, Format: "jpeg"}}}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"department": choice}),
	})
	if err != nil {
		t.Fatalf("config assets: %v", err)
	}
	if sent["assets"].(map[string]any)["logo"].(map[string]any)["format"] != "jpeg" {
		t.Fatalf("config assets: %#v", sent["assets"])
	}
	onlyImages()

	_, err = (Jev{Assets: logo}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"department": choice}),
		"assets":    nil,
	})
	if err != nil {
		t.Fatalf("nil assets: %v", err)
	}
	if sent["assets"].(map[string]any)["logo"].(map[string]any)["format"] != "png" {
		t.Fatalf("nil assets did not use config: %#v", sent["assets"])
	}
	onlyImages()

	_, err = (Jev{LongContext: true}).Perform(context.Background(), map[string]*objects.Value{
		"state":       objects.NewValue("ticket"),
		"questions":   objects.NewValue(jev.Questions{"department": choice}),
		"longContext": objects.NewValue(false),
	})
	if err != nil {
		t.Fatalf("long context false: %v", err)
	}
	neither()

	called = false
	_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"department": choice}),
		"assets":    objects.NewValue(jev.Assets{}),
	})
	if err != nil || !called {
		t.Fatalf("empty assets: called=%v err=%v", called, err)
	}
	if _, exists := sent["assets"]; exists {
		t.Fatalf("empty assets were sent: %#v", sent["assets"])
	}
	_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"department": choice}),
		"assets":    objects.NewValue(map[string]any{"logo": map[string]any{"data_base64": png, "format": "png"}}),
	})
	if err != nil || !called || sent["assets"].(map[string]any)["logo"].(map[string]any)["format"] != "png" {
		t.Fatalf("plain assets: called=%v err=%v", called, err)
	}
	for _, asset := range []jev.Assets{
		{"logo": {DataBase64: "abc", Format: "png"}},
		{"logo": {DataBase64: png + " ", Format: "png"}},
		{"logo": {DataBase64: png, Format: "gif"}},
		{"logo": {DataBase64: png, Format: "png", Type: "text"}},
		{" ": {DataBase64: png, Format: "png"}},
	} {
		called = false
		_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
			"state":     objects.NewValue("ticket"),
			"questions": objects.NewValue(jev.Questions{"department": choice}),
			"assets":    objects.NewValue(asset),
		})
		if err == nil || !strings.Contains(err.Error(), "asset") || called {
			t.Fatalf("asset %#v: called=%v err=%v", asset, called, err)
		}
	}
	called = false
	_, err = (Jev{Assets: jev.Assets{"logo": {DataBase64: png, Format: "gif"}}}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"department": choice}),
		"assets":    objects.NewValue(logo),
	})
	if err != nil || !called || sent["assets"].(map[string]any)["logo"].(map[string]any)["format"] != "png" {
		t.Fatalf("overridden config assets: called=%v err=%v sent=%#v", called, err, sent["assets"])
	}
	called = false
	_, err = (Jev{Assets: jev.Assets{"logo": {DataBase64: png, Format: "png", Part: "file"}}}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"department": choice}),
	})
	if err == nil || !strings.Contains(err.Error(), "part") || called {
		t.Fatalf("part asset: called=%v err=%v", called, err)
	}
	_, err = (Jev{Assets: logo}).Perform(context.Background(), map[string]*objects.Value{
		"state":     objects.NewValue("ticket"),
		"questions": objects.NewValue(jev.Questions{"assets": choice, "department": choice}),
	})
	if err != nil {
		t.Fatalf("question id assets: %v", err)
	}
	if sent["questions"].(map[string]any)["assets"].(map[string]any)["type"] != "choice" {
		t.Fatalf("question id assets was not sent: %#v", sent["questions"])
	}
	if sent["assets"].(map[string]any)["logo"].(map[string]any)["format"] != "png" {
		t.Fatalf("assets beside question id: %#v", sent["assets"])
	}
	called = false
	for _, id := range []string{"model", "usage"} {
		_, err = (Jev{}).Perform(context.Background(), map[string]*objects.Value{
			"state":     objects.NewValue("ticket"),
			"questions": objects.NewValue(jev.Questions{"department": choice, id: choice}),
		})
		if err != nil || sent["questions"].(map[string]any)[id].(map[string]any)["type"] != "choice" || sent["model"] != jev.Model {
			t.Fatalf("question id %s: err=%v body=%#v", id, err, sent)
		}
	}
}

func TestJevBottomAndTableConversions(t *testing.T) {
	ctx := context.Background()
	questionObject, err := (JevQuestionFromObject{}).Perform(ctx, map[string]*objects.Value{
		"object": objects.NewValue(map[string]any{
			"type":         "choice",
			"instructions": "Which team",
			"criteria":     map[string]any{"technical": "bugs"},
		}),
	})
	if err != nil {
		t.Fatalf("question object: %v", err)
	}
	question := objects.ValueTo[jev.Question](questionObject["question"])
	back, err := (ObjectFromJevQuestion{}).Perform(ctx, map[string]*objects.Value{"question": objects.NewValue(question)})
	if err != nil {
		t.Fatalf("question back: %v", err)
	}
	object := objects.ValueTo[map[string]any](back["object"])
	criteria, _ := object["criteria"].(map[string]any)
	if object["type"] != "choice" || object["instructions"] != "Which team" || criteria["technical"] != "bugs" {
		t.Fatalf("question object: %#v", object)
	}
	fields, err := (FieldsFromJevQuestion{}).Perform(ctx, map[string]*objects.Value{"question": objects.NewValue(question)})
	if err != nil || objects.ValueTo[string](fields["type"]) != "choice" || objects.ValueTo[string](fields["instructions"]) != "Which team" {
		t.Fatalf("question fields: %v %#v", err, fields)
	}

	confidence := 0.9
	built, err := (JevAnswerFromFields{}).Perform(ctx, map[string]*objects.Value{
		"type":          objects.NewValue("choice"),
		"choice":        objects.NewValue("technical"),
		"confidence":    objects.NewValue(confidence),
		"probabilities": objects.NewValue(map[string]float64{"technical": 0.9}),
	})
	if err != nil {
		t.Fatalf("answer fields: %v", err)
	}
	answer := objects.ValueTo[jev.Answer](built["answer"])
	if answer.Type != "choice" || answer.Choice != "technical" || answer.Confidence == nil || *answer.Confidence != 0.9 {
		t.Fatalf("answer: %#v", answer)
	}
	answerObject, err := (ObjectFromJevAnswer{}).Perform(ctx, map[string]*objects.Value{"answer": objects.NewValue(answer)})
	if err != nil {
		t.Fatalf("answer object: %v", err)
	}
	again, err := (JevAnswerFromObject{}).Perform(ctx, map[string]*objects.Value{"object": answerObject["object"]})
	if err != nil {
		t.Fatalf("answer again: %v", err)
	}
	round := objects.ValueTo[jev.Answer](again["answer"])
	if round.Choice != "technical" || round.Confidence == nil || *round.Confidence != 0.9 || round.Probabilities["technical"] != 0.9 {
		t.Fatalf("answer round: %#v", round)
	}
	box, err := (JevAnswerFromFields{}).Perform(ctx, map[string]*objects.Value{
		"type": objects.NewValue("box"),
		"box":  objects.NewValue(map[string]float64{"top": 0.1, "bottom": 0.4, "left": 0.2, "right": 0.5}),
	})
	if err != nil {
		t.Fatalf("box fields: %v", err)
	}
	if objects.ValueTo[jev.Answer](box["answer"]).Confidence != nil {
		t.Fatalf("box confidence: %#v", objects.ValueTo[jev.Answer](box["answer"]))
	}
	_, err = (JevAnswerFromObject{}).Perform(ctx, map[string]*objects.Value{
		"object": objects.NewValue(map[string]any{"type": "other"}),
	})
	if err == nil || !strings.Contains(err.Error(), "type") {
		t.Fatalf("answer type: %v", err)
	}

	assetBuilt, err := (JevAssetFromFields{}).Perform(ctx, map[string]*objects.Value{
		"type":       objects.NewValue("image"),
		"dataBase64": objects.NewValue("aGVsbG8="),
		"format":     objects.NewValue("png"),
	})
	if err != nil {
		t.Fatalf("asset fields: %v", err)
	}
	asset := objects.ValueTo[jev.Asset](assetBuilt["asset"])
	assetObject, err := (ObjectFromJevAsset{}).Perform(ctx, map[string]*objects.Value{"asset": objects.NewValue(asset)})
	if err != nil {
		t.Fatalf("asset object: %v", err)
	}
	assetAgain, err := (JevAssetFromObject{}).Perform(ctx, map[string]*objects.Value{"object": assetObject["object"]})
	if err != nil {
		t.Fatalf("asset again: %v", err)
	}
	assetFields, err := (FieldsFromJevAsset{}).Perform(ctx, map[string]*objects.Value{"asset": assetAgain["asset"]})
	if err != nil || objects.ValueTo[string](assetFields["dataBase64"]) != "aGVsbG8=" || objects.ValueTo[string](assetFields["format"]) != "png" || objects.ValueTo[string](assetFields["type"]) != "image" {
		t.Fatalf("asset fields back: %v %#v", err, assetFields)
	}

	keep := jev.Question{Type: "noul", Instructions: "stays"}
	merged, err := (JevQuestionsFromQuestion{}).Perform(ctx, map[string]*objects.Value{
		"department": questionObject["question"],
		"keep":       objects.NewValue(keep),
		"drop":       nil,
	})
	if err != nil {
		t.Fatalf("merge questions: %v", err)
	}
	questions := objects.ValueTo[jev.Questions](merged["questions"])
	if _, exists := questions["drop"]; exists || questions["department"].Type != "choice" || questions["keep"].Instructions != "stays" {
		t.Fatalf("questions: %#v", questions)
	}
	split, err := (JevQuestionFromQuestions{}).Perform(ctx, map[string]*objects.Value{"questions": merged["questions"]})
	if err != nil || objects.ValueTo[jev.Question](split["department"]).Type != "choice" || objects.ValueTo[jev.Question](split["keep"]).Instructions != "stays" {
		t.Fatalf("split questions: %v %#v", err, split)
	}
	if _, exists := split["drop"]; exists {
		t.Fatalf("dropped question returned: %#v", split)
	}

	keepNoul := 0.2
	answers, err := (JevAnswersFromAnswer{}).Perform(ctx, map[string]*objects.Value{
		"department": built["answer"],
		"keep":       objects.NewValue(jev.Answer{Type: "noul", Noul: &keepNoul}),
		"drop":       nil,
	})
	if err != nil {
		t.Fatalf("merge answers: %v", err)
	}
	answerSplit, err := (JevAnswerFromAnswers{}).Perform(ctx, map[string]*objects.Value{"answers": answers["answers"]})
	if err != nil {
		t.Fatalf("split answers: %v", err)
	}
	kept := objects.ValueTo[jev.Answer](answerSplit["keep"])
	if objects.ValueTo[jev.Answer](answerSplit["department"]).Choice != "technical" || kept.Noul == nil || *kept.Noul != 0.2 {
		t.Fatalf("split answers: %#v", answerSplit)
	}
	if _, exists := answerSplit["drop"]; exists {
		t.Fatalf("dropped answer returned: %#v", answerSplit)
	}

	assets, err := (JevAssetsFromAsset{}).Perform(ctx, map[string]*objects.Value{
		"logo": assetBuilt["asset"],
		"keep": objects.NewValue(jev.Asset{DataBase64: "aGVsbG8=", Format: "jpg"}),
		"drop": nil,
	})
	if err != nil {
		t.Fatalf("merge assets: %v", err)
	}
	assetSplit, err := (JevAssetFromAssets{}).Perform(ctx, map[string]*objects.Value{"assets": assets["assets"]})
	if err != nil || objects.ValueTo[jev.Asset](assetSplit["logo"]).Format != "png" || objects.ValueTo[jev.Asset](assetSplit["keep"]).Format != "jpg" {
		t.Fatalf("split assets: %v %#v", err, assetSplit)
	}
	if _, exists := assetSplit["drop"]; exists {
		t.Fatalf("dropped asset returned: %#v", assetSplit)
	}

	questionTable, err := (JevQuestionsFromObject{}).Perform(ctx, map[string]*objects.Value{
		"object": objects.NewValue(map[string]any{
			"department": map[string]any{"type": "choice", "criteria": map[string]any{"technical": "bugs"}},
			"keep":       map[string]any{"type": "noul", "instructions": "stays"},
		}),
	})
	if err != nil {
		t.Fatalf("questions object: %v", err)
	}
	questionsBack, err := (ObjectFromJevQuestions{}).Perform(ctx, map[string]*objects.Value{"questions": questionTable["questions"]})
	if err != nil {
		t.Fatalf("questions back: %v", err)
	}
	questionsObject := objects.ValueTo[map[string]any](questionsBack["object"])
	department, _ := questionsObject["department"].(map[string]any)
	if department["type"] != "choice" || questionsObject["keep"].(map[string]any)["instructions"] != "stays" {
		t.Fatalf("questions object: %#v", questionsObject)
	}
	_, err = (JevQuestionsFromObject{}).Perform(ctx, map[string]*objects.Value{
		"object": objects.NewValue(map[string]any{"department": map[string]any{"type": "choice"}}),
	})
	if err == nil || !strings.Contains(err.Error(), "department") {
		t.Fatalf("bad question in table: %v", err)
	}

	answerTable, err := (JevAnswersFromObject{}).Perform(ctx, map[string]*objects.Value{
		"object": objects.NewValue(map[string]any{
			"department": map[string]any{"type": "choice", "choice": "technical", "confidence": 0.9},
		}),
	})
	if err != nil {
		t.Fatalf("answers object: %v", err)
	}
	answerBack, err := (ObjectFromJevAnswers{}).Perform(ctx, map[string]*objects.Value{"answers": answerTable["answers"]})
	if err != nil {
		t.Fatalf("answers back: %v", err)
	}
	gotAnswer := objects.ValueTo[map[string]any](answerBack["object"])["department"].(map[string]any)
	if gotAnswer["choice"] != "technical" || gotAnswer["confidence"] != 0.9 {
		t.Fatalf("answers object: %#v", gotAnswer)
	}

	assetTable, err := (JevAssetsFromObject{}).Perform(ctx, map[string]*objects.Value{
		"object": objects.NewValue(map[string]any{
			"logo": map[string]any{"data_base64": "aGVsbG8=", "format": "png"},
		}),
	})
	if err != nil {
		t.Fatalf("assets object: %v", err)
	}
	assetBack, err := (ObjectFromJevAssets{}).Perform(ctx, map[string]*objects.Value{"assets": assetTable["assets"]})
	if err != nil {
		t.Fatalf("assets back: %v", err)
	}
	gotAsset := objects.ValueTo[map[string]any](assetBack["object"])["logo"].(map[string]any)
	if gotAsset["data_base64"] != "aGVsbG8=" || gotAsset["format"] != "png" {
		t.Fatalf("assets object: %#v", gotAsset)
	}
	empty, err := (ObjectFromJevQuestions{}).Perform(ctx, nil)
	if err != nil || len(objects.ValueTo[map[string]any](empty["object"])) != 0 {
		t.Fatalf("empty questions: %v %#v", err, empty)
	}
}
