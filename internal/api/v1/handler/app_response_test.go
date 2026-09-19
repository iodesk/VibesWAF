package handler

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/iodesk/VibesWAF/internal/domain/app"
)

func TestAppResponseCarriesEnabled(t *testing.T) {
	cases := []struct {
		enabled bool
		want    string
	}{
		{true, `"enabled":true`},
		{false, `"enabled":false`},
	}

	for _, c := range cases {
		payload, err := json.Marshal(toAppResponse(&app.App{ID: "app-1", Domain: "example.test", Enabled: c.enabled}))
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if !strings.Contains(string(payload), c.want) {
			t.Fatalf("response for enabled=%v is missing %s: %s", c.enabled, c.want, payload)
		}
	}
}

func TestAppResponseCarriesConfigOverrides(t *testing.T) {
	payload, err := json.Marshal(toAppResponse(&app.App{ID: "app-1", Domain: "example.test", Enabled: false}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, field := range []string{`"id":`, `"domain":`, `"config":`, `"under_attack_mode":`, `"created_at":`, `"updated_at":`} {
		if !strings.Contains(string(payload), field) {
			t.Fatalf("response is missing %s: %s", field, payload)
		}
	}
}
