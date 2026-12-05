package offline

import (
	"encoding/json"
	"math"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/internal/testutil"
	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/extension"
	"github.com/DuncanDoyle/snellius/pkg/health"
	"github.com/DuncanDoyle/snellius/pkg/install"
	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/process"
)

// stuck is a ready controller past its progress deadline at generation gen.
func stuck(gen, observed int64) *appsv1.Deployment {
	d := controller(1, 1)
	d.Generation, d.Status.ObservedGeneration = gen, observed
	d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
	return d
}

var ctrlRef = objects.Ref{Group: "apps", Kind: "Deployment", Namespace: "kgw", Name: "kgateway"}

func key021(ref objects.Ref) string {
	return comparekey.Key("kgw.kgateway", health.CodeRolloutStuck, comparekey.BranchRolloutController, ref, "")
}

// branchState is the state of the install's branch named check/branch.
func branchState(r *Result, check, branch string) string {
	i := slices.IndexFunc(r.Installs[0].Branches, func(b BranchOutcome) bool { return b.Check == check && b.Branch == branch })
	if i < 0 {
		return ""
	}
	return r.Installs[0].Branches[i].State
}

func has021(r *Result) bool {
	return slices.ContainsFunc(r.Installs[0].Findings, func(f health.Finding) bool {
		return f.Code == health.CodeRolloutStuck && f.Compare != nil && f.Compare.Key == key021(ctrlRef)
	})
}

// Plain inputs (design §6.2, §10): a declared install whose controller comes
// from an independent read or a complete list decides 005 and 021; an undeclared one cannot.
func TestPlainInputDecides005And021(t *testing.T) {
	d := stuck(1, 1)
	listed := plain(t, d, true)
	listed.Observations = []Observation{{Object: toU(t, d), Source: "list", List: "deps"}}
	listed.Lists = []List{{ID: "deps", Kind: deploymentKind, Namespace: d.Namespace, State: Complete}}
	for name, in := range map[string]Input{"independent read": plain(t, d, true), "complete list": listed} {
		r := run(t, in)
		if !decided(r) || branchState(r, "stuck rollouts", comparekey.BranchRolloutController) != branchDecided || !has021(r) {
			t.Errorf("%s: branches %+v findings %+v; want 005 and 021 decided", name, r.Installs[0].Branches, r.Installs[0].Findings)
		}
		if got := branchState(r, "stuck rollouts", comparekey.BranchRolloutProxy); got != branchCouldNotCheck {
			t.Errorf("%s: proxy 021 %q; want could not check", name, got)
		}
	}
	r := run(t, plain(t, d, false))
	if decided(r) || branchState(r, "stuck rollouts", comparekey.BranchRolloutController) != branchCouldNotCheck || len(r.Installs[0].Findings) != 0 {
		t.Errorf("undeclared: %+v; want could not check", r.Installs[0])
	}
}

// noRollouts is a pack's process source that reports no rollout.
type noRollouts struct{}

func (noRollouts) Controller(install.Resolved, *cache.Snapshot) process.Set { return process.Set{} }

func (noRollouts) Proxies(install.Resolved, objects.Ref, *cache.Snapshot) process.Set {
	return process.Set{}
}

// A pack with its own process source: the controller 021 could not check and a
// recorded 021 stays undecided, while 005 still decides (design §6.3).
func TestCustomProcessSourceCouldNotCheck021(t *testing.T) {
	in := plain(t, stuck(1, 1), true)
	r, err := Run(t.Context(), in, Options{Registry: extension.New(extension.WithProcessSource(noRollouts{}))})
	if err != nil {
		t.Fatal(err)
	}
	if !decided(r) || branchState(r, "stuck rollouts", comparekey.BranchRolloutController) != branchCouldNotCheck {
		t.Errorf("branches %+v; want 005 decided and 021 could not check", r.Installs[0].Branches)
	}
	rec := Recorded{Install: "kgw.kgateway", Code: health.CodeRolloutStuck, Key: key021(ctrlRef), Reason: comparekey.ReasonProgressDeadline,
		Severity: health.SeverityWarning, Resource: &ctrlRef}
	if got := Compare([]Recorded{rec}, r); len(got) != 1 || got[0].Class != UndecidedOffline {
		t.Errorf("recorded 021: %+v; want undecided offline", got)
	}
}

