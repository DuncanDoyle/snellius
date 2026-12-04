package offline

import (
	"context"
	"slices"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/internal/testutil"
	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/engine"
	"github.com/DuncanDoyle/snellius/pkg/health"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

var end = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// controller is a kgateway controller Deployment with current status.
func controller(desired, ready int32) *appsv1.Deployment {
	d := testutil.ControllerDeployment("kgw", "kgateway", "cr.kgateway.dev/kgateway-dev/kgateway:v2.4.7", desired, ready)
	d.Generation, d.Status.ObservedGeneration, d.ResourceVersion = 1, 1, "10"
	return d
}

func toU(t *testing.T, d *appsv1.Deployment) *unstructured.Unstructured {
	t.Helper()
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(d)
	if err != nil {
		t.Fatal(err)
	}
	u := &unstructured.Unstructured{Object: m}
	u.SetAPIVersion("apps/v1")
	u.SetKind("Deployment")
	return u
}

// plain is a plain input: d as an independent read, declared when declared.
func plain(t *testing.T, d *appsv1.Deployment, declared bool) Input {
	in := Input{Start: end.Add(-time.Minute), End: end, Observations: []Observation{{Object: toU(t, d), Source: "get"}}}
	if declared {
		in.Installs = []InstallScope{{Namespace: d.Namespace, Deployment: d.Name, Chosen: "flag"}}
	}
	return in
}

func run(t *testing.T, in Input) *Result {
	t.Helper()
	r, err := Run(context.Background(), in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Installs) != 1 {
		t.Fatalf("installs %+v; want one", r.Installs)
	}
	return r
}

// decided reports whether the 005 branch decided for the install.
func decided(r *Result) bool {
	return slices.ContainsFunc(r.Installs[0].Branches, func(b BranchOutcome) bool {
		return b.Branch == comparekey.BranchControllerNotReady && b.State == branchDecided
	})
}

func key005(d *appsv1.Deployment) string {
	return comparekey.Key(d.Namespace+"."+d.Name, health.CodeControllerNotReady, comparekey.BranchControllerNotReady,
		objects.Ref{Group: "apps", Kind: "Deployment", Namespace: d.Namespace, Name: d.Name}, "")
}

// Plain inputs (design §6.2, §10): a declared install with its controller
// Deployment from an independent read decides 005; an undeclared one cannot.
func TestPlainInputDecides005(t *testing.T) {
	d := controller(2, 1)
	r := run(t, plain(t, d, true))
	if !decided(r) || len(r.Installs[0].Findings) != 1 || r.Installs[0].Findings[0].Compare.Reason != comparekey.ReasonNotReady {
		t.Fatalf("declared: branches %+v findings %+v; want 005 not-ready decided", r.Installs[0].Branches, r.Installs[0].Findings)
	}
	// The decided error is published, yet the install is unknown: the other checks could not check.
	if r.Installs[0].State != health.StateUnknown || r.Convergence != "unknown" || !r.CapturedAt.Equal(end) {
		t.Errorf("state %s, convergence %q, captured %v", r.Installs[0].State, r.Convergence, r.CapturedAt)
	}
	r = run(t, plain(t, d, false))
	if decided(r) || len(r.Installs[0].Findings) != 0 || r.Installs[0].State != health.StateUnknown {
		t.Errorf("undeclared: %+v; want could not check and unknown", r.Installs[0])
	}
	if !slices.ContainsFunc(r.Coverage, func(n CoverageNote) bool { return n.Input == "install kgw.kgateway" }) {
		t.Errorf("undeclared: coverage %+v; want a note", r.Coverage)
	}
}

// A ready, current controller decides with no finding, and the install is unknown, never healthy.
func TestReadyControllerIsNeverHealthy(t *testing.T) {
	r := run(t, plain(t, controller(1, 1), true))
	if !decided(r) || len(r.Installs[0].Findings) != 0 || r.Installs[0].State != health.StateUnknown {
		t.Fatalf("%+v; want 005 decided, no finding, unknown", r.Installs[0])
	}
}

// Two reads of one Deployment that disagree conflict it; a Deployment only in
// an incomplete list is not identified; a complete list without it is no longer complete.
func TestDuplicatesAndConflicts(t *testing.T) {
	d := controller(1, 1)
	other := d.DeepCopy()
	other.ResourceVersion, other.Status.ReadyReplicas = "11", 0
	listed := func(state ListState, objs ...*unstructured.Unstructured) Input {
		in := plain(t, d, true)
		in.Observations = nil
		in.Lists = []List{{ID: "deps", Kind: deploymentKind, Namespace: d.Namespace, State: state}}
		for _, u := range objs {
			in.Observations = append(in.Observations, Observation{Object: u, Source: "list", List: "deps"})
		}
		return in
	}
	for _, c := range []struct {
		name    string
		in      Input
		decided bool
	}{
		{"same object twice", func() Input {
			in := listed(Complete, toU(t, d))
			in.Observations = append(in.Observations, Observation{Object: toU(t, d), Source: "get"})
			return in
		}(), true},
		{"copies differ", func() Input {
			in := listed(Complete, toU(t, d))
			in.Observations = append(in.Observations, Observation{Object: toU(t, other), Source: "get"})
			return in
		}(), false},
		{"only in an incomplete list", listed(Filtered, toU(t, d)), false},
		{"complete list lacks the read", func() Input {
			in := listed(Complete)
			in.Observations = append(in.Observations, Observation{Object: toU(t, d), Source: "get"})
			return in
		}(), false},
	} {
		if got := decided(run(t, c.in)); got != c.decided {
			t.Errorf("%s: decided %v; want %v", c.name, got, c.decided)
		}
	}
}

// Two Namespace reads with equal names and different labels conflict; equal ones are one object.
func TestEmptyIdentitiesMergeOnlyOnEqualContent(t *testing.T) {
	ns := func(labels map[string]string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		u.SetAPIVersion("v1")
		u.SetKind("Namespace")
		u.SetName("kgw")
		u.SetLabels(labels)
		return u
	}
	in := Input{End: end, Observations: []Observation{{Object: ns(map[string]string{"a": "1"})}, {Object: ns(map[string]string{"a": "1"})}}}
	a, err := assemble(in, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.conflicted) != 0 || len(a.snap.Namespaces) != 1 {
		t.Errorf("equal: conflicted %v, namespaces %d; want one object", a.conflicted, len(a.snap.Namespaces))
	}
	in.Observations[1].Object = ns(map[string]string{"a": "2"})
	if a, _ = assemble(in, nil, nil, nil, nil, nil); !a.conflicted[objects.Ref{Kind: "Namespace", Name: "kgw"}] {
		t.Errorf("different labels: conflicted %v; want the Namespace", a.conflicted)
	}
}

// Compare: exact keys, the four classes and legacy matching for 005 only (design §8.3).
func TestCompare(t *testing.T) {
	notReady := controller(2, 1)
	k := key005(notReady)
	res := &objects.Ref{Group: "apps", Kind: "Deployment", Namespace: "kgw", Name: "kgateway"}
	rNotReady, rReady := run(t, plain(t, notReady, true)), run(t, plain(t, controller(1, 1), true))
	rUndeclared := run(t, plain(t, notReady, false))
	exact := Recorded{Install: "kgw.kgateway", Code: health.CodeControllerNotReady, Key: k, Reason: comparekey.ReasonNotReady, Severity: health.SeverityError, Resource: res}
	legacy := Recorded{Install: "kgw.kgateway", Code: health.CodeControllerNotReady, Severity: health.SeverityError, Resource: res}
	other := Recorded{Install: "kgw.kgateway", Code: health.CodeRouteUnattached, Severity: health.SeverityWarning}
	class := func(ds []Difference) []DiffClass {
		var out []DiffClass
		for _, d := range ds {
			out = append(out, d.Class)
		}
		return out
	}
	for _, c := range []struct {
		name string
		rec  []Recorded
		r    *Result
		want []DiffClass
	}{
		{"same finding", []Recorded{exact}, rNotReady, nil},
		{"reason differs", []Recorded{func() Recorded { e := exact; e.Reason = comparekey.ReasonScaledToZero; return e }()}, rNotReady, []DiffClass{Changed}},
		{"cleared on its exact key", []Recorded{exact}, rReady, []DiffClass{ClearedOffline}},
		{"not assessed", []Recorded{exact}, rUndeclared, []DiffClass{UndecidedOffline}},
		{"legacy, same severity", []Recorded{legacy}, rNotReady, []DiffClass{UndecidedOffline}},
		{"legacy, severity differs", []Recorded{func() Recorded { l := legacy; l.Severity = health.SeverityWarning; return l }()}, rNotReady, []DiffClass{Changed}},
		{"legacy, now ready", []Recorded{legacy}, rReady, []DiffClass{ClearedOffline}},
		{"other code", []Recorded{other}, rReady, []DiffClass{UndecidedOffline}},
		{"ambiguous key", []Recorded{exact, exact}, rReady, []DiffClass{UndecidedOffline, UndecidedOffline}},
		{"new offline", nil, rNotReady, []DiffClass{NewOffline}},
	} {
		if got := class(Compare(c.rec, c.r)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v; want %v", c.name, got, c.want)
		}
	}
}

// A selected Deployment that fails the selector cannot lend its UID to an
// unselected one that passes it (review #1).
func TestUIDClaimedTwiceCouldNotCheck(t *testing.T) {
	a := controller(1, 1)
	a.Labels = nil // fails the controller selector
	b := testutil.ControllerDeployment("kgw", "b", "cr.kgateway.dev/kgateway-dev/kgateway:v2.4.7", 1, 1)
	b.UID, b.Generation, b.Status.ObservedGeneration, b.ResourceVersion = a.UID, 1, 1, "5"
	in := plain(t, a, true)
	in.Observations = append(in.Observations, Observation{Object: toU(t, b), Source: "get"})
	r, err := Run(context.Background(), in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Installs) != 1 || r.Installs[0].Install != "kgw.b" || decided(r) {
		t.Fatalf("installs %+v; want kgw.b, could not check", r.Installs)
	}
	rec := Recorded{Install: "kgw.b", Code: health.CodeControllerNotReady, Key: key005(b), Reason: comparekey.ReasonNotReady,
		Severity: health.SeverityError, Resource: &objects.Ref{Group: "apps", Kind: "Deployment", Namespace: "kgw", Name: "b"}}
	if got := Compare([]Recorded{rec}, r); len(got) != 1 || got[0].Class != UndecidedOffline {
		t.Errorf("recorded 005 %+v; want undecided offline", got)
	}
}

// A recorded key that contradicts its install, code or resource is undecided, never cleared (review #3).
func TestContradictoryRecordedKeyIsUndecided(t *testing.T) {
	d := controller(1, 1)
	r := run(t, plain(t, d, true))
	res := objects.Ref{Group: "apps", Kind: "Deployment", Namespace: "kgw", Name: "kgateway"}
	exact := Recorded{Install: "kgw.kgateway", Code: health.CodeControllerNotReady, Key: key005(d), Reason: comparekey.ReasonNotReady,
		Severity: health.SeverityError, Resource: &res}
	other := res
	other.Name = "other"
	for name, c := range map[string]struct {
		rec  func(Recorded) Recorded
		want DiffClass
	}{
		"exact":         {func(r Recorded) Recorded { return r }, ClearedOffline},
		"wrong code":    {func(r Recorded) Recorded { r.Code = health.CodeRolloutStuck; return r }, UndecidedOffline},
		"wrong install": {func(r Recorded) Recorded { r.Install = "kgw.other"; return r }, UndecidedOffline},
		"wrong subject": {func(r Recorded) Recorded { r.Resource = &other; return r }, UndecidedOffline},
		"meaning key": {func(r Recorded) Recorded {
			r.Key = comparekey.Key("kgw.kgateway", health.CodeControllerNotReady, comparekey.BranchControllerNotReady, res, "x")
			return r
		}, UndecidedOffline},
		"not a key": {func(r Recorded) Recorded { r.Key = "x"; return r }, UndecidedOffline},
	} {
		if got := Compare([]Recorded{c.rec(exact)}, r); len(got) != 1 || got[0].Class != c.want {
			t.Errorf("%s: %+v; want %s", name, got, c.want)
		}
	}
}

// On plain inputs, a list member assembly cannot decode leaves the list not complete (review #6).
func TestUndecodableMemberInvalidatesList(t *testing.T) {
	d := controller(1, 1)
	bad := toU(t, testutil.ControllerDeployment("kgw", "bad", "img", 1, 1))
	bad.Object["spec"] = map[string]any{"replicas": "many"}
	in := plain(t, d, true)
	in.Observations = []Observation{{Object: toU(t, d), List: "deps"}, {Object: bad, List: "deps"}}
	in.Lists = []List{{ID: "deps", Kind: deploymentKind, Namespace: "kgw", State: Complete}}
	r := run(t, in)
	if decided(r) {
		t.Error("005 decided from a list with an undecodable member")
	}
	if !slices.ContainsFunc(r.Coverage, func(n CoverageNote) bool { return n.Input == "deps" }) {
		t.Errorf("coverage %+v; want a note for the list", r.Coverage)
	}
}

// The offline engine's clock and Now are both stopped at the capture end (design §6.1).
func TestFixedClockAtCaptureEnd(t *testing.T) {
	cfg, _, err := config(plain(t, controller(1, 1), true), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Clock.Now().Equal(end) || !cfg.Now().Equal(end) {
		t.Errorf("clock %v, now %v; want %v", cfg.Clock.Now(), cfg.Now(), end)
	}
}

// Two Deployments of a complete list that share a UID leave the list not
// complete: its kind is not readable and the result says why (step 3 re-review #2).
func TestSharedUIDInvalidatesList(t *testing.T) {
	a := controller(1, 1)
	b := testutil.ControllerDeployment("kgw", "b", "cr.kgateway.dev/kgateway-dev/kgateway:v2.4.7", 1, 1)
	b.UID, b.ResourceVersion = a.UID, "7"
	in := plain(t, a, true)
	in.Observations = []Observation{{Object: toU(t, a), List: "deps"}, {Object: toU(t, b), List: "deps"}}
	in.Lists = []List{{ID: "deps", Kind: deploymentKind, State: Complete}}
	cfg, asm, err := config(in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if asm.snap.Access[cache.DeploymentsGVR].OK {
		t.Error("Deployments readable from a list whose members share a UID")
	}
	r := result(in, engine.New(cfg).Compute(), asm)
	if !slices.ContainsFunc(r.Coverage, func(n CoverageNote) bool { return n.Input == "deps" }) {
		t.Errorf("coverage %+v; want a note for the list", r.Coverage)
	}
}

// The selected Deployment's own ref and UID match, but another object claims
// the same UID: could not check (step 3 re-review, #1 P3).
func TestOwnUIDClaimedElsewhereCouldNotCheck(t *testing.T) {
	a := controller(1, 1)
	c := toU(t, controller(1, 1))
	c.SetName("c")
	c.SetLabels(nil) // fails every selector
	in := plain(t, a, true)
	in.Observations = append(in.Observations, Observation{Object: c, Source: "get"})
	if decided(run(t, in)) {
		t.Error("005 decided for a Deployment whose UID another object claims")
	}
}
