// Package frombundle converts a support bundle read with kgwbundle into an
// offline.Input. It is the only package that imports kgwbundle.
package frombundle

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/DuncanDoyle/kgwbundle"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/offline"
)

// workloadKinds are the kinds of the workload list files.
var workloadKinds = map[string]objects.GroupKind{
	"deployments.yaml":    {Group: "apps", Kind: "Deployment"},
	"pods.yaml":           {Kind: "Pod"},
	"services.yaml":       {Kind: "Service"},
	"endpointslices.yaml": {Group: "discovery.k8s.io", Kind: "EndpointSlice"},
}

var (
	eventKind     = objects.GroupKind{Kind: "Event"}
	namespaceKind = objects.GroupKind{Kind: "Namespace"}
)

// notEvaluated is the reason of an input frombundle does not read yet.
const notEvaluated = "not evaluated yet"

// Input converts b under the coverage rules of design §5. It never refuses a
// readable bundle: every gap becomes not complete, with its reason in Notes.
// This release reads the manifest's scope, discovery, resources/, workloads/,
// install/ and proxy inventory.
func Input(b *kgwbundle.Bundle) (offline.Input, error) {
	if b == nil {
		return offline.Input{}, errors.New("frombundle: nil bundle")
	}
	m := b.Manifest()
	whole, why := wholeManifest(b)
	in := offline.Input{Start: m.Start, End: m.End, ResourceBound: m.Scope.Namespace,
		WorkloadNamespaces: slices.Clone(m.Scope.WorkloadNamespaces), OutsideBound: slices.Clone(m.Scope.OutsideBound),
		UnreliableMessages: map[objects.Ref]bool{}}
	if !whole {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: kgwbundle.ManifestFile, Reason: "not whole: " + why})
	}
	for _, i := range m.Scope.Installs {
		in.Installs = append(in.Installs, offline.InstallScope{Namespace: i.Namespace, Deployment: i.Deployment, Chosen: i.Chosen})
	}
	if n := m.Scope.InstallsOmitted; n > 0 {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: "installs", Reason: fmt.Sprintf("%d installs left out of the manifest; other installs may exist", n)})
	}
	for _, ns := range m.Scope.OutsideBound {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: "namespace " + ns, Reason: "outside the -n bound: not collected"})
	}
	for _, name := range b.Missing() {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: name, Reason: "not in format 0 bundles"})
	}
	for _, e := range m.Excluded {
		in.Excluded = append(in.Excluded, offline.Exclusion{Kind: groupKind(e.Kind), Reason: e.Reason, Count: e.Count})
	}
	var namespaced map[objects.GroupKind]bool
	in.Discovery, namespaced = discovery(b, &in)
	nsFiles := map[string]bool{}
	seen := map[string]bool{}
	skipped := map[string]bool{}
	for _, it := range m.Items {
		if seen[it.Path] {
			continue
		}
		seen[it.Path] = true
		parts := strings.Split(it.Path, "/")
		switch {
		case parts[0] == "resources":
			// read per kind by resourceLists
		case len(parts) == 3 && parts[0] == "workloads":
			nsFiles[parts[1]] = nsFiles[parts[1]] || parts[2] == "namespace.yaml"
			workloads(b, &in, it.Path, parts[1], parts[2], whole)
		case len(parts) == 3 && parts[0] == "install" && path.Ext(parts[2]) == ".yaml":
			u, reason := objectAt(b, it.Path, installKinds[parts[1] == "_cluster"], parts[1], strings.TrimSuffix(parts[2], ".yaml"))
			if reason != "" {
				in.Notes = append(in.Notes, offline.CoverageNote{Input: it.Path, Reason: reason})
				continue
			}
			in.Observations = append(in.Observations, observations(b, &in, it.Path, "", []*unstructured.Unstructured{u})...)
		case it.Path == kgwbundle.ServedPath || it.Path == kgwbundle.CRDsPath:
			// read by discovery and crdList
		case parts[0] == "cluster":
			in.Notes = append(in.Notes, offline.CoverageNote{Input: it.Path, Reason: notEvaluated})
		default:
			if it.Status != kgwbundle.ItemOK {
				in.Notes = append(in.Notes, offline.CoverageNote{Input: it.Path, Reason: string(it.Status) + ": " + it.Reason})
			}
			if !skipped[parts[0]] {
				skipped[parts[0]] = true
				in.Notes = append(in.Notes, offline.CoverageNote{Input: parts[0] + "/", Reason: notEvaluated})
			}
		}
	}
	resourceLists(b, &in, whole, namespaced)
	namespaceLists(&in, m.Scope, nsFiles)
	in.Lists = append(in.Lists, proxyList(b), crdList(b))
	for _, p := range b.Unlisted() {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: p, Reason: "member without a record: not evidence"})
	}
	return in, nil
}

