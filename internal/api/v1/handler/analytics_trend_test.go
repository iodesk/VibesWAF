package handler

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTrendWindowClauseAlignsWithBucketCount(t *testing.T) {
	cases := []struct {
		rangeParam  string
		bucketCount int
		want        string
	}{
		{"5min", 5, "ts >= toStartOfMinute(now()) - interval 4 minute"},
		{"15min", 15, "ts >= toStartOfMinute(now()) - interval 14 minute"},
		{"1h", 60, "ts >= toStartOfMinute(now()) - interval 59 minute"},
		{"1d", 24, "ts >= toStartOfHour(now()) - interval 23 hour"},
		{"7d", 7, "ts >= toDate(now()) - interval 6 day"},
		{"30d", 30, "ts >= toDate(now()) - interval 29 day"},
	}
	for _, tc := range cases {
		if got := trendWindowClause(tc.rangeParam, tc.bucketCount); got != tc.want {
			t.Fatalf("trendWindowClause(%q, %d) = %q, want %q", tc.rangeParam, tc.bucketCount, got, tc.want)
		}
	}

	if got := trendWindowClause("7d", 0); got != "ts >= toDate(now()) - interval 1 day" {
		t.Fatalf("trendWindowClause with an empty grid = %q", got)
	}
}

func TestGenerateCategoryTrendBucketsKeepsOldestBucket(t *testing.T) {
	now := time.Date(2026, 9, 11, 9, 31, 0, 0, time.UTC)

	cases := []struct {
		rangeParam  string
		bucketCount int
		timeFormat  string
		oldest      time.Time
		oldestLabel string
	}{
		{"5min", 5, "2006-01-02T15:04:00Z", time.Date(2026, 9, 11, 9, 27, 0, 0, time.UTC), "09:27"},
		{"1h", 60, "2006-01-02T15:04:00Z", time.Date(2026, 9, 11, 8, 32, 0, 0, time.UTC), "08:32"},
		{"1d", 24, "2006-01-02T15:00:00Z", time.Date(2026, 9, 10, 10, 0, 0, 0, time.UTC), "10:00"},
		{"7d", 7, "2006-01-02", time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC), "Sep 5"},
		{"30d", 30, "2006-01-02", time.Date(2026, 8, 13, 0, 0, 0, 0, time.UTC), "Aug 13"},
	}

	for _, tc := range cases {
		dataMap := map[string]*CategoryTrend{
			tc.oldest.Format(tc.timeFormat): {Label: tc.oldestLabel, IPReputation: 7},
		}

		got := generateCategoryTrendBuckets(tc.rangeParam, tc.bucketCount, dataMap, tc.timeFormat, now)
		if len(got) != tc.bucketCount {
			t.Fatalf("%s: got %d buckets, want %d", tc.rangeParam, len(got), tc.bucketCount)
		}

		if got[0].Label != tc.oldestLabel || got[0].IPReputation != 7 {
			t.Fatalf("%s: oldest bucket = %+v, want label %q with its data retained",
				tc.rangeParam, got[0], tc.oldestLabel)
		}

		newestLabel := formatLabelForRange(trendBucketStart(tc.rangeParam, now, 0), tc.rangeParam)
		if last := got[len(got)-1].Label; last != newestLabel {
			t.Fatalf("%s: newest bucket = %q, want %q", tc.rangeParam, last, newestLabel)
		}

		for i := 1; i < len(got); i++ {
			prev := trendBucketStart(tc.rangeParam, now, tc.bucketCount-i)
			cur := trendBucketStart(tc.rangeParam, now, tc.bucketCount-1-i)
			if !cur.After(prev) {
				t.Fatalf("%s: buckets not ascending at index %d (%s then %s)",
					tc.rangeParam, i, prev, cur)
			}
		}
	}
}