// copying is the upstream detector, but the install's Deployment is an edited copy.
type copying struct {
	install.UpstreamDetector
	edit func(*appsv1.Deployment)
}

func (copying) Name() string { return "copying" }

func (c copying) Detect(d *appsv1.Deployment) (install.Install, bool) {
	in, ok := c.UpstreamDetector.Detect(d)
	in.Deployment = d.DeepCopy()
	c.edit(in.Deployment)
	return in, ok
}

// A detector's copy of the controller is not evidence: 005 and 021 decide only
// on the captured copy, so an edited one reads could not check (step 5 review P1).
func TestDetectorCopyIsNotEvidence(t *testing.T) {
	rec := Recorded{Install: "kgw.kgateway", Code: health.CodeRolloutStuck, Key: key021(ctrlRef), Reason: comparekey.ReasonProgressDeadline,
		Severity: health.SeverityWarning, Resource: &ctrlRef}
	for _, c := range []struct {
		name     string
		captured *appsv1.Deployment
		edit     func(*appsv1.Deployment)
		decides  bool
	}{
		{"unchanged copy", stuck(1, 1), func(*appsv1.Deployment) {}, true},
		{"deadline dropped", stuck(1, 1), func(d *appsv1.Deployment) { d.Status.Conditions = nil }, false},
		{"stale capture, observed bumped", stuck(2, 1), func(d *appsv1.Deployment) { d.Status.ObservedGeneration = 2 }, false},
	} {
		reg := extension.New(extension.WithDetectors(copying{edit: c.edit}))
		r, err := Run(t.Context(), plain(t, c.captured, true), Options{Registry: reg})
		if err != nil {
			t.Fatal(err)
		}
		st := branchState(r, "stuck rollouts", comparekey.BranchRolloutController)
		if decided(r) != c.decides || (st == branchDecided) != c.decides || has021(r) != c.decides {
			t.Errorf("%s: 005 decided %v, 021 %q, findings %+v; want decided %v", c.name, decided(r), st, r.Installs[0].Findings, c.decides)
		}
		got := Compare([]Recorded{rec}, r)
		if c.decides != (len(got) == 0) || !c.decides && got[0].Class != UndecidedOffline {
			t.Errorf("%s: recorded 021 %+v; want no difference when decided, else undecided", c.name, got)
		}
	}
}

