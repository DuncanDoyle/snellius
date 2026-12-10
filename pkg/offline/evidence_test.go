package offline

import (
	"slices"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/internal/testutil"
	"github.com/DuncanDoyle/snellius/pkg/health"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// ctrlIn is a ready controller Deployment with current status in namespace ns.
func ctrlIn(ns string) *appsv1.Deployment {
	d := testutil.ControllerDeployment(ns, "kgateway", "cr.kgateway.dev/kgateway-dev/kgateway:v2.4.7", 1, 1)
	d.Generation, d.Status.ObservedGeneration, d.ResourceVersion = 1, 1, "10"
	return d
}

// recordedIn are a recorded exact 005 and controller 021 on ns's controller.
func recordedIn(ns string) []Recorded {
	ref := objects.Ref{Group: "apps", Kind: "Deployment", Namespace: ns, Name: "kgateway"}
	id := ns + ".kgateway"
	return []Recorded{
		{Install: id, Code: health.CodeControllerNotReady, Key: comparekey.Key(id, health.CodeControllerNotReady, comparekey.BranchControllerNotReady, ref, ""),
			Reason: comparekey.ReasonNotReady, Severity: health.SeverityError, Resource: &ref},
		{Install: id, Code: health.CodeRolloutStuck, Key: comparekey.Key(id, health.CodeRolloutStuck, comparekey.BranchRolloutController, ref, ""),
			Reason: comparekey.ReasonProgressDeadline, Severity: health.SeverityWarning, Resource: &ref},
	}
}

// installsIn is a plain input that declares an install in each namespace, with no observations.
func installsIn(nss ...string) Input {
	in := Input{Start: end.Add(-time.Minute), End: end}
	for _, ns := range nss {
		in.Installs = append(in.Installs, InstallScope{Namespace: ns, Deployment: "kgateway", Chosen: "flag"})
	}
	return in
}

// classesIn runs in and returns, per namespace, the classes of its recorded 005 and 021.
func classesIn(t *testing.T, in Input, nss ...string) (map[string][]DiffClass, *Result) {
	t.Helper()
	r, err := Run(t.Context(), in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]DiffClass{}
	for _, ns := range nss {
		for _, d := range Compare(recordedIn(ns), r) {
			out[ns] = append(out[ns], d.Class)
		}
	}
	return out, r
}

var (
	cleared   = []DiffClass{ClearedOffline, ClearedOffline}
	undecided = []DiffClass{UndecidedOffline, UndecidedOffline}
)

// wantClasses checks the outcomes of each namespace's recorded findings.
func wantClasses(t *testing.T, name string, got map[string][]DiffClass, want map[string][]DiffClass) {
	t.Helper()
	for ns, w := range want {
		if !slices.Equal(got[ns], w) {
			t.Errorf("%s: %s recorded 005 and 021 %v; want %v", name, ns, got[ns], w)
		}
	}
}

// Phase review finding 1: a plain Deployments list for A with a member from B blocks A and B,
// while a clean install in C decides (design §6.4.5).
func TestPlainListMembership(t *testing.T) {
	in := installsIn("a", "b", "c")
	in.Lists = []List{{ID: "deps-a", Kind: deploymentKind, Namespace: "a", State: Complete}}
	in.Observations = []Observation{
		{Object: toU(t, ctrlIn("a")), Source: "list a", List: "deps-a"},
		{Object: toU(t, ctrlIn("b")), Source: "list a", List: "deps-a"},
		{Object: toU(t, ctrlIn("b")), Source: "get b"},
		{Object: toU(t, ctrlIn("c")), Source: "get c"},
	}
	got, _ := classesIn(t, in, "a", "b", "c")
	wantClasses(t, "member from another namespace", got, map[string][]DiffClass{"a": undecided, "b": undecided, "c": cleared})
}

// A repeated list ID blocks the installs of every declaration, in either input order, even
// beside their own independent reads (design §6.4.5).
func TestRepeatedListIDBlocks(t *testing.T) {
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		in := installsIn("a", "b", "c")
		for _, ns := range order {
			in.Lists = append(in.Lists, List{ID: "deps", Kind: deploymentKind, Namespace: ns, State: Complete})
			in.Observations = append(in.Observations, Observation{Object: toU(t, ctrlIn(ns)), Source: "list " + ns, List: "deps"},
				Observation{Object: toU(t, ctrlIn(ns)), Source: "get " + ns})
		}
		in.Observations = append(in.Observations, Observation{Object: toU(t, ctrlIn("c")), Source: "get c"})
		got, _ := classesIn(t, in, "a", "b", "c")
		wantClasses(t, "repeated list ID, order "+strings.Join(order, ","), got, map[string][]DiffClass{"a": undecided, "b": undecided, "c": cleared})
	}
}

