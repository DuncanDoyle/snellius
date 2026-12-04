package offline

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	utiljson "k8s.io/apimachinery/pkg/util/json"

	"github.com/DuncanDoyle/snellius/internal/cachefacts"
	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/install"
	"github.com/DuncanDoyle/snellius/pkg/kinds"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// The workload kinds assembly turns into typed snapshot fields.
var (
	deploymentKind = objects.GroupKind{Group: "apps", Kind: "Deployment"}
	podKind        = objects.GroupKind{Kind: "Pod"}
	namespaceKind  = objects.GroupKind{Kind: "Namespace"}
)

// notCollected is the access of an input the capture does not prove whole.
var notCollected = cache.Access{Err: "not collected", NotCollected: true}

// assembly is one offline snapshot and what the run needs beside it.
type assembly struct {
	snap *cache.Snapshot
	// controllers are the identified controller Deployments by UID, as captured (design §6.2).
	controllers map[types.UID]install.Captured
	// conflicted are the objects two usable observations disagree on (design §5.4).
	conflicted map[objects.Ref]bool
	notes      []CoverageNote
	// lists are the input lists, by ID, with what assembly left of their completeness.
	lists map[string]*listState
	// kept is the one copy of each object that every later step reads (design §5.4).
	kept map[objects.Ref]observed
	// gaps are the namespaces where an observation that may be a Deployment was unusable (design §6.2 rule 4).
	gaps map[string]bool
}

// observed is one observation with its list, nil for an independent read or an unknown list ID.
type observed struct {
	Observation
	list *listState
}

// listState is a list and whether it still counts as complete.
type listState struct {
	List
	complete bool
}

// covers reports whether l is a complete list of gk whose domain holds namespace ns.
func (l *listState) covers(gk objects.GroupKind, ns string) bool {
	return l != nil && l.complete && l.Kind == gk && (l.Namespace == "" || l.Namespace == ns)
}

// assemble builds one snapshot from in's observations: duplicates merged,
// conflicts marked, complete populations kept closed, Pods and Deployments
// selected as the cache watches them (design §5.4).
func assemble(in Input, served []kinds.Served, unknown map[objects.GroupKind]bool, podSel, depSel, proxySel []labels.Selector) (*assembly, error) {
	a := &assembly{controllers: map[types.UID]install.Captured{}, conflicted: map[objects.Ref]bool{}, lists: map[string]*listState{}, gaps: map[string]bool{}}
	lists := a.lists
	for _, l := range in.Lists {
		if _, dup := lists[l.ID]; dup || l.ID == "" {
			a.notes = append(a.notes, CoverageNote{Input: "list " + l.ID, Reason: "list ID empty or repeated"})
			lists[l.ID] = &listState{List: l} // a repeated ID proves nothing
			continue
		}
		lists[l.ID] = &listState{List: l, complete: l.State == Complete}
	}
	byRef := map[objects.Ref][]observed{}
	var order []objects.Ref
	dropped := map[types.UID]bool{} // UIDs of observations dropped as unusable
	for _, o := range in.Observations {
		if o.Object == nil || o.Object.GetKind() == "" || o.Object.GetName() == "" {
			if uid := rawUID(o.Object); uid != "" {
				dropped[uid] = true
			}
			if ns := deploymentGap(o); ns != "" {
				a.gaps[ns] = true
			}
			a.notes = append(a.notes, CoverageNote{Input: o.Source, Reason: "observation without a kind or name"})
			if l := lists[o.List]; l != nil {
				l.complete = false // a dropped member leaves the list not whole
			}
			continue
		}
		r := objects.RefOf(o.Object)
		if _, seen := byRef[r]; !seen {
			order = append(order, r)
		}
		byRef[r] = append(byRef[r], observed{Observation: o, list: lists[o.List]})
	}
	a.close(lists, byRef)
	claims := map[types.UID][]objects.Ref{}
	for _, r := range order {
		obs := byRef[r]
		for _, o := range obs[1:] {
			if !sameObject(obs[0].Object, o.Object) {
				a.conflicted[r] = true
			}
		}
		for _, o := range obs {
			if uid := o.Object.GetUID(); uid != "" && !slices.Contains(claims[uid], r) {
				claims[uid] = append(claims[uid], r)
			}
		}
	}
	// One UID claimed by two objects, or also by an unusable observation, conflicts
	// every claimant, before any selector drops one (review #1, step 5 re-review r5).
	for uid, refs := range claims {
		if len(refs) > 1 || dropped[uid] {
			for _, r := range refs {
				a.conflicted[r] = true
			}
		}
	}
	// A list with a conflicted member no longer proves its population (review r2 #2).
	for r := range a.conflicted {
		for _, o := range byRef[r] {
			if o.list != nil {
				o.list.complete = false
			}
		}
	}
	// The kept copy is chosen once, after every list is invalidated; the snapshot, the
	// detector, the captured copy and the guards all read this one observation.
	a.kept = make(map[objects.Ref]observed, len(order))
	kept := make([]*unstructured.Unstructured, 0, len(order))
	for _, r := range order {
		a.kept[r] = keep(byRef[r])
		kept = append(kept, a.kept[r].Object)
	}
	snap, err := a.snapshot(in, kept, byRef, served, unknown, lists, podSel, depSel, proxySel)
	if err != nil {
		return nil, err
	}
	a.snap = snap
	a.identify(in)
	return a, nil
}

