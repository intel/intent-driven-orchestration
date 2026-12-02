package controller

import (
	"testing"

	"github.com/intel/intent-driven-orchestration/pkg/common"
	"github.com/intel/intent-driven-orchestration/pkg/generated/clientset/versioned/fake"
	informers "github.com/intel/intent-driven-orchestration/pkg/generated/informers/externalversions"
)

func TestIntentTargetNamespace(t *testing.T) {
	for _, tc := range []struct{ reference, want string }{
		{"orders", "tenant/orders"}, {"tenant/orders", "tenant/orders"},
		{"victim/orders", ""}, {"kube-system/coredns", ""},
		{"", ""}, {"/orders", ""}, {"tenant/", ""}, {"tenant/orders/extra", ""},
		{"../orders", ""}, {"tenant/../orders", ""}, {" orders", ""},
	} {
		t.Run(tc.reference, func(t *testing.T) {
			client := fake.NewSimpleClientset()
			factory := informers.NewSharedInformerFactory(client, 0)
			updates := make(chan common.Intent, 1)
			monitor := NewIntentMonitor(client, factory.Ido().V1alpha1().Intents(), updates)
			intent := newIntent("rightsizing", 1)
			intent.Namespace = "tenant"
			intent.Spec.TargetRef.Name = tc.reference
			if err := factory.Ido().V1alpha1().Intents().Informer().GetIndexer().Add(intent); err != nil {
				t.Fatal(err)
			}
			if err := monitor.processIntent("tenant/rightsizing"); err != nil {
				t.Fatal(err)
			}
			update := <-updates
			if update.Key != "tenant/rightsizing" {
				t.Fatal(update)
			}
			if tc.want == "" {
				if update.Priority != -1 || update.TargetKey != "" {
					t.Fatalf("invalid target was accepted: %+v", update)
				}
			} else if update.TargetKey != tc.want || update.Priority < 0 {
				t.Fatalf("unexpected target: %+v", update)
			}
		})
	}
}

func TestWorkerRejectsCrossNamespaceAndDeletedIntents(_ *testing.T) {
	// The client and planner are deliberately unusable: rejected work must not
	// read workload state, query telemetry, or construct/execute a plan.
	c := &IntentController{intents: map[string]common.Intent{
		"tenant/attack":        {Key: "tenant/attack", TargetKey: "victim/orders", ActivelyManaged: true},
		"tenant/control-plane": {Key: "tenant/control-plane", TargetKey: "kube-system/coredns", ActivelyManaged: true},
	}}
	c.SetPlanner(dummyPlanner{})
	tasks := make(chan string, 3)
	tasks <- "tenant/attack"
	tasks <- "tenant/control-plane"
	tasks <- "tenant/deleted"
	close(tasks)
	c.worker(0, tasks)
}
