package cache

import (
	"errors"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	toolscache "k8s.io/client-go/tools/cache"
)

// gatewaysGVR is a served kind for the hand-built caches below.
var gatewaysGVR = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}

// scriptedInformer answers HasSynced from script, one value per call, then repeats
// the last value. Only HasSynced and GetStore are implemented.
type scriptedInformer struct {
	toolscache.SharedIndexInformer
	store  toolscache.Store
	script []bool
	calls  int
}

func (s *scriptedInformer) HasSynced() bool {
	s.calls++
	return s.script[min(s.calls, len(s.script))-1]
}

func (s *scriptedInformer) GetStore() toolscache.Store { return s.store }

// scripted is an informer for namespace ns whose HasSynced follows script.
func scripted(ns string, script ...bool) (tracked, *scriptedInformer) {
	inf := &scriptedInformer{store: toolscache.NewStore(toolscache.MetaNamespaceKeyFunc), script: script}
	return tracked{namespace: ns, inf: inf, progress: &progress{}}, inf
}

// failed is an informer for namespace ns whose last call failed with err.
func failed(ns string, err error) tracked {
	t, _ := scripted(ns, true)
	t.progress.failure(err)
	return t
}

// handBuilt is a cache over the given informers, with a synced Namespaces informer
// and synced Pods and Deployments unless replaced.
func handBuilt(namespaces []string, dyn map[schema.GroupVersionResource][]tracked) *Cache {
	ns, _ := scripted("", true)
	pods, _ := scripted("", true)
	deploys, _ := scripted("", true)
	return &Cache{now: time.Now, dyn: dyn, listOnly: map[schema.GroupVersionResource]bool{}, namespaces: namespaces,
		ns: ns, pods: []tracked{pods}, deploys: []tracked{deploys}}
}

// requireConsistent fails when s is Synced while a kind it reports is loading.
func requireConsistent(t *testing.T, s *Snapshot) {
	t.Helper()
	if !s.Synced {
		return
	}
	for gvr, a := range s.Access {
		if !a.OK && a.Err == "" {
			t.Errorf("Synced with %s loading", gvr.Resource)
		}
	}
	for gvr, byNS := range s.NamespaceAccess {
		for ns, a := range byNS {
			if !a.OK && a.Err == "" {
				t.Errorf("Synced with %s loading in %q", gvr.Resource, ns)
			}
		}
	}
}

// An informer that finishes loading during a walk is reported once: a Snapshot
// never reads Synced while that kind's Access is loading.
func TestSnapshotSyncedAgreesWithAccessWhileLoading(t *testing.T) {
	for _, tc := range []struct {
		name  string
		scope []string
		put   func(c *Cache, flip tracked)
		gvr   schema.GroupVersionResource
	}{
		{"served kind", nil, func(c *Cache, f tracked) { c.dyn[gatewaysGVR] = []tracked{f} }, gatewaysGVR},
		{"scoped served kind", []string{"shop"}, func(c *Cache, f tracked) { c.dyn[gatewaysGVR] = []tracked{f} }, gatewaysGVR},
		{"pods", nil, func(c *Cache, f tracked) { c.pods = []tracked{f} }, PodsGVR},
		{"deployments", nil, func(c *Cache, f tracked) { c.deploys = []tracked{f} }, DeploymentsGVR},
		// Namespaces already read their access once; this guards that behaviour.
		{"namespaces", nil, func(c *Cache, f tracked) { c.ns = f }, NamespacesGVR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ns := ""
			if tc.scope != nil {
				ns = tc.scope[0]
			}
			flip, _ := scripted(ns, false, true)
			c := handBuilt(tc.scope, map[schema.GroupVersionResource][]tracked{})
			tc.put(c, flip)
			s := c.Snapshot()
			if a := s.Access[tc.gvr]; a != (Access{}) {
				t.Fatalf("Access %+v, want loading from the first read", a)
			}
			if s.Synced {
				t.Fatal("Synced with a required informer loading in the same walk")
			}
			requireConsistent(t, s)
		})
	}
}

