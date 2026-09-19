package handler

import (
	"strings"
	"testing"
)

func TestScoreBucketCountExprUsesScoreColumn(t *testing.T) {
	expr := scoreBucketCountExpr(scoreBucketDef{Range: "20–39", Min: 20, Max: 39})

	if !strings.Contains(expr, "score >=") || !strings.Contains(expr, "score <=") {
		t.Fatalf("bucket expression does not read the score column: %q", expr)
	}
	for _, forbidden := range []string{"JSONExtract", "pipeline_trace"} {
		if strings.Contains(expr, forbidden) {
			t.Fatalf("bucket expression still parses JSON (%s): %q", forbidden, expr)
		}
	}
}