// close keeps complete populations closed: an object of a complete list's kind
// and domain that another read holds but the list lacks is conflicted, and the
// list no longer counts as complete (design §5.4).
func (a *assembly) close(lists map[string]*listState, byRef map[objects.Ref][]observed) {
	for _, l := range lists {
		if !l.complete {
			continue
		}
		for r, obs := range byRef {
			gk := objects.GroupKind{Group: r.Group, Kind: r.Kind}
			if gk != l.Kind || (l.Namespace != "" && r.Namespace != l.Namespace) {
				continue
			}
			if !slices.ContainsFunc(obs, func(o observed) bool { return o.list == l }) {
				a.conflicted[r] = true
				l.complete = false
			}
		}
	}
}

// sameObject reports whether two normalized observations are one object: the same
// canonical JSON, which includes UID and resourceVersion (design §5.4).
func sameObject(x, y *unstructured.Unstructured) bool {
	bx, ex := json.Marshal(x.Object)
	by, ey := json.Marshal(y.Object)
	return ex == nil && ey == nil && bytes.Equal(bx, by)
}

// normalize returns in with every observation as Kubernetes would read it back from
// JSON: integers as int64, JSON types only (design §10). in is not changed. An
// observation that does not round-trip keeps only its raw string UID, so assembly drops it.
func normalize(in Input) Input {
	in.Observations = slices.Clone(in.Observations)
	for i, o := range in.Observations {
		if u := normalized(o.Object); u != nil {
			in.Observations[i].Object = u
			continue
		}
		if o.Object != nil {
			in.Observations[i].rawKind, _ = o.Object.Object["kind"].(string)
			meta, _ := o.Object.Object["metadata"].(map[string]any)
			in.Observations[i].rawNamespace, _ = meta["namespace"].(string)
		}
		if uid := rawUID(o.Object); uid != "" {
			in.Observations[i].Object = &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"uid": string(uid)}}}
		} else {
			in.Observations[i].Object = nil
		}
	}
	return in
}

// deploymentGap reports the namespace of a dropped observation that may be a
// Deployment: its kind reads as Deployment or cannot be read at all; "" when it cannot.
func deploymentGap(o Observation) string {
	kind, ns := o.rawKind, o.rawNamespace
	if o.Object != nil && o.Object.GetKind() != "" {
		kind, ns = o.Object.GetKind(), o.Object.GetNamespace()
	} else if o.Object != nil && ns == "" {
		ns = o.Object.GetNamespace()
	}
	if kind != "" && kind != deploymentKind.Kind {
		return ""
	}
	return ns
}

// normalized is u read back from its JSON encoding; nil when u does not round-trip
// or is not a fixed point: the read-back must encode to the same bytes. A number such
// as 1000000000000000100.0 or -0 reads back as another value, so it makes u unusable.
func normalized(u *unstructured.Unstructured) *unstructured.Unstructured {
	if u == nil {
		return nil
	}
	b, err := json.Marshal(u.Object)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := utiljson.Unmarshal(b, &m); err != nil || m == nil {
		return nil
	}
	if again, err := json.Marshal(m); err != nil || !bytes.Equal(again, b) {
		return nil
	}
	n := &unstructured.Unstructured{Object: m}
	if !typedIdentity(n) {
		return nil
	}
	return n
}