// wholeManifest applies design §5.2: nothing cut from the manifest, the member
// limit recorded and not reached, and the writer finished. The reason is why not.
func wholeManifest(b *kgwbundle.Bundle) (bool, string) {
	m := b.Manifest()
	s := m.Scope
	switch {
	case m.ItemsOmitted > 0 || m.ReplicasOmitted > 0 || m.CollectorsOmitted > 0 || m.Truncated:
		return false, "entries cut from the manifest"
	case s.OutsideBoundOmitted > 0 || s.WorkloadNamespacesOmitted > 0 || s.InstallsOmitted > 0:
		return false, "scope entries cut from the manifest"
	case slices.ContainsFunc(s.Installs, func(i kgwbundle.Install) bool {
		return i.Discovery.SelectorsOmitted > 0 || i.Discovery.UnwatchedOmitted > 0
	}):
		return false, "discovery scope entries cut from the manifest"
	case m.MemberLimit.Limit <= 0 || m.MemberLimit.Refused != 0:
		return false, "member limit not recorded or reached"
	case m.Finalization != "complete":
		return false, "the writer did not finish"
	case b.Metadata(kgwbundle.ManifestFile).Clipped:
		return false, "manifest clipped"
	}
	return true, ""
}

// discovery reads served.json (design §5.5), and whether each served kind is
// namespaced. A failure names its group version unknown; an unattributed
// failure, an unusable file or format 0 leaves every group version unknown.
// Otherwise discovery is complete: a group version it omits is absent.
func discovery(b *kgwbundle.Bundle, in *offline.Input) (offline.Discovery, map[objects.GroupKind]bool) {
	if len(b.Missing()) > 0 {
		return offline.Discovery{}, nil
	}
	s, _, reason := kgwbundle.DecodeServed(b)
	if reason != "" {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: kgwbundle.ServedPath, Reason: string(reason)})
		return offline.Discovery{}, nil
	}
	gvs := map[string]offline.GroupVersion{}
	namespaced := map[objects.GroupKind]bool{}
	for _, r := range s.Resources {
		key := schema.GroupVersion{Group: r.Group, Version: r.Version}.String()
		gv := gvs[key]
		gv.State, gv.Resources = offline.GroupVersionServed, append(gv.Resources, offline.Resource{Name: r.Resource, Kind: r.Kind})
		gvs[key] = gv
		namespaced[objects.GroupKind{Group: r.Group, Kind: r.Kind}] = r.Namespaced
	}
	for _, f := range s.Failures {
		key := schema.GroupVersion{Group: f.Group, Version: f.Version}.String()
		in.Notes = append(in.Notes, offline.CoverageNote{Input: "discovery " + cmpReason(key, "(unattributed)"), Reason: string(f.Status) + ": " + f.Reason})
		if f.Version == "" {
			return offline.Discovery{}, nil
		}
		gvs[key] = offline.GroupVersion{State: offline.GroupVersionUnknown}
	}
	return offline.Discovery{GroupVersions: gvs, Complete: true}, namespaced
}