// With one namespace loading and another denied, the kind's aggregate is denied
// (worst), yet Synced follows the loading informer, not the settled aggregate.
func TestSnapshotSyncedWithDeniedAndLoadingInformers(t *testing.T) {
	for _, loadingFirst := range []bool{true, false} {
		loading, _ := scripted("loading", false, true)
		denied := failed("denied", apierrors.NewForbidden(gatewaysGVR.GroupResource(), "", errors.New("no")))
		ts := []tracked{denied, loading}
		if loadingFirst {
			ts = []tracked{loading, denied}
		}
		c := handBuilt([]string{"denied", "loading"}, map[schema.GroupVersionResource][]tracked{gatewaysGVR: ts})
		s := c.Snapshot()
		if s.Synced {
			t.Errorf("loading first %v: Synced with one namespace loading and one denied", loadingFirst)
		}
		if a := s.Access[gatewaysGVR]; !a.Denied || a.OK {
			t.Errorf("loading first %v: Access %+v, want denied", loadingFirst, a)
		}
		byNS := s.NamespaceAccess[gatewaysGVR]
		if a, ok := byNS["loading"]; !ok || a != (Access{}) {
			t.Errorf("loading first %v: namespace loading %+v (present %v), want loading", loadingFirst, a, ok)
		}
		if a, ok := byNS["denied"]; !ok || !a.Denied || a.OK {
			t.Errorf("loading first %v: namespace denied %+v (present %v), want denied", loadingFirst, a, ok)
		}
	}
}

// In list mode a failed required LIST holds back Synced and shows in Access;
// a denied one does not hold it back, and a list-only kind never does.
// It guards existing list-mode behaviour that the single read must keep.
func TestListedSnapshotFailedRequiredInformer(t *testing.T) {
	listOnlyGVR := schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "grpcroutes"}
	for _, tc := range []struct {
		name     string
		listOnly bool
		err      error
		synced   bool
	}{
		{"failed", false, errors.New("boom"), false},
		{"denied", false, apierrors.NewForbidden(gatewaysGVR.GroupResource(), "", errors.New("no")), true},
		{"failed list-only", true, errors.New("boom"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gvr := gatewaysGVR
			if tc.listOnly {
				gvr = listOnlyGVR
			}
			c := handBuilt(nil, map[schema.GroupVersionResource][]tracked{gvr: {failed("", tc.err)}})
			c.listOnly[gvr] = tc.listOnly
			c.listed = true
			s := c.Snapshot()
			if s.Synced != tc.synced {
				t.Errorf("Synced %v, want %v", s.Synced, tc.synced)
			}
			if a := s.Access[gvr]; a.OK || a.Err == "" || a.Denied != apierrors.IsForbidden(tc.err) {
				t.Errorf("Access %+v, want the failure", a)
			}
			// The same failure outside list mode settles.
			c.listed = false
			if s := c.Snapshot(); !s.Synced {
				t.Error("watch mode: a failed required informer must settle")
			}
		})
	}
}

// Fingerprint and Snapshot each read every informer once per walk, so each
// reports what it saw, and a Snapshot's Source matches its own Access.
func TestFingerprintAndSnapshotEachReadOnce(t *testing.T) {
	flip, inf := scripted("", false, true, false, true)
	c := handBuilt(nil, map[schema.GroupVersionResource][]tracked{gatewaysGVR: {flip}})
	fp := c.Fingerprint()
	if inf.calls != 1 {
		t.Fatalf("Fingerprint read HasSynced %d times, want 1", inf.calls)
	}
	if a := fp.Access[gatewaysGVR.String()]; a != (Access{}) {
		t.Fatalf("Fingerprint Access %+v, want loading", a)
	}
	s := c.Snapshot()
	if inf.calls != 2 {
		t.Fatalf("Snapshot read HasSynced %d times in all, want 2", inf.calls)
	}
	if a := s.Access[gatewaysGVR]; !a.OK || !s.Synced {
		t.Fatalf("Snapshot Access %+v Synced %v, want both from the second read", a, s.Synced)
	}
	if got, want := s.Source.Access[gatewaysGVR.String()], s.Access[gatewaysGVR]; got != want {
		t.Fatalf("Source Access %+v, Snapshot Access %+v", got, want)
	}
	s = c.Snapshot()
	if s.Synced {
		t.Fatal("Synced with the kind loading on the third read")
	}
	requireConsistent(t, s)
}
