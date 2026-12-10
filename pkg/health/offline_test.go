package health

import (
	"reflect"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/pkg/install"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// offlineInput is w's input evaluated offline, with the controller identified when identified is set.
func offlineInput(t *testing.T, w *world, identified bool) Input {
	t.Helper()
	in := w.input(t)
	in.Offline = &Offline{Controllers: map[types.UID]install.Captured{}, BuiltInProcess: true}
	if identified {
		in.Offline.Controllers[w.ctrl.UID] = install.NewCaptured(w.ctrl.DeepCopy())
	}
	return in
}

// key021 is the controller 021 comparison key of w's controller.
func key021(w *world) string {
	return comparekey.Key("kgw.kgateway", CodeRolloutStuck, comparekey.BranchRolloutController, controllerRef(w.ctrl), "")
}

// pastDeadline is a Progressing condition past its progress deadline.
var pastDeadline = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}

// rolloutInput is w offline with the process data process.Kube reads, as the engine gives it.
func rolloutInput(t *testing.T, w *world) Input {
	t.Helper()
	in := processInput(t, w)
	in.Offline = offlineInput(t, w, true).Offline
	return in
}

// key005 is the 005 comparison key of w's controller.
func key005(w *world) string {
	return comparekey.Key("kgw.kgateway", CodeControllerNotReady, comparekey.BranchControllerNotReady, controllerRef(w.ctrl), "")
}

// currentWorld is healthyWorld whose controller status describes its current generation.
func currentWorld(desired, ready int32) *world {
	w := healthyWorld()
	w.ctrl.Spec.Replicas, w.ctrl.Status.ReadyReplicas = &desired, ready
	w.ctrl.Generation, w.ctrl.Status.ObservedGeneration = 1, 1
	return w
}

func checkResult(r Report, name string) (CheckResult, bool) {
	for _, c := range r.Checks {
		if c.Name == name {
			return c, true
		}
	}
	return CheckResult{}, false
}