// workloads adds one workload file of namespace ns: a list of its kind, the
// Events list, or the Namespace read. A list is complete only when every item
// passes its checks and ns is a requested workload namespace in an unclipped
// scope, or the scope is nil and the manifest whole (design §5.3).
func workloads(b *kgwbundle.Bundle, in *offline.Input, p, ns, file string, whole bool) {
	switch file {
	case "namespace.yaml":
		objs, reason := decode(b, p)
		if reason == "" && (len(objs) != 1 || objects.RefOf(objs[0]) != (objects.Ref{Kind: "Namespace", Name: ns})) {
			objs, reason = nil, "not the namespace's object"
		}
		l := offline.List{ID: p, Kind: namespaceKind, Namespace: ns, State: offline.Complete}
		if reason != "" {
			l.State, l.Reason = stateOf(b, p), reason
		}
		in.Lists = append(in.Lists, l)
		in.Observations = append(in.Observations, observations(b, in, p, p, objs)...)
		return
	case "events.yaml":
		events(b, in, p, ns)
		return
	}
	gk, ok := workloadKinds[file]
	if !ok {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: p, Reason: notEvaluated})
		return
	}
	l := offline.List{ID: p, Kind: gk, Namespace: ns, State: offline.Complete}
	objs, reason := decodeList(b, p)
	scope := b.Manifest().Scope
	switch {
	case reason != "":
		l.State, l.Reason = stateOf(b, p), reason
	case checkItems(objs, gk, ns) != "":
		l.State, l.Reason, objs = offline.NotCollected, checkItems(objs, gk, ns), nil
	case scope.WorkloadNamespacesOmitted > 0:
		l.State, l.Reason = offline.NotCollected, "workload namespaces cut from the manifest"
	case scope.WorkloadNamespaces == nil && !whole:
		l.State, l.Reason = offline.NotCollected, "all workload namespaces requested, but the manifest is not whole"
	case scope.WorkloadNamespaces != nil && !slices.Contains(scope.WorkloadNamespaces, ns):
		l.State, l.Reason = offline.NotCollected, "namespace not among the requested workload namespaces"
	}
	in.Lists = append(in.Lists, l)
	in.Observations = append(in.Observations, observations(b, in, p, l.ID, objs)...)
}

// events adds the Events list of namespace ns (design §5.3): the record status
// first, then the item checks, then Filtered at the capture window's Since. It is never complete.
func events(b *kgwbundle.Bundle, in *offline.Input, p, ns string) {
	l := offline.List{ID: p, Kind: eventKind, Namespace: ns}
	objs, reason := decodeList(b, p)
	switch {
	case reason != "":
		l.State, l.Reason, objs = stateOf(b, p), reason, nil
	case checkItems(objs, eventKind, ns) != "":
		l.State, l.Reason, objs = offline.NotCollected, checkItems(objs, eventKind, ns), nil
	default:
		// The writer drops Events older than Since, so even an empty list proves no absence.
		l.State, l.Reason, l.Since = offline.Filtered, "Events before the capture window left out", b.Manifest().Window.Since
	}
	in.Lists = append(in.Lists, l)
	in.Observations = append(in.Observations, observations(b, in, p, p, objs)...)
}

// namespaceLists applies the Namespace content rule (design §5.3): each
// namespace.yaml list is complete only when the scope names its namespaces,
// unclipped, and every one of them has a usable namespace.yaml of its name.
func namespaceLists(in *offline.Input, scope kgwbundle.Scope, present map[string]bool) {
	reason := ""
	switch {
	case scope.WorkloadNamespaces == nil:
		reason = "the workload namespaces are not listed"
	case scope.WorkloadNamespacesOmitted > 0:
		reason = "workload namespaces cut from the manifest"
	}
	for _, ns := range scope.WorkloadNamespaces {
		if !present[ns] {
			p := "workloads/" + ns + "/namespace.yaml"
			in.Lists = append(in.Lists, offline.List{ID: p, Kind: namespaceKind, Namespace: ns, State: offline.NotCollected, Reason: "no record"})
		}
	}
	requested := func(l offline.List) bool { return l.Kind == namespaceKind && slices.Contains(scope.WorkloadNamespaces, l.Namespace) }
	if reason == "" && slices.ContainsFunc(in.Lists, func(l offline.List) bool { return requested(l) && l.State != offline.Complete }) {
		reason = "a workload namespace has no usable namespace.yaml"
	}
	for i, l := range in.Lists {
		switch {
		case l.Kind != namespaceKind || l.State != offline.Complete:
		case !requested(l):
			in.Lists[i].State, in.Lists[i].Reason = offline.NotCollected, "namespace not among the requested workload namespaces"
		case reason != "":
			in.Lists[i].State, in.Lists[i].Reason = offline.NotCollected, reason
		}
	}
}

