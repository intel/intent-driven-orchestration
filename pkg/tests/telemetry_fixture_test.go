package tests

import (
	"encoding/json"
	"os"
	"sync"
	"testing"

	"github.com/intel/intent-driven-orchestration/pkg/common"
)

func TestTraceTelemetryUsesIndependentEndpoints(t *testing.T) {
	cfg := common.Config{}
	cfg.Controller.TelemetryEndpoint = "http://127.0.0.1:39090/data"
	cfg.Monitor.Profile.Queries = "traces/queries.json"

	first := newTestFixture(t)
	first.prometheus = prometheusDummy{valLock: &sync.RWMutex{}, vals: make(map[string]float64)}
	firstConfig := first.startPrometheus(cfg)
	second := newTestFixture(t)
	second.prometheus = prometheusDummy{valLock: &sync.RWMutex{}, vals: make(map[string]float64)}
	secondConfig := second.startPrometheus(cfg)

	if first.prometheusServer.URL == second.prometheusServer.URL {
		t.Fatal("trace fixtures share a telemetry listener")
	}
	if cfg.Controller.TelemetryEndpoint != "http://127.0.0.1:39090/data" || cfg.Monitor.Profile.Queries != "traces/queries.json" {
		t.Fatal("fixture setup modified the shared trace configuration")
	}
	for _, tc := range []struct {
		fixture *testFixture
		config  common.Config
	}{{&first, firstConfig}, {&second, secondConfig}} {
		tc.fixture.checkPrometheus()
		if tc.config.Controller.TelemetryEndpoint != tc.fixture.prometheusServer.URL+"/data" {
			t.Fatal("host telemetry endpoint does not use the fixture listener")
		}
		contents, err := os.ReadFile(tc.config.Monitor.Profile.Queries)
		if err != nil {
			t.Fatal(err)
		}
		var profiles map[string]map[string]string
		if err := json.Unmarshal(contents, &profiles); err != nil {
			t.Fatal(err)
		}
		if len(profiles) == 0 {
			t.Fatal("fixture profile definitions are empty")
		}
		for name, profile := range profiles {
			if profile["endpoint"] != tc.fixture.prometheusServer.URL+"/query" {
				t.Fatalf("profile %s does not use its fixture listener", name)
			}
		}
	}
	// Closing one trace's server must not stop the next trace's telemetry.
	first.prometheusServer.Close()
	second.checkPrometheus()
}