// Every registered check has a matrix entry for its exact type, every branch
// names its codes, and every code is in some branch (design §7.1).
func TestOfflineMatrixCoversEveryCheck(t *testing.T) {
	names := map[string]bool{}
	for _, c := range Upstream() {
		names[c.Name()] = true
		e, ok := offlineMatrix[c.Name()]
		if !ok || reflect.TypeOf(e.check) != reflect.TypeOf(c) {
			t.Errorf("check %q has no offline matrix entry", c.Name())
			continue
		}
		if len(e.branches) == 0 {
			t.Errorf("check %q has no branches", c.Name())
		}
		for _, b := range e.branches {
			if b.name == "" || len(b.codes) == 0 {
				t.Errorf("check %q has a branch without a name or codes: %+v", c.Name(), b)
			}
		}
	}
	for name := range offlineMatrix {
		if !names[name] {
			t.Errorf("matrix entry %q is not a registered check", name)
		}
	}
	codes := map[string]bool{}
	for _, e := range offlineMatrix {
		for _, b := range e.branches {
			for _, c := range b.codes {
				codes[c] = true
			}
		}
	}
	for name, code := range codeConstants(t) {
		if !codes[code] {
			t.Errorf("code %s (%s) has no offline matrix entry", code, name)
		}
	}
	// Each producer's branches and codes, as its source raises them.
	want := map[string]map[string][]string{
		"cluster access":           {"access": {CodeSignalUnavailable}},
		"served kinds":             {"served": {CodeSignalUnavailable}},
		"controller scope":         {"scope": {CodeSignalUnavailable}},
		"controller pods":          {"not-ready": {CodeControllerNotReady}},
		"resource status":          {"status": {CodeConditionFalse, CodeRouteUnattached, CodeRefUnresolved, CodeRefNotPermitted, CodeRuleReplaced, CodeListenerConflicted}, "status-target": {CodePolicyTargetNotFound}, "declared": {CodeDelegatedNotAttached}, "computed-trigger": {CodeDelegatedNotAttached}, "policy-target": {CodePolicyTargetNotFound, CodeComputedDisagrees}},
		"gateway proxies":          {"proxy": {CodeProxyNotReady}, "self-managed": {CodeSelfManagedProxy}},
		"xDS rejects":              {"gauge": {CodeXDSRejected}, "growth": {CodeXDSRejected}, "restart-hold": {CodeXDSRejected}, "unavailable": {CodeSignalUnavailable}},
		"watched namespaces":       {"unwatched": {CodeNamespaceNotWatched}},
		"gateway ownership":        {"ambiguous": {CodeAmbiguousOwnership}},
		"scope matches controller": {"mismatch": {CodeScopeMismatch}, "unavailable": {CodeSignalUnavailable}},
		"backend status":           {"backend": {CodeConditionFalse}},
		"process restarts":         {"restarts": {CodeProcessRestarting}},
		"probe failures":           {"probes": {CodeProbeFailing}},
		"stuck rollouts":           {"controller": {CodeRolloutStuck}, "proxy": {CodeRolloutStuck}},
		"version skew":             {"skew": {CodeVersionSkew}},
		"proxy config warming":     {"warming": {CodeProxyConfigWarming}},
		"proxy connection":         {"disconnected": {CodeProxyDisconnected}},
		"computed views":           {"computed": {CodeComputedDisagrees}},
		"status progress":          {"progress": {CodeStatusNotProgressing}},
		"backend endpoints":        {"endpoints": {CodeBackendNoReadyEndpoints}},
		"withheld config":          {"withheld": {CodeConfigWithheld}, "released": {CodeConfigWithheld}},
	}
	got := map[string]map[string][]string{}
	for name, e := range offlineMatrix {
		got[name] = map[string][]string{}
		for _, b := range e.branches {
			got[name][b.name] = b.codes
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("matrix branches and codes per producer:\n got %v\nwant %v", got, want)
	}
}

// Offline, every branch but 005 and the controller 021 reads could not check, including checks that
// return OK with no findings live (design §7.1, §13.2).
func TestOfflineEveryOtherBranchCouldNotCheck(t *testing.T) {
	w := currentWorld(1, 1)
	live := Evaluate(w.input(t), Upstream(), w.runtime(Runtime{}))
	for _, name := range []string{backendCheck{}.Name(), progressCheck{}.Name()} {
		if c, _ := checkResult(live, name); !c.OK {
			t.Fatalf("live %q: %+v; want OK", name, c)
		}
	}
	off := Evaluate(offlineInput(t, w, true), Upstream(), w.runtime(Runtime{}))
	for _, c := range off.Checks {
		if c.Name == (controllerCheck{}).Name() {
			if !c.OK {
				t.Errorf("005 with an identified, current, ready controller: %+v; want OK", c)
			}
			continue
		}
		if c.OK || c.Unavailable != AvailNotCollected || c.Error == "" {
			t.Errorf("offline %q: %+v; want could not check", c.Name, c)
		}
	}
	if len(off.Findings) != 0 {
		t.Errorf("offline findings %+v; want none", off.Findings)
	}
	if off.State != StateUnknown {
		t.Errorf("offline state %s; want unknown", off.State)
	}
	var decided []string
	for _, b := range off.Offline.Branches {
		if b.Decided {
			decided = append(decided, b.Check+"/"+b.Branch)
		}
	}
	if want := []string{"controller pods/not-ready", "stuck rollouts/controller"}; !slices.Equal(decided, want) {
		t.Errorf("decided branches %v; want %v", decided, want)
	}
	if live.Offline != nil {
		t.Error("a live report must carry no offline outcome")
	}
}

// 005 decides only for an identified controller with current status; spec.replicas 0 decides from spec alone (design §7.2).
func TestOfflineControllerNotReady(t *testing.T) {
	key := key005
	for _, c := range []struct {
		name       string
		w          func() *world
		identified bool
		decided    bool
		reason     string // the 005 finding's reason token; "" for none
	}{
		{"not ready, current", func() *world { return currentWorld(2, 1) }, true, true, comparekey.ReasonNotReady},
		{"ready, current", func() *world { return currentWorld(1, 1) }, true, true, ""},
		{"stale status shows ready", func() *world {
			w := currentWorld(1, 1)
			w.ctrl.Generation = 2
			return w
		}, true, false, ""},
		{"generation 0", func() *world {
			w := currentWorld(1, 1)
			w.ctrl.Generation, w.ctrl.Status.ObservedGeneration = 0, 0
			return w
		}, true, false, ""},
		{"scaled to 0 with stale status", func() *world {
			w := currentWorld(0, 1)
			w.ctrl.Generation = 3
			return w
		}, true, true, comparekey.ReasonScaledToZero},
		{"not identified", func() *world { return currentWorld(2, 1) }, false, false, ""},
	} {
		w := c.w()
		r := Evaluate(offlineInput(t, w, c.identified), []Check{controllerCheck{}}, Runtime{})
		cr, _ := checkResult(r, controllerCheck{}.Name())
		assessed := slices.Contains(r.Offline.Assessed, key(w))
		if assessed != c.decided || cr.OK != c.decided {
			t.Errorf("%s: assessed %v, result %+v; want decided %v", c.name, assessed, cr, c.decided)
		}
		var reasons []string
		for _, f := range r.Findings {
			if f.Compare == nil || f.Compare.Key != key(w) {
				t.Errorf("%s: finding %+v without its comparison key", c.name, f)
				continue
			}
			reasons = append(reasons, f.Compare.Reason)
		}
		var want []string
		if c.reason != "" {
			want = []string{c.reason}
		}
		if !slices.Equal(reasons, want) {
			t.Errorf("%s: reasons %v; want %v", c.name, reasons, want)
		}
		if !c.decided && r.State != StateUnknown {
			t.Errorf("%s: state %s; want unknown", c.name, r.State)
		}
	}
}

// withEntry adds a test-only matrix entry for c, with one branch that runs but never decides
// when eligible, else one that could not check; it is removed when the test ends.
func withEntry(t *testing.T, c funcCheck, eligible bool) {
	t.Helper()
	b := cnc("test", CodeConditionFalse)
	if eligible {
		b.decide = func(Input) (objects.Ref, string) { return objects.Ref{}, offlineNotDecided }
	}
	offlineMatrix[c.name] = offlineEntry{check: funcCheck{name: c.name}, branches: []offlineBranch{b}}
	t.Cleanup(func() { delete(offlineMatrix, c.name) })
}

// A check that reads another check's output sees the rewritten output (design §7.1).
// The dependent has a test-only entry: without a decide-now branch it would not run offline.
func TestOfflineDependentSeesRewrittenOutput(t *testing.T) {
	w := currentWorld(2, 1)
	var seen []CheckOutput
	dep := funcCheck{name: "dependent", inputs: InputSet{Checks: []string{controllerCheck{}.Name()}}, run: func(ctx RunContext) ([]Finding, CheckResult) {
		o, _ := ctx.Output(controllerCheck{}.Name())
		seen = append(seen, o)
		return nil, CheckResult{Name: "dependent", OK: true}
	}}
	withEntry(t, dep, true)
	live := Evaluate(w.input(t), []Check{controllerCheck{}, dep}, Runtime{})
	if len(seen) != 1 || len(seen[0].Findings) != 1 || !has(live, CodeControllerNotReady, SeverityError, "") {
		t.Fatalf("live: the dependent saw %+v; want the 005", seen)
	}
	seen = nil
	off := Evaluate(offlineInput(t, w, false), []Check{controllerCheck{}, dep}, Runtime{})
	if len(seen) != 1 || len(seen[0].Findings) != 0 || seen[0].Result.OK || seen[0].Result.Unavailable != AvailNotCollected {
		t.Fatalf("offline: the dependent saw %+v; want could not check", seen)
	}
	if d, _ := checkResult(off, "dependent"); d.OK || d.Error != offlineNotDecided {
		t.Errorf("the dependent: %+v; want could not check", d)
	}
}

// Offline, a check with no decide-now branch, or no entry, is not run: an eligible
// dependent reads its built could-not-check output, and roll-up counts it (design §6.4.4).
func TestOfflineDisabledChecksDoNotRun(t *testing.T) {
	w := currentWorld(1, 1)
	var ran []string
	body := func(name string) func(RunContext) ([]Finding, CheckResult) {
		return func(RunContext) ([]Finding, CheckResult) {
			ran = append(ran, name)
			return nil, CheckResult{Name: name, OK: true}
		}
	}
	disabled := funcCheck{name: "disabled", run: body("disabled")}
	unlisted := funcCheck{name: "unlisted", run: body("unlisted")}
	var seen []CheckOutput
	dep := funcCheck{name: "dependent", inputs: InputSet{Checks: []string{"disabled", "unlisted"}}, run: func(ctx RunContext) ([]Finding, CheckResult) {
		for _, n := range []string{"disabled", "unlisted"} {
			o, _ := ctx.Output(n)
			seen = append(seen, o)
		}
		return nil, CheckResult{Name: "dependent", OK: true}
	}}
	withEntry(t, disabled, false)
	withEntry(t, dep, true)
	r := Evaluate(offlineInput(t, w, true), []Check{disabled, unlisted, dep}, Runtime{})
	if len(ran) != 0 {
		t.Errorf("ran %v; want no disabled body run", ran)
	}
	want := []CheckOutput{
		{Result: CheckResult{Name: "disabled", Required: true, CollectedAt: w.input(t).Now, Error: offlineNotDecided, Unavailable: AvailNotCollected}},
		{Result: CheckResult{Name: "unlisted", Required: true, CollectedAt: w.input(t).Now, Error: offlineNoRule, Unavailable: AvailNotCollected}},
	}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("the dependent saw %+v; want %+v", seen, want)
	}
	if r.State != StateUnknown {
		t.Errorf("state %s; want unknown", r.State)
	}
	var branches []string
	for _, b := range r.Offline.Branches {
		branches = append(branches, b.Check+"/"+b.Branch+": "+b.Reason)
	}
	if want := []string{"disabled/test: " + offlineNotDecided, "unlisted/: " + offlineNoRule, "dependent/test: " + offlineNotDecided}; !slices.Equal(branches, want) {
		t.Errorf("branches %v; want %v", branches, want)
	}
}

