package service

import (
	"testing"

	"github.com/iodesk/VibesWAF/internal/domain/app"
)

func upstream(host string, port int, healthy bool) app.Upstream {
	return app.Upstream{Scheme: "http", Host: host, Port: port, Enabled: true, Healthy: healthy}
}

func TestApplyLiveHealthCopiesMatchingUpstreams(t *testing.T) {
	live := []app.Upstream{upstream("10.0.0.1", 80, false), upstream("10.0.0.2", 80, true)}
	listed := []app.Upstream{upstream("10.0.0.1", 80, true), upstream("10.0.0.2", 80, false)}

	applyLiveHealth(live, listed)

	if listed[0].Healthy {
		t.Fatalf("listed upstream 0 kept healthy=true, want the live value false")
	}
	if !listed[1].Healthy {
		t.Fatalf("listed upstream 1 kept healthy=false, want the live value true")
	}
}

func TestApplyLiveHealthLeavesChangedUpstreamsAlone(t *testing.T) {
	live := []app.Upstream{upstream("10.0.0.9", 9000, false)}
	listed := []app.Upstream{upstream("10.0.0.1", 80, true)}

	applyLiveHealth(live, listed)

	if !listed[0].Healthy {
		t.Fatalf("listed upstream with a different address was overwritten: %+v", listed[0])
	}
}

func TestApplyLiveHealthHandlesShorterLiveList(t *testing.T) {
	live := []app.Upstream{upstream("10.0.0.1", 80, false)}
	listed := []app.Upstream{upstream("10.0.0.1", 80, true), upstream("10.0.0.2", 80, true)}

	applyLiveHealth(live, listed)

	if listed[0].Healthy {
		t.Fatalf("first upstream should follow the live value")
	}
	if !listed[1].Healthy {
		t.Fatalf("upstream without a live counterpart must keep its stored value")
	}
}