// typedFor is a new typed object for the kinds assembly converts; nil for any other kind.
func typedFor(gk objects.GroupKind) any {
	switch gk {
	case deploymentKind:
		return &appsv1.Deployment{}
	case podKind:
		return &corev1.Pod{}
	case namespaceKind:
		return &corev1.Namespace{}
	case cache.ServicesKind:
		return &corev1.Service{}
	case cache.EndpointSlicesKind:
		return &discoveryv1.EndpointSlice{}
	}
	return nil
}

// typedIdentity reports whether u, of a kind assembly converts, survives raw → typed
// → raw: every value at a path the typed schema knows reads back unchanged. This
// rejects a changed known value, such as an int32 field holding 4294967297 or
// 4294967296 (read as 0). Paths the schema does not know are ignored, so an object
// from a newer cluster stays usable.
func typedIdentity(u *unstructured.Unstructured) bool {
	r := objects.RefOf(u)
	t := typedFor(objects.GroupKind{Group: r.Group, Kind: r.Kind})
	if t == nil {
		return true
	}
	if runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, t) != nil {
		return false
	}
	back, err := runtime.DefaultUnstructuredConverter.ToUnstructured(t)
	return err == nil && knownWithin(u.Object, back, reflect.TypeOf(t))
}

var (
	marshalerType   = reflect.TypeFor[json.Marshaler]()
	unmarshalerType = reflect.TypeFor[json.Unmarshaler]()
)

// knownWithin reports whether every value of raw at a path that type t knows is in
// back unchanged (within). A type with its own JSON form, such as a time or a
// quantity, is compared whole; a field t does not know is skipped.
func knownWithin(raw, back any, t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Implements(marshalerType) || reflect.PointerTo(t).Implements(unmarshalerType) {
		return within(raw, back)
	}
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		rm, ok := raw.(map[string]any)
		if !ok {
			return within(raw, back)
		}
		bm, _ := back.(map[string]any)
		for k, v := range rm {
			var ft reflect.Type
			known := true
			if t.Kind() == reflect.Struct {
				ft, known = jsonField(t, k)
			} else {
				ft = t.Elem() // a map's values
			}
			if known && !knownWithin(v, bm[k], ft) {
				return false
			}
		}
		return true
	case reflect.Slice:
		rs, ok := raw.([]any)
		if !ok || t.Elem().Kind() == reflect.Uint8 {
			return within(raw, back)
		}
		bs, _ := back.([]any)
		if len(rs) != 0 && len(rs) != len(bs) {
			return false
		}
		for i := range rs {
			if !knownWithin(rs[i], bs[i], t.Elem()) {
				return false
			}
		}
		return true
	}
	return within(raw, back)
}

// jsonField is the type of struct t's field named name in JSON, looking through
// inlined embedded structs; false when t has no such field.
func jsonField(t reflect.Type, name string) (reflect.Type, bool) {
	for i := range t.NumField() {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case tag == "-":
		case tag == "" && f.Anonymous:
			et := f.Type
			for et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct {
				if ft, ok := jsonField(et, name); ok {
					return ft, true
				}
			}
		case tag == name, tag == "" && f.Name == name:
			return f.Type, true
		}
	}
	return nil, false
}

// within reports whether every value of x is in y unchanged. null, [], {}, 0, false and
// "" count as absent, because the typed form cannot tell them from absence; y may hold more.
func within(x, y any) bool {
	switch xv := x.(type) {
	case nil:
		return true
	case int64, float64, bool, string:
		if y == nil && reflect.ValueOf(xv).IsZero() {
			return true
		}
	case map[string]any:
		yv, _ := y.(map[string]any)
		for k, v := range xv {
			if !within(v, yv[k]) {
				return false
			}
		}
		return true
	case []any:
		yv, _ := y.([]any)
		if len(xv) == 0 {
			return true
		}
		if len(xv) != len(yv) {
			return false
		}
		for i := range xv {
			if !within(xv[i], yv[i]) {
				return false
			}
		}
		return true
	}
	bx, ex := json.Marshal(x)
	by, ey := json.Marshal(y)
	return ex == nil && ey == nil && bytes.Equal(bx, by)
}