// resourceLists adds one list per resource kind with records, and the kind's
// usable objects. A kind is complete only when the manifest is whole, the
// resources collector is ok, no record at or above the kind is not ok, and
// every record of the kind holds the object its path names (design §5.3).
func resourceLists(b *kgwbundle.Bundle, in *offline.Input, whole bool, namespaced map[objects.GroupKind]bool) {
	m := b.Manifest()
	paths := map[string][]string{}
	var order []string
	var notOK []kgwbundle.Item
	for _, it := range m.Items {
		if it.Path != "resources" && !strings.HasPrefix(it.Path, "resources/") {
			continue
		}
		if it.Status != kgwbundle.ItemOK {
			notOK = append(notOK, it)
		}
		parts := strings.Split(it.Path, "/")
		dir := strings.Join(parts[:min(3, len(parts))], "/")
		if len(parts) != 5 || slices.Contains(paths[dir], it.Path) {
			continue
		}
		if _, ok := paths[dir]; !ok {
			order = append(order, dir)
		}
		paths[dir] = append(paths[dir], it.Path)
	}
	collectorOK := slices.ContainsFunc(m.Collectors, func(c kgwbundle.CollectorEntry) bool {
		return c.Name == "resources" && c.Status == kgwbundle.CollectorOK
	})
	// Under -n the writer requests the bound and each install namespace on its own.
	var requested []string
	if s := m.Scope; s.Namespace != "" {
		requested = append(requested, s.Namespace)
		for _, i := range s.Installs {
			requested = append(requested, i.Namespace)
		}
	}
	// An overflow entry may hold any kind's exclusions (our call).
	overflow := slices.ContainsFunc(in.Excluded, func(e offline.Exclusion) bool { return e.Kind == objects.GroupKind{Kind: "other"} && e.Count > 0 })
	for _, dir := range order {
		parts := strings.Split(dir, "/")
		gk := groupKind(parts[1] + "/" + parts[2])
		isNamespaced, known := namespaced[gk]
		// What holds for every list of the kind.
		kind := offline.List{State: offline.Complete}
		above := slices.DeleteFunc(slices.Clone(notOK), func(it kgwbundle.Item) bool {
			return it.Path != "resources" && it.Path != "resources/"+parts[1] && it.Path != dir
		})
		switch {
		case !whole:
			kind.State, kind.Reason = offline.NotCollected, "the manifest is not whole"
		case !collectorOK:
			kind.State, kind.Reason = offline.NotCollected, "the resources collector is not ok"
		case len(above) > 0:
			kind.State, kind.Reason = statusState(above), above[0].Path+": "+string(above[0].Status)
		case !known:
			kind.State, kind.Reason = offline.NotCollected, "discovery does not say whether the kind is namespaced"
		case overflow || slices.ContainsFunc(in.Excluded, func(e offline.Exclusion) bool { return e.Kind == gk && e.Count > 0 }):
			kind.State, kind.Reason = offline.Filtered, "objects excluded on purpose"
		}
		// One list per domain: cluster-wide, or each requested namespace under -n.
		lists := map[string]*offline.List{}
		var ids []string
		var obs []offline.Observation
		for _, p := range paths[dir] {
			ps := strings.Split(p, "/")
			id, domain := dir, ""
			if isNamespaced && requested != nil && ps[3] != "_cluster" {
				id, domain = dir+"/"+ps[3], ps[3]
			}
			l := lists[id]
			if l == nil {
				l = &offline.List{ID: id, Kind: gk, Namespace: domain, State: offline.Complete}
				lists[id] = l
				ids = append(ids, id)
			}
			u, reason := objectAt(b, p, gk, ps[3], strings.TrimSuffix(ps[4], ".yaml"))
			switch {
			case reason != "":
				// A mismatched or undecodable member is no evidence at all.
				*l = notComplete(*l, stateOf(b, p), p+": "+reason)
				continue
			case known && (ps[3] == "_cluster") == isNamespaced:
				*l = notComplete(*l, offline.NotCollected, p+": scope does not match discovery")
				continue
			case slices.ContainsFunc(b.Records(p), func(r kgwbundle.Record) bool { return !r.Committed }):
				*l = notComplete(*l, stateOf(b, p), p+": a record of the member is not usable")
			case domain != "" && !slices.Contains(requested, domain):
				*l = notComplete(*l, offline.NotCollected, "namespace not requested")
			}
			obs = append(obs, observations(b, in, p, id, []*unstructured.Unstructured{u})...)
		}
		for _, id := range ids {
			l := notComplete(*lists[id], kind.State, kind.Reason)
			below := slices.ContainsFunc(notOK, func(it kgwbundle.Item) bool { return strings.HasPrefix(it.Path, id+"/") })
			switch {
			case l.State != offline.Complete:
			case below:
				l.State, l.Reason = offline.NotCollected, "a record below the kind is not ok"
			case slices.ContainsFunc(b.Unlisted(), func(p string) bool { return strings.HasPrefix(p, id+"/") }):
				l.State, l.Reason = offline.NotCollected, "a member has no record"
			}
			in.Lists = append(in.Lists, l)
		}
		in.Observations = append(in.Observations, obs...)
	}
}

