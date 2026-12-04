package health

import (
	"encoding/json"
	"reflect"
	"slices"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// Offline marks an evaluation over one offline capture (bundle library design §7);
// a nil Offline is a live run.
type Offline struct {
	// Controllers are the UIDs of the identified controller Deployments (design §6.2).
	Controllers map[types.UID]bool
}

// CompareData is a finding's comparison key and reason token (bundle library design §8.1).
type CompareData struct {
	Key    string
	Reason string
}

// CompareKey is the comparison key of one assessed subject: install, code,
// branch, subject and meaning key, written as a JSON array.
func CompareKey(install, code, branch string, subject objects.Ref, meaning string) string {
	b, _ := json.Marshal([]string{install, code, branch, subject.Group, subject.Kind, subject.Namespace, subject.Name, meaning}) // strings always marshal
	return string(b)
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

// Branch tokens and reason tokens of the decide-now branches (design §8.1).
const (
	BranchControllerNotReady = "not-ready"
	ReasonScaledToZero       = "scaled-to-zero"
	ReasonNotReady           = "not-ready"
)

// Reasons a branch could not check offline; generic text that names no object.
const (
	offlineNoRule        = "no offline rule for this check"
	offlineNotDecided    = "not decided offline in this release"
	offlineNotIdentified = "controller Deployment not identified in the capture"
	offlineStaleStatus   = "controller Deployment status not current"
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

// offlineMatrix has an entry for every registered check (design §7.2).
var offlineMatrix = func() map[string]offlineEntry {
	m := map[string]offlineEntry{}
	for _, e := range []offlineEntry{
		{cacheCheck{}, []offlineBranch{cnc("access", CodeSignalUnavailable)}},
		{kindsCheck{}, []offlineBranch{cnc("served", CodeSignalUnavailable)}},
		{scopeCheck{}, []offlineBranch{cnc("scope", CodeSignalUnavailable)}},
		{controllerCheck{}, []offlineBranch{{name: BranchControllerNotReady, codes: []string{CodeControllerNotReady}, decide: decideController}}},
		{conditionsCheck{}, []offlineBranch{cnc("status", CodeConditionFalse, CodeRouteUnattached, CodeRefUnresolved, CodeRefNotPermitted,
			CodeRuleReplaced, CodePolicyTargetNotFound, CodeListenerConflicted), cnc("declared", CodeDelegatedNotAttached)}},
		{proxyCheck{}, []offlineBranch{cnc("proxy", CodeProxyNotReady, CodeSelfManagedProxy)}},
		{xdsCheck{}, []offlineBranch{cnc("gauge", CodeXDSRejected), cnc("growth", CodeXDSRejected), cnc("restart-hold", CodeXDSRejected),
			cnc("unavailable", CodeSignalUnavailable)}},
		{unwatchedCheck{}, []offlineBranch{cnc("unwatched", CodeNamespaceNotWatched)}},
		{ambiguityCheck{}, []offlineBranch{cnc("ambiguous", CodeAmbiguousOwnership)}},
		{verifyCheck{}, []offlineBranch{cnc("mismatch", CodeScopeMismatch, CodeSignalUnavailable)}},
		{backendCheck{}, []offlineBranch{cnc("backend", CodeConditionFalse)}},
		{restartsCheck{}, []offlineBranch{cnc("restarts", CodeProcessRestarting)}},
		{probesCheck{}, []offlineBranch{cnc("probes", CodeProbeFailing)}},
		{rolloutsCheck{}, []offlineBranch{cnc("controller", CodeRolloutStuck), cnc("proxy", CodeRolloutStuck)}},
		{skewCheck{}, []offlineBranch{cnc("skew", CodeVersionSkew)}},
		{proxyStatsCheck{proxyWarming}, []offlineBranch{cnc("warming", CodeProxyConfigWarming)}},
		{proxyStatsCheck{proxyDisconnected}, []offlineBranch{cnc("disconnected", CodeProxyDisconnected)}},
		{computedCheck{}, []offlineBranch{cnc("computed", CodeComputedDisagrees, CodeDelegatedNotAttached, CodePolicyTargetNotFound)}},
		{progressCheck{}, []offlineBranch{cnc("progress", CodeStatusNotProgressing)}},
		{endpointsCheck{}, []offlineBranch{cnc("endpoints", CodeBackendNoReadyEndpoints)}},
		{withheldCheck{}, []offlineBranch{cnc("withheld", CodeConfigWithheld), cnc("released", CodeConfigWithheld)}},
	} {
		m[e.check.Name()] = e
	}
	return m
}()

// decideController is 005's prerequisite: the install's controller Deployment is
// identified and its status current; spec.replicas 0 decides from spec alone.
func decideController(in Input) (objects.Ref, string) {
	d := in.Install.Deployment
	if d == nil || d.UID == "" || in.Offline == nil || !in.Offline.Controllers[d.UID] {
		return objects.Ref{}, offlineNotIdentified
	}
	if !scaledToZero(d) && (d.Generation <= 0 || d.Status.ObservedGeneration != d.Generation) {
		return objects.Ref{}, offlineStaleStatus
	}
	return controllerRef(d), ""
}

// scaledToZero reports whether d's spec asks for 0 replicas.
func scaledToZero(d *appsv1.Deployment) bool { return d.Spec.Replicas != nil && *d.Spec.Replicas == 0 }

// controllerRef is the ref of controller Deployment d.
func controllerRef(d *appsv1.Deployment) objects.Ref {
	return objects.Ref{Group: "apps", Kind: "Deployment", Namespace: d.Namespace, Name: d.Name}
}

// offlineRewrite keeps only the findings and OK result of c's decide-now branches
// whose prerequisites hold; the rest could not check (design §7.1). It records
// each branch's outcome and assessed keys in rep.
func offlineRewrite(c Check, in Input, fs []Finding, cr CheckResult, rep *OfflineReport) ([]Finding, CheckResult) {
	e, ok := offlineMatrix[c.Name()]
	if !ok || reflect.TypeOf(c) != reflect.TypeOf(e.check) || c.Name() != e.check.Name() {
		rep.Branches = append(rep.Branches, OfflineBranch{Check: c.Name(), Reason: offlineNoRule})
		return nil, couldNotCheck(c, cr, in, offlineNoRule)
	}
	assessed := map[string]bool{}
	why := ""
	for _, b := range e.branches {
		ob := OfflineBranch{Check: c.Name(), Branch: b.name, Codes: slices.Clone(b.codes), Reason: offlineNotDecided}
		if b.decide != nil {
			var subj objects.Ref
			if subj, ob.Reason = b.decide(in); ob.Reason == "" {
				ob.Decided = true
				for _, code := range b.codes {
					k := CompareKey(in.Install.ID(), code, b.name, subj, "")
					assessed[k] = true
					rep.Assessed = append(rep.Assessed, k)
				}
			}
		}
		if !ob.Decided && why == "" {
			why = ob.Reason
		}
		rep.Branches = append(rep.Branches, ob)
	}
	// Only a finding on an assessed key survives; one without comparison data cannot be cleared or matched.
	var kept []Finding
	for _, f := range fs {
		if f.Compare != nil && assessed[f.Compare.Key] {
			kept = append(kept, f)
		}
	}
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
// the state unknown, and no offline install is healthy (design §7.1).
func rollUpOffline(fs []Finding, cs []CheckResult) State {
	s := RollUp(fs, cs)
	if s == StateError {
		return s
	}
	for _, c := range cs {
		if !c.OK {
			return StateUnknown
		}
	}
	if s == StateHealthy {
		return StateUnknown
	}
	return s
}
