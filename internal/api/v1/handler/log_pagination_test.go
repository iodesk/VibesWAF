package handler

import "testing"

func TestTrimLogBatchDetectsNextBatch(t *testing.T) {
	rows := []int{1, 2, 3, 4}
	page, hasMore := trimLogBatch(rows, 3)
	if !hasMore {
		t.Fatal("hasMore = false, want true")
	}
	if len(page) != 3 || page[0] != 1 || page[2] != 3 {
		t.Fatalf("page = %#v, want first 3 rows", page)
	}
}

func TestTrimLogBatchHandlesLastBatch(t *testing.T) {
	rows := []int{1, 2}
	page, hasMore := trimLogBatch(rows, 3)
	if hasMore {
		t.Fatal("hasMore = true, want false")
	}
	if len(page) != 2 {
		t.Fatalf("page length = %d, want 2", len(page))
	}
}

func TestLogBatchOffset(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"", 0},
		{"50", 50},
		{"-1", 0},
		{"invalid", 0},
	} {
		if got := parseLogBatchOffset(tc.input); got != tc.want {
			t.Fatalf("parseLogBatchOffset(%q) = %d, want %d", tc.input, got, tc.want)
		}
	}
}

func TestLogBatchLimit(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"", 50},
		{"25", 25},
		{"0", 50},
		{"101", 50},
		{"invalid", 50},
	} {
		if got := parseLogBatchLimit(tc.input); got != tc.want {
			t.Fatalf("parseLogBatchLimit(%q) = %d, want %d", tc.input, got, tc.want)
		}
	}
}
