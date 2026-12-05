package frombundle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/offline"
)

// longName is a valid 252-byte object name: name plus ".yaml" passes 255 bytes.
var longName = strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 60)

// longController is writer/clean with the controller renamed to longName in both copies
// and the scope, its install member at the shortened path the writer gives it.
func longController(t *testing.T) (archive []byte, installPath string) {
	t.Helper()
	rename := replace(`(\n\s+)name: kgateway\n(\s+)namespace: kgateway-system\n`, "${1}name: "+longName+"\n${2}namespace: kgateway-system\n")
	archive = rebuild(t, fixture(t, "writer/clean.tar.gz"), both(rename), func(item map[string]any) {
		item["scope"].(map[string]any)["installs"].([]any)[0].(map[string]any)["deployment"] = longName
	})
	installPath = "install/kgateway-system/" + shortened(longName)
	return renamed(t, archive, installCopy, installPath), installPath
}

// shortened is the writer's file name for a name whose ".yaml" file passes 255 bytes:
// the name cut, then "-" and 12 hex digits of its SHA-256 (kgwctl pkg/bundle File).
func shortened(name string) string {
	sum := sha256.Sum256([]byte(name))
	suffix := "-" + hex.EncodeToString(sum[:])[:12]
	return strings.TrimRight(name[:255-len(".yaml")-len(suffix)], ".-") + suffix + ".yaml"
}

// decidedAny reports whether any install's check decided.
func decidedAny(r *offline.Result, check string) bool {
	return slices.ContainsFunc(r.Installs, func(ir offline.InstallResult) bool { return slices.Contains(outcome(ir, check), decidedState) })
}