// A check that only shares a built-in check's name gets no decide-now rule.
func TestOfflineSameNameCheckCouldNotCheck(t *testing.T) {
	w := currentWorld(1, 1)
	impostor := funcCheck{name: controllerCheck{}.Name()}
	r := Evaluate(offlineInput(t, w, true), []Check{impostor}, Runtime{})
	if c, _ := checkResult(r, impostor.name); c.OK || len(r.Offline.Assessed) > 0 {
		t.Errorf("same-name check: %+v, assessed %v; want could not check", c, r.Offline.Assessed)
	}
}

// Offline roll-up: a could-not-check result makes the install unknown, decided errors included; no offline install is healthy.
func TestOfflineRollUp(t *testing.T) {
	ok := CheckResult{Name: "a", OK: true, Required: true}
	cnc := CheckResult{Name: "b", Unavailable: AvailNotCollected, Error: "x"}
	warn := []Finding{{Code: "X", Severity: SeverityWarning}}
	errf := []Finding{{Code: "X", Severity: SeverityError}}
	for _, c := range []struct {
		fs   []Finding
		cs   []CheckResult
		want State
	}{
		{nil, []CheckResult{ok}, StateUnknown},
		{nil, []CheckResult{ok, cnc}, StateUnknown},
		{warn, []CheckResult{ok, cnc}, StateUnknown},
		{warn, []CheckResult{ok}, StateWarning},
		{errf, []CheckResult{ok, cnc}, StateUnknown},
		{errf, []CheckResult{ok}, StateError},
	} {
		if got := rollUpOffline(c.fs, c.cs); got != c.want {
			t.Errorf("rollUpOffline(%v, %v) = %s; want %s", c.fs, c.cs, got, c.want)
		}
	}
	if RollUp(nil, []CheckResult{ok, cnc}) != StateHealthy {
		t.Error("live roll-up must keep ignoring not-available results")
	}
}

