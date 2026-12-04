package frombundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DuncanDoyle/kgwbundle"

	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/offline"
)

// Coverage only (design §13.1): these tests assert lists, observations and
// notes, never a decision.

// coverage is one fixture's read: its bundle, its input and the result of a run.
type coverage struct {
	b  *kgwbundle.Bundle
	in offline.Input
	r  *offline.Result
}

// listOf returns the list with ID id, and false when there is none.
func (c coverage) listOf(id string) (offline.List, bool) {
	i := slices.IndexFunc(c.in.Lists, func(l offline.List) bool { return l.ID == id })
	if i < 0 {
		return offline.List{}, false
	}
	return c.in.Lists[i], true
}

// state is the state of list id, "" when there is none.
func (c coverage) state(id string) offline.ListState {
	l, _ := c.listOf(id)
	return l.State
}

// observed counts the observations of ref.
func (c coverage) observed(ref objects.Ref) int {
	n := 0
	for _, o := range c.in.Observations {
		if objects.RefOf(o.Object) == ref {
			n++
		}
	}
	return n
}

// noted reports whether the result's coverage has a note for input whose reason contains reason.
func (c coverage) noted(input, reason string) bool {
	return slices.ContainsFunc(c.r.Coverage, func(n offline.CoverageNote) bool {
		return n.Input == input && strings.Contains(n.Reason, reason)
	})
}

// complete returns the IDs of the complete lists whose ID starts with prefix.
func (c coverage) complete(prefix string) []string {
	var out []string
	for _, l := range c.in.Lists {
		if l.State == offline.Complete && strings.HasPrefix(l.ID, prefix) {
			out = append(out, l.ID)
		}
	}
	return out
}

