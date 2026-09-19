package handler

import (
	"strings"
	"testing"
	"time"
)

func TestLogCursorRoundTrip(t *testing.T) {
	want := logCursor{TS: time.Date(2026, 9, 19, 7, 1, 2, 345000000, time.UTC), ID: "0199abcd-1234-7000-8000-123456789abc"}
	raw := encodeLogCursor(want)
	got, err := decodeLogCursor(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !got.TS.Equal(want.TS) || got.ID != want.ID {
		t.Fatalf("cursor = %#v, want %#v", got, want)
	}
}

func TestLogCursorRejectsMalformedValue(t *testing.T) {
	for _, raw := range []string{"bad", encodeLogCursor(logCursor{}), encodeLogCursor(logCursor{TS: time.Now(), ID: "bad"})} {
		if _, err := decodeLogCursor(raw); err == nil {
			t.Fatalf("decodeLogCursor(%q) succeeded", raw)
		}
	}
}

func TestBuildLogCursorPredicateIsKeysetNotOffset(t *testing.T) {
	cursor := logCursor{TS: time.Date(2026, 9, 19, 7, 1, 2, 345000000, time.UTC), ID: "0199abcd-1234-7000-8000-123456789abc"}
	predicate, args := buildLogCursorPredicate(cursor)
	if !strings.Contains(predicate, "ts < ?") || !strings.Contains(predicate, "event_id < ?") || strings.Contains(predicate, "OFFSET") {
		t.Fatalf("predicate = %q", predicate)
	}
	if len(args) != 3 {
		t.Fatalf("args = %#v, want 3", args)
	}
}
