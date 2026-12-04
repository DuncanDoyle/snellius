package health

import (
	"reflect"
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/types"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// offlineInput is w's input evaluated offline, with the controller identified when identified is set.
func offlineInput(t *testing.T, w *world, identified bool) Input {
	t.Helper()
	in := w.input(t)
	in.Offline = &Offline{Controllers: map[types.UID]objects.Ref{}}
	if identified {
		in.Offline.Controllers[w.ctrl.UID] = controllerRef(w.ctrl)
	}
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

// Offline, every branch but 005 reads could not check, including checks that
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
	if want := []string{"controller pods/not-ready"}; !slices.Equal(decided, want) {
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

// A check that reads another check's output sees the rewritten output (design §7.1).
func TestOfflineDependentSeesRewrittenOutput(t *testing.T) {
	w := currentWorld(2, 1)
	var seen []CheckOutput
	dep := funcCheck{name: "dependent", inputs: InputSet{Checks: []string{controllerCheck{}.Name()}}, run: func(ctx RunContext) ([]Finding, CheckResult) {
		o, _ := ctx.Output(controllerCheck{}.Name())
		seen = append(seen, o)
		return nil, CheckResult{Name: "dependent", OK: true}
	}}
	live := Evaluate(w.input(t), []Check{controllerCheck{}, dep}, Runtime{})
	if len(seen) != 1 || len(seen[0].Findings) != 1 || !has(live, CodeControllerNotReady, SeverityError, "") {
		t.Fatalf("live: the dependent saw %+v; want the 005", seen)
	}
	seen = nil
	off := Evaluate(offlineInput(t, w, false), []Check{controllerCheck{}, dep}, Runtime{})
	if len(seen) != 1 || len(seen[0].Findings) != 0 || seen[0].Result.OK || seen[0].Result.Unavailable != AvailNotCollected {
		t.Fatalf("offline: the dependent saw %+v; want could not check", seen)
	}
	if d, _ := checkResult(off, "dependent"); d.OK || d.Error != offlineNoRule {
		t.Errorf("a check without a matrix entry: %+v; want could not check", d)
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
	in.Offline.Controllers[w.ctrl.UID] = objects.Ref{Group: "apps", Kind: "Deployment", Namespace: "kgw", Name: "other"}
	r := Evaluate(in, []Check{controllerCheck{}}, Runtime{})
	if len(r.Offline.Assessed) != 0 || len(r.Findings) != 0 {
		t.Errorf("assessed %v, findings %+v; want could not check", r.Offline.Assessed, r.Findings)
	}
}

// A decide-now branch whose finding carries no matching comparison data is not assessed (review #4).
func TestOfflineUnattributedFindingWithdrawsTheBranch(t *testing.T) {
	w := currentWorld(2, 1)
	in := offlineInput(t, w, true)
	for name, cmp := range map[string]*CompareData{"no data": nil, "other key": {Key: "x", Reason: comparekey.ReasonNotReady}} {
		rep := &OfflineReport{}
		fs, cr := offlineRewrite(controllerCheck{}, in, []Finding{{Code: CodeControllerNotReady, Severity: SeverityError, Compare: cmp}},
			ok(controllerCheck{}.Name(), true, in.Now), rep)
		if len(rep.Assessed) != 0 || len(fs) != 0 || cr.OK || rep.Branches[0].Decided {
			t.Errorf("%s: assessed %v, findings %+v, result %+v; want could not check", name, rep.Assessed, fs, cr)
		}
	}
}