// The identification binds a UID to its Deployment: the same UID on another ref does not decide.
func TestOfflineControllerBoundToRef(t *testing.T) {
	w := currentWorld(2, 1)
	in := offlineInput(t, w, false)
	other := w.ctrl.DeepCopy()
	other.Name = "other"
	in.Offline.Controllers[w.ctrl.UID] = install.NewCaptured(other)
	r := Evaluate(in, []Check{controllerCheck{}}, Runtime{})
	if len(r.Offline.Assessed) != 0 || len(r.Findings) != 0 {
		t.Errorf("assessed %v, findings %+v; want could not check", r.Offline.Assessed, r.Findings)
	}
}

// The checks' Deployment must be the captured copy: a different resourceVersion,
// generation, replica count or status reads could not check for 005 and 021 (step 5 review P1).
func TestOfflineControllerMustBeTheCapturedCopy(t *testing.T) {
	for name, edit := range map[string]func(d *appsv1.Deployment){
		"same":                func(*appsv1.Deployment) {},
		"resourceVersion":     func(d *appsv1.Deployment) { d.ResourceVersion = "other" },
		"generation":          func(d *appsv1.Deployment) { d.Generation = 2 }, // the status stays equal
		"replicas":            func(d *appsv1.Deployment) { n := int32(5); d.Spec.Replicas = &n },
		"deadline dropped":    func(d *appsv1.Deployment) { d.Status.Conditions = nil },
		"observed generation": func(d *appsv1.Deployment) { d.Status.ObservedGeneration = 0 },
	} {
		w := currentWorld(1, 1)
		w.ctrl.Status.Conditions = pastDeadline
		in := rolloutInput(t, w)
		captured := w.ctrl.DeepCopy()
		edit(captured)
		in.Offline.Controllers[w.ctrl.UID] = install.NewCaptured(captured)
		r := Evaluate(in, []Check{controllerCheck{}, rolloutsCheck{}}, Runtime{})
		want := 0
		if name == "same" {
			want = 2 // the 005 and the 021 keys
		}
		if len(r.Offline.Assessed) != want || r.Offline.Branches[0].Decided != (want > 0) || r.Offline.Branches[1].Decided != (want > 0) {
			t.Errorf("%s: assessed %v, branches %+v; want %d keys", name, r.Offline.Assessed, r.Offline.Branches, want)
		}
	}
}

