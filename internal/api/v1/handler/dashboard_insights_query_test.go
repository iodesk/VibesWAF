package handler

import (
	"strings"
	"testing"
)

func TestDashboardInsightsQueryUsesOneScanForAllDimensions(t *testing.T) {
	query, args := buildDashboardInsightsQuery("30d", "app-1")

	for _, want := range []string{
		"GROUP BY GROUPING SETS",
		"(ip)", "(host)", "(country)", "(asn_org)", "(device_type)", "(os)",
		"LIMIT 20 BY dimension",
		"app_id = ?",
	} {
		if !strings.Contains(query, want) {
			t.Fatalf("query does not contain %q:\n%s", want, query)
		}
	}
	if strings.Count(query, "FROM waf_events") != 1 {
		t.Fatalf("query scans waf_events %d times, want once", strings.Count(query, "FROM waf_events"))
	}
	if len(args) != 1 || args[0] != "app-1" {
		t.Fatalf("args = %#v, want [app-1]", args)
	}
}

func TestDashboardInsightsQueryUsesExactRange(t *testing.T) {
	query, args := buildDashboardInsightsQuery("7d", "")
	if !strings.Contains(query, "ts >= now() - interval 7 day") {
		t.Fatalf("query has wrong range:\n%s", query)
	}
	if strings.Contains(query, "app_id = ?") || len(args) != 0 {
		t.Fatalf("unexpected app filter: query=%s args=%#v", query, args)
	}
}

func TestPercent(t *testing.T) {
	if got := percent(2, 8); got != 25 {
		t.Fatalf("percent(2, 8) = %v, want 25", got)
	}
	if got := percent(1, 0); got != 0 {
		t.Fatalf("percent(1, 0) = %v, want 0", got)
	}
}
