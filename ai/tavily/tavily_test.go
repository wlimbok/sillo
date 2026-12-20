package tavily

import (
	"encoding/json"
	"testing"
)

func TestHitKeepsZeroScore(t *testing.T) {
	encoded, err := json.Marshal([]Hit{{Title: "t", Score: 0}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(decoded) != 1 || decoded[0]["score"] != float64(0) {
		t.Fatalf("score 0 dropped: %s", encoded)
	}
}