// A decide-now branch whose finding carries no matching comparison data is not assessed (review #4).
func TestOfflineUnattributedFindingWithdrawsTheBranch(t *testing.T) {
	w := currentWorld(2, 1)
	in := offlineInput(t, w, true)
	for name, cmp := range map[string]*CompareData{"no data": nil, "other key": {Key: "x", Reason: comparekey.ReasonNotReady}} {
		rep := &OfflineReport{}
		fs, cr := offlineRewrite(controllerCheck{}, in, []Finding{{Code: CodeControllerNotReady, Severity: SeverityError, Compare: cmp, branch: comparekey.BranchControllerNotReady}},
			ok(controllerCheck{}.Name(), true, in.Now), rep)
		if len(rep.Assessed) != 0 || len(fs) != 0 || cr.OK || rep.Branches[0].Decided {
			t.Errorf("%s: assessed %v, findings %+v, result %+v; want could not check", name, rep.Assessed, fs, cr)
		}
	}
}

// A finding tagged with the decided branch but another code, or with no branch
// at all, withholds the assessment (step 3 re-review #1).
func TestOfflineMislabelledFindingWithdrawsTheBranch(t *testing.T) {
	w := currentWorld(2, 1)
	in := offlineInput(t, w, true)
	good := CompareData{Key: key005(w), Reason: comparekey.ReasonNotReady}
	for name, f := range map[string]Finding{
		"other code": {Code: "KGWUI-999", Severity: SeverityError, Compare: &good, branch: comparekey.BranchControllerNotReady},
		"no branch":  {Code: CodeControllerNotReady, Severity: SeverityError, Compare: &good},
	} {
		rep := &OfflineReport{}
		fs, cr := offlineRewrite(controllerCheck{}, in, []Finding{f}, ok(controllerCheck{}.Name(), true, in.Now), rep)
		if len(rep.Assessed) != 0 || len(fs) != 0 || cr.OK {
			t.Errorf("%s: assessed %v, findings %+v, result %+v; want could not check", name, rep.Assessed, fs, cr)
		}
	}
}

