package handler

import (
	"testing"

	"github.com/iodesk/VibesWAF/internal/pipeline"
)

func TestShouldResetTrustedHistorySkipsActiveFloodPenalty(t *testing.T) {
	ctx := &pipeline.Context{
		Action:          "challenge",
		CurrentDecision: pipeline.NewDecision("challenge", "flood", "flood_penalty_active"),
	}

	if shouldResetTrustedHistory(ctx, false) {
		t.Fatal("active flood penalty must not repeat the trusted-history reset")
	}
}

func TestShouldResetTrustedHistoryKeepsInitialAndNonFloodResets(t *testing.T) {
	tests := []struct {
		name      string
		ctx       *pipeline.Context
		proxy     bool
		wantReset bool
	}{
		{
			name:      "initial flood limit",
			ctx:       &pipeline.Context{Action: "challenge", CurrentDecision: pipeline.NewDecision("challenge", "flood", "basic_access_limit")},
			wantReset: true,
		},
		{
			name:      "scoring challenge",
			ctx:       &pipeline.Context{Action: "challenge", CurrentDecision: pipeline.NewDecision("challenge", "decision_engine", "score_threshold")},
			wantReset: true,
		},
		{
			name:      "proxied request",
			ctx:       &pipeline.Context{Action: "allow"},
			proxy:     true,
			wantReset: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldResetTrustedHistory(tt.ctx, tt.proxy); got != tt.wantReset {
				t.Fatalf("shouldResetTrustedHistory = %v, want %v", got, tt.wantReset)
			}
		})
	}
}
