package jev

import "testing"

func TestValidateQuestionReportsCriteriaShape(t *testing.T) {
	cases := []struct {
		name     string
		question Question
		want     string
	}{
		{name: "choice value", question: Question{Type: "choice", Criteria: map[string]any{"a": 1}}, want: "must be a string, object, or array"},
		{name: "score level", question: Question{Type: "score", Criteria: []any{"low", 2}}, want: "must be a string, object, or array"},
		{name: "noul list", question: Question{Type: "noul", Instructions: "x", Criteria: []any{"a"}}, want: "criteria must be an object"},
		{name: "box criteria", question: Question{Type: "box", Instructions: "find", Criteria: map[string]any{"x": "y"}}, want: "criteria is not allowed"},
	}
	for _, test := range cases {
		err := ValidateQuestion(test.question)
		if err == nil || err.Error() != test.want {
			t.Fatalf("%s: got %v", test.name, err)
		}
	}
}