// Two installs: an unusable Deployment observation in A blocks only A and leaves A's list
// not complete; one that claims B's UID also blocks B (design §6.4.3).
func TestRejectionBlocksOnlyItsDomain(t *testing.T) {
	in := installsIn("a", "b")
	in.Lists = []List{{ID: "deps-a", Kind: deploymentKind, Namespace: "a", State: Complete}}
	in.Observations = []Observation{
		{Object: toU(t, ctrlIn("a")), Source: "list a", List: "deps-a"},
		{Object: toU(t, ctrlIn("b")), Source: "get b"},
		// A Deployment in A with no name: assembly cannot use it.
		{Object: &unstructured.Unstructured{Object: map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]any{"namespace": "a"}}}, Source: "get x"},
	}
	got, r := classesIn(t, in, "a", "b")
	wantClasses(t, "rejection in A", got, map[string][]DiffClass{"a": undecided, "b": cleared})
	if !slices.ContainsFunc(r.Coverage, func(n CoverageNote) bool { return n.Input == "deps-a" && strings.Contains(n.Reason, "not complete") }) {
		t.Errorf("coverage %+v; want A's list not complete", r.Coverage)
	}
	claim := &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"namespace": "z", "uid": string(ctrlIn("b").UID)}}}
	in.Observations = append(in.Observations, Observation{Object: claim, Source: "get y"})
	got, _ = classesIn(t, in, "a", "b")
	wantClasses(t, "rejection claiming B's UID", got, map[string][]DiffClass{"a": undecided, "b": undecided})
}

// Codex B.1 #2: an observation with kind Deployment but no apiVersion, name or UID in N is
// any kind there, never core/Deployment, so it blocks the ready controller read in N.
func TestUnreadableGroupIsAnyKind(t *testing.T) {
	in := installsIn("a")
	bare := &unstructured.Unstructured{Object: map[string]any{"kind": "Deployment", "metadata": map[string]any{"namespace": "a"}}}
	in.Observations = []Observation{{Object: toU(t, ctrlIn("a")), Source: "get a"}, {Object: bare, Source: "get bare"}}
	got, _ := classesIn(t, in, "a")
	wantClasses(t, "kind without apiVersion", got, map[string][]DiffClass{"a": undecided})
}

// Gate review P1: a ready controller whose only change is an apiVersion that is not apps/v1
// is not evidence, alone or beside a clean read, so 005 and 021 stay undecided.
func TestDeploymentAPIVersionMustBeServed(t *testing.T) {
	for _, av := range []string{"apps/", "apps/v2", "", "v1"} {
		bad := toU(t, ctrlIn("a"))
		bad.Object["apiVersion"] = av
		for name, obs := range map[string][]Observation{
			"alone":            {{Object: bad, Source: "get a"}},
			"beside clean get": {{Object: toU(t, ctrlIn("a")), Source: "get a"}, {Object: bad, Source: "get bad"}},
		} {
			in := installsIn("a")
			in.Observations = obs
			got, _ := classesIn(t, in, "a")
			wantClasses(t, "apiVersion "+av+" "+name, got, map[string][]DiffClass{"a": undecided})
		}
	}
}

// A Deployment conflict in another namespace leaves the install decided (design §6.4.3).
func TestConflictElsewhereStaysLocal(t *testing.T) {
	in := installsIn("a")
	x := testutil.ControllerDeployment("z", "x", "img", 1, 1)
	x.ResourceVersion = "1"
	x2 := x.DeepCopy()
	x2.ResourceVersion = "2"
	in.Observations = []Observation{{Object: toU(t, ctrlIn("a")), Source: "get a"}, {Object: toU(t, x), Source: "get x"}, {Object: toU(t, x2), Source: "get x again"}}
	got, r := classesIn(t, in, "a")
	wantClasses(t, "conflict in z", got, map[string][]DiffClass{"a": cleared})
	conflicted := func(n CoverageNote) bool {
		return n.Input == "Deployment z/x" && strings.HasPrefix(n.Reason, "conflicted")
	}
	if !slices.ContainsFunc(r.Coverage, conflicted) {
		t.Errorf("coverage %+v; want one note for the conflicted Deployment", r.Coverage)
	}
}