// Findings count for the branch that produced them, not by code: a could-not-check
// branch's finding with the same code leaves the decided branch alone (step 3 re-review #3).
func TestOfflineBranchesSharingACode(t *testing.T) {
	const name, code = "synthetic", "KGWUI-900"
	subj := objects.Ref{Group: "apps", Kind: "Deployment", Namespace: "kgw", Name: "c"}
	synthetic := funcCheck{name: name}
	offlineMatrix[name] = offlineEntry{check: synthetic, branches: []offlineBranch{
		{name: "decides", codes: []string{code}, decide: func(Input) (objects.Ref, string) { return subj, "" }},
		cnc("cannot", code),
	}}
	t.Cleanup(func() { delete(offlineMatrix, name) })
	in := offlineInput(t, currentWorld(1, 1), false)
	k := comparekey.Key(in.Install.ID(), code, "decides", subj, "")
	decided := Finding{Code: code, Severity: SeverityWarning, Compare: &CompareData{Key: k}, branch: "decides"}
	other := Finding{Code: code, Severity: SeverityWarning, branch: "cannot"}
	rep := &OfflineReport{}
	fs, _ := offlineRewrite(synthetic, in, []Finding{decided, other}, CheckResult{Name: name, OK: true}, rep)
	if !slices.Equal(rep.Assessed, []string{k}) || len(fs) != 1 || fs[0].branch != "decides" {
		t.Errorf("assessed %v, kept %+v; want the decided branch and its finding only", rep.Assessed, fs)
	}
	if got := []bool{rep.Branches[0].Decided, rep.Branches[1].Decided}; !slices.Equal(got, []bool{true, false}) {
		t.Errorf("decided %v; want [true false]", got)
	}
}

// The controller 021 decides only for an identified controller with current
// status and the built-in process source; the deadline needs a ready replica (design §7.2, §13.2).
func TestOfflineRolloutController(t *testing.T) {
	for _, c := range []struct {
		name          string
		ready         int32
		gen, observed int64
		identified    bool
		builtIn       bool
		decided       bool
		finding       bool
	}{
		{"deadline, one ready, current", 1, 1, 1, true, true, true, true},
		{"old deadline on stale status", 1, 2, 1, true, true, false, false},
		{"generation 0", 1, 0, 0, true, true, false, false},
		{"zero ready", 0, 1, 1, true, true, true, false},
		{"custom process source", 1, 1, 1, true, false, false, false},
		{"not identified", 1, 1, 1, false, true, false, false},
	} {
		w := currentWorld(2, c.ready)
		w.ctrl.Generation, w.ctrl.Status.ObservedGeneration, w.ctrl.Status.Conditions = c.gen, c.observed, pastDeadline
		in := rolloutInput(t, w)
		in.Offline.BuiltInProcess = c.builtIn
		if !c.identified {
			clear(in.Offline.Controllers)
		}
		r := Evaluate(in, []Check{rolloutsCheck{}}, Runtime{})
		if got := slices.Contains(r.Offline.Assessed, key021(w)); got != c.decided || r.Offline.Branches[0].Decided != c.decided {
			t.Errorf("%s: assessed %v, branches %+v; want decided %v", c.name, r.Offline.Assessed, r.Offline.Branches, c.decided)
		}
		var keys []string
		for _, f := range r.Findings {
			if f.Compare != nil && f.Compare.Reason == comparekey.ReasonProgressDeadline {
				keys = append(keys, f.Compare.Key)
			}
		}
		if want := []string{key021(w)}; c.finding != slices.Equal(keys, want) || !c.finding && len(r.Findings) > 0 {
			t.Errorf("%s: findings %+v; want a 021 finding %v", c.name, r.Findings, c.finding)
		}
	}
}

// A proxy 021 neither withdraws nor joins the controller assessment: it is dropped as could not check.
func TestOfflineProxyRolloutLeavesControllerAlone(t *testing.T) {
	w := currentWorld(2, 1)
	w.ctrl.Status.Conditions = pastDeadline
	withProxy(w, 1, 1).Status.Conditions = pastDeadline
	in := rolloutInput(t, w)
	if live := Evaluate(processInput(t, w), []Check{rolloutsCheck{}}, Runtime{}); len(live.Findings) != 2 {
		t.Fatalf("live: %+v; want the controller and the proxy 021", live.Findings)
	}
	r := Evaluate(in, []Check{rolloutsCheck{}}, Runtime{})
	if len(r.Findings) != 1 || r.Findings[0].Resource.Kind != "Deployment" || !slices.Equal(r.Offline.Assessed, []string{key021(w)}) {
		t.Errorf("findings %+v, assessed %v; want the controller 021 only", r.Findings, r.Offline.Assessed)
	}
	if got := []bool{r.Offline.Branches[0].Decided, r.Offline.Branches[1].Decided}; !slices.Equal(got, []bool{true, false}) {
		t.Errorf("decided %v; want [true false]", got)
	}
	if c, _ := checkResult(r, rolloutsCheckName); c.OK {
		t.Errorf("result %+v; want could not check for the proxy branch", c)
	}
}
