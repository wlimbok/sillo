package base

import (
	"sillo/sillo/internal/objects"
	"testing"
)

func TestAssert(t *testing.T) {
	performNode(t, Assert{}, map[string]*objects.Value{"condition": objects.NewValue(true)})
	requireNodeError(t, Assert{Message: "failed"}, map[string]*objects.Value{"condition": objects.NewValue(false)}, "failed")
	requireNodeError(t, Assert{}, map[string]*objects.Value{"condition": objects.NewValue("no")}, "assert failed")
}