func TestTrendGridStartsInsideTheSQLWindow(t *testing.T) {
	now := time.Date(2026, 9, 11, 9, 31, 0, 0, time.UTC)

	cases := []struct {
		rangeParam  string
		bucketCount int
		want        time.Time
	}{
		{"1h", 60, time.Date(2026, 9, 11, 8, 32, 0, 0, time.UTC)},
		{"1d", 24, time.Date(2026, 9, 10, 10, 0, 0, 0, time.UTC)},
		{"7d", 7, time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC)},
		{"30d", 30, time.Date(2026, 8, 13, 0, 0, 0, 0, time.UTC)},
	}

	for _, tc := range cases {
		oldest := trendBucketStart(tc.rangeParam, now, tc.bucketCount-1)
		if !oldest.Equal(tc.want) {
			t.Fatalf("%s: window starts at %s, want %s", tc.rangeParam, oldest, tc.want)
		}
	}
}

func TestThreatScoreBucketsCoverWholeRange(t *testing.T) {
	if len(threatScoreBuckets) == 0 {
		t.Fatal("no score buckets defined")
	}
	if first := threatScoreBuckets[0]; first.Min != 0 {
		t.Fatalf("first bucket starts at %d, want 0", first.Min)
	}
	if last := threatScoreBuckets[len(threatScoreBuckets)-1]; last.Max != 100 {
		t.Fatalf("last bucket ends at %d, want 100", last.Max)
	}

	for i, b := range threatScoreBuckets {
		if b.Range == "" {
			t.Fatalf("bucket %d has no label", i)
		}
		if b.Min > b.Max {
			t.Fatalf("bucket %d has min %d above max %d", i, b.Min, b.Max)
		}
		if i > 0 {
			if prev := threatScoreBuckets[i-1]; b.Min != prev.Max+1 {
				t.Fatalf("bucket %d starts at %d, want %d (ranges must not gap or overlap)",
					i, b.Min, prev.Max+1)
			}
		}
		expr := scoreBucketCountExpr(b)
		if !strings.Contains(expr, fmt.Sprintf("score >= %d", b.Min)) || !strings.Contains(expr, fmt.Sprintf("score <= %d", b.Max)) {
			t.Fatalf("bucket %d expression %q does not bound the score to %d..%d", i, expr, b.Min, b.Max)
		}
	}
}

func TestCategoryReasonPredicateCoversNormalizeCategory(t *testing.T) {
	trendCategories := map[string]bool{
		"ip_reputation":    true,
		"bot_detection":    true,
		"waf_rule":         true,
		"protocol_anomaly": true,
	}

	aliases := []string{
		"ip_reputation", "datacenter_asn", "cloud_provider",
		"bot_detection", "bot_score", "bot_composite",
		"waf_anomaly", "owasp_crs", "owasp_crs_rule",
		"protocol_anomaly",
	}

	for _, alias := range aliases {
		normalized := normalizeCategory(alias)
		if !trendCategories[normalized] {
			t.Fatalf("alias %q normalizes to %q, which is not a trend category", alias, normalized)
		}

		matched := ""
		for _, pattern := range categoryReasonPatterns[normalized] {
			if reasonPatternCovers(pattern, alias) {
				matched = pattern
				break
			}
		}
		if matched == "" {
			t.Fatalf("alias %q maps to %q but no reason pattern covers it", alias, normalized)
		}

		if expr := categoryReasonPredicate(normalized); !strings.Contains(expr, "%"+matched+":%") {
			t.Fatalf("predicate %q does not embed pattern %q", expr, matched)
		}
		if expr := categoryReasonCountExpr(normalized); !strings.HasPrefix(expr, "countIf(") || !strings.Contains(expr, "%"+matched+":%") {
			t.Fatalf("count expression %q does not count pattern %q", expr, matched)
		}
		if expr := categoryScoreSumExpr(normalized); !strings.Contains(expr, reasonScoreRegex(matched)+":") {
			t.Fatalf("score sum %q does not embed pattern %q", expr, matched)
		}
	}
}