// rawUID is u's metadata.uid when it is a string, read without trusting the rest of u.
func rawUID(u *unstructured.Unstructured) types.UID {
	if u == nil {
		return ""
	}
	m, _ := u.Object["metadata"].(map[string]any)
	s, _ := m["uid"].(string)
	return types.UID(s)
}

// keep picks the copy assembly keeps: a qualifying one first (from a list complete
// for its domain, else an independent read), else one from any list. So the
// snapshot, the detector, the captured copy and the freshness guards read the qualifying copy.
func keep(obs []observed) observed {
	r := objects.RefOf(obs[0].Object)
	gk := objects.GroupKind{Group: r.Group, Kind: r.Kind}
	if i := slices.IndexFunc(obs, func(o observed) bool { return o.list.covers(gk, r.Namespace) }); i >= 0 {
		return obs[i]
	}
	if i := slices.IndexFunc(obs, func(o observed) bool { return o.List == "" }); i >= 0 {
		return obs[i]
	}
	if i := slices.IndexFunc(obs, func(o observed) bool { return o.List != "" }); i >= 0 {
		return obs[i]
	}
	return obs[0]
}

// identify marks each selected install's controller Deployment whose kept copy
// qualifies and has no conflict (design §6.2), recording that exact copy as the
// captured one the health guard compares the install's Deployment against.
func (a *assembly) identify(in Input) {
	// Design §6.2 rule 4, on the final state: a namespace with an unusable or a
	// conflicted Deployment observation identifies no Deployment.
	incomplete := maps.Clone(a.gaps)
	for r := range a.conflicted {
		if r.Group == deploymentKind.Group && r.Kind == deploymentKind.Kind {
			incomplete[r.Namespace] = true
		}
	}
	for _, ns := range slices.Sorted(maps.Keys(incomplete)) {
		a.notes = append(a.notes, CoverageNote{Input: "namespace " + ns,
			Reason: "Deployment evidence incomplete: a Deployment observation is unusable or conflicted"})
	}
	for _, s := range in.Installs {
		r := objects.Ref{Group: deploymentKind.Group, Kind: deploymentKind.Kind, Namespace: s.Namespace, Name: s.Deployment}
		k, ok := a.kept[r]
		if !ok || a.conflicted[r] || incomplete[r.Namespace] {
			continue
		}
		if k.List != "" && !k.list.covers(deploymentKind, r.Namespace) {
			continue // no qualifying read: keep prefers one whenever it exists
		}
		var d appsv1.Deployment
		if u := k.Object; u.GetUID() != "" && convert(u, &d) == nil {
			a.controllers[d.UID] = install.NewCaptured(&d)
		}
	}
}