// read converts archive and runs it.
func read(t *testing.T, archive []byte) coverage {
	t.Helper()
	b, err := kgwbundle.Read(bytes.NewReader(archive), kgwbundle.ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	in, err := Input(b)
	if err != nil {
		t.Fatal(err)
	}
	r, err := offline.Run(context.Background(), in, offline.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return coverage{b, in, r}
}

var (
	gatewayRef      = objects.Ref{Group: "gateway.networking.k8s.io", Kind: "Gateway", Namespace: "kgateway-system", Name: "http"}
	gatewayClassRef = objects.Ref{Group: "gateway.networking.k8s.io", Kind: "GatewayClass", Name: "kgateway"}
	routeRef        = objects.Ref{Group: "gateway.networking.k8s.io", Kind: "HTTPRoute", Namespace: "default", Name: "example"}
)

// Lists of the writer fixtures.
const (
	gatewayList = "resources/gateway.networking.k8s.io/Gateway"
	classList   = "resources/gateway.networking.k8s.io/GatewayClass"
	routeList   = "resources/gateway.networking.k8s.io/HTTPRoute"
)

// workloadLists are the workload, Namespace and Events lists of the writer fixtures' namespaces.
func workloadLists() (complete, events []string) {
	for _, ns := range []string{"default", "kgateway-system"} {
		for _, f := range []string{"deployments", "pods", "services", "endpointslices", "namespace"} {
			complete = append(complete, "workloads/"+ns+"/"+f+".yaml")
		}
		events = append(events, "workloads/"+ns+"/events.yaml")
	}
	return complete, events
}

// asClean asserts writer/clean's coverage (design §13.1).
func asClean(t *testing.T, c coverage) {
	t.Helper()
	lists, events := workloadLists()
	for _, id := range lists {
		if st := c.state(id); st != offline.Complete {
			t.Errorf("%s: %q; want complete", id, st)
		}
	}
	for _, id := range events {
		if l, _ := c.listOf(id); l.State != offline.Filtered || !l.Since.Equal(c.b.Manifest().Window.Since) || l.Since.IsZero() {
			t.Errorf("%s: %+v; want filtered at the window's since", id, l)
		}
	}
	if got := c.complete("resources/"); !slices.Equal(got, []string{gatewayList, classList, routeList}) {
		t.Errorf("complete resource kinds %v; want Gateway, GatewayClass, HTTPRoute only", got)
	}
	if st := c.state("proxies"); st != offline.Complete {
		t.Errorf("proxies: %q; want complete", st)
	}
	if st := c.state(kgwbundle.CRDsPath); st != offline.Complete {
		t.Errorf("CRDs: %q; want complete", st)
	}
	if n, m := c.observed(controllerRef), c.observed(gatewayClassRef); n != 2 || m != 2 {
		t.Errorf("controller observed %d, GatewayClass %d; want each twice", n, m)
	}
	// Observed twice, one object: no list lost its completeness in assembly.
	for _, id := range slices.Concat(lists, []string{gatewayList, classList, routeList}) {
		if c.noted(id, "") {
			t.Errorf("%s noted in the result; want complete after assembly", id)
		}
	}
	if len(c.in.UnreliableMessages) != 0 {
		t.Errorf("unreliable %v; want none", c.in.UnreliableMessages)
	}
}

// notWhole asserts a manifest that is not whole: no resource kind complete, observations kept.
func notWhole(observations bool) func(*testing.T, coverage) {
	return func(t *testing.T, c coverage) {
		t.Helper()
		if !c.noted(kgwbundle.ManifestFile, "not whole") {
			t.Error("no note that the manifest is not whole")
		}
		if got := c.complete("resources/"); len(got) != 0 {
			t.Errorf("complete resource kinds %v; want none", got)
		}
		if observations && (c.observed(gatewayRef) == 0 || c.observed(routeRef) == 0) {
			t.Error("resources not observed; want observations kept")
		}
	}
}

// withNotes is asClean plus notes for the inputs not evaluated.
func withNotes(t *testing.T, c coverage) {
	t.Helper()
	asClean(t, c)
	for _, in := range []string{"proxies/", "controller/", "check/", "cluster/version.json"} {
		if !c.noted(in, notEvaluated) {
			t.Errorf("no note for %s", in)
		}
	}
}

// expectations are the §13.1 rows, per fixture path under testdata/conformance.
var expectations = map[string]func(*testing.T, coverage){
	"writer/clean.tar.gz":                              asClean,
	"writer/no-endpoints.tar.gz":                       withNotes,
	"writer/rejected-listener.tar.gz":                  withNotes,
	"writer/listener-earlier-section-malformed.tar.gz": withNotes,
	"writer/listener-error-state.tar.gz":               withNotes,
	"writer/listener-last-section-fails.tar.gz":        withNotes,
	"writer/listener-malformed-and-error-state.tar.gz": withNotes,
	"writer/listener-null-entries.tar.gz":              withNotes,
	"writer/listener-section-empty.tar.gz":             withNotes,
	"writer/listener-section-missing.tar.gz":           withNotes,
	"writer/listener-section-undecodable.tar.gz":       withNotes,
	"writer/dump-too-deep.tar.gz":                      withNotes,
	"writer/dump-with-redactions.tar.gz":               withNotes,
	"writer/dump-without-route-section.tar.gz":         withNotes,
	"writer/dropped-oversize-dump.tar.gz": func(t *testing.T, c coverage) {
		withNotes(t, c)
		if !c.noted("proxies/kgateway-system/http-a/config_dump.json", "dropped") {
			t.Error("no note for the dropped dump")
		}
	},
	"writer/truncated-ok-log.tar.gz":     withNotes,
	"writer/cut-manifest.tar.gz":         notWhole(true),
	"writer/bounded-manifest.tar.gz":     notWhole(true),
	"reader/refused-members.tar.gz":      notWhole(false),
	"reader/outside-bound-cut.tar.gz":    notWhole(false),
	"writer/outside-bound.tar.gz": func(t *testing.T, c coverage) {
		pods := slices.ContainsFunc(c.in.Observations, func(o offline.Observation) bool {
			return o.Object.GetKind() == "Pod" && o.Object.GetNamespace() == "kgateway-system"
		})
		if c.observed(controllerRef) == 0 || c.observed(gatewayRef) == 0 || !pods {
			t.Error("controller, its Pods or the kgateway-system Gateway not observed")
		}
		if l, _ := c.listOf("proxies/default"); l.State != offline.Complete || l.Namespace != "default" {
			t.Errorf("proxies/default: %+v; want complete in default", l)
		}
		if _, ok := c.listOf("proxies"); ok {
			t.Error("a cluster-wide proxy list under -n")
		}
		if !c.noted("namespace backend", "outside the -n bound") {
			t.Error("no note for namespace backend")
		}
		// Under -n default the writer requests default and the install namespace separately;
		// the kgateway-system Gateway proves only its own namespace.
		if got := c.complete("resources/"); !slices.Equal(got, []string{gatewayList + "/kgateway-system", classList, routeList + "/default"}) {
			t.Errorf("complete resource lists %v; want Gateway in kgateway-system, GatewayClass, HTTPRoute in default", got)
		}
		if l, _ := c.listOf(gatewayList + "/kgateway-system"); l.Namespace != "kgateway-system" {
			t.Errorf("Gateway list domain %q; want kgateway-system", l.Namespace)
		}
	},
	"writer/partial-discovery.tar.gz": func(t *testing.T, c coverage) {
		if got := c.complete("resources/"); len(got) != 0 {
			t.Errorf("complete resource kinds %v; want none", got)
		}
		if gv := c.in.Discovery.GroupVersions["batch/v1"]; gv.State != offline.GroupVersionUnknown {
			t.Errorf("batch/v1: %+v; want unknown", gv)
		}
		if gv := c.in.Discovery.GroupVersions["gateway.networking.k8s.io/v1"]; gv.State != offline.GroupVersionServed {
			t.Errorf("gateway v1: %+v; want served", gv)
		}
		if !c.noted("discovery batch/v1", "failed") {
			t.Error("no note for batch/v1")
		}
	},
	"writer/proxy-inventory-failed.tar.gz": func(t *testing.T, c coverage) {
		if st := c.state("proxies"); st != offline.Failed {
			t.Errorf("proxies: %q; want failed", st)
		}
	},
	"writer/proxy-list-empty.tar.gz": func(t *testing.T, c coverage) {
		if st := c.state("proxies"); st != offline.Complete {
			t.Errorf("proxies: %q; want complete and empty", st)
		}
	},
	"writer/reader-role-only.tar.gz": func(t *testing.T, c coverage) {
		for _, p := range []string{"proxies/kgateway-system/http-a/config_dump.json", "controller/kgateway-system/kgateway-7d9f8b6c5-abcde/logs/kgateway.log"} {
			if !c.noted(p, "denied") {
				t.Errorf("no denied note for %s", p)
			}
		}
	},
	"writer/identity-changed.tar.gz": func(t *testing.T, c coverage) {
		asClean(t, c)
		if slices.ContainsFunc(c.in.Observations, func(o offline.Observation) bool { return strings.HasPrefix(o.Source, "proxies/") }) {
			t.Error("an observation from the changed Pod's items")
		}
	},
	"writer/v0.1.1.tar.gz": func(t *testing.T, c coverage) {
		for _, m := range c.b.Missing() {
			if !c.noted(m, "format 0") {
				t.Errorf("no note for missing input %s", m)
			}
		}
		if len(c.in.Discovery.GroupVersions) != 0 || !c.noted("discovery", "every group is unknown") {
			t.Errorf("discovery %+v; want none recorded, so the Catalog knows no group", c.in.Discovery)
		}
		if got := c.complete("resources/"); len(got) != 0 {
			t.Errorf("complete resource kinds %v; want none", got)
		}
		if st := c.state("proxies"); st != offline.NotCollected {
			t.Errorf("proxies: %q; want not collected", st)
		}
		if st := c.state(kgwbundle.CRDsPath); st != offline.NotCollected {
			t.Errorf("CRDs: %q; want not collected", st)
		}
	},
	// ok.yaml has no apiVersion or namespace, so it does not match its path and is no evidence.
	"payload/yaml-aliases.tar.gz": func(t *testing.T, c coverage) {
		if len(c.in.Observations) != 0 {
			t.Errorf("observations %d; want none", len(c.in.Observations))
		}
		if l, _ := c.listOf(routeList); l.State == offline.Complete || !strings.Contains(l.Reason, string(kgwbundle.ReasonUndecodable)) {
			t.Errorf("HTTPRoute: %+v; want not complete, undecodable", l)
		}
	},
	"payload/deep-json.tar.gz": func(t *testing.T, c coverage) {
		if len(c.in.Observations) != 0 {
			t.Errorf("observations %d; want none", len(c.in.Observations))
		}
		if l, _ := c.listOf(routeList); l.State == offline.Complete || !strings.Contains(l.Reason, "does not match its path") {
			t.Errorf("HTTPRoute: %+v; want not complete, mismatched", l)
		}
		if !c.noted("cluster/version.json", notEvaluated) {
			t.Error("no note for cluster/version.json")
		}
	},
}

// conformance returns the kgwbundle module's conformance directory and version.
func conformance(t *testing.T) (dir, version string) {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}} {{.Version}}", "github.com/DuncanDoyle/kgwbundle").Output()
	if err != nil {
		t.Fatalf("locate kgwbundle: %v", err)
	}
	dir, version, _ = strings.Cut(strings.TrimSpace(string(out)), " ")
	return filepath.Join(dir, "testdata", "conformance"), version
}