// proxyList reconciles the proxy inventory (design §5.3): complete only when it
// is valid and ok, its own record is not failed or denied, and it lists every
// replica of its domain it counted, each with a record of its own directory.
// Its domain is the inventory's own: the -n namespace, or the cluster.
func proxyList(b *kgwbundle.Bundle) offline.List {
	m := b.Manifest()
	l := offline.List{ID: "proxies", Kind: cache.ProxyPodsKind, Namespace: m.Scope.Namespace, State: offline.NotCollected}
	if l.Namespace != "" {
		l.ID += "/" + l.Namespace
	}
	var proxies []kgwbundle.Replica
	for _, r := range m.Replicas {
		if r.Role == "proxy" && (l.Namespace == "" || r.Namespace == l.Namespace) {
			proxies = append(proxies, r)
		}
	}
	// recorded: an item under the replica's own directory whose source is that replica.
	recorded := func(r kgwbundle.Replica) bool {
		return slices.ContainsFunc(m.Items, func(it kgwbundle.Item) bool {
			s := it.Source
			return strings.HasPrefix(it.Path, "proxies/"+r.Namespace+"/"+r.Pod+"/") && s.Namespace == r.Namespace && s.Pod == r.Pod && s.UID == r.UID && r.UID != ""
		})
	}
	var own []kgwbundle.Item
	for _, r := range b.Records(l.ID) {
		if r.Status != kgwbundle.ItemOK {
			own = append(own, r.Item)
		}
	}
	pi := m.ProxyInventory
	switch {
	case !pi.Valid():
		l.Reason = "no valid proxy inventory"
	case pi.Status != kgwbundle.ItemOK:
		l.State, l.Reason = statusState([]kgwbundle.Item{{Status: pi.Status}}), "proxy Pod list "+string(pi.Status)
	case len(own) > 0:
		l.State, l.Reason = statusState(own), "the proxy Pod list record is "+string(own[0].Status)
	case *pi.Replicas != len(proxies):
		l.Reason = fmt.Sprintf("%d proxy replicas counted, %d listed", *pi.Replicas, len(proxies))
	case slices.ContainsFunc(proxies, func(r kgwbundle.Replica) bool { return !recorded(r) }):
		l.Reason = "a proxy replica has no records"
	default:
		l.State = offline.Complete
	}
	return l
}