// snapshot turns the kept objects into a cache.Snapshot in offline mode. A
// kind is readable only through a complete cluster-wide list; anything else is
// not collected.
func (a *assembly) snapshot(in Input, kept []*unstructured.Unstructured, byRef map[objects.Ref][]observed, served []kinds.Served, unknown map[objects.GroupKind]bool,
	lists map[string]*listState, podSel, depSel, proxySel []labels.Selector,
) (*cache.Snapshot, error) {
	s := &cache.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{}, Access: map[schema.GroupVersionResource]cache.Access{},
		Synced: true, TakenAt: in.End, Mode: cache.ModeOffline}
	pods, err := cachefacts.NewSelection(podSel, nil)
	if err != nil {
		return nil, err
	}
	deps, err := cachefacts.NewSelection(depSel, nil)
	if err != nil {
		return nil, err
	}
	byKind := map[objects.GroupKind]kinds.Served{}
	for _, k := range served {
		byKind[objects.GroupKind{Group: k.Group, Kind: k.Kind}] = k
	}
	var p cachefacts.Printer
	uids := map[types.UID]objects.Ref{}
	// dupUID reports a second object with o's UID, which live reads dedupe; assemble conflicted both.
	dupUID := func(o metav1.Object, r objects.Ref) bool {
		if _, ok := uids[o.GetUID()]; ok && o.GetUID() != "" {
			return true
		}
		uids[o.GetUID()] = r
		return false
	}
	var svcs []*corev1.Service
	var eps []*discoveryv1.EndpointSlice
	for _, u := range kept {
		r := objects.RefOf(u)
		gk := objects.GroupKind{Group: r.Group, Kind: r.Kind}
		var err error
		switch gk {
		case deploymentKind:
			var d appsv1.Deployment
			if err = convert(u, &d); err == nil && deps.Matches(&d) && !dupUID(&d, r) {
				p.Add(cache.DeploymentsGVR, &d)
				s.Deployments = append(s.Deployments, &d)
			}
		case podKind:
			var pod corev1.Pod
			if err = convert(u, &pod); err == nil && pods.Matches(&pod) && !dupUID(&pod, r) {
				p.Add(cache.PodsGVR, &pod)
				s.Pods = append(s.Pods, &pod)
			}
		case namespaceKind:
			var ns corev1.Namespace
			if err = convert(u, &ns); err == nil {
				p.Add(cache.NamespacesGVR, &ns)
				s.Namespaces = append(s.Namespaces, &ns)
			}
		case cache.ServicesKind:
			var svc corev1.Service
			if err = convert(u, &svc); err == nil {
				svcs = append(svcs, &svc)
			}
		case cache.EndpointSlicesKind:
			var es discoveryv1.EndpointSlice
			if err = convert(u, &es); err == nil {
				eps = append(eps, &es)
			}
		default:
			if k, ok := byKind[gk]; ok {
				p.Add(k.GVR(), u)
				s.Objects[k.GVR()] = append(s.Objects[k.GVR()], u)
			}
		}
		if err != nil {
			a.conflicted[r] = true
			a.notes = append(a.notes, CoverageNote{Input: r.Kind + " " + r.String(), Reason: "object does not decode as its kind"})
			for _, o := range byRef[r] {
				if o.list != nil {
					o.list.complete = false // a dropped member leaves the list not whole
				}
			}
		}
	}
	slices.SortFunc(s.Deployments, func(x, y *appsv1.Deployment) int { return byKey(x, y) })
	slices.SortFunc(s.Pods, func(x, y *corev1.Pod) int { return byKey(x, y) })
	slices.SortFunc(s.Namespaces, func(x, y *corev1.Namespace) int { return byKey(x, y) })
	slices.SortFunc(svcs, func(x, y *corev1.Service) int { return byKey(x, y) })
	slices.SortFunc(eps, func(x, y *discoveryv1.EndpointSlice) int { return byKey(x, y) })
	for _, objs := range s.Objects {
		slices.SortFunc(objs, func(x, y *unstructured.Unstructured) int { return byKey(x, y) })
	}
	for _, svc := range svcs {
		p.Add(cache.ServicesGVR, svc)
		s.Services = append(s.Services, cachefacts.ServiceFactOf(svc))
	}
	for _, es := range eps {
		p.Add(cache.EndpointSlicesGVR, es)
		s.EndpointSlices = append(s.EndpointSlices, cachefacts.SliceFactOf(es))
	}
	// A kind is readable only through a complete cluster-wide list (our call, step 3).
	access := func(gk objects.GroupKind) cache.Access {
		for _, l := range lists {
			if l.covers(gk, "") && l.Namespace == "" && !unknown[gk] {
				return cache.Access{OK: true}
			}
		}
		return notCollected
	}
	for gk, k := range byKind {
		s.Access[k.GVR()] = access(gk)
	}
	s.Access[cache.NamespacesGVR] = access(namespaceKind)
	s.Access[cache.PodsGVR] = access(podKind)
	s.Access[cache.DeploymentsGVR] = access(deploymentKind)
	s.Access[cache.ServicesGVR] = access(cache.ServicesKind)
	s.Access[cache.EndpointSlicesGVR] = access(cache.EndpointSlicesKind)
	s.Access[cache.EventsGVR], s.Access[cache.CRDsGVR] = notCollected, notCollected
	if len(proxySel) > 0 {
		s.Access[cache.ProxyPodsGVR] = notCollected
	}
	s.Source = p.Finish(s.Access, nil)
	return s, nil
}