// Codex B.1 #1: a name the writer shortens. A successful GET at the shortened path is valid,
// and a denied GET there falls back to the complete workload list.
func TestShortenedInstallPath(t *testing.T) {
	if f := shortened(longName); len(longName) != 252 || len(f) != 255 {
		t.Fatalf("shortened %q (%d bytes) for a %d-byte name", f, len(f), len(longName))
	}
	archive, p := longController(t)
	for name, a := range map[string][]byte{
		"ok GET":     archive,
		"denied GET": rebuild(t, without(t, archive, p), nil, appendRecord(map[string]any{"path": p, "status": "denied", "reason": "403"})),
	} {
		in := input(t, a)
		for _, rej := range in.Rejections {
			if rej.Reason == noOutcome || rej.Source == p {
				t.Errorf("%s: rejection %+v; want none for the install read", name, rej)
			}
		}
		r, err := offline.Run(context.Background(), in, offline.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !decidedAny(r, "controller pods") || !decidedAny(r, "stuck rollouts") {
			t.Errorf("%s: installs %+v; want 005 and 021 decided (coverage %+v)", name, r.Installs, r.Coverage)
		}
	}
}

// Codex B.1 #3: a failed LIST followed by a committed retry still claims the retry's UIDs,
// so the install copy that shares one is conflicted; typed ok records that never
// committed are one rejection each.
func TestRetryUIDsAndUncommittedTypedRecords(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	failedList := map[string]any{"path": workloadCopy, "status": "failed", "reason": "500", "source": map[string]any{"operation": "list"}}
	_, r := outcomes(t, rebuild(t, clean, nil, insertBefore(workloadCopy, failedList)))
	if !slices.ContainsFunc(r.Coverage, func(n offline.CoverageNote) bool {
		return n.Input == "Deployment "+controllerRef.String() && strings.HasPrefix(n.Reason, "conflicted")
	}) {
		t.Errorf("coverage %+v; want the install copy conflicted by the retry's UID", r.Coverage)
	}
	typedOK := map[string]any{"path": routeList + "/default/example.yaml", "status": "ok", "size": 3, "contentType": "object"}
	_, r = outcomes(t, rebuild(t, clean, nil, appendRecord(typedOK), appendRecord(typedOK)))
	n := 0
	for _, c := range r.Coverage {
		if c.Input == routeList+"/default/example.yaml" { // every rejection of the path, not only the record ones
			n++
		}
	}
	if n != 2 {
		t.Errorf("two uncommitted typed ok records: %d rejections; want 2 (coverage %+v)", n, r.Coverage)
	}
}

// Codex B.1 #4: a rejected served.json gives no discovery, so no resources/ member is
// admitted; rejected CRD metadata is not described as usable.
func TestRejectedDiscoveryAndCRDs(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	drop := func(p string) map[string]any {
		return map[string]any{"path": p, "status": "dropped", "reason": "member limit", "contentType": "json"}
	}
	c := read(t, rebuild(t, clean, nil, appendRecord(drop("cluster/served.json")), appendRecord(drop("cluster/crds.json"))))
	if c.in.Discovery.Complete || len(c.in.Discovery.GroupVersions) != 0 {
		t.Errorf("discovery %+v; want none from a rejected served.json", c.in.Discovery)
	}
	if c.observed(routeRef) != 0 || c.observed(gatewayRef) != 0 {
		t.Error("resources/ members admitted without usable discovery")
	}
	if c.noted("cluster/crds.json", "usable") && !c.noted("cluster/crds.json", "not usable") {
		t.Errorf("coverage %+v; want rejected CRD metadata not described as usable", c.r.Coverage)
	}
}

// Codex B.1 #5: domains per the place table. A known resources/ member with no record keeps
// its kind and namespace; an unknown workloads file is anywhere; a Deployments LIST error at
// resources/apps/Deployment uses its source namespace.
func TestPlaceTableDomains(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	route := []byte("apiVersion: gateway.networking.k8s.io/v1\nkind: HTTPRoute\nmetadata:\n  name: extra\n  namespace: default\n")
	other := map[string]any{"path": "resources/apps/Deployment", "status": "failed", "reason": "500", "source": map[string]any{"operation": "list", "namespace": "other"}}
	for _, c := range []struct {
		name    string
		archive []byte
		want    offline.DiffClass
	}{
		{"unlisted HTTPRoute member", addMember(t, clean, routeList+"/default/extra.yaml", route), offline.ClearedOffline},
		// In another namespace than the controller's, so only the anywhere domain blocks it.
		{"unknown workloads file", withMember(t, clean, "workloads/default/configmaps.yaml", "object", []byte("kind: List\nitems: []\n")), offline.UndecidedOffline},
		{"Deployments LIST error in another source namespace", rebuild(t, clean, nil, appendRecord(other)), offline.ClearedOffline},
		// Round 2: content under a cluster-scoped place. Malformed metadata, or a kind with no
		// apiVersion, cannot be read as cluster scope or as the core group.
		{"Deployment with malformed metadata under install/_cluster", withMember(t, clean, "install/_cluster/x.yaml", "object",
			[]byte("apiVersion: apps/v1\nkind: Deployment\nmetadata: oops\n")), offline.UndecidedOffline},
		{"Deployment with no apiVersion under install/_cluster", withMember(t, clean, "install/_cluster/x.yaml", "object",
			[]byte("kind: Deployment\nmetadata:\n  name: x\n  namespace: kgateway-system\n")), offline.UndecidedOffline},
	} {
		if got, r := outcomes(t, c.archive); !slices.Equal(got, two(c.want)) {
			t.Errorf("%s: recorded 005 and 021 %v; want %s (coverage %+v)", c.name, got, c.want, r.Coverage)
		}
	}
}

// Codex B.1 #6: a missing install GET is a not collected list with its rejection; a failed
// cluster-wide Namespace LIST keeps the cluster Namespace list.
func TestExpectedInstallListAndNamespaceFailure(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	list := func(in offline.Input, id string) (offline.List, bool) {
		i := slices.IndexFunc(in.Lists, func(l offline.List) bool { return l.ID == id })
		if i < 0 {
			return offline.List{}, false
		}
		return in.Lists[i], true
	}
	in := input(t, without(t, clean, installCopy))
	if l, ok := list(in, installCopy); !ok || l.State != offline.NotCollected || l.Kind != (objects.GroupKind{Group: "apps", Kind: "Deployment"}) {
		t.Errorf("lists %+v; want %s not collected", in.Lists, installCopy)
	}
	withList := func(r offline.Rejection) bool {
		return r.Source == installCopy && slices.Equal(r.Lists, []string{installCopy})
	}
	if !slices.ContainsFunc(in.Rejections, withList) {
		t.Errorf("rejections %+v; want the missing GET with its list", in.Rejections)
	}
	in = input(t, rebuild(t, clean, nil, appendRecord(map[string]any{"path": "workloads/namespace.yaml", "status": "failed", "reason": "500", "source": map[string]any{"operation": "list"}})))
	if l, ok := list(in, "workloads/namespace.yaml"); !ok || l.State != offline.Failed || l.Kind != namespaceKind || l.Namespace != "" {
		t.Errorf("lists %+v; want a failed cluster-wide Namespace list", in.Lists)
	}
}
