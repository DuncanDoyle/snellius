// Package frombundle converts a support bundle read with kgwbundle into an
// offline.Input. It is the only package that imports kgwbundle.
package frombundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/DuncanDoyle/kgwbundle"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	utiljson "k8s.io/apimachinery/pkg/util/json"

	"github.com/DuncanDoyle/snellius/internal/rawkind"
	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/offline"
)

// workloadKinds are the kinds of the workload list files.
var workloadKinds = map[string]objects.GroupKind{
	"deployments.yaml":    deploymentKind,
	"pods.yaml":           {Kind: "Pod"},
	"services.yaml":       {Kind: "Service"},
	"endpointslices.yaml": {Group: "discovery.k8s.io", Kind: "EndpointSlice"},
}

var (
	deploymentKind = objects.GroupKind{Group: "apps", Kind: "Deployment"}
	eventKind      = objects.GroupKind{Kind: "Event"}
	namespaceKind  = objects.GroupKind{Kind: "Namespace"}
)

// notEvaluated is the reason of an input frombundle does not read yet.
const notEvaluated = "not evaluated yet"

// unattributed labels a discovery failure that names no version.
const unattributed = "(unattributed)"

// notThisRelease is the reason of an input whose completeness this release never claims (D-158).
const notThisRelease = "completeness not evaluated in this release"

// noOutcome is the reason of a requested read with no record (design §6.4.2).
const noOutcome = "requested, no outcome"

// unlisted is the reason of a member that no ok record of its size commits.
const unlisted = "member without a committed ok record of its size: not evidence"

