package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUpstreamHealthyIsSerializedWhenFalse(t *testing.T) {
	payload, err := json.Marshal(Upstream{Host: "127.0.0.1", Port: 8080, Enabled: true, Healthy: false})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(payload), `"healthy":false`) {
		t.Fatalf("unhealthy upstream does not report healthy:false: %s", payload)
	}
}

func TestUpstreamHealthyIsSerializedWhenTrue(t *testing.T) {
	payload, err := json.Marshal(Upstream{Host: "127.0.0.1", Port: 8080, Enabled: true, Healthy: true})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(payload), `"healthy":true`) {
		t.Fatalf("healthy upstream does not report healthy:true: %s", payload)
	}
}
