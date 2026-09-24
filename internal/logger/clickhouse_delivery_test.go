package logger

import "testing"

func TestLogCountsDroppedEntriesWhenBufferIsFull(t *testing.T) {
	c := &Clickhouse{ch: make(chan LogEntry, 1), stopCh: make(chan struct{})}

	c.Log(LogEntry{IP: "1.1.1.1"})
	c.Log(LogEntry{IP: "2.2.2.2"})
	c.Log(LogEntry{IP: "3.3.3.3"})

	stats := c.DeliveryStats()
	if stats.Capacity != 1 || stats.Queued != 1 {
		t.Fatalf("queued=%d capacity=%d, want 1/1", stats.Queued, stats.Capacity)
	}
	if stats.DroppedEntries != 2 {
		t.Fatalf("dropped=%d, want 2", stats.DroppedEntries)
	}
}

func TestDeliveryStatsStartAtZero(t *testing.T) {
	c := &Clickhouse{ch: make(chan LogEntry, 4), stopCh: make(chan struct{})}

	stats := c.DeliveryStats()
	if stats.DroppedEntries != 0 || stats.LostEntries != 0 || stats.FailedBatches != 0 || stats.RetriedBatches != 0 || stats.AppendErrors != 0 {
		t.Fatalf("fresh writer reported %+v", stats)
	}
}
