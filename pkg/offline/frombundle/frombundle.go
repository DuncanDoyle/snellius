// Package frombundle converts a support bundle read with kgwbundle into an
// offline.Input. It is the only package that imports kgwbundle.
package frombundle

import (
	"bytes"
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
	utiljson "k8s.io/apimachinery/pkg/util/json"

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

// unattributed labels a discovery failure that names no version.
const unattributed = "(unattributed)"

// notThisRelease is the reason of an input whose completeness this release never claims (D-158).
const notThisRelease = "completeness not evaluated in this release"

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
	var scopes map[schema.GroupVersionKind]int
	in.Discovery, scopes = discovery(b, &in)
	nsFiles := map[string]bool{}
	seen := map[string]bool{}
	skipped := map[string]bool{}
	consumed := map[string]bool{} // members a known reader handled (design §6.2 rule 4)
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
			_, known := workloadKinds[parts[2]]
			consumed[it.Path] = known || parts[2] == "namespace.yaml" || parts[2] == "events.yaml"
			workloads(b, &in, it.Path, parts[1], parts[2], whole)
		case len(parts) == 3 && parts[0] == "install" && path.Ext(parts[2]) == ".yaml":
			consumed[it.Path] = true
			u, reason := objectAt(b, it.Path, installKinds[parts[1] == "_cluster"], parts[1], strings.TrimSuffix(parts[2], ".yaml"))
			if reason != "" {
				in.Notes = append(in.Notes, offline.CoverageNote{Input: it.Path, Reason: reason})
				in.Observations = append(in.Observations, unusableUIDs(b, it.Path)...)
				continue
			}
			in.Observations = append(in.Observations, observations(b, &in, it.Path, "", []*unstructured.Unstructured{u})...)
		case it.Path == kgwbundle.ServedPath || it.Path == kgwbundle.CRDsPath:
			consumed[it.Path] = true // read by discovery and crdNote
		case parts[0] == "cluster":
			consumed[it.Path] = opaqueMember(b, it.Path)
			in.Notes = append(in.Notes, offline.CoverageNote{Input: it.Path, Reason: notEvaluated})
		default:
			consumed[it.Path] = opaqueMember(b, it.Path)
			if it.Status != kgwbundle.ItemOK {
				in.Notes = append(in.Notes, offline.CoverageNote{Input: it.Path, Reason: string(it.Status) + ": " + it.Reason})
			}
			if !skipped[parts[0]] {
				skipped[parts[0]] = true
				in.Notes = append(in.Notes, offline.CoverageNote{Input: parts[0] + "/", Reason: notEvaluated})
			}
		}
	}
	resourceLists(b, &in, scopes, consumed)
	namespaceLists(&in, m.Scope, nsFiles)
	in.Lists = append(in.Lists, proxyList(b))
	in.Notes = append(in.Notes, crdNote(b))
	for _, p := range b.Unlisted() {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: p, Reason: "member without a committed ok record of its size: not evidence"})
	}
	cleanCapture(b, &in, consumed)
	return in, nil
}

// opaqueMember reports whether p is a member this release knows but does not read,
// committed with the content type its path expects (opaqueType). An object at a log
// path is not consumed, so it is a gap.
func opaqueMember(b *kgwbundle.Bundle, p string) bool {
	want := opaqueType(strings.Split(p, "/"))
	r, _, ok := b.Committed(p)
	return want != "" && ok && r.ContentType == want
}

// opaqueType is the content type of a known member path this release does not read:
// the cluster version, the check report, controller logs and metrics, and proxy files;
// "" for any other path.
func opaqueType(parts []string) string {
	proxyFiles := map[string]string{"metrics.txt": kgwbundle.ContentPrometheus, "stats.txt": kgwbundle.ContentText,
		"server_info.json": kgwbundle.ContentJSON, "certs.json": kgwbundle.ContentJSON,
		"config_dump.json": kgwbundle.ContentConfigDump, "clusters.txt": kgwbundle.ContentText}
	switch {
	case len(parts) == 2 && (parts[0] == "cluster" && parts[1] == "version.json" || parts[0] == "check" && parts[1] == "check.json"):
		return kgwbundle.ContentJSON
	case len(parts) == 4 && parts[0] == "controller" && parts[3] == "metrics.txt":
		return kgwbundle.ContentPrometheus
	case len(parts) == 4 && parts[0] == "proxies":
		return proxyFiles[parts[3]]
	case len(parts) == 5 && (parts[0] == "controller" || parts[0] == "proxies") && parts[3] == "logs" && path.Ext(parts[4]) == ".log":
		return kgwbundle.ContentText
	}
	return ""
}

