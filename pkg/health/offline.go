package health

import (
	"cmp"
	"maps"
	"reflect"
	"slices"

	"k8s.io/apimachinery/pkg/types"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/pkg/install"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// Offline marks an evaluation over one offline capture (bundle library design §7);
// a nil Offline is a live run.
type Offline struct {
	// Controllers are the identified controller Deployments as captured (design §6.2), by UID.
	// The install's Deployment must be the captured copy (install.Captured.Same).
	Controllers map[types.UID]install.Captured
	// BuiltInProcess reports that the install's process source is process.Kube
	// (design §6.3). The engine sets it per install.
	BuiltInProcess bool
}

// CompareData is a finding's comparison key and reason token (bundle library design §8.1).
type CompareData struct {
	Key    string
	Reason string
}

// OfflineReport is what an offline Evaluate decided, per matrix branch.
type OfflineReport struct {
	// Assessed are the comparison keys of the subjects that decide-now branches assessed.
	Assessed []string
	// Branches are the outcomes of every check's branches, in run order.
	Branches []OfflineBranch
}

// OfflineBranch is one branch's offline outcome.
type OfflineBranch struct {
	Check, Branch string
	Codes         []string
	Decided       bool
	// Reason says why the branch could not check; generic text that names no object.
	Reason string
}

// Reasons a branch could not check offline; generic text that names no object.
const (
	offlineNoRule        = "no offline rule for this check"
	offlineNotDecided    = "not decided offline in this release"
	offlineNotIdentified = "controller Deployment not identified in the capture"
	offlineStaleStatus   = "controller Deployment status not current"
	offlineUnattributed  = "a finding carried no matching comparison data"
	offlineCustomProcess = "the install's process source is not the built-in one"
	offlineNotCaptured   = "the install's controller Deployment differs from the captured copy"
)

// offlineBranch is one branch of the offline matrix (design §7.2). A nil
// decide reads could not check; otherwise it returns the assessed subject or why not.
type offlineBranch struct {
	name   string
	codes  []string
	decide func(in Input) (objects.Ref, string)
}

// offlineEntry is one registered check's matrix entry; check is the built-in it applies to.
type offlineEntry struct {
	check    Check
	branches []offlineBranch
}

// cnc is a branch that could not check offline in this release.
func cnc(name string, codes ...string) offlineBranch { return offlineBranch{name: name, codes: codes} }

// offlineMatrix has an entry for every registered check, its branches named
// after the producing paths (design §7.2).
var offlineMatrix = func() map[string]offlineEntry {
	m := map[string]offlineEntry{}
	for _, e := range []offlineEntry{
		{cacheCheck{}, []offlineBranch{cnc("access", CodeSignalUnavailable)}},
		{kindsCheck{}, []offlineBranch{cnc("served", CodeSignalUnavailable)}},
		{scopeCheck{}, []offlineBranch{cnc("scope", CodeSignalUnavailable)}},
		{controllerCheck{}, []offlineBranch{{name: comparekey.BranchControllerNotReady, codes: []string{CodeControllerNotReady}, decide: decideController}}},
		{conditionsCheck{}, []offlineBranch{
			cnc("status", CodeConditionFalse, CodeRouteUnattached, CodeRefUnresolved, CodeRefNotPermitted, CodeRuleReplaced, CodeListenerConflicted),
			cnc("status-target", CodePolicyTargetNotFound), cnc("declared", CodeDelegatedNotAttached),
			cnc("computed-trigger", CodeDelegatedNotAttached), cnc("policy-target", CodePolicyTargetNotFound, CodeComputedDisagrees)}},
		{proxyCheck{}, []offlineBranch{cnc("proxy", CodeProxyNotReady), cnc("self-managed", CodeSelfManagedProxy)}},
		{xdsCheck{}, []offlineBranch{cnc("gauge", CodeXDSRejected), cnc("growth", CodeXDSRejected), cnc("restart-hold", CodeXDSRejected),
			cnc("unavailable", CodeSignalUnavailable)}},
		{unwatchedCheck{}, []offlineBranch{cnc("unwatched", CodeNamespaceNotWatched)}},
		{ambiguityCheck{}, []offlineBranch{cnc("ambiguous", CodeAmbiguousOwnership)}},
		{verifyCheck{}, []offlineBranch{cnc("mismatch", CodeScopeMismatch), cnc("unavailable", CodeSignalUnavailable)}},
		{backendCheck{}, []offlineBranch{cnc("backend", CodeConditionFalse)}},
		{restartsCheck{}, []offlineBranch{cnc("restarts", CodeProcessRestarting)}},
		{probesCheck{}, []offlineBranch{cnc("probes", CodeProbeFailing)}},
		{rolloutsCheck{}, []offlineBranch{{name: comparekey.BranchRolloutController, codes: []string{CodeRolloutStuck}, decide: decideRollout},
			cnc(comparekey.BranchRolloutProxy, CodeRolloutStuck)}},
		{skewCheck{}, []offlineBranch{cnc("skew", CodeVersionSkew)}},
		{proxyStatsCheck{proxyWarming}, []offlineBranch{cnc("warming", CodeProxyConfigWarming)}},
		{proxyStatsCheck{proxyDisconnected}, []offlineBranch{cnc("disconnected", CodeProxyDisconnected)}},
		{computedCheck{}, []offlineBranch{cnc("computed", CodeComputedDisagrees)}},
		{progressCheck{}, []offlineBranch{cnc("progress", CodeStatusNotProgressing)}},
		{endpointsCheck{}, []offlineBranch{cnc("endpoints", CodeBackendNoReadyEndpoints)}},
		{withheldCheck{}, []offlineBranch{cnc("withheld", CodeConfigWithheld), cnc("released", CodeConfigWithheld)}},
	} {
		m[e.check.Name()] = e
	}
	return m
}()

// decideController is 005's prerequisite: the install's controller Deployment is
// identified by UID and ref, and its status current; spec.replicas 0 decides from spec alone.
func decideController(in Input) (objects.Ref, string) {
	r, why := identifiedController(in)
	if why == "" && !scaledToZero(in.Install.Deployment) && !currentStatus(in) {
		return objects.Ref{}, offlineStaleStatus
	}
	return r, why
}

// decideRollout is the controller 021's prerequisite: identified, current status
// and the built-in process source. A stale deadline reason never decides.
func decideRollout(in Input) (objects.Ref, string) {
	r, why := identifiedController(in)
	switch {
	case why != "":
		return objects.Ref{}, why
	case !currentStatus(in):
		return objects.Ref{}, offlineStaleStatus
	case !in.Offline.BuiltInProcess:
		return objects.Ref{}, offlineCustomProcess
	}
	return r, ""
}

// identifiedController is the install's controller Deployment when it is
// identified by UID and ref (design §6.2) and is the captured copy, else why not.
func identifiedController(in Input) (objects.Ref, string) {
	d := in.Install.Deployment
	if d == nil || d.UID == "" || in.Offline == nil {
		return objects.Ref{}, offlineNotIdentified
	}
	c, ok := in.Offline.Controllers[d.UID]
	if !ok {
		return objects.Ref{}, offlineNotIdentified
	}
	// A detector may hand the checks another copy; only the captured one is evidence.
	if !c.Same(d) {
		return objects.Ref{}, offlineNotCaptured
	}
	return controllerRef(d), ""
}

// currentStatus reports whether the controller's status describes its current generation.
func currentStatus(in Input) bool {
	d := in.Install.Deployment
	return d.Generation > 0 && d.Status.ObservedGeneration == d.Generation
}

// offlineLookup is c's matrix entry. A check that only shares a built-in's name,
// with another concrete type, has none.
func offlineLookup(c Check) (offlineEntry, bool) {
	e, ok := offlineMatrix[c.Name()]
	if !ok || reflect.TypeOf(c) != reflect.TypeOf(e.check) || c.Name() != e.check.Name() {
		return offlineEntry{}, false
	}
	return e, true
}

// offlineDisabled builds c's result without running it when no branch of its entry
// decides now, or it has no entry (design §6.4.4); ok is false when c must run.
func offlineDisabled(c Check, in Input, rep *OfflineReport) (CheckResult, bool) {
	e, ok := offlineLookup(c)
	if ok && slices.ContainsFunc(e.branches, func(b offlineBranch) bool { return b.decide != nil }) {
		return CheckResult{}, false
	}
	why := offlineNoRule
	if !ok {
		rep.Branches = append(rep.Branches, OfflineBranch{Check: c.Name(), Reason: why})
	}
	for _, b := range e.branches {
		why = offlineNotDecided
		rep.Branches = append(rep.Branches, OfflineBranch{Check: c.Name(), Branch: b.name, Codes: slices.Clone(b.codes), Reason: why})
	}
	return couldNotCheck(c, CheckResult{Required: true}, in, why), true
}

// offlineRewrite keeps only the findings and OK result of c's decide-now branches
// whose prerequisites hold; the rest could not check (design §7.1). A decided
// branch with a finding it cannot attribute to its assessed key is withdrawn.
// It records each branch's outcome and assessed keys in rep.
func offlineRewrite(c Check, in Input, fs []Finding, cr CheckResult, rep *OfflineReport) ([]Finding, CheckResult) {
	e, ok := offlineLookup(c)
	if !ok {
		rep.Branches = append(rep.Branches, OfflineBranch{Check: c.Name(), Reason: offlineNoRule})
		return nil, couldNotCheck(c, cr, in, offlineNoRule)
	}
	outs := make([]OfflineBranch, len(e.branches))
	keys := make([]map[string]bool, len(e.branches)) // each decided branch's assessed keys
	for i, b := range e.branches {
		outs[i] = OfflineBranch{Check: c.Name(), Branch: b.name, Codes: slices.Clone(b.codes), Reason: offlineNotDecided}
		if b.decide == nil {
			continue
		}
		subj, why := b.decide(in)
		if outs[i].Reason = why; why != "" {
			continue
		}
		outs[i].Decided, keys[i] = true, map[string]bool{}
		for _, code := range b.codes {
			keys[i][comparekey.Key(in.Install.ID(), code, b.name, subj, "")] = true
		}
	}
	// Each finding counts for the branch that tagged it, never by code. A finding
	// without a known branch could come from any decided one, so it withdraws them all;
	// a decided branch's finding must have its code and an assessed key.
	for _, f := range fs {
		i := slices.IndexFunc(e.branches, func(b offlineBranch) bool { return b.name == f.branch })
		for j := range outs {
			if outs[j].Decided && (i < 0 || j == i && (!slices.Contains(e.branches[i].codes, f.Code) || f.Compare == nil || !keys[i][f.Compare.Key])) {
				outs[j].Decided, outs[j].Reason = false, offlineUnattributed
			}
		}
	}
	var kept []Finding
	why := ""
	for i := range outs {
		if !outs[i].Decided {
			why = cmp.Or(why, outs[i].Reason)
			continue
		}
		rep.Assessed = append(rep.Assessed, slices.Sorted(maps.Keys(keys[i]))...)
	}
	for _, f := range fs {
		if i := slices.IndexFunc(outs, func(o OfflineBranch) bool { return o.Decided && o.Branch == f.branch }); i >= 0 {
			kept = append(kept, f)
		}
	}
	rep.Branches = append(rep.Branches, outs...)
	if why != "" {
		return kept, couldNotCheck(c, cr, in, why)
	}
	return kept, cr
}

// couldNotCheck is c's result when a branch could not check offline: not OK, not collected.
func couldNotCheck(c Check, cr CheckResult, in Input, why string) CheckResult {
	return CheckResult{Name: c.Name(), Required: cr.Required, CollectedAt: in.Now, Error: why, Unavailable: AvailNotCollected}
}

// rollUpOffline is RollUp for an offline run: any result that is not OK makes
// the state unknown, decided errors included, and no offline install is healthy (design §7.1).
func rollUpOffline(fs []Finding, cs []CheckResult) State {
	for _, c := range cs {
		if !c.OK {
			return StateUnknown
		}
	}
	if s := RollUp(fs, cs); s != StateHealthy {
		return s
	}
	return StateUnknown
}
