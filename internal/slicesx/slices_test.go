package slicesx

import (
	"slices"
	"testing"
)

func TestSliceIntersectReturnsCommonItems(t *testing.T) {
	got := SliceIntersect([]int{1, 2, 3}, []int{2, 3, 4})
	want := []int{2, 3}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected intersect result: %#v", got)
	}
}

func TestSliceFilterUniqueFiltersAndDeduplicates(t *testing.T) {
	got := SliceFilterUnique([]string{"u1", "", "u2", "u1", "u3", "", "u2"}, func(v string) bool {
		return v != ""
	})
	want := []string{"u1", "u2", "u3"}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected filter unique result: %#v", got)
	}
}