// An independent read and a filtered-list copy with one UID and resourceVersion are one
// object only when their raw objects are exactly equal. Any other difference conflicts,
// and 005 and 021 could not check, even though assembly keeps the list copy, which here
// is ready and current (step 5 re-reviews P1).
func TestSameVersionOtherContentConflicts(t *testing.T) {
	recs := []Recorded{
		{Install: "kgw.kgateway", Code: health.CodeControllerNotReady, Key: key005(controller(1, 1)), Reason: comparekey.ReasonNotReady, Severity: health.SeverityError, Resource: &ctrlRef},
		{Install: "kgw.kgateway", Code: health.CodeRolloutStuck, Key: key021(ctrlRef), Reason: comparekey.ReasonProgressDeadline, Severity: health.SeverityWarning, Resource: &ctrlRef},
	}
	cond := func(msg string) []appsv1.DeploymentCondition {
		return []appsv1.DeploymentCondition{{Type: appsv1.DeploymentAvailable, Status: corev1.ConditionTrue, Message: msg}}
	}
	for _, c := range []struct {
		name    string
		read    func(d *appsv1.Deployment)        // edits the independent read
		raw     func(read, listed map[string]any) // edits both raw objects, after conversion
		decides bool
	}{
		{"exactly equal", func(*appsv1.Deployment) {}, nil, true},
		{"status", func(d *appsv1.Deployment) {
			d.Status.ReadyReplicas, d.Status.Conditions = 0, stuck(1, 1).Status.Conditions
		}, nil, false},
		{"labels: only the list copy matches the selector", func(d *appsv1.Deployment) { d.Labels = nil }, nil, false},
		{"annotations", func(d *appsv1.Deployment) { d.Annotations = map[string]string{"note": "x"} }, nil, false},
		{"generation", func(d *appsv1.Deployment) { d.Generation = 2 }, nil, false},
		{"spec", func(d *appsv1.Deployment) { d.Spec.MinReadySeconds = 5 }, nil, false},
		{"condition message", func(d *appsv1.Deployment) { d.Status.Conditions = cond("redacted") }, nil, false},
		{"managedFields", func(d *appsv1.Deployment) {
			d.ManagedFields = []metav1.ManagedFieldsEntry{{Manager: "other-writer", Operation: metav1.ManagedFieldsOperationUpdate}}
		}, nil, false},
		{"invalid independent copy (managedFields: {})", func(*appsv1.Deployment) {}, func(read, _ map[string]any) {
			read["metadata"].(map[string]any)["managedFields"] = map[string]any{}
		}, false},
		{"empty versus null conditions", func(*appsv1.Deployment) {}, func(read, listed map[string]any) {
			read["status"].(map[string]any)["conditions"] = []any{}
			listed["status"].(map[string]any)["conditions"] = nil
		}, false},
		// -0 reads back as 0, so the list copy is not a fixed point: unusable, and its UID conflicts.
		{"0 versus -0 in managedFields", func(*appsv1.Deployment) {}, func(read, listed map[string]any) {
			entry := func(v float64) []any {
				return []any{map[string]any{"manager": "w", "operation": "Update", "fieldsType": "FieldsV1", "fieldsV1": map[string]any{"f:x": v}}}
			}
			read["metadata"].(map[string]any)["managedFields"] = entry(0)
			listed["metadata"].(map[string]any)["managedFields"] = entry(math.Copysign(0, -1))
		}, false},
		// The Codex r7 case: a fractional json.Number reads back as another value, so the
		// list copy is unusable; the qualifying read is stale. Could not check.
		{"json.Number 1000000000000000100.0 versus stale int64", func(*appsv1.Deployment) {}, func(read, listed map[string]any) {
			read["metadata"].(map[string]any)["generation"] = int64(1000000000000000128)
			listed["metadata"].(map[string]any)["generation"] = int64(1000000000000000128)
			read["status"].(map[string]any)["observedGeneration"] = int64(1000000000000000100)
			listed["status"].(map[string]any)["observedGeneration"] = json.Number("1000000000000000100.0")
		}, false},
		// A nil map and nil both read back as null: one object, decided on the shared evidence.
		{"map(nil) versus nil conditions", func(*appsv1.Deployment) {}, func(read, listed map[string]any) {
			read["status"].(map[string]any)["conditions"] = map[string]any(nil)
			listed["status"].(map[string]any)["conditions"] = nil
		}, true},
		// float64 and int64 of one JSON number read back as the same int64, which is
		// stale like the independent read: could not check.
		{"float64 versus int64 observedGeneration", func(*appsv1.Deployment) {}, func(read, listed map[string]any) {
			read["metadata"].(map[string]any)["generation"] = int64(1000000000000000128)
			listed["metadata"].(map[string]any)["generation"] = int64(1000000000000000128)
			read["status"].(map[string]any)["observedGeneration"] = int64(1000000000000000100)
			listed["status"].(map[string]any)["observedGeneration"] = float64(1000000000000000100)
		}, false},
	} {
		listed := controller(1, 1)
		read := listed.DeepCopy()
		c.read(read)
		if c.name == "condition message" {
			listed.Status.Conditions = cond("original")
		}
		in := plain(t, read, true)
		in.Observations = append(in.Observations, Observation{Object: toU(t, listed), Source: "list", List: "deps"})
		if c.raw != nil {
			c.raw(in.Observations[0].Object.Object, in.Observations[1].Object.Object)
		}
		in.Lists = []List{{ID: "deps", Kind: deploymentKind, Namespace: read.Namespace, State: Filtered}}
		r, err := Run(t.Context(), in, Options{})
		if err != nil {
			t.Fatal(err)
		}
		// Each row's result shape: the label-only row detects no install, because the kept
		// qualifying read lacks the selector label; every other row has exactly one.
		if want := map[bool]int{true: 0, false: 1}[c.name == "labels: only the list copy matches the selector"]; len(r.Installs) != want {
			t.Errorf("%s: installs %+v; want %d", c.name, r.Installs, want)
			continue
		}
		if len(r.Installs) == 0 {
			for _, d := range Compare(recs, r) {
				if d.Class != UndecidedOffline {
					t.Errorf("%s: recorded %s: %s; want undecided", c.name, d.Recorded.Code, d.Class)
				}
			}
			continue
		}
		st := branchState(r, "stuck rollouts", comparekey.BranchRolloutController)
		if decided(r) != c.decides || (st == branchDecided) != c.decides {
			t.Errorf("%s: 005 decided %v, 021 %q; want decided %v", c.name, decided(r), st, c.decides)
		}
		if c.name == "float64 versus int64 observedGeneration" { // one object, read as stale
			for _, b := range r.Installs[0].Branches {
				if b.Branch == comparekey.BranchControllerNotReady && b.Reason != "controller Deployment status not current" {
					t.Errorf("%s: 005 reason %q; want stale status", c.name, b.Reason)
				}
			}
		}
		want := UndecidedOffline
		if c.decides {
			want = ClearedOffline // ready, current and no deadline
		}
		ds := Compare(recs, r)
		if len(ds) != len(recs) {
			t.Errorf("%s: differences %+v; want one per recorded entry", c.name, ds)
		}
		for _, d := range ds {
			if d.Class != want {
				t.Errorf("%s: recorded %s: %s; want %s", c.name, d.Recorded.Code, d.Class, want)
			}
		}
	}
}