// Every conformance fixture has an expectation; a new one fails this test until it gets one.
func TestConformanceFixtures(t *testing.T) {
	dir, version := conformance(t)
	if version != "v0.2.1" {
		t.Fatalf("kgwbundle %s; the expectations are for v0.2.1", version)
	}
	seen := map[string]bool{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".tar.gz") {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		t.Run(rel, func(t *testing.T) {
			if strings.HasPrefix(rel, "hostile/") {
				refused(t, p, data)
				return
			}
			want, ok := expectations[rel]
			if !ok {
				t.Fatal("no expectation for this fixture")
			}
			c := read(t, data)
			for _, l := range c.in.Lists {
				if l.Kind.Kind == "Event" && l.State == offline.Complete {
					t.Errorf("%s: an Events list is complete", l.ID)
				}
			}
			want(t, c)
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for rel := range expectations {
		if !seen[rel] {
			t.Errorf("expectation for %s, which is not a fixture", rel)
		}
	}
}

// refused asserts that Read refuses a hostile archive with the rule its summary names.
func refused(t *testing.T, p string, data []byte) {
	t.Helper()
	raw, err := os.ReadFile(strings.TrimSuffix(p, ".tar.gz") + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		MaxTotal int64  `json:"maxTotal"`
		Error    string `json:"error"`
	}
	if err := json.Unmarshal(raw, &want); err != nil || want.Error == "" {
		t.Fatalf("summary %s: %v", raw, err)
	}
	_, err = kgwbundle.Read(bytes.NewReader(data), kgwbundle.ReadOptions{MaxTotal: want.MaxTotal})
	i := slices.IndexFunc(rules, func(r error) bool { return r.Error() == want.Error })
	if i < 0 || !errors.Is(err, rules[i]) {
		t.Errorf("Read: %v; want refused with %q", err, want.Error)
	}
}

// rules are kgwbundle's rule errors, which the hostile summaries name by text.
var rules = []error{kgwbundle.ErrMalformed, kgwbundle.ErrLink, kgwbundle.ErrNotRegular, kgwbundle.ErrUnsafePath, kgwbundle.ErrPathTooLong,
	kgwbundle.ErrSecondRoot, kgwbundle.ErrDuplicate, kgwbundle.ErrPathClash, kgwbundle.ErrMemberTooLarge, kgwbundle.ErrTotalTooLarge,
	kgwbundle.ErrTooManyMembers, kgwbundle.ErrTrailingData, kgwbundle.ErrSecondStream, kgwbundle.ErrMissingManifest,
	kgwbundle.ErrInvalidManifest, kgwbundle.ErrFormatTooNew, kgwbundle.ErrDepth, kgwbundle.ErrTooManyNodes, kgwbundle.ErrAliases}

// addMember returns archive with one more member at rel, which no manifest record names.
func addMember(t *testing.T, archive []byte, rel string, data []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
		if root, r, _ := strings.Cut(h.Name, "/"); r == kgwbundle.ManifestFile {
			nh := *h
			nh.Name, nh.Size = root+"/"+rel, int64(len(data))
			if err := tw.WriteHeader(&nh); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// manifestItems applies edit to every manifest item whose path is p.
func manifestItems(p string, edit func(map[string]any)) func(map[string]any) {
	return func(item map[string]any) {
		for _, it := range item["items"].([]any) {
			if m := it.(map[string]any); m["path"] == p {
				edit(m)
			}
		}
	}
}

// The built cases of design §13.1, coverage only.
func TestBuiltCoverageCases(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	lists, _ := workloadLists()
	const events = "workloads/default/events.yaml"
	const pods = "workloads/kgateway-system/pods.yaml"
	scope := func(edit func(map[string]any)) func(map[string]any) {
		return func(item map[string]any) { edit(item["scope"].(map[string]any)) }
	}

	t.Run("omitted workload namespace", func(t *testing.T) {
		c := read(t, rebuild(t, clean, nil, scope(func(s map[string]any) { s["workloadNamespacesOmitted"] = 1 })))
		for _, id := range lists {
			if st := c.state(id); st != offline.NotCollected {
				t.Errorf("%s: %q; want not collected", id, st)
			}
		}
	})
	t.Run("all workload namespaces, manifest whole", func(t *testing.T) {
		c := read(t, rebuild(t, clean, nil, scope(func(s map[string]any) { delete(s, "workloadNamespaces") })))
		if st := c.state(workloadCopy); st != offline.Complete {
			t.Errorf("%s: %q; want complete", workloadCopy, st)
		}
		if st := c.state("workloads/default/namespace.yaml"); st != offline.NotCollected {
			t.Errorf("namespace.yaml: %q; want not collected without listed namespaces", st)
		}
	})
	t.Run("all workload namespaces, manifest not whole", func(t *testing.T) {
		c := read(t, rebuild(t, clean, nil, scope(func(s map[string]any) { delete(s, "workloadNamespaces") }),
			func(item map[string]any) { item["finalization"] = "interrupted" }))
		if st := c.state(workloadCopy); st != offline.NotCollected {
			t.Errorf("%s: %q; want not collected", workloadCopy, st)
		}
	})
	t.Run("missing proxy replica record", func(t *testing.T) {
		drop := func(item map[string]any) {
			item["items"] = slices.DeleteFunc(item["items"].([]any), func(it any) bool {
				src, _ := it.(map[string]any)["source"].(map[string]any)
				return src["pod"] == "http-a"
			})
		}
		c := read(t, rebuild(t, clean, nil, drop))
		if l, _ := c.listOf("proxies"); l.State != offline.NotCollected || !strings.Contains(l.Reason, "no records") {
			t.Errorf("proxies: %+v; want not collected, a replica without records", l)
		}
	})
	t.Run("unlisted resource member", func(t *testing.T) {
		extra := []byte("apiVersion: gateway.networking.k8s.io/v1\nkind: HTTPRoute\nmetadata:\n  name: extra\n  namespace: default\n")
		c := read(t, addMember(t, clean, routeList+"/default/extra.yaml", extra))
		if l, _ := c.listOf(routeList); l.State != offline.NotCollected || l.Reason != "a member has no record" {
			t.Errorf("HTTPRoute: %+v; want not collected", l)
		}
		if c.observed(objects.Ref{Group: routeRef.Group, Kind: "HTTPRoute", Namespace: "default", Name: "extra"}) != 0 {
			t.Error("the unlisted member observed")
		}
	})
	t.Run("duplicate UID in a workload list", func(t *testing.T) {
		dup := map[string]func(string) string{pods: replace(`94802f2b-078d-4a7d-b940-86a2c77a35f8`, "68ce59cc-70bb-4f3b-9c86-1daea009f090")}
		c := read(t, rebuild(t, clean, dup))
		if l, _ := c.listOf(pods); l.State != offline.NotCollected || slices.ContainsFunc(c.in.Observations, func(o offline.Observation) bool { return o.List == pods }) {
			t.Errorf("%s: %+v; want not collected with no item kept", pods, l)
		}
	})
	t.Run("install/ and workloads/ copies differ", func(t *testing.T) {
		c := read(t, rebuild(t, clean, map[string]func(string) string{installCopy: replace(`resourceVersion: "287"`, `resourceVersion: "286"`)}))
		if !c.noted(workloadCopy, "conflicts") {
			t.Errorf("coverage %+v; want %s not complete after assembly", c.r.Coverage, workloadCopy)
		}
	})
	t.Run("Deployment only in install/, workloads/ list complete", func(t *testing.T) {
		empty := map[string]func(string) string{workloadCopy: func(string) string { return "apiVersion: v1\nitems: []\nkind: List\nmetadata: {}\n" }}
		c := read(t, rebuild(t, clean, empty))
		if c.state(workloadCopy) != offline.Complete || !c.noted(workloadCopy, "conflicts") {
			t.Errorf("coverage %+v; want the complete list closed by the install/ read", c.r.Coverage)
		}
	})
	eventsList := func(items string) map[string]func(string) string {
		return map[string]func(string) string{events: func(string) string { return "apiVersion: v1\nkind: List\nmetadata: {}\nitems:\n" + items }}
	}
	event := func(kind, name, uid string) string {
		return "- apiVersion: v1\n  kind: " + kind + "\n  metadata:\n    name: " + name + "\n    namespace: default\n    uid: " + uid + "\n"
	}
	t.Run("events all filtered", func(t *testing.T) {
		c := read(t, clean) // the writer left every Event out: the list is empty
		if l, _ := c.listOf(events); l.State != offline.Filtered || !l.Since.Equal(c.b.Manifest().Window.Since) {
			t.Errorf("events: %+v; want filtered with Since", l)
		}
	})
	for name, items := range map[string]string{
		"events wrong kind":     event("Event", "a", "u1") + event("Pod", "b", "u2"),
		"events duplicate UID":  event("Event", "a", "u1") + event("Event", "b", "u1"),
		"events duplicate name": event("Event", "a", "u1") + event("Event", "a", "u2"),
	} {
		t.Run(name, func(t *testing.T) {
			c := read(t, rebuild(t, clean, eventsList(items)))
			if l, _ := c.listOf(events); l.State != offline.NotCollected || slices.ContainsFunc(c.in.Observations, func(o offline.Observation) bool { return o.List == events }) {
				t.Errorf("events: %+v; want not collected with no item kept", l)
			}
		})
	}
	t.Run("events kept", func(t *testing.T) {
		c := read(t, rebuild(t, clean, eventsList(event("Event", "a", "u1"))))
		if l, _ := c.listOf(events); l.State != offline.Filtered || c.observed(objects.Ref{Kind: "Event", Namespace: "default", Name: "a"}) != 1 {
			t.Errorf("events: %+v; want filtered with the Event observed", l)
		}
	})
	t.Run("events denied", func(t *testing.T) {
		c := read(t, rebuild(t, clean, nil, manifestItems(events, func(m map[string]any) { m["status"], m["reason"] = "denied", "403" })))
		if st := c.state(events); st != offline.Denied {
			t.Errorf("events: %q; want denied", st)
		}
	})
	t.Run("namespace.yaml of another name", func(t *testing.T) {
		c := read(t, rebuild(t, clean, map[string]func(string) string{"workloads/default/namespace.yaml": replace(`name: default`, "name: other")}))
		for _, id := range []string{"workloads/default/namespace.yaml", "workloads/kgateway-system/namespace.yaml"} {
			if st := c.state(id); st != offline.NotCollected {
				t.Errorf("%s: %q; want not collected", id, st)
			}
		}
	})
	t.Run("redaction marks", func(t *testing.T) {
		c := read(t, rebuild(t, clean, nil, manifestItems(routeList+"/default/example.yaml", func(m map[string]any) { m["redactions"] = 5 })))
		if !c.in.UnreliableMessages[routeRef] || len(c.in.UnreliableMessages) != 1 {
			t.Errorf("unreliable %v; want the HTTPRoute only", c.in.UnreliableMessages)
		}
	})
	t.Run("excluded objects", func(t *testing.T) {
		c := read(t, rebuild(t, clean, nil, func(item map[string]any) {
			item["excluded"] = []any{map[string]any{"kind": "gateway.networking.k8s.io/HTTPRoute", "reason": "ownership", "count": 2}}
		}))
		if st := c.state(routeList); st != offline.Filtered {
			t.Errorf("HTTPRoute: %q; want filtered", st)
		}
	})
}

// Fix round 1 of the step 4 review: members that prove nothing, scope, overflow
// exclusions, the proxy inventory's own domain and CRD coverage.
func TestReviewR1Coverage(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	const example = routeList + "/default/example.yaml"

	t.Run("controller only in a mismatched member", func(t *testing.T) {
		noWorkload := map[string]func(string) string{workloadCopy: replace(`(\n\s+)namespace: kgateway-system\n`, "${1}namespace: other\n")}
		const mismatched = "resources/apps/Deployment/kgateway-system/other.yaml"
		in := input(t, renamed(t, rebuild(t, clean, noWorkload), installCopy, mismatched))
		r, err := offline.Run(context.Background(), in, offline.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, ir := range r.Installs {
			if slices.Contains(outcome(ir, "controller pods"), decidedState) {
				t.Errorf("%s: 005 decided from a mismatched member", ir.Install)
			}
		}
		if got := classes(offline.Compare([]offline.Recorded{recorded005(true)}, r)); !slices.Equal(got, []offline.DiffClass{offline.UndecidedOffline}) {
			t.Errorf("recorded 005 %v; want undecided offline", got)
		}
		if slices.ContainsFunc(in.Observations, func(o offline.Observation) bool { return o.Source == mismatched }) {
			t.Error("the mismatched member observed")
		}
	})
	t.Run("a second ok record for a member", func(t *testing.T) {
		dup := func(item map[string]any) {
			item["items"] = append(item["items"].([]any), map[string]any{"path": example, "size": 1, "contentType": "object", "status": "ok"})
		}
		c := read(t, rebuild(t, clean, nil, dup))
		if st := c.state(routeList); st == offline.Complete {
			t.Error("HTTPRoute complete with an inconsistent record")
		}
	})
	t.Run("a List in a single-object member", func(t *testing.T) {
		c := read(t, rebuild(t, clean, map[string]func(string) string{example: indentAsList}))
		if st := c.state(routeList); st == offline.Complete || c.observed(routeRef) != 0 {
			t.Errorf("HTTPRoute %q, observed %d; want not complete and not observed", st, c.observed(routeRef))
		}
	})
	t.Run("a namespaced kind under _cluster", func(t *testing.T) {
		moved := renamed(t, rebuild(t, clean, map[string]func(string) string{example: replace(`(?m)^  namespace: default\n`, "")}), example, routeList+"/_cluster/example.yaml")
		c := read(t, moved)
		if st := c.state(routeList); st == offline.Complete {
			t.Error("HTTPRoute complete from a namespaced kind under _cluster")
		}
	})
	t.Run("overflow exclusions", func(t *testing.T) {
		c := read(t, rebuild(t, clean, nil, func(item map[string]any) {
			item["excluded"] = []any{map[string]any{"kind": "other", "reason": "ownership", "count": 3}}
		}))
		if got := c.complete("resources/"); len(got) != 0 {
			t.Errorf("complete resource kinds %v; want none", got)
		}
	})
	t.Run("denied proxy record with an empty ok inventory", func(t *testing.T) {
		deny := func(item map[string]any) {
			item["items"] = append(item["items"].([]any), map[string]any{"path": "proxies", "status": "denied", "reason": "403"})
		}
		c := read(t, rebuild(t, fixture(t, "writer/proxy-list-empty.tar.gz"), nil, deny))
		if st := c.state("proxies"); st != offline.Denied {
			t.Errorf("proxies: %q; want denied", st)
		}
	})
	t.Run("proxy replica outside the inventory's domain", func(t *testing.T) {
		bound := func(item map[string]any) {
			item["scope"].(map[string]any)["namespace"] = "default"
			item["proxyInventory"] = map[string]any{"status": "ok", "replicas": 0}
		}
		c := read(t, rebuild(t, clean, nil, bound))
		if st := c.state("proxies/default"); st != offline.Complete {
			t.Errorf("proxies/default: %q; want complete, the kgateway-system replica ignored", st)
		}
	})
	t.Run("clipped CRD annotations", func(t *testing.T) {
		c := read(t, rebuild(t, clean, map[string]func(string) string{kgwbundle.CRDsPath: replace(`"name":`, `"clippedAnnotations": ["a"], "name":`)}))
		if st := c.state(kgwbundle.CRDsPath); st != offline.NotCollected {
			t.Errorf("CRDs: %q; want not collected", st)
		}
	})
}
