package offline

import (
	"context"
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/DuncanDoyle/snellius/internal/testutil"
	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/kinds"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// Coverage only (design §13.1): these tests assert the snapshot assembly builds, never a decision.

const gw = "gateway.networking.k8s.io"

// route returns an unstructured object of kind at apiVersion.
func route(apiVersion, kind, name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion(apiVersion)
	u.SetKind(kind)
	u.SetNamespace("default")
	u.SetName(name)
	return u
}

// The client-free resolver and Catalog (design §5.5): per-resource fallback,
// an absent group version moves on, an unknown one makes the kind unknown,
// and lower-version objects stay visible.
func TestResolverAndCatalog(t *testing.T) {
	descs := []kinds.Descriptor{
		{Group: gw, Kind: "TCPRoute", Resource: "tcproutes", Versions: []string{"v1", "v1alpha2"}, Namespaced: true},
		{Group: gw, Kind: "TLSRoute", Resource: "tlsroutes", Versions: []string{"v1", "v1alpha3", "v1alpha2"}, Namespaced: true},
		{Group: "example.dev", Kind: "Absent", Resource: "absents", Versions: []string{"v1"}, Namespaced: true},
		{Group: "batch", Kind: "Job", Resource: "jobs", Versions: []string{"v1"}, Namespaced: true},
	}
	d := Discovery{Complete: true, GroupVersions: map[string]GroupVersion{
		gw + "/v1":       {State: GroupVersionServed, Resources: []Resource{{Name: "httproutes", Kind: "HTTPRoute"}}},
		gw + "/v1alpha2": {State: GroupVersionServed, Resources: []Resource{{Name: "tcproutes", Kind: "TCPRoute"}}},
		gw + "/v1alpha3": {State: GroupVersionUnknown},
		"example.dev/v1": {State: GroupVersionAbsent},
		"batch/v1":       {State: GroupVersionUnknown},
	}}
	obs := []Observation{
		{Object: route(gw+"/v1alpha2", "TCPRoute", "tcp"), List: "tcp"},
		{Object: route(gw+"/v1alpha2", "TLSRoute", "tls"), List: "tls"},
	}
	served, unknown, cat := resolve(d, descs, obs)
	versions := map[string]string{}
	for _, s := range served {
		versions[s.Kind] = s.Version
	}
	// TCPRoute falls back to v1alpha2; TLSRoute stops at the unknown v1alpha3, served at its observed version;
	// the absent kind is not served; Job's only version is unknown.
	if want := map[string]string{"TCPRoute": "v1alpha2", "TLSRoute": "v1alpha2", "Job": "v1"}; !reflect.DeepEqual(versions, want) {
		t.Errorf("served %v; want %v", versions, want)
	}
	if want := map[objects.GroupKind]bool{{Group: gw, Kind: "TLSRoute"}: true, {Group: "batch", Kind: "Job"}: true}; !reflect.DeepEqual(unknown, want) {
		t.Errorf("unknown %v; want %v", unknown, want)
	}
	if cat.Known(gw) || cat.Known("batch") || !cat.Known("apps") || !cat.Served(gw, "TCPRoute") || cat.Complete() {
		t.Errorf("catalog: known gw %v, batch %v, apps %v; want only apps known", cat.Known(gw), cat.Known("batch"), cat.Known("apps"))
	}

	lists := []List{{ID: "tcp", Kind: objects.GroupKind{Group: gw, Kind: "TCPRoute"}, State: Complete}, {ID: "tls", Kind: objects.GroupKind{Group: gw, Kind: "TLSRoute"}, State: Complete}}
	a, err := assemble(Input{End: end, Observations: obs, Lists: lists}, served, unknown, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	tcp := schema.GroupVersionResource{Group: gw, Version: "v1alpha2", Resource: "tcproutes"}
	tls := schema.GroupVersionResource{Group: gw, Version: "v1alpha2", Resource: "tlsroutes"}
	if len(a.snap.Objects[tcp]) != 1 || !a.snap.Access[tcp].OK {
		t.Errorf("v1alpha2 TCPRoute: %d objects, access %+v; want visible and readable", len(a.snap.Objects[tcp]), a.snap.Access[tcp])
	}
	if acc := a.snap.Access[tls]; acc.OK || !acc.NotCollected {
		t.Errorf("unknown TLSRoute access %+v; want not collected despite a complete list", acc)
	}
	notes := discoveryNotes(d, unknown)
	if len(notes) != 2 || notes[0].Input != "kind batch/Job" || notes[1].Input != "kind "+gw+"/TLSRoute" {
		t.Errorf("notes %+v; want the two unknown kinds, sorted", notes)
	}

	// No recorded discovery, as in format 0: every kind unknown, and a Catalog that knows no group.
	served, unknown, cat = resolve(Discovery{}, descs, nil)
	if len(served) != len(descs) || len(unknown) != len(descs) || cat.Known("apps") || cat.Known(gw) {
		t.Errorf("no discovery: served %d, unknown %d, apps known %v; want every kind unknown, no group known", len(served), len(unknown), cat.Known("apps"))
	}
	if notes := discoveryNotes(Discovery{}, nil); len(notes) != 1 || notes[0].Input != "discovery" {
		t.Errorf("no discovery: notes %+v; want one", notes)
	}
}

// A complete discovery answers alike for every descriptor: an omitted group
// version is absent, a named failure stays unknown (step 4 review #6).
func TestCompleteDiscoveryForPackKinds(t *testing.T) {
	descs := []kinds.Descriptor{
		{Group: "pack.example", Kind: "Widget", Resource: "widgets", Versions: []string{"v2", "v1"}, Namespaced: true},
		{Group: "other.example", Kind: "Gadget", Resource: "gadgets", Versions: []string{"v1"}, Namespaced: true},
		{Group: "failed.example", Kind: "Gizmo", Resource: "gizmos", Versions: []string{"v1"}, Namespaced: true},
	}
	d := Discovery{Complete: true, GroupVersions: map[string]GroupVersion{
		"pack.example/v1":   {State: GroupVersionServed, Resources: []Resource{{Name: "widgets", Kind: "Widget"}}},
		"failed.example/v1": {State: GroupVersionUnknown},
	}}
	served, unknown, cat := resolve(d, descs, nil)
	if len(served) != 2 || served[0].Kind != "Widget" || served[0].Version != "v1" || served[1].Kind != "Gizmo" {
		t.Errorf("served %+v; want Widget at v1 and the unknown Gizmo", served)
	}
	if len(unknown) != 1 || !unknown[objects.GroupKind{Group: "failed.example", Kind: "Gizmo"}] {
		t.Errorf("unknown %v; want Gizmo only", unknown)
	}
	if !cat.Known("pack.example") || !cat.Known("other.example") || cat.Known("failed.example") {
		t.Error("catalog disagrees with the resolver")
	}
	// A partial account: omitted versions unknown, and the Catalog claims no group (re-review #4).
	d.Complete = false
	_, unknown, cat = resolve(d, descs, nil)
	if !unknown[objects.GroupKind{Group: "pack.example", Kind: "Widget"}] {
		t.Errorf("incomplete discovery: unknown %v; want an omitted group version unknown", unknown)
	}
	if cat.Known("pack.example") || cat.Known("other.example") || cat.Complete() {
		t.Error("incomplete discovery: the Catalog knows a group or claims to be complete")
	}
	if notes := discoveryNotes(d, nil); len(notes) != 1 || notes[0].Reason != "not complete: every group is unknown" {
		t.Errorf("incomplete discovery: notes %+v", notes)
	}
}

// Assembly against the cache's one-shot list path, cache.ListOnce (design §13.2): for the same objects,
// the Service, EndpointSlice and Namespace facts, and those kinds' Source prints and access, are equal.
// List and watch parity is pkg/cache's own test.
func TestServiceFactsMatchTheListPath(t *testing.T) {
	svc := &corev1.Service{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Service"},
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web", UID: "s1", ResourceVersion: "3"},
		Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "web"}, Type: corev1.ServiceTypeClusterIP,
			Ports: []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}}}}
	ready := true
	es := &discoveryv1.EndpointSlice{TypeMeta: metav1.TypeMeta{APIVersion: "discovery.k8s.io/v1", Kind: "EndpointSlice"},
		ObjectMeta:  metav1.ObjectMeta{Namespace: "default", Name: "web-abc", UID: "e1", ResourceVersion: "4", Labels: map[string]string{discoveryv1.LabelServiceName: "web"}},
		AddressType: discoveryv1.AddressTypeIPv4,
		Endpoints:   []discoveryv1.Endpoint{{Addresses: []string{"10.0.0.1"}, Conditions: discoveryv1.EndpointConditions{Ready: &ready}}}}
	ns := &corev1.Namespace{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"},
		ObjectMeta: metav1.ObjectMeta{Name: "default", UID: "n1", ResourceVersion: "5", Labels: map[string]string{"team": "web"}}}
	dyn, kube := testutil.Clients(t, svc, es, ns)
	live, err := cache.ListOnce(context.Background(), cache.Config{Dynamic: dyn, Kube: kube, Served: testutil.ServedUpstream(), Endpoints: true})
	if err != nil {
		t.Fatal(err)
	}
	// Each object in a complete cluster-wide list, as a whole capture of each kind.
	kindOf := map[string]objects.GroupKind{"svc": cache.ServicesKind, "eps": cache.EndpointSlicesKind, "ns": namespaceKind}
	var obs []Observation
	var lists []List
	for id, o := range map[string]runtime.Object{"svc": svc, "eps": es, "ns": ns} {
		m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(o)
		if err != nil {
			t.Fatal(err)
		}
		obs = append(obs, Observation{Object: &unstructured.Unstructured{Object: m}, Source: id, List: id})
		lists = append(lists, List{ID: id, Kind: kindOf[id], State: Complete})
	}
	a, err := assemble(Input{End: end, Observations: obs, Lists: lists}, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(live.Services) != 1 || !reflect.DeepEqual(a.snap.Services, live.Services) {
		t.Errorf("services %+v; want %+v", a.snap.Services, live.Services)
	}
	if len(live.EndpointSlices) != 1 || !reflect.DeepEqual(a.snap.EndpointSlices, live.EndpointSlices) {
		t.Errorf("slices %+v; want %+v", a.snap.EndpointSlices, live.EndpointSlices)
	}
	if len(live.Namespaces) != 1 || !reflect.DeepEqual(a.snap.Namespaces, live.Namespaces) {
		t.Errorf("namespaces %+v; want %+v", a.snap.Namespaces, live.Namespaces)
	}
	// The Source fingerprint agrees per kind: object prints and access.
	for _, gvr := range []schema.GroupVersionResource{cache.ServicesGVR, cache.EndpointSlicesGVR, cache.NamespacesGVR} {
		k := gvr.String()
		if got, want := a.snap.Source.Kinds[k], live.Source.Kinds[k]; got != want || want.Count != 1 {
			t.Errorf("%s print %+v; want %+v", k, got, want)
		}
		if got, want := a.snap.Source.Access[k], live.Source.Access[k]; got != want || !want.OK {
			t.Errorf("%s access %+v; want %+v", k, got, want)
		}
	}
}

// Two Namespace files: equal names and labels are one object and leave the
// list complete; different labels conflict and the list is not complete (design §5.4).
func TestNamespaceCopiesInAList(t *testing.T) {
	ns := func(label string) *unstructured.Unstructured {
		u := route("v1", "Namespace", "kgw")
		u.SetNamespace("")
		u.SetLabels(map[string]string{"a": label})
		return u
	}
	l := List{ID: "workloads/kgw/namespace.yaml", Kind: namespaceKind, Namespace: "kgw", State: Complete}
	for label, wantComplete := range map[string]bool{"1": true, "2": false} {
		in := Input{End: end, Lists: []List{l}, Observations: []Observation{{Object: ns("1"), List: l.ID}, {Object: ns(label), Source: "resources"}}}
		a, err := assemble(in, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.lists[l.ID].complete; got != wantComplete || len(a.snap.Namespaces) != 1 {
			t.Errorf("label %s: complete %v, namespaces %d; want complete %v and one object", label, got, len(a.snap.Namespaces), wantComplete)
		}
		if conflicted := a.conflicted[objects.Ref{Kind: "Namespace", Name: "kgw"}]; conflicted == wantComplete {
			t.Errorf("label %s: conflicted %v", label, conflicted)
		}
	}
}