// An unusable observation that carries a valid copy's UID conflicts it: a copy whose
// metadata.name is a number, or one that does not round-trip through JSON (step 5 re-reviews r5, r6).
func TestDroppedObservationUIDConflicts(t *testing.T) {
	recs := []Recorded{
		{Install: "kgw.kgateway", Code: health.CodeControllerNotReady, Key: key005(controller(1, 1)), Reason: comparekey.ReasonNotReady, Severity: health.SeverityError, Resource: &ctrlRef},
		{Install: "kgw.kgateway", Code: health.CodeRolloutStuck, Key: key021(ctrlRef), Reason: comparekey.ReasonProgressDeadline, Severity: health.SeverityWarning, Resource: &ctrlRef},
	}
	for name, edit := range map[string]func(map[string]any){
		"numeric name":   func(o map[string]any) { o["metadata"].(map[string]any)["name"] = int64(7) },
		"not JSON (NaN)": func(o map[string]any) { o["spec"].(map[string]any)["x"] = math.NaN() },
	} {
		in := plain(t, controller(1, 1), true)
		bad := in.Observations[0].Object.DeepCopy()
		edit(bad.Object)
		in.Observations = append(in.Observations, Observation{Object: bad, Source: "get"})
		r := run(t, in)
		if decided(r) || branchState(r, "stuck rollouts", comparekey.BranchRolloutController) != branchCouldNotCheck {
			t.Errorf("%s: branches %+v; want 005 and 021 could not check", name, r.Installs[0].Branches)
		}
		ds := Compare(recs, r)
		if len(ds) != len(recs) || ds[0].Class != UndecidedOffline || ds[1].Class != UndecidedOffline {
			t.Errorf("%s: recorded: %+v; want both undecided offline", name, ds)
		}
	}
}