// wholeManifest applies design §5.2: nothing cut from the manifest, the member
// limit recorded and not reached, and the writer finished. The reason is why not.
func wholeManifest(b *kgwbundle.Bundle) (bool, string) {
	if b.Manifest().Scope.InstallsOmitted > 0 {
		return false, "scope entries cut from the manifest"
	}
	return wholeBesideInstalls(b)
}

// wholeBesideInstalls is wholeManifest without the InstallsOmitted count, which only
// says other installs may exist (design §6.2 rule 1) and hides no written copy.
func wholeBesideInstalls(b *kgwbundle.Bundle) (bool, string) {
	m := b.Manifest()
	s := m.Scope
	switch {
	case m.ItemsOmitted > 0 || m.ReplicasOmitted > 0 || m.CollectorsOmitted > 0 || m.Truncated:
		return false, "entries cut from the manifest"
	case s.OutsideBoundOmitted > 0 || s.WorkloadNamespacesOmitted > 0:
		return false, "scope entries cut from the manifest"
	case slices.ContainsFunc(s.Installs, func(i kgwbundle.Install) bool {
		return i.Discovery.SelectorsOmitted > 0 || i.Discovery.UnwatchedOmitted > 0
	}):
		return false, "discovery scope entries cut from the manifest"
	case m.MemberLimit.Limit <= 0 || m.MemberLimit.Refused != 0:
		return false, "member limit not recorded or reached"
	case m.Finalization != "complete":
		return false, "the writer did not finish"
	case b.Metadata(kgwbundle.ManifestFile).Clipped && s.InstallsOmitted == 0: // Clipped also counts InstallsOmitted
		return false, "manifest clipped"
	}
	return true, ""
}

// discovery reads served.json (design §5.5). A failure names its group version
// unknown; an unattributed failure, an unusable file or format 0 leaves every
// group version unknown. Otherwise discovery is complete: a group version it omits is absent.
// It also returns each served kind's scope, per group version and kind; rows that disagree make it unknown.
func discovery(b *kgwbundle.Bundle, in *offline.Input) (offline.Discovery, map[schema.GroupVersionKind]int) {
	if len(b.Missing()) > 0 {
		in.Observations = append(in.Observations, gap(kgwbundle.ServedPath))
		return offline.Discovery{}, nil
	}
	s, _, reason := kgwbundle.DecodeServed(b)
	if reason != "" {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: kgwbundle.ServedPath, Reason: string(reason)})
		in.Observations = append(in.Observations, gap(kgwbundle.ServedPath))
		return offline.Discovery{}, nil
	}
	gvs := map[string]offline.GroupVersion{}
	scopes := map[schema.GroupVersionKind]int{}
	for _, r := range s.Resources {
		key := schema.GroupVersion{Group: r.Group, Version: r.Version}.String()
		gv := gvs[key]
		gv.State, gv.Resources = offline.GroupVersionServed, append(gv.Resources, offline.Resource{Name: r.Resource, Kind: r.Kind})
		gvs[key] = gv
		gvk, sc := schema.GroupVersionKind{Group: r.Group, Version: r.Version, Kind: r.Kind}, scopeCluster
		if r.Namespaced {
			sc = scopeNamespaced
		}
		if prev, seen := scopes[gvk]; seen && prev != sc {
			sc = scopeUnknown // contradicting rows prove no scope, in either order
		}
		scopes[gvk] = sc
	}
	for _, f := range s.Failures {
		key := schema.GroupVersion{Group: f.Group, Version: f.Version}.String()
		// A failure without a version is unattributed, whatever its group; the gate counts it.
		label := key
		if f.Version == "" {
			label = unattributed
		}
		in.Notes = append(in.Notes, offline.CoverageNote{Input: "discovery " + label, Reason: string(f.Status) + ": " + f.Reason})
		if f.Version == "" {
			return offline.Discovery{}, nil
		}
		gvs[key] = offline.GroupVersion{State: offline.GroupVersionUnknown}
		for gvk := range scopes {
			if gvk.GroupVersion().String() == key {
				delete(scopes, gvk) // an unknown group version proves no scope
			}
		}
	}
	return offline.Discovery{GroupVersions: gvs, Complete: true}, scopes
}