// crdList is the Gateway API CRD metadata's coverage (design §5.3): complete
// when crds.json is usable and no CRD has a clipped annotation. It holds no observations.
func crdList(b *kgwbundle.Bundle) offline.List {
	l := offline.List{ID: kgwbundle.CRDsPath, Kind: objects.GroupKind{Group: "apiextensions.k8s.io", Kind: "CustomResourceDefinition"}, State: offline.Complete}
	c, _, reason := kgwbundle.DecodeCRDs(b)
	switch {
	case reason != "":
		l.State, l.Reason = stateOf(b, kgwbundle.CRDsPath), string(reason)
	case slices.ContainsFunc(c.CRDs, func(d kgwbundle.CRD) bool { return len(d.ClippedAnnotations) > 0 }):
		l.State, l.Reason = offline.NotCollected, "a CRD annotation was clipped"
	}
	return l
}

// installKinds are the kinds an install/ member holds: the controller
// Deployment in its namespace, the GatewayClass under _cluster.
var installKinds = map[bool]objects.GroupKind{false: {Group: "apps", Kind: "Deployment"}, true: {Group: "gateway.networking.k8s.io", Kind: "GatewayClass"}}

// objectAt decodes the member at p as one object of kind gk whose namespace
// directory dir ("_cluster" for none) and name match its path; the reason is why not.
func objectAt(b *kgwbundle.Bundle, p string, gk objects.GroupKind, dir, name string) (*unstructured.Unstructured, string) {
	o, reason := decodeObject(b, p)
	if reason != "" {
		return nil, reason
	}
	u, ok := o.(*unstructured.Unstructured)
	if !ok {
		return nil, "not one object"
	}
	if objects.RefOf(u) != refAt(gk, dir, name) {
		return nil, "object does not match its path"
	}
	return u, ""
}

// refAt is the ref a member path names: kind gk, namespace directory dir ("_cluster" for none) and name.
func refAt(gk objects.GroupKind, dir, name string) objects.Ref {
	if dir == "_cluster" {
		dir = ""
	}
	return objects.Ref{Group: gk.Group, Kind: gk.Kind, Namespace: dir, Name: name}
}

// notComplete gives l state st and reason, unless it already says why it is not complete.
func notComplete(l offline.List, st offline.ListState, reason string) offline.List {
	if l.State == offline.Complete {
		l.State, l.Reason = st, reason
	}
	return l
}

// checkItems returns why a list's items fail the workload item checks, or "".
func checkItems(objs []*unstructured.Unstructured, gk objects.GroupKind, ns string) string {
	names, uids := map[string]bool{}, map[string]bool{}
	for _, u := range objs {
		r := objects.RefOf(u)
		switch {
		case r.Group != gk.Group || r.Kind != gk.Kind:
			return "an item has another kind"
		case r.Namespace != ns:
			return "an item is in another namespace"
		case r.Name == "" || u.GetUID() == "":
			return "an item has no name or UID"
		case names[r.Name] || uids[string(u.GetUID())]:
			return "two items share a name or UID"
		}
		names[r.Name], uids[string(u.GetUID())] = true, true
	}
	return ""
}

// stateOf maps the record statuses of an unusable item to a list state (design §5.3).
// It runs only when the member is unusable.
func stateOf(b *kgwbundle.Bundle, p string) offline.ListState {
	var items []kgwbundle.Item
	for _, r := range b.Records(p) {
		items = append(items, r.Item)
	}
	return statusState(items)
}