// Input converts b under the coverage rules of design §5 and §6.4. It never
// refuses a readable bundle: every gap becomes a list that is not complete,
// a Rejection or a note. This release reads the manifest's scope, discovery,
// resources/, workloads/, install/ and proxy inventory.
func Input(b *kgwbundle.Bundle) (offline.Input, error) {
	if b == nil {
		return offline.Input{}, errors.New("frombundle: nil bundle")
	}
	m := b.Manifest()
	in := offline.Input{Start: m.Start, End: m.End, ResourceBound: m.Scope.Namespace,
		WorkloadNamespaces: slices.Clone(m.Scope.WorkloadNamespaces), OutsideBound: slices.Clone(m.Scope.OutsideBound),
		UnreliableMessages: map[objects.Ref]bool{}}
	if whole, why := wholeManifest(b); !whole {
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
	manifestRejections(b, &in)
	r := &reader{b: b, in: &in, unlisted: map[string]bool{}}
	for _, p := range b.Unlisted() {
		r.unlisted[p] = true
	}
	// Discovery and CRD metadata count only when their path is evidence (design §6.4.1).
	served := r.classify(kgwbundle.ServedPath, r.place(kgwbundle.ServedPath)).evidence
	crds := r.classify(kgwbundle.CRDsPath, r.place(kgwbundle.CRDsPath)).evidence
	if served {
		in.Discovery, r.scopes = discovery(b, &in)
	}
	r.resLists = resourceLists(b, &in, r.scopes)
	seen := map[string]bool{}
	for _, it := range m.Items {
		if !seen[it.Path] {
			seen[it.Path] = true
			r.path(it.Path)
		}
	}
	for _, p := range b.Unlisted() {
		if !seen[p] { // a member with no record at all: the manifest never named it
			in.Rejections = append(in.Rejections, r.info(p, r.place(p)).rejection(unlisted))
		}
	}
	expectedReads(b, &in)
	namespaceLists(&in, m.Scope)
	in.Lists = append(in.Lists, proxyList(b))
	if n, ok := crdNote(b, crds); ok {
		in.Notes = append(in.Notes, n)
	}
	return in, nil
}

// reader classifies the archive paths of one bundle (design §6.4.1).
type reader struct {
	b      *kgwbundle.Bundle
	in     *offline.Input
	scopes map[schema.GroupVersionKind]int
	// resLists are the list IDs of the resources/ paths.
	resLists map[string]string
	// unlisted are the members no record commits.
	unlisted map[string]bool
}

// class is what one path's records and member give (design §6.4.1).
type class struct {
	// rejections are the per-record rejections, then the path's own, if any.
	rejections []offline.Rejection
	// why is the path's own rejection reason; "" when it has none.
	why string
	// objs are the member's objects when the path is evidence.
	objs     []*unstructured.Unstructured
	evidence bool
	// noResponse marks a path whose records are all untyped request errors, with no member.
	noResponse bool
}

// classify reads every record of p and its member once and gives p one class: evidence,
// no response, or a rejection. The per-record rules run first, independent of the class:
// one rejection per typed record that committed no member, one per failed Deployments LIST.
func (r *reader) classify(p string, pl place) class {
	info := r.info(p, pl)
	var c class
	oks, covered := 0, true // covered: every ok record without a member has its own rejection
	for _, rec := range info.records {
		switch {
		case rec.Committed:
			oks++
		case rec.ContentType != "": // the writer held a response and lost it
			if rec.Status == kgwbundle.ItemOK {
				oks++
			}
			c.rejections = append(c.rejections, info.rejection(string(rec.Status)+": "+cmpReason(rec.Reason, "no committed member of its size")))
		case rec.Status == kgwbundle.ItemOK:
			oks, covered = oks+1, false
		case deploymentsList(p, rec): // a failed LIST may have lost later pages
			rej := info.rejection("Deployments list " + string(rec.Status) + ": " + rec.Reason)
			rej.Domains, rej.NoObject = []offline.Domain{{Kind: deploymentKind, Namespace: listNamespace(p, rec)}}, false
			c.rejections = append(c.rejections, rej)
		}
	}
	clean := len(c.rejections) == 0
	_, ev := kgwbundle.ItemEvidence(r.b, p)
	_, _, committed := r.b.Committed(p)
	switch {
	case oks > 1 && !covered:
		c.why = "several ok records"
	case committed && ev != "":
		c.why = string(ev)
	case !committed && oks > 0 && !covered:
		c.why = string(ev)
	case r.unlisted[p] && (oks == 0 || !covered):
		c.why = unlisted
	case committed && pl.read == nil:
		c.why = "no reader for this member"
	case committed:
		c.objs, c.why = pl.read()
	}
	if c.why != "" {
		c.rejections = append(c.rejections, info.rejection(c.why))
	}
	c.evidence = c.why == "" && committed && oks == 1 && clean
	c.noResponse = oks == 0 && clean && c.why == ""
	if !c.evidence {
		c.objs = nil
	}
	return c
}

// path classifies p and adds its rejections, list, notes and observations.
func (r *reader) path(p string) {
	rs := r.b.Records(p)
	pl := r.place(p)
	c := r.classify(p, pl)
	r.in.Rejections = append(r.in.Rejections, c.rejections...)
	why, evidence, objs := c.why, c.evidence, c.objs
	if pl.list != nil {
		l := *pl.list
		if !evidence {
			l.State, l.Reason, l.Since = stateOf(r.b, p), cmpReason(why, recordReason(rs)), time.Time{}
		}
		r.in.Lists = append(r.in.Lists, l)
	}
	if c.noResponse && pl.list == nil {
		for _, rec := range rs { // no response and no list: the record says what failed
			r.in.Notes = append(r.in.Notes, offline.CoverageNote{Input: p, Reason: string(rec.Status) + ": " + rec.Reason})
		}
	}
	r.in.Observations = append(r.in.Observations, observations(r.b, r.in, p, pl.member, objs)...)
	r.notEvaluated(p)
}

// place is what frombundle knows of an archive path (design §6.4.1).
type place struct {
	// list is the list the path declares, in its state when the path is evidence.
	list *offline.List
	// member is the ID of the list the path's objects belong to; "" for an independent read.
	member string
	// read consumes the committed member; nil when no reader knows the path.
	read func() ([]*unstructured.Unstructured, string)
	// domains are where a copy the path hides could be; known is false for anywhere.
	domains []offline.Domain
	known   bool
}

// place returns p's list, reader and domain.
func (r *reader) place(p string) place {
	parts := strings.Split(p, "/")
	switch {
	case parts[0] == "workloads" && len(parts) == 3:
		return r.workloadPlace(p, parts[1], parts[2])
	case parts[0] == "workloads" && len(parts) == 2:
		gk, ok := workloadKinds[parts[1]]
		switch parts[1] {
		case "events.yaml":
			gk, ok = eventKind, true
		case "namespace.yaml": // the cluster-wide Namespace read
			gk, ok = namespaceKind, true
		}
		if !ok {
			return place{} // an unknown file: anywhere
		}
		// The cluster-wide record, which the writer keeps only on failure.
		l := &offline.List{ID: p, Kind: gk, State: offline.NotCollected, Reason: "cluster-wide read"}
		return place{list: l, member: p, domains: []offline.Domain{{Kind: gk, Cluster: gk == namespaceKind}}, known: true}
	case parts[0] == "install" && len(parts) == 3 && path.Ext(parts[2]) == ".yaml":
		cluster := parts[1] == "_cluster"
		gk := installKinds[cluster]
		return place{read: func() ([]*unstructured.Unstructured, string) {
			return one(objectAt(r.b, p, gk, parts[1], fileIs(parts[2])))
		}, domains: []offline.Domain{pathDomain(gk, parts[1])}, known: true}
	case parts[0] == "resources":
		pl := place{member: r.resLists[p]}
		if len(parts) != 5 || path.Ext(parts[4]) != ".yaml" {
			return pl // a wrongly nested member stays unconsumed
		}
		gk := groupKind(parts[1] + "/" + parts[2])
		pl.domains, pl.known = []offline.Domain{pathDomain(gk, parts[3])}, true
		if pl.member == "" {
			return pl // a member with no record: its place still names its kind and namespace
		}
		pl.read = func() ([]*unstructured.Unstructured, string) {
			u, why := objectAt(r.b, p, gk, parts[3], fileIs(parts[4]))
			if why == "" {
				why = servedAt(r.in.Discovery, r.scopes, u, parts[3] == "_cluster")
			}
			return one(u, why)
		}
		return pl
	case p == kgwbundle.ServedPath:
		return place{read: func() ([]*unstructured.Unstructured, string) {
			_, _, why := kgwbundle.DecodeServed(r.b)
			return nil, string(why)
		}}
	case p == kgwbundle.CRDsPath:
		return place{read: func() ([]*unstructured.Unstructured, string) {
			_, _, why := kgwbundle.DecodeCRDs(r.b)
			return nil, string(why)
		}}
	}
	// A known opaque path is consumed only with the content type it expects.
	if want := opaqueType(parts); want != "" {
		if rec, _, ok := r.b.Committed(p); ok && rec.ContentType == want {
			return place{read: func() ([]*unstructured.Unstructured, string) { return nil, "" }}
		}
	}
	return place{}
}

// workloadPlace is the place of workloads/<ns>/<file>: a workload list, the Events
// list or the Namespace read. A workload list is complete as evidence only when ns
// was requested (design §5.3); rejections that touch it are assembly's.
func (r *reader) workloadPlace(p, ns, file string) place {
	switch file {
	case "namespace.yaml":
		return place{list: &offline.List{ID: p, Kind: namespaceKind, Namespace: ns, State: offline.Complete}, member: p,
			read: func() ([]*unstructured.Unstructured, string) {
				// One Namespace object, as the install reader requires; a List is rejected.
				return one(objectAt(r.b, p, namespaceKind, "_cluster", func(name string) bool { return name == ns }))
			}, domains: []offline.Domain{{Kind: namespaceKind, Cluster: true}}, known: true}
	case "events.yaml":
		// The writer drops Events older than Since, so even an empty list proves no absence.
		l := &offline.List{ID: p, Kind: eventKind, Namespace: ns, State: offline.Filtered,
			Reason: "Events before the capture window left out", Since: r.b.Manifest().Window.Since}
		return place{list: l, member: p, read: r.listReader(p, eventKind, ns), domains: []offline.Domain{{Kind: eventKind, Namespace: ns}}, known: true}
	}
	gk, ok := workloadKinds[file]
	if !ok {
		return place{} // an unknown file: anywhere (design §6.4.1 place table)
	}
	l := &offline.List{ID: p, Kind: gk, Namespace: ns, State: offline.Complete}
	switch s := r.b.Manifest().Scope; {
	case s.WorkloadNamespaces != nil && !slices.Contains(s.WorkloadNamespaces, ns):
		l.State, l.Reason = offline.NotCollected, "namespace not among the requested workload namespaces"
	case s.WorkloadNamespaces == nil && len(r.b.Records("workloads/"+file)) > 0:
		l.State, l.Reason = offline.NotCollected, "the cluster-wide read failed"
	}
	return place{list: l, member: p, read: r.listReader(p, gk, ns), domains: []offline.Domain{{Kind: gk, Namespace: ns}}, known: true}
}

// listReader reads p as a List whose items pass the workload item checks (design §5.3).
func (r *reader) listReader(p string, gk objects.GroupKind, ns string) func() ([]*unstructured.Unstructured, string) {
	return func() ([]*unstructured.Unstructured, string) {
		objs, why := decodeList(r.b, p)
		if why == "" {
			why = checkItems(objs, gk, ns)
		}
		return objs, why
	}
}

// one wraps a single read object.
func one(u *unstructured.Unstructured, why string) ([]*unstructured.Unstructured, string) {
	if why != "" {
		return nil, why
	}
	return []*unstructured.Unstructured{u}, ""
}

// pathDomain is kind gk in namespace directory dir, cluster-scoped under _cluster.
func pathDomain(gk objects.GroupKind, dir string) offline.Domain {
	if dir == "_cluster" {
		return offline.Domain{Kind: gk, Cluster: true}
	}
	return offline.Domain{Kind: gk, Namespace: dir}
}

// pathInfo is what every rejection of one path shares, computed once: its records, its
// list, whether it holds no object, and the domains and UIDs of its place and committed bytes.
type pathInfo struct {
	source   string
	records  []kgwbundle.Record
	list     string
	noObject bool
	domains  []offline.Domain
	uids     []types.UID
	// scan reads the domains and UIDs on the first rejection; nil once done.
	scan func()
}

// info returns p's pathInfo at place pl (design §6.4.1). The committed bytes are scanned
// only when the path has a rejection, so a clean member is decoded once, by its reader.
func (r *reader) info(p string, pl place) *pathInfo {
	info := &pathInfo{source: p, records: r.b.Records(p), list: pl.member}
	info.noObject = noObject(info.records)
	info.scan = func() {
		raw, parsed := committedRaw(r.b, p)
		if pl.known {
			cluster := !slices.ContainsFunc(pl.domains, func(d offline.Domain) bool { return !d.Cluster })
			info.domains = slices.Clone(pl.domains)
			if parsed {
				info.domains = append(info.domains, contentDomains(raw, cluster)...)
			}
		}
		if parsed {
			info.uids = rawUIDs(raw)
		}
	}
	return info
}

// rejection is one rejection of the path, with the shared domains, list and UIDs.
func (info *pathInfo) rejection(why string) offline.Rejection {
	if info.scan != nil && !info.noObject {
		info.scan()
	}
	info.scan = nil
	rej := offline.Rejection{Source: info.source, Reason: why, NoObject: info.noObject,
		Domains: slices.Clone(info.domains), UIDs: slices.Clone(info.uids)}
	if info.list != "" {
		rej.Lists = []string{info.list}
	}
	return rej
}

// noObject reports whether every record of a path carries a content type that holds no
// object; a path with no record, or one record that may hold an object, does not.
func noObject(rs []kgwbundle.Record) bool {
	return len(rs) > 0 && !slices.ContainsFunc(rs, func(rec kgwbundle.Record) bool {
		switch rec.ContentType {
		case kgwbundle.ContentText, kgwbundle.ContentPrometheus, kgwbundle.ContentJSON, kgwbundle.ContentConfigDump:
			return false
		}
		return true
	})
}

// rawObjects are the top-level value of raw unless it is a List, and every item.
func rawObjects(raw any) []map[string]any {
	m, _ := raw.(map[string]any)
	var out []map[string]any
	if k, _ := m["kind"].(string); k != "List" {
		out = append(out, m)
	}
	its, _ := m["items"].([]any)
	for _, it := range its {
		o, _ := it.(map[string]any)
		out = append(out, o)
	}
	return out
}

// contentDomains are the kind and namespace of each object in raw; a field that cannot
// be read is any, and an absent namespace is cluster on a cluster-scoped place.
func contentDomains(raw any, cluster bool) []offline.Domain {
	var out []offline.Domain
	for _, o := range rawObjects(raw) {
		if o == nil { // not an object: nothing can be read
			out = append(out, offline.Domain{})
			continue
		}
		d := offline.Domain{Kind: rawkind.GroupKind(o["apiVersion"], o["kind"])}
		// An absent namespace on a cluster-scoped place is cluster; an unreadable one is any,
		// including one under metadata that is not a map.
		rawMeta, hasMeta := o["metadata"]
		meta, metaOK := rawMeta.(map[string]any)
		rawNS, hasNS := meta["namespace"]
		switch ns, nsOK := rawNS.(string); {
		case hasMeta && !metaOK:
		case hasNS && nsOK:
			d.Namespace = ns
		case !hasNS:
			d.Cluster = cluster
		}
		out = append(out, d)
	}
	return out
}

// rawUIDs are the string metadata.uid values of raw's top-level object and every item (design §5.4).
func rawUIDs(raw any) []types.UID {
	m, _ := raw.(map[string]any)
	objs := []any{m}
	if its, ok := m["items"].([]any); ok {
		objs = append(objs, its...)
	}
	var out []types.UID
	for _, o := range objs {
		obj, _ := o.(map[string]any)
		meta, _ := obj["metadata"].(map[string]any)
		if uid, _ := meta["uid"].(string); uid != "" {
			out = append(out, types.UID(uid))
		}
	}
	return out
}

// deploymentsList reports whether rec, an untyped request error at p, is a Deployments
// LIST: by p's read domain first, else by its operation (design §6.4.1).
func deploymentsList(p string, rec kgwbundle.Record) bool {
	parts := strings.Split(p, "/")
	n := len(parts)
	switch {
	case parts[0] == "workloads" && (n == 2 || n == 3):
		return parts[n-1] == "deployments.yaml"
	case parts[0] == "resources" && n >= 3:
		return parts[1] == "apps" && parts[2] == "Deployment"
	case parts[0] == "resources" && n == 2 && parts[1] != "apps":
		return false
	case p == "resources" || p == "install" || p == "cluster": // errors before any Deployment request
		return false
	case p == "install/_cluster" || strings.HasPrefix(p, "install/_cluster/"): // GatewayClass
		return false
	case parts[0] == "install" && n == 3 && path.Ext(parts[2]) == ".yaml": // a single GET
		return false
	case parts[0] == "proxies" || parts[0] == "controller" && n >= 2: // the Pod inventory and per-Pod reads
		return false
	case p == kgwbundle.ServedPath || p == kgwbundle.CRDsPath:
		return false
	}
	return rec.Source.Operation == "list"
}

// listNamespace is the namespace of a Deployments LIST record: from its path, else its
// source; "" for any namespace.
func listNamespace(p string, rec kgwbundle.Record) string {
	parts := strings.Split(p, "/")
	switch {
	case parts[0] == "workloads" && len(parts) == 3:
		return parts[1]
	case parts[0] == "workloads":
		return ""
	case parts[0] == "resources" && len(parts) >= 4 && parts[3] != "_cluster":
		return parts[3]
	case parts[0] == "resources" && len(parts) >= 4:
		return ""
	}
	return rec.Source.Namespace // a path with no namespace: the record's own, if any
}

// recordReason is the reason of the first record that is not ok, "" for none.
func recordReason(rs []kgwbundle.Record) string {
	for _, rec := range rs {
		if rec.Status != kgwbundle.ItemOK {
			return rec.Reason
		}
	}
	return ""
}

// notEvaluated notes the inputs this release does not read: each cluster/ file other
// than discovery and CRD metadata, and each other top-level directory once.
func (r *reader) notEvaluated(p string) {
	top, _, _ := strings.Cut(p, "/")
	n := offline.CoverageNote{Input: top + "/", Reason: notEvaluated}
	switch top {
	case "resources", "workloads", "install":
		return
	case "cluster":
		if p == kgwbundle.ServedPath || p == kgwbundle.CRDsPath {
			return
		}
		n.Input = p
	}
	if !slices.Contains(r.in.Notes, n) {
		r.in.Notes = append(r.in.Notes, n)
	}
}

// Collectors kgwctl builds in; objectCollectors are the ones that write objects (design §6.4.3).
var (
	builtinCollectors = []string{"install", "workloads", "resources", "version", "api", "check", "logs", "controller-metrics", "proxy-metrics", "proxy-admin"}
	objectCollectors  = []string{"install", "workloads", "resources"}
)

// manifestRejections are the manifest fields and collector outcomes that can hide a copy
// of a Deployment (design §6.4.3), as rejections; outcomes that hide none are notes.
func manifestRejections(b *kgwbundle.Bundle, in *offline.Input) {
	m := b.Manifest()
	add := func(src, why string, ds ...offline.Domain) {
		in.Rejections = append(in.Rejections, offline.Rejection{Source: src, Reason: why, Domains: ds})
	}
	if m.ItemsOmitted > 0 {
		add(kgwbundle.ManifestFile, fmt.Sprintf("%d records cut from the manifest", m.ItemsOmitted))
	}
	if m.Truncated {
		add(kgwbundle.ManifestFile, "the manifest is truncated")
	}
	if m.MemberLimit.Limit <= 0 {
		add(kgwbundle.ManifestFile, "the member limit is not recorded")
	}
	if m.Finalization != "complete" {
		add(kgwbundle.ManifestFile, "the writer did not finish: "+cmpReason(m.Finalization, "no finalization"))
	}
	if m.CollectorsOmitted > 0 {
		add(kgwbundle.ManifestFile, fmt.Sprintf("%d collector entries cut from the manifest", m.CollectorsOmitted))
	}
	if s := m.Scope; s.WorkloadNamespacesOmitted > 0 {
		var seen []string
		for _, i := range s.Installs {
			if !slices.Contains(s.WorkloadNamespaces, i.Namespace) && !slices.Contains(seen, i.Namespace) {
				seen = append(seen, i.Namespace)
				add(kgwbundle.ManifestFile, "workload namespaces cut from the manifest", offline.Domain{Kind: deploymentKind, Namespace: i.Namespace})
			}
		}
	}
	for _, c := range m.Collectors {
		outcome := fmt.Sprintf("%s, %d late", c.Status, c.Late)
		switch {
		case !slices.Contains(builtinCollectors, c.Name):
			add("collector "+c.Name, "not a built-in collector, so its reads are not accounted for")
		case slices.Contains(objectCollectors, c.Name) && (c.Late > 0 || !slices.Contains([]kgwbundle.CollectorStatus{kgwbundle.CollectorOK, kgwbundle.CollectorPartial, kgwbundle.CollectorSkipped}, c.Status)):
			add("collector "+c.Name, outcome+": writes may have been discarded at seal")
		case c.Status != kgwbundle.CollectorOK || c.Late > 0:
			in.Notes = append(in.Notes, offline.CoverageNote{Input: "collector " + c.Name, Reason: outcome})
		}
	}
	for _, e := range m.Excluded {
		if e.Count > 0 && (e.Kind == "other" || groupKind(e.Kind) == deploymentKind) {
			add("excluded "+e.Kind, fmt.Sprintf("%d left out (%s), with no namespace", e.Count, e.Reason))
		}
	}
}

// expectedReads adds a rejection and a not collected list for each read the manifest
// requested that has no record (design §6.4.2). A skipped collector expects no reads.
func expectedReads(b *kgwbundle.Bundle, in *offline.Input) {
	m := b.Manifest()
	s := m.Scope
	expects := func(name string) bool {
		i := slices.IndexFunc(m.Collectors, func(c kgwbundle.CollectorEntry) bool { return c.Name == name })
		return i < 0 || m.Collectors[i].Status != kgwbundle.CollectorSkipped
	}
	var want []string
	if expects("workloads") {
		if s.WorkloadNamespaces != nil {
			for _, ns := range s.WorkloadNamespaces {
				for _, f := range []string{"deployments.yaml", "pods.yaml", "services.yaml", "endpointslices.yaml", "events.yaml", "namespace.yaml"} {
					want = append(want, "workloads/"+ns+"/"+f)
				}
			}
			if s.Namespace != "" {
				want = append(want, "workloads/"+s.Namespace+"/namespace.yaml")
			}
			for _, i := range s.Installs {
				want = append(want, "workloads/"+i.Namespace+"/namespace.yaml")
			}
		} else if len(b.Records("workloads/deployments.yaml")) == 0 {
			// Conservative: the writer writes no file for an empty partition (design §6.4.2).
			for _, i := range s.Installs {
				want = append(want, "workloads/"+i.Namespace+"/deployments.yaml")
			}
		}
	}
	if expects("install") {
		for _, i := range s.Installs {
			want = append(want, "install/"+i.Namespace+"/"+fileName(i.Deployment, ".yaml"))
		}
	}
	var done []string
	for _, p := range want {
		if slices.Contains(done, p) || len(b.Records(p)) > 0 {
			continue
		}
		done = append(done, p)
		parts := strings.Split(p, "/")
		rej := offline.Rejection{Source: p, Reason: noOutcome}
		l := offline.List{ID: p, Kind: workloadKinds[parts[2]], Namespace: parts[1], State: offline.NotCollected, Reason: noOutcome}
		switch {
		case parts[0] == "install": // the expected GET, as a list that is not complete (design §6.4.2)
			l.Kind = deploymentKind
		case parts[2] == "events.yaml":
			l.Kind = eventKind
		case parts[2] == "namespace.yaml":
			l.Kind = namespaceKind
		}
		rej.Domains, rej.Lists = []offline.Domain{{Kind: l.Kind, Namespace: l.Namespace, Cluster: l.Kind == namespaceKind}}, []string{p}
		if l.Kind == namespaceKind {
			rej.Domains[0].Namespace = ""
		}
		in.Rejections = append(in.Rejections, rej)
		in.Lists = append(in.Lists, l)
	}
}

// wholeManifest applies design §5.2: nothing cut from the manifest, the member limit
// recorded and not reached, and the writer finished. It only sets a coverage note.
func wholeManifest(b *kgwbundle.Bundle) (bool, string) {
	m := b.Manifest()
	s := m.Scope
	switch {
	case m.ItemsOmitted > 0 || m.ReplicasOmitted > 0 || m.CollectorsOmitted > 0 || m.Truncated:
		return false, "entries cut from the manifest"
	case s.InstallsOmitted > 0 || s.OutsideBoundOmitted > 0 || s.WorkloadNamespacesOmitted > 0:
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

// discovery reads served.json (design §5.5). A failure names its group version
// unknown; an unattributed failure, an unusable file or format 0 leaves every
// group version unknown. Otherwise discovery is complete: a group version it omits is absent.
// It also returns each served kind's scope, per group version and kind; rows that disagree make it unknown.
func discovery(b *kgwbundle.Bundle, in *offline.Input) (offline.Discovery, map[schema.GroupVersionKind]int) {
	if len(b.Missing()) > 0 {
		return offline.Discovery{}, nil
	}
	s, _, reason := kgwbundle.DecodeServed(b)
	if reason != "" {
		return offline.Discovery{}, nil // the path's own class says why (design §6.4.1)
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
		label := key
		if f.Version == "" { // a failure without a version is unattributed, whatever its group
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

// namespaceLists applies the Namespace content rule (design §5.3): each
// namespace.yaml list is complete only when the scope names its namespaces,
// unclipped, and every one of them has a usable namespace.yaml of its name.
// A requested namespace.yaml with no record is a list of expectedReads.
func namespaceLists(in *offline.Input, scope kgwbundle.Scope) {
	reason := ""
	switch {
	case scope.WorkloadNamespaces == nil:
		reason = "the workload namespaces are not listed"
	case scope.WorkloadNamespacesOmitted > 0:
		reason = "workload namespaces cut from the manifest"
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

// resourceLists declares the listing domains of the resources/ records and returns the
// list ID of each resources/ path. Resource kinds are never complete in this release
// (D-158); a failure record at a domain's own path sets its state (design §6.4.2).
func resourceLists(b *kgwbundle.Bundle, in *offline.Input, scopes map[schema.GroupVersionKind]int) map[string]string {
	ids := map[string]string{}
	members := map[string][]string{}
	var order, levels []string
	seen := map[string]bool{}
	for _, it := range b.Manifest().Items {
		parts := strings.Split(it.Path, "/")
		if parts[0] != "resources" || len(parts) < 3 || seen[it.Path] {
			continue
		}
		seen[it.Path] = true
		dir := strings.Join(parts[:3], "/")
		if _, ok := members[dir]; !ok {
			order = append(order, dir)
			members[dir] = nil
		}
		switch {
		case len(parts) == 5 && path.Ext(parts[4]) == ".yaml":
			members[dir] = append(members[dir], it.Path)
		case len(parts) <= 4:
			levels = append(levels, it.Path)
		}
	}
	// Under -n the writer lists a namespaced kind in the bound and in each install namespace on its own.
	var requested []string
	if s := b.Manifest().Scope; s.Namespace != "" {
		requested = append(requested, s.Namespace)
		for _, i := range s.Installs {
			requested = append(requested, i.Namespace)
		}
	}
	start := len(in.Lists)
	for _, dir := range order {
		parts := strings.Split(dir, "/")
		gk := groupKind(parts[1] + "/" + parts[2])
		add := func(id, ns string) string {
			if !slices.ContainsFunc(in.Lists[start:], func(l offline.List) bool { return l.ID == id }) {
				in.Lists = append(in.Lists, offline.List{ID: id, Kind: gk, Namespace: ns, State: offline.NotCollected, Reason: notThisRelease})
			}
			return id
		}
		// List domains mirror the writer's record paths; discovery only decides evidence.
		listOf := func(nsDir string) string {
			if requested == nil || nsDir == "_cluster" {
				return add(dir, "")
			}
			return add(dir+"/"+nsDir, nsDir)
		}
		for _, p := range levels {
			if lp := strings.Split(p, "/"); strings.Join(lp[:3], "/") == dir {
				ns := ""
				if len(lp) == 4 && lp[3] != "_cluster" {
					ns = lp[3]
				}
				ids[p] = add(p, ns)
			}
		}
		namespaced, clusterRecord := kindScope(scopes, gk) == scopeNamespaced, false
		for _, p := range members[dir] {
			ps := strings.Split(p, "/")
			ids[p] = listOf(ps[3])
			namespaced = namespaced || ps[3] != "_cluster"
			clusterRecord = clusterRecord || ps[3] == "_cluster"
		}
		// A _cluster record fixes the domain; a requested namespace without records still has its list.
		if requested != nil && namespaced && !clusterRecord {
			for _, ns := range requested {
				add(dir+"/"+ns, ns)
			}
		}
	}
	for i := start; i < len(in.Lists); i++ {
		if rs := b.Records(in.Lists[i].ID); slices.ContainsFunc(rs, func(r kgwbundle.Record) bool { return r.Status != kgwbundle.ItemOK }) {
			var items []kgwbundle.Item
			for _, r := range rs {
				items = append(items, r.Item)
			}
			in.Lists[i].State, in.Lists[i].Reason = statusState(items), recordReason(rs)
		}
	}
	return ids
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

// crdNote states what design §5.3 finds for the Gateway API CRD metadata when its path
// is evidence. It is a note, never a list. A rejected path, or one with no response, has
// its own coverage; a path with no record at all is not usable.
func crdNote(b *kgwbundle.Bundle, evidence bool) (offline.CoverageNote, bool) {
	c, _, reason := kgwbundle.DecodeCRDs(b)
	switch {
	case !evidence && len(b.Records(kgwbundle.CRDsPath)) > 0:
		return offline.CoverageNote{}, false
	case !evidence:
		return offline.CoverageNote{Input: kgwbundle.CRDsPath, Reason: "not usable: " + cmpReason(string(reason), "no record")}, true
	case slices.ContainsFunc(c.CRDs, func(d kgwbundle.CRD) bool { return len(d.ClippedAnnotations) > 0 }):
		return offline.CoverageNote{Input: kgwbundle.CRDsPath, Reason: "a CRD annotation was clipped"}, true
	}
	return offline.CoverageNote{Input: kgwbundle.CRDsPath, Reason: "usable, no annotation clipped; " + notThisRelease}, true
}

// installKinds are the kinds an install/ member holds: the controller
// Deployment in its namespace, the GatewayClass under _cluster.
var installKinds = map[bool]objects.GroupKind{false: deploymentKind, true: {Group: "gateway.networking.k8s.io", Kind: "GatewayClass"}}

// objectAt decodes the member at p as one object of kind gk in namespace directory dir
// ("_cluster" for none) whose name the path names (named); the reason is why not.
func objectAt(b *kgwbundle.Bundle, p string, gk objects.GroupKind, dir string, named func(string) bool) (*unstructured.Unstructured, string) {
	o, reason := decodeObject(b, p)
	if reason != "" {
		return nil, reason
	}
	u, ok := o.(*unstructured.Unstructured)
	if !ok {
		return nil, "not one object"
	}
	if dir == "_cluster" {
		dir = ""
	}
	if r := objects.RefOf(u); r.Group != gk.Group || r.Kind != gk.Kind || r.Namespace != dir || r.Name == "" || !named(r.Name) {
		return nil, "object does not match its path"
	}
	return u, ""
}

// fileIs matches an object name to file, the path component the writer gives it.
func fileIs(file string) func(string) bool {
	return func(name string) bool { return fileName(name, ".yaml") == file }
}

// maxComponent and hashDigits are the writer's path component limit and the length of
// the hash suffix of a shortened name (kgwctl pkg/bundle File).
const (
	maxComponent = 255
	hashDigits   = 12
)

// fileName is the path component the writer gives an object name: name plus ext, or, when
// that passes 255 bytes, name cut and given "-" and the first 12 hex digits of its SHA-256.
func fileName(name, ext string) string {
	if f := name + ext; len(f) <= maxComponent {
		return f
	}
	sum := sha256.Sum256([]byte(name))
	suffix := "-" + hex.EncodeToString(sum[:])[:hashDigits]
	n := maxComponent - len(ext) - len(suffix)
	if n > len(name) {
		n = len(name)
	}
	return strings.TrimRight(name[:n], ".-") + suffix + ext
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

// stateOf maps the record statuses of a path that is not evidence to a list state (design §5.3).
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