// workloads adds one workload file of namespace ns: a list of its kind, the
// Events list, or the Namespace read. A list is complete only when every item
// passes its checks and ns is a requested workload namespace in an unclipped
// scope, or the scope is nil and the manifest whole (design §5.3).
func workloads(b *kgwbundle.Bundle, in *offline.Input, p, ns, file string, whole bool) {
	switch file {
	case "namespace.yaml":
		// One Namespace object, as the install reader requires; a List is rejected.
		var objs []*unstructured.Unstructured
		u, reason := objectAt(b, p, namespaceKind, "_cluster", ns)
		if reason == "" {
			objs = []*unstructured.Unstructured{u}
		}
		l := offline.List{ID: p, Kind: namespaceKind, Namespace: ns, State: offline.Complete}
		if reason != "" {
			l.State, l.Reason = stateOf(b, p), reason
			in.Observations = append(in.Observations, unusableUIDs(b, p)...)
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
		in.Observations = append(in.Observations, unusableUIDs(b, p)...)
	case checkItems(objs, gk, ns) != "":
		l.State, l.Reason, objs = offline.NotCollected, checkItems(objs, gk, ns), nil
		in.Observations = append(in.Observations, unusableUIDs(b, p)...)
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
		in.Observations = append(in.Observations, unusableUIDs(b, p)...)
	case checkItems(objs, eventKind, ns) != "":
		l.State, l.Reason, objs = offline.NotCollected, checkItems(objs, eventKind, ns), nil
		in.Observations = append(in.Observations, unusableUIDs(b, p)...)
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
	requested := func(l offline.List) bool {
		return l.Kind == namespaceKind && slices.Contains(scope.WorkloadNamespaces, l.Namespace)
	}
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

// resourceLists adds each resource member that holds the object its path names,
// at a group version and scope discovery served. Resource kinds are never
// complete in this release (D-158): each listing domain gets a not collected list.
func resourceLists(b *kgwbundle.Bundle, in *offline.Input, scopes map[schema.GroupVersionKind]int, consumed map[string]bool) {
	paths := map[string][]string{}
	var order []string
	for _, it := range b.Manifest().Items {
		if it.Path != "resources" && !strings.HasPrefix(it.Path, "resources/") {
			continue
		}
		if it.Status != kgwbundle.ItemOK {
			in.Notes = append(in.Notes, offline.CoverageNote{Input: it.Path, Reason: string(it.Status) + ": " + it.Reason})
		}
		parts := strings.Split(it.Path, "/")
		dir := strings.Join(parts[:min(3, len(parts))], "/")
		if len(parts) != 5 || path.Ext(parts[4]) != ".yaml" || slices.Contains(paths[dir], it.Path) {
			continue // a wrongly nested member stays unconsumed
		}
		consumed[it.Path] = true
		if _, ok := paths[dir]; !ok {
			order = append(order, dir)
		}
		paths[dir] = append(paths[dir], it.Path)
	}
	// Under -n the writer lists a namespaced kind in the bound and in each install namespace on its own.
	var requested []string
	if s := b.Manifest().Scope; s.Namespace != "" {
		requested = append(requested, s.Namespace)
		for _, i := range s.Installs {
			requested = append(requested, i.Namespace)
		}
	}
	for _, dir := range order {
		parts := strings.Split(dir, "/")
		gk := groupKind(parts[1] + "/" + parts[2])
		var ids []string
		add := func(id, ns string) {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
				in.Lists = append(in.Lists, offline.List{ID: id, Kind: gk, Namespace: ns, State: offline.NotCollected, Reason: notThisRelease})
			}
		}
		// List domains mirror the writer's record paths; discovery only decides evidence.
		listOf := func(nsDir string) string {
			if requested == nil || nsDir == "_cluster" {
				add(dir, "")
				return dir
			}
			add(dir+"/"+nsDir, nsDir)
			return dir + "/" + nsDir
		}
		namespaced, clusterRecord := kindScope(scopes, gk) == scopeNamespaced, false
		for _, p := range paths[dir] {
			ps := strings.Split(p, "/")
			listOf(ps[3])
			namespaced = namespaced || ps[3] != "_cluster"
			clusterRecord = clusterRecord || ps[3] == "_cluster"
		}
		// A _cluster record fixes the domain; discovery never adds namespace lists to it.
		namespaced = namespaced && !clusterRecord
		// A requested namespace without records still has its list, for a kind read per namespace.
		if requested != nil && namespaced {
			for _, ns := range requested {
				add(dir+"/"+ns, ns)
			}
		}
		for _, p := range paths[dir] {
			ps := strings.Split(p, "/")
			u, reason := objectAt(b, p, gk, ps[3], strings.TrimSuffix(ps[4], ".yaml"))
			if reason == "" {
				reason = servedAt(in.Discovery, scopes, u, ps[3] == "_cluster")
			}
			if reason != "" {
				// A mismatched, undecodable or unproven member is no evidence at all, but its UID still blocks.
				in.Notes = append(in.Notes, offline.CoverageNote{Input: p, Reason: reason})
				in.Observations = append(in.Observations, unusableUIDs(b, p)...)
				continue
			}
			in.Observations = append(in.Observations, observations(b, in, p, listOf(ps[3]), []*unstructured.Unstructured{u})...)
		}
	}
}

// Scopes of a kind across the discovery rows that serve it.
const (
	scopeUnknown = iota
	scopeNamespaced
	scopeCluster
)

// kindScope is gk's scope across every serving row, unknown when none or they disagree.
func kindScope(scopes map[schema.GroupVersionKind]int, gk objects.GroupKind) int {
	st := scopeUnknown
	for gvk, s := range scopes {
		if gvk.Group != gk.Group || gvk.Kind != gk.Kind {
			continue
		}
		if s == scopeUnknown || st != scopeUnknown && st != s {
			return scopeUnknown
		}
		st = s
	}
	return st
}

// servedAt says why u is no evidence under usable discovery, "" when it is:
// its own group version must serve its kind, at the scope its path claims.
func servedAt(d offline.Discovery, scopes map[schema.GroupVersionKind]int, u *unstructured.Unstructured, cluster bool) string {
	gv := d.GroupVersions[u.GetAPIVersion()]
	sc, ok := scopes[u.GroupVersionKind()]
	switch {
	case gv.State != offline.GroupVersionServed || !ok:
		return "its version is not served by recorded discovery"
	case sc == scopeUnknown:
		return "its scope is unknown: discovery rows disagree"
	case (sc == scopeCluster) != cluster:
		return "its scope does not match recorded discovery"
	}
	return ""
}

// proxyList is the proxy inventory's list in its own domain (the -n namespace,
// or the cluster). It is never complete in this release (D-158).
func proxyList(b *kgwbundle.Bundle) offline.List {
	ns := b.Manifest().Scope.Namespace
	l := offline.List{ID: "proxies", Kind: cache.ProxyPodsKind, Namespace: ns, State: offline.NotCollected, Reason: notThisRelease}
	if ns != "" {
		l.ID += "/" + ns
	}
	return l
}

// crdNote states what design §5.3 finds for the Gateway API CRD metadata:
// usable with no clipped annotation, or why not. It is a note, never a list.
func crdNote(b *kgwbundle.Bundle) offline.CoverageNote {
	n := offline.CoverageNote{Input: kgwbundle.CRDsPath, Reason: "usable, no annotation clipped; " + notThisRelease}
	c, _, reason := kgwbundle.DecodeCRDs(b)
	switch {
	case reason != "":
		n.Reason = "not usable: " + string(reason)
	case slices.ContainsFunc(c.CRDs, func(d kgwbundle.CRD) bool { return len(d.ClippedAnnotations) > 0 }):
		n.Reason = "a CRD annotation was clipped"
	}
	return n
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

// unusableUIDs are the raw string UIDs of the item at p, its top-level object and any
// items, as observations without a kind or name. Assembly drops them but conflicts every
// object that claims one of their UIDs (design §5.4), so an unusable item still blocks its UIDs.
// They come from the committed bytes under kgwbundle's YAML limits, whatever the evidence
// gate said, so a truncated or unverified member still blocks.
// A rejected member the writer wrote (an ok record) is always at least one such
// observation, so the clean-capture gate sees it; a denied or failed record wrote no copy.
func unusableUIDs(b *kgwbundle.Bundle, p string) []offline.Observation {
	var out []offline.Observation
	if wrote(b, p) {
		out = append(out, gap(p))
	}
	raw, ok := committedRaw(b, p)
	if !ok {
		return out
	}
	m, _ := raw.(map[string]any)
	objs := []any{m}
	if its, ok := m["items"].([]any); ok {
		objs = append(objs, its...)
	}
	for _, o := range objs {
		obj, _ := o.(map[string]any)
		meta, _ := obj["metadata"].(map[string]any)
		if uid, _ := meta["uid"].(string); uid != "" {
			out = append(out, offline.Observation{Object: &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"uid": uid}}}, Source: p})
		}
	}
	return out
}

