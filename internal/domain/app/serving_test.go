package app

import "testing"

func TestServingFollowsEnabled(t *testing.T) {
	enabled := &App{ID: "app-1", Enabled: true}
	disabled := &App{ID: "app-2", Enabled: false}

	cases := []struct {
		name string
		app  *App
		want bool
	}{
		{"enabled app serves", enabled, true},
		{"disabled app does not serve", disabled, false},
		{"missing app does not serve", nil, false},
	}

	for _, c := range cases {
		if got := c.app.Serving(); got != c.want {
			t.Fatalf("%s: Serving() = %v, want %v", c.name, got, c.want)
		}
	}
}