// A Deployment copy that does not survive raw → typed → raw is unusable at normalization,
// even when every copy is the same: it is not in the snapshot and not identified.
func TestInvalidDeploymentCopyIsUnusable(t *testing.T) {
	in := plain(t, controller(1, 1), true)
	in.Observations[0].Object.Object["metadata"].(map[string]any)["managedFields"] = map[string]any{}
	in.Observations = append(in.Observations, Observation{Object: in.Observations[0].Object.DeepCopy(), Source: "get"})
	_, asm, err := config(in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(asm.snap.Deployments) != 0 || len(asm.controllers) != 0 {
		t.Errorf("deployments %v, controllers %v; want neither", asm.snap.Deployments, asm.controllers)
	}
}

// A value the typed form would change makes the observation unusable: an int32 field
// holding 4294967297 would read as 1 (Q8 review P1 3).
func TestTypedNarrowingIsUnusable(t *testing.T) {
	recs := []Recorded{
		{Install: "kgw.kgateway", Code: health.CodeControllerNotReady, Key: key005(controller(1, 1)), Reason: comparekey.ReasonNotReady, Severity: health.SeverityError, Resource: &ctrlRef},
		{Install: "kgw.kgateway", Code: health.CodeRolloutStuck, Key: key021(ctrlRef), Reason: comparekey.ReasonProgressDeadline, Severity: health.SeverityWarning, Resource: &ctrlRef},
	}
	in := plain(t, controller(1, 1), true)
	in.Observations[0].Object.Object["spec"].(map[string]any)["replicas"] = int64(4294967297)
	r, err := Run(t.Context(), in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Installs) != 0 {
		t.Errorf("installs %+v; want none: the only copy is unusable", r.Installs)
	}
	for _, d := range Compare(recs, r) {
		if d.Class != UndecidedOffline {
			t.Errorf("recorded %s: %s; want undecided", d.Recorded.Code, d.Class)
		}
	}
}

// A recorded 021 clears only on its exact key: current status, no deadline and
// an identified Deployment. Stale status, a contradictory key or a Gateway stay undecided.
func TestCompare021(t *testing.T) {
	exact := Recorded{Install: "kgw.kgateway", Code: health.CodeRolloutStuck, Key: key021(ctrlRef), Reason: comparekey.ReasonProgressDeadline,
		Severity: health.SeverityWarning, Resource: &ctrlRef}
	legacy := exact
	legacy.Key, legacy.Reason = "", ""
	gw := objects.Ref{Group: "gateway.networking.k8s.io", Kind: "Gateway", Namespace: "kgw", Name: "kgateway"}
	onGateway := legacy
	onGateway.Resource = &gw
	other := ctrlRef
	other.Name = "other"
	// The assessed key with a resource it contradicts: only the resource check keeps it undecided.
	contradictory, onGatewayKeyed := exact, exact
	contradictory.Resource, onGatewayKeyed.Resource = &other, &gw
	rStuck, rClean := run(t, plain(t, stuck(1, 1), true)), run(t, plain(t, controller(1, 1), true))
	rStale := run(t, plain(t, stuck(2, 1), true))
	for _, c := range []struct {
		name string
		rec  Recorded
		r    *Result
		want []DiffClass
	}{
		{"same finding", exact, rStuck, nil},
		{"cleared on its exact key", exact, rClean, []DiffClass{ClearedOffline}},
		{"stale status", exact, rStale, []DiffClass{UndecidedOffline}},
		{"key on another Deployment's record", contradictory, rClean, []DiffClass{UndecidedOffline}},
		{"key on a Gateway's record", onGatewayKeyed, rClean, []DiffClass{UndecidedOffline}},
		{"legacy, same severity", legacy, rStuck, []DiffClass{UndecidedOffline}},
		{"legacy, now clean", legacy, rClean, []DiffClass{ClearedOffline}},
		{"legacy on a Gateway", onGateway, rClean, []DiffClass{UndecidedOffline}},
	} {
		var got []DiffClass
		for _, d := range Compare([]Recorded{c.rec}, c.r) {
			got = append(got, d.Class)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v; want %v", c.name, got, c.want)
		}
	}
	if has021(rStale) || branchState(rStale, "stuck rollouts", comparekey.BranchRolloutController) != branchCouldNotCheck {
		t.Errorf("stale status: %+v; want could not check and no 021", rStale.Installs[0])
	}
}

// The kept copy is chosen after list invalidation: a complete list that a conflicting
// sibling invalidates no longer qualifies, so every step reads the independent read (Q8 review P2).
func TestKeptCopyChosenAfterInvalidation(t *testing.T) {
	d := controller(1, 1)
	b := testutil.ControllerDeployment("kgw", "b", "cr.kgateway.dev/kgateway-dev/kgateway:v2.4.7", 1, 1)
	b.ResourceVersion = "7"
	b2 := b.DeepCopy()
	b2.ResourceVersion = "8" // two different copies of b conflict it
	in := plain(t, d, true)
	in.Observations = append(in.Observations,
		Observation{Object: toU(t, d), Source: "list", List: "deps"},
		Observation{Object: toU(t, b), Source: "list", List: "deps"},
		Observation{Object: toU(t, b2), Source: "get"})
	in.Lists = []List{{ID: "deps", Kind: deploymentKind, Namespace: "kgw", State: Complete}}
	_, asm, err := config(in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The conflicted sibling also makes the namespace's Deployment evidence incomplete (rule 4).
	if k := asm.kept[ctrlRef]; k.List != "" || len(asm.controllers) != 0 {
		t.Errorf("kept from list %q, controllers %v; want the independent read, not identified", k.List, asm.controllers)
	}
}

// Design §6.2 rule 4 on plain input: a conflicted or unusable Deployment in the namespace
// leaves a healthy controller there undecided (Q8 review r4).
func TestDeploymentEvidenceGate(t *testing.T) {
	recs := []Recorded{
		{Install: "kgw.kgateway", Code: health.CodeControllerNotReady, Key: key005(controller(1, 1)), Reason: comparekey.ReasonNotReady, Severity: health.SeverityError, Resource: &ctrlRef},
		{Install: "kgw.kgateway", Code: health.CodeRolloutStuck, Key: key021(ctrlRef), Reason: comparekey.ReasonProgressDeadline, Severity: health.SeverityWarning, Resource: &ctrlRef},
	}
	other := func(rv string) *unstructured.Unstructured {
		b := testutil.ControllerDeployment("kgw", "b", "cr.kgateway.dev/kgateway-dev/kgateway:v2.4.7", 1, 1)
		b.ResourceVersion = rv
		return toU(t, b)
	}
	redacted := other("9")
	redacted.Object["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)["automountServiceAccountToken"] = "[redacted]"
	// A kind that cannot be read, in a known namespace, with no UID that matches anything.
	unreadable := other("10")
	unreadable.Object["kind"] = int64(7)
	unreadable.SetUID("unrelated")
	for name, extra := range map[string][]Observation{
		"second controller with a resourceVersion disagreement": {{Object: other("7"), Source: "get"}, {Object: other("8"), Source: "get"}},
		"ordinary Deployment that fails typed conversion":       {{Object: redacted, Source: "get"}},
		"observation with an unreadable kind":                   {{Object: unreadable, Source: "get"}},
	} {
		in := plain(t, controller(1, 1), true)
		in.Observations = append(in.Observations, extra...)
		r, err := Run(t.Context(), in, Options{})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(r.Installs, func(ir InstallResult) bool { return ir.Install == "kgw.kgateway" })
		if i < 0 {
			t.Fatalf("%s: installs %+v; want kgw.kgateway", name, r.Installs)
		}
		for _, b := range r.Installs[i].Branches {
			if (b.Branch == comparekey.BranchControllerNotReady || b.Check == "stuck rollouts") && b.State == branchDecided {
				t.Errorf("%s: %s/%s decided; want could not check", name, b.Check, b.Branch)
			}
		}
		for _, d := range Compare(recs, r) {
			if d.Class != UndecidedOffline {
				t.Errorf("%s: recorded %s: %s; want undecided", name, d.Recorded.Code, d.Class)
			}
		}
		// Changed in B.1: the note names the blocked install, not the whole capture (design §6.4.3).
		if !slices.ContainsFunc(r.Coverage, func(n CoverageNote) bool { return n.Input == "install kgw.kgateway" }) {
			t.Errorf("%s: coverage %+v; want the install's evidence note", name, r.Coverage)
		}
	}
}

// Codex q8 r6 #2: an unreadable item tied to a namespaced Deployments list, with neither a
// namespace nor a UID of its own, still leaves a healthy independent read undecided.
func TestUnreadableListItemBlocks(t *testing.T) {
	recs := []Recorded{
		{Install: "kgw.kgateway", Code: health.CodeControllerNotReady, Key: key005(controller(1, 1)), Reason: comparekey.ReasonNotReady, Severity: health.SeverityError, Resource: &ctrlRef},
		{Install: "kgw.kgateway", Code: health.CodeRolloutStuck, Key: key021(ctrlRef), Reason: comparekey.ReasonProgressDeadline, Severity: health.SeverityWarning, Resource: &ctrlRef},
	}
	in := plain(t, controller(1, 1), true)
	item := &unstructured.Unstructured{Object: map[string]any{"kind": int64(7), "metadata": map[string]any{"name": "x"}}}
	in.Observations = append(in.Observations, Observation{Object: item, Source: "list", List: "deps"})
	in.Lists = []List{{ID: "deps", Kind: deploymentKind, Namespace: "kgw", State: Complete}}
	r := run(t, in)
	if decided(r) || branchState(r, "stuck rollouts", comparekey.BranchRolloutController) == branchDecided {
		t.Errorf("branches %+v; want 005 and 021 could not check", r.Installs[0].Branches)
	}
	for _, d := range Compare(recs, r) {
		if d.Class != UndecidedOffline {
			t.Errorf("recorded %s: %s; want undecided", d.Recorded.Code, d.Class)
		}
	}
}
