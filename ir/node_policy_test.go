package ir

import (
	"testing"
	"time"
)

func TestBuildNodeOptionsKeepsZeroMaxDuration(t *testing.T) {
	options := buildNodeOptions(&NodeOptionsSpec{Policy: &NodePolicySpec{MaxDuration: "0s"}})
	if options == nil || options.Policy == nil || options.Policy.MaxDuration == nil || *options.Policy.MaxDuration != 0 {
		t.Fatalf("zero maxDuration was dropped: %#v", options)
	}
	options = buildNodeOptions(&NodeOptionsSpec{Policy: &NodePolicySpec{MaxDuration: "30m"}})
	if options.Policy == nil || options.Policy.MaxDuration == nil || *options.Policy.MaxDuration != 30*time.Minute {
		t.Fatalf("positive maxDuration changed: %#v", options.Policy)
	}
	options = buildNodeOptions(&NodeOptionsSpec{Policy: &NodePolicySpec{Retry: false}})
	if options.Policy == nil || options.Policy.MaxDuration != nil {
		t.Fatalf("unset maxDuration was stored: %#v", options.Policy)
	}
}