// gap is an observation of p that could not be read: assembly drops it and the
// clean-capture gate (design §6.2 rule 4) blocks the controller branches.
func gap(p string) offline.Observation { return offline.Observation{Source: p} }

// wrote reports whether the writer wrote a copy of p: a record of p is ok.
func wrote(b *kgwbundle.Bundle, p string) bool {
	return slices.ContainsFunc(b.Records(p), func(r kgwbundle.Record) bool { return r.Status == kgwbundle.ItemOK })
}

// cleanCapture is the bundle side of the clean-capture gate (design §6.2 rule 4). It is
// an allowlist: anything not known to be clean adds a gap observation, so a new path
// fails closed. Clean means all of: (a) each path has at most one ok record, and that
// record is committed and usable, while records that are not ok wrote no copy; (b) a
// known reader consumed every member with an ok record; (c) every note is cleanNote's.
func cleanCapture(b *kgwbundle.Bundle, in *offline.Input, consumed map[string]bool) {
	add := func(input, why string) { in.Observations = append(in.Observations, gap(input+" ("+why+")")) }
	unlisted := b.Unlisted()
	for _, p := range unlisted {
		add(p, "a member without a committed ok record of its size")
	}
	seen := map[string]bool{}
	for _, it := range b.Manifest().Items {
		if seen[it.Path] {
			continue
		}
		seen[it.Path] = true
		oks := 0
		for _, r := range b.Records(it.Path) {
			if r.Status == kgwbundle.ItemOK {
				oks++
			}
		}
		switch _, reason := kgwbundle.ItemEvidence(b, it.Path); {
		case oks > 1:
			add(it.Path, "several ok records")
		case oks == 1 && reason != "":
			add(it.Path, string(reason))
		case oks == 1 && !consumed[it.Path]:
			add(it.Path, "no reader for this member")
		}
	}
	for _, n := range in.Notes {
		if !cleanNote(b, n, unlisted) {
			add(n.Input, n.Reason)
		}
	}
}

