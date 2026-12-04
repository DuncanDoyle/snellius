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

// notEvaluated is the reason of an input frombundle does not read yet.
const notEvaluated = "not evaluated yet"

// Input converts b under the coverage rules of design §5. It never refuses a
// readable bundle: every gap becomes not complete, with its reason in Notes.
// This release reads the manifest's installs, workloads/ and install/.
func Input(b *kgwbundle.Bundle) (offline.Input, error) {
	if b == nil {
		return offline.Input{}, errors.New("frombundle: nil bundle")
	}
	m := b.Manifest()
	in := offline.Input{Start: m.Start, End: m.End, ResourceBound: m.Scope.Namespace,
		WorkloadNamespaces: slices.Clone(m.Scope.WorkloadNamespaces), OutsideBound: slices.Clone(m.Scope.OutsideBound),
		UnreliableMessages: map[objects.Ref]bool{}}
	for _, i := range m.Scope.Installs {
		in.Installs = append(in.Installs, offline.InstallScope{Namespace: i.Namespace, Deployment: i.Deployment, Chosen: i.Chosen})
	}
	if n := m.Scope.InstallsOmitted; n > 0 {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: "installs", Reason: fmt.Sprintf("%d installs left out of the manifest; other installs may exist", n)})
	}
	for _, e := range m.Excluded {
		in.Excluded = append(in.Excluded, offline.Exclusion{Kind: groupKind(e.Kind), Reason: e.Reason, Count: e.Count})
	}
	seen := map[string]bool{}
	skipped := map[string]bool{}
	for _, it := range m.Items {
		if seen[it.Path] {
			continue
		}
		seen[it.Path] = true
		parts := strings.Split(it.Path, "/")
		switch {
		case len(parts) == 3 && parts[0] == "workloads":
			workloads(b, &in, it.Path, parts[1], parts[2], m.Scope)
		case len(parts) == 3 && parts[0] == "install" && path.Ext(parts[2]) == ".yaml":
			u, reason := installRead(b, it.Path, parts[1], strings.TrimSuffix(parts[2], ".yaml"))
			if reason != "" {
				in.Notes = append(in.Notes, offline.CoverageNote{Input: it.Path, Reason: reason})
				continue
			}
			in.Observations = append(in.Observations, observations(b, &in, it.Path, "", []*unstructured.Unstructured{u})...)
		case !skipped[parts[0]]:
			skipped[parts[0]] = true
			in.Notes = append(in.Notes, offline.CoverageNote{Input: parts[0] + "/", Reason: notEvaluated})
		}
	}
	return in, nil
}

// workloads adds one workload file of namespace ns: a list of its kind, or the
// Namespace read. A list is complete only when every item passes its checks
// and ns is a requested workload namespace in an unclipped scope (design §5.3).
func workloads(b *kgwbundle.Bundle, in *offline.Input, p, ns, file string, scope kgwbundle.Scope) {
	switch file {
	case "namespace.yaml":
		objs, reason := decode(b, p)
		if reason == "" && (len(objs) != 1 || objs[0].GetKind() != "Namespace" || objs[0].GetName() != ns) {
			objs, reason = nil, "not the namespace's object"
		}
		if reason != "" {
			in.Notes = append(in.Notes, offline.CoverageNote{Input: p, Reason: reason})
		}
		in.Observations = append(in.Observations, observations(b, in, p, "", objs)...)
		return
	case "events.yaml":
		in.Lists = append(in.Lists, offline.List{ID: p, Kind: objects.GroupKind{Kind: "Event"}, Namespace: ns, State: offline.NotCollected, Reason: notEvaluated})
		return
	}
	gk, ok := workloadKinds[file]
	if !ok {
		in.Notes = append(in.Notes, offline.CoverageNote{Input: p, Reason: notEvaluated})
		return
	}
	l := offline.List{ID: p, Kind: gk, Namespace: ns, State: offline.Complete}
	objs, reason := decodeList(b, p)
	if reason == "" {
		reason = checkItems(objs, gk, ns)
	}
	switch {
	case reason != "":
		l.State, l.Reason, objs = stateOf(b, p), reason, nil
	case scope.WorkloadNamespacesOmitted > 0 || !slices.Contains(scope.WorkloadNamespaces, ns):
		// A nil WorkloadNamespaces needs the whole-manifest rule, which this release does not apply (our call, step 3).
		l.State, l.Reason = offline.NotCollected, "namespace not among the requested workload namespaces"
	}
	in.Lists = append(in.Lists, l)
	in.Observations = append(in.Observations, observations(b, in, p, l.ID, objs)...)
}

// installKinds are the kinds an install/ member holds: the controller
// Deployment in its namespace, the GatewayClass under _cluster.
var installKinds = map[bool]objects.GroupKind{false: {Group: "apps", Kind: "Deployment"}, true: {Group: "gateway.networking.k8s.io", Kind: "GatewayClass"}}

// installRead decodes the install/ member at p as one object whose kind,
// namespace and name match its path; the reason is why not, "" when it does.
func installRead(b *kgwbundle.Bundle, p, dir, name string) (*unstructured.Unstructured, string) {
	o, reason := decodeObject(b, p)
	if reason != "" {
		return nil, reason
	}
	u, ok := o.(*unstructured.Unstructured)
	if !ok {
		return nil, "not one object"
	}
	cluster := dir == "_cluster"
	ns := dir
	if cluster {
		ns = ""
	}
	r, gk := objects.RefOf(u), installKinds[cluster]
	if r.Group != gk.Group || r.Kind != gk.Kind || r.Namespace != ns || r.Name != name {
		return nil, "object does not match its path"
	}
	return u, ""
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
// It runs only when the member is unusable: denied wins, then failed, timeout or dropped.
func stateOf(b *kgwbundle.Bundle, p string) offline.ListState {
	st := offline.NotCollected
	for _, r := range b.Records(p) {
		switch r.Status {
		case kgwbundle.ItemDenied:
			return offline.Denied
		case kgwbundle.ItemFailed, kgwbundle.ItemTimeout, kgwbundle.ItemDropped:
			st = offline.Failed
		}
	}
	return st
}

// observations wraps objs read from p, in list (or "" for an independent read).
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