// statusState maps record statuses to a list state: denied wins, then failed,
// timeout or dropped; anything else is not collected.
func statusState(items []kgwbundle.Item) offline.ListState {
	st := offline.NotCollected
	for _, it := range items {
		switch it.Status {
		case kgwbundle.ItemDenied:
			return offline.Denied
		case kgwbundle.ItemFailed, kgwbundle.ItemTimeout, kgwbundle.ItemDropped:
			st = offline.Failed
		}
	}
	return st
}


// observations wraps objs read from p, in list (or "" for an independent read),
// and marks the objects of a file whose messages redaction may have rewritten (design §5.6).
func observations(b *kgwbundle.Bundle, in *offline.Input, p, list string, objs []*unstructured.Unstructured) []offline.Observation {
	unreliable := len(objs) > 0 && kgwbundle.UnreliableMessages(b, p)
	out := make([]offline.Observation, 0, len(objs))
	for _, u := range objs {
		if unreliable {
			in.UnreliableMessages[objects.RefOf(u)] = true
		}
		out = append(out, offline.Observation{Object: u, Source: p, List: list})
	}
	return out
}

// decode reads the objects of the item at p: one object, or the items of a
// List. The reason is why the item is not usable, "" when it is.
func decode(b *kgwbundle.Bundle, p string) ([]*unstructured.Unstructured, string) {
	o, reason := decodeObject(b, p)
	if reason != "" {
		return nil, reason
	}
	if l, ok := o.(*unstructured.UnstructuredList); ok {
		return items(l), ""
	}
	return []*unstructured.Unstructured{o.(*unstructured.Unstructured)}, ""
}

// decodeList reads the item at p, which must be a "kind: List" envelope with an items array.
func decodeList(b *kgwbundle.Bundle, p string) ([]*unstructured.Unstructured, string) {
	raw, reason := decodeRaw(b, p)
	if reason != "" {
		return nil, reason
	}
	m, _ := raw.(map[string]any)
	if _, isArray := m["items"].([]any); m["kind"] != "List" || !isArray {
		return nil, "not a List"
	}
	o, reason := toObject(raw)
	if reason != "" {
		return nil, reason
	}
	l, ok := o.(*unstructured.UnstructuredList)
	if !ok {
		return nil, "not a List"
	}
	return items(l), ""
}

// decodeObject decodes the usable object item at p under the shared payload limits.
func decodeObject(b *kgwbundle.Bundle, p string) (runtime.Object, string) {
	raw, reason := decodeRaw(b, p)
	if reason != "" {
		return nil, reason
	}
	return toObject(raw)
}

// decodeRaw decodes the usable object item at p into plain values.
func decodeRaw(b *kgwbundle.Bundle, p string) (any, string) {
	var raw any
	ev, reason := kgwbundle.DecodeEvidence(b, p, kgwbundle.ContentObject, &raw)
	if !ev.Usable {
		return nil, cmpReason(string(reason), "not usable")
	}
	return raw, ""
}

// toObject turns plain values into an Unstructured or UnstructuredList.
func toObject(raw any) (runtime.Object, string) {
	js, err := json.Marshal(raw)
	if err != nil {
		return nil, "not an object"
	}
	o, err := runtime.Decode(unstructured.UnstructuredJSONScheme, js)
	if err != nil {
		return nil, fmt.Sprintf("not an object: %v", err)
	}
	return o, ""
}

// items returns l's items.
func items(l *unstructured.UnstructuredList) []*unstructured.Unstructured {
	out := make([]*unstructured.Unstructured, 0, len(l.Items))
	for i := range l.Items {
		out = append(out, &l.Items[i])
	}
	return out
}

// groupKind parses "group/Kind", with "core" for the core group.
func groupKind(s string) objects.GroupKind {
	g, k, ok := strings.Cut(s, "/")
	if !ok {
		return objects.GroupKind{Kind: s}
	}
	if g == "core" {
		g = ""
	}
	return objects.GroupKind{Group: g, Kind: k}
}

// cmpReason is r, or def when r is empty.
func cmpReason(r, def string) string {
	if r == "" {
		return def
	}
	return r
}