// cleanNote reports whether n is on the allowlist of notes that hide no copy the
// controller branches could read. Any other note is a gap.
func cleanNote(b *kgwbundle.Bundle, n offline.CoverageNote, unlisted []string) bool {
	whole, _ := wholeBesideInstalls(b)
	switch {
	case n.Reason == notEvaluated: // an input this release does not read
		return true
	case n.Reason == "usable, no annotation clipped; "+notThisRelease: // usable CRD metadata (D-158)
		return true
	case n.Input == "installs": // InstallsOmitted: other installs may exist (rule 1)
		return true
	case n.Input == kgwbundle.ManifestFile && whole: // not whole only for InstallsOmitted
		return true
	case strings.HasPrefix(n.Input, "discovery ") && n.Input != "discovery "+unattributed:
		// A failure naming both group and version; any member it rejects is a gap of its own.
		return true
	}
	// A path whose records are all not ok wrote no copy. On a path with an ok record,
	// only the note of one record that is not ok is clean, such as a failed attempt
	// before a committed retry, which (a) checks on its own.
	rs := b.Records(n.Input)
	if len(rs) == 0 || slices.Contains(unlisted, n.Input) {
		return false
	}
	notOK := func(r kgwbundle.Record) bool { return r.Status != kgwbundle.ItemOK }
	return !slices.ContainsFunc(rs, func(r kgwbundle.Record) bool { return !notOK(r) }) ||
		slices.ContainsFunc(rs, func(r kgwbundle.Record) bool { return notOK(r) && n.Reason == string(r.Status)+": "+r.Reason })
}

// committedRaw decodes the committed bytes of p under kgwbundle's YAML limits,
// ignoring the evidence gate; false when there are none or they do not parse.
func committedRaw(b *kgwbundle.Bundle, p string) (any, bool) {
	_, data, ok := b.Committed(p)
	if !ok || data == nil {
		return nil, false
	}
	var raw any
	if kgwbundle.DecodeYAML(data, &raw, kgwbundle.DefaultYAMLLimits) != nil {
		return nil, false
	}
	return raw, true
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

// toObject turns plain values into an Unstructured or UnstructuredList. The values
// must read back from JSON as themselves (design §10), checked here at the first
// read-back, before an integer conversion can hide a value such as -0.
func toObject(raw any) (runtime.Object, string) {
	js, err := json.Marshal(raw)
	if err != nil {
		return nil, "not an object"
	}
	var back any
	if err := utiljson.Unmarshal(js, &back); err != nil {
		return nil, "not an object"
	}
	if again, err := json.Marshal(back); err != nil || !bytes.Equal(again, js) {
		return nil, "a value does not read back as itself"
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