// convert decodes u into a typed object.
func convert(u *unstructured.Unstructured, into any) error {
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, into); err != nil {
		return fmt.Errorf("decode %s %s: %w", u.GetKind(), objects.RefOf(u), err)
	}
	return nil
}

// byKey orders objects by "namespace/name", as the cache does.
func byKey(x, y metav1.Object) int {
	return cmp.Or(strings.Compare(x.GetNamespace(), y.GetNamespace()), strings.Compare(x.GetName(), y.GetName()))
}

// resolve returns the served kinds of descs under d, the kinds discovery left
// unknown, and the reference Catalog. Per descriptor, in version order: a served
// group version that lists the resource resolves it; a served one without it, or
// an absent one, moves on; an unknown one makes the kind unknown, served at the
// version of its observations or its first version, with its lists not collected.
func resolve(d Discovery, descs []kinds.Descriptor, obs []Observation) ([]kinds.Served, map[objects.GroupKind]bool, kinds.Catalog) {
	unknown := map[objects.GroupKind]bool{}
	var served []kinds.Served
	for _, desc := range kinds.Dedupe(descs) {
		gk := objects.GroupKind{Group: desc.Group, Kind: desc.Kind}
		for _, v := range desc.Versions {
			gv, held := d.GroupVersions[schema.GroupVersion{Group: desc.Group, Version: v}.String()]
			if !held && d.Complete {
				gv.State = GroupVersionAbsent
			}
			if gv.State == GroupVersionServed && slices.ContainsFunc(gv.Resources, func(r Resource) bool { return r.Name == desc.Resource }) {
				served = append(served, kinds.Served{Descriptor: desc, Version: v})
				break
			}
			if gv.State == GroupVersionServed || gv.State == GroupVersionAbsent {
				continue
			}
			unknown[gk] = true
			served = append(served, kinds.Served{Descriptor: desc, Version: observedVersion(desc, obs)})
			break
		}
	}
	if !d.Complete {
		return served, unknown, kinds.Catalog{} // a partial account proves no group lacks a kind
	}
	var gks []schema.GroupKind
	var groups []string
	for key, gv := range d.GroupVersions {
		g, _ := schema.ParseGroupVersion(key)
		switch gv.State {
		case GroupVersionServed:
			for _, r := range gv.Resources {
				gks = append(gks, schema.GroupKind{Group: g.Group, Kind: r.Kind})
			}
		case GroupVersionAbsent:
		default:
			groups = append(groups, g.Group)
		}
	}
	return served, unknown, kinds.NewCatalog(gks, groups)
}

// discoveryNotes say which kinds discovery left unknown, sorted, and when the
// reference Catalog knows no group (design §5.5).
func discoveryNotes(d Discovery, unknown map[objects.GroupKind]bool) []CoverageNote {
	var out []CoverageNote
	switch {
	case len(d.GroupVersions) == 0 && !d.Complete:
		out = append(out, CoverageNote{Input: "discovery", Reason: "not recorded: every group is unknown"})
	case !d.Complete:
		out = append(out, CoverageNote{Input: "discovery", Reason: "not complete: every group is unknown"})
	}
	for _, gk := range slices.SortedFunc(maps.Keys(unknown), func(x, y objects.GroupKind) int {
		return cmp.Or(strings.Compare(x.Group, y.Group), strings.Compare(x.Kind, y.Kind))
	}) {
		out = append(out, CoverageNote{Input: "kind " + gk.Group + "/" + gk.Kind, Reason: "discovery unknown: not collected"})
	}
	return out
}

// observedVersion is the version of desc's first observation that names one of
// its versions, else its first version.
func observedVersion(desc kinds.Descriptor, obs []Observation) string {
	for _, o := range obs {
		if o.Object == nil || o.Object.GetKind() != desc.Kind {
			continue
		}
		if gv, err := schema.ParseGroupVersion(o.Object.GetAPIVersion()); err == nil && gv.Group == desc.Group && slices.Contains(desc.Versions, gv.Version) {
			return gv.Version
		}
	}
	return desc.Versions[0]
}
