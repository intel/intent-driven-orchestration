package controller

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/intel/intent-driven-orchestration/pkg/common"
)

func TestKPIEndpointAuthorization(t *testing.T) {
	const allowed = "http://prometheus.telemetry:9090/api/v1/query"
	t.Setenv(allowedKPIEndpointsEnv, allowed+", https://metrics.example/query")
	for _, endpoint := range []string{
		"http://127.0.0.1/latest/meta-data/secret", "http://169.254.169.254/latest/meta-data/iam/security-credentials/",
		"http://[::1]/", "http://kubernetes.default.svc/", "file:///etc/passwd", "ftp://metrics.example/query",
		"//prometheus.telemetry:9090/api/v1/query", allowed + "/other", allowed + "?query=secret", allowed + "#fragment",
		"http://user:pass@prometheus.telemetry:9090/api/v1/query", "http://prometheus.telemetry:9091/api/v1/query",
		"http://prometheus.telemetry.evil:9090/api/v1/query", "http://prometheus.telemetry:9090/api/v1/%71uery",
	} {
		if err := validateKPIEndpoint(endpoint); err == nil {
			t.Errorf("accepted unapproved endpoint %q", endpoint)
		}
	}
	for _, endpoint := range []string{allowed, "https://metrics.example/query"} {
		if err := validateKPIEndpoint(endpoint); err != nil {
			t.Errorf("rejected approved endpoint: %v", err)
		}
	}
	t.Setenv(allowedKPIEndpointsEnv, "")
	if err := validateKPIEndpoint(allowed); err == nil {
		t.Fatal("empty allowlist did not fail closed")
	}
}

func TestDoQueryBlocksSSRFAndRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		_, _ = w.Write([]byte(`{"data":{"result":[{"value":[0,"99"]}]}}`))
	}))
	defer target.Close()
	var allowedHits atomic.Int32
	approved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowedHits.Add(1)
		if r.URL.Query().Get("query") == "redirect" {
			http.Redirect(w, r, target.URL+"/latest/meta-data/secret", http.StatusFound)
			return
		}
		if r.URL.Query().Get("query") != "up & safe" {
			t.Errorf("query was not escaped: %v", r.URL)
		}
		_, _ = w.Write([]byte(`{"data":{"result":[{"value":[0,"1.25"]}]}}`))
	}))
	defer approved.Close()
	previous := Client
	Client = newTelemetryClient()
	defer func() { Client = previous }()
	t.Setenv(allowedKPIEndpointsEnv, approved.URL+"/query")
	profile := common.Profile{External: true, Address: target.URL + "/latest/meta-data/secret", Query: "up"}
	if value := doQuery(profile, common.Intent{}); value != -1 {
		t.Fatalf("SSRF accepted: %v", value)
	}
	profile.Address = approved.URL + "/query"
	profile.Query = "up & safe"
	if value := doQuery(profile, common.Intent{}); value != 1.25 {
		t.Fatalf("approved query failed: %v", value)
	}
	profile.Query = "redirect"
	if value := doQuery(profile, common.Intent{}); value != -1 {
		t.Fatalf("redirect accepted: %v", value)
	}
	if targetHits.Load() != 0 || allowedHits.Load() != 2 {
		t.Fatalf("unexpected requests: target=%d approved=%d", targetHits.Load(), allowedHits.Load())
	}
}

func TestProfileMonitorRejectsUnapprovedEndpoint(t *testing.T) {
	t.Setenv(allowedKPIEndpointsEnv, "")
	f := newProfileFixture(t)
	profile := newKPIProfile("ssrf", "latency", "up", true, "http://169.254.169.254/latest/meta-data/")
	f.objects = append(f.objects, profile)
	f.profileLister = append(f.profileLister, profile)
	stopper := make(chan struct{})
	defer close(stopper)
	monitor, _ := f.newMonitor(stopper)
	// Use a buffered channel to inspect the invalidation synchronously.
	updates := make(chan common.Profile, 1)
	monitor.update = updates
	if err := monitor.processProfile("default/ssrf"); err != nil {
		t.Fatal(err)
	}
	if update := <-updates; update.ProfileType != common.Obsolete {
		t.Fatal("unsafe profile was activated")
	}
	for _, action := range f.client.Actions() {
		if action.GetVerb() == "update" && action.GetSubresource() == "status" {
			return
		}
	}
	t.Fatal("profile rejection status was not updated")
}
