package health

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/ctrllogs"
	"github.com/DuncanDoyle/snellius/pkg/health/own"
	"github.com/DuncanDoyle/snellius/pkg/install"
	"github.com/DuncanDoyle/snellius/pkg/kinds"
	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/platform"
	"github.com/DuncanDoyle/snellius/pkg/process"
	"github.com/DuncanDoyle/snellius/pkg/proxymode"
)

// Upstream returns every check, core and kgateway, in their run order (design §5.2, Phase 3 §9.3).
func Upstream() []Check {
	return []Check{cacheCheck{}, kindsCheck{}, scopeCheck{}, controllerCheck{}, conditionsCheck{}, proxyCheck{}, xdsCheck{}, unwatchedCheck{}, ambiguityCheck{}, verifyCheck{}, backendCheck{},
		restartsCheck{}, probesCheck{}, rolloutsCheck{}, skewCheck{}, proxyStatsCheck{proxyWarming}, proxyStatsCheck{proxyDisconnected}, computedCheck{}, progressCheck{}, endpointsCheck{},
		withheldCheck{}}
}

// Core returns the checks that read only Gateway API status, the cluster and
// process data, in Upstream's order (Phase 5 design §6).
func Core() []Check {
	return []Check{cacheCheck{}, kindsCheck{}, scopeCheck{}, controllerCheck{}, conditionsCheck{}, proxyCheck{}, unwatchedCheck{}, ambiguityCheck{},
		restartsCheck{}, probesCheck{}, rolloutsCheck{}, progressCheck{}, endpointsCheck{}}
}

// Kgateway returns the checks that read kgateway metrics, proxy stats, version
// tables, computed views or kgateway Backends, in Upstream's order (Phase 5 design §6).
func Kgateway() []Check {
	return []Check{xdsCheck{}, verifyCheck{}, backendCheck{}, skewCheck{}, proxyStatsCheck{proxyWarming}, proxyStatsCheck{proxyDisconnected}, computedCheck{}, withheldCheck{}}
}

func ref(u *unstructured.Unstructured) *objects.Ref { r := objects.RefOf(u); return &r }

func since(c metav1.Condition) *time.Time {
	if c.LastTransitionTime.IsZero() {
		return nil
	}
	t := c.LastTransitionTime.Time
	return &t
}

func ok(name string, required bool, at time.Time) CheckResult {
	return CheckResult{Name: name, OK: true, Required: required, CollectedAt: at}
}

// unavailable is a KGWUI-008 and a required result that is not OK. With
// collection, why must be fixed text that names no object: every viewer sees both.
func unavailable(in Input, name, why string, collection bool) ([]Finding, CheckResult) {
	var b *Basis
	r := CheckResult{Name: name, Required: true, CollectedAt: in.Now, Error: why, Collection: collection}
	if collection {
		b, r.fixed = &Basis{Collection: true, text: why}, why
	}
	return []Finding{{Code: CodeSignalUnavailable, Slug: "signal-unavailable", Severity: SeverityInfo, Install: in.Install.ID(),
		Message: "Could not check " + name, Detail: why, Key: []string{name}, Basis: b}}, r
}

// accessText is fixed text for why access a fails: the API server's own
// message may name namespaces, objects or the UI's ServiceAccount.
func accessText(a cache.Access) string {
	switch AccessAvailability(a) {
	case AvailDenied:
		return "access denied"
	case AvailFailing:
		return "the watch is failing"
	case AvailNotCollected:
		return "not collected"
	}
	return "not synced yet"
}

// cacheCheck: the snapshot is synced and the core kinds are readable; optional
// watches are left to the checks that read them.
type cacheCheck struct{}

// Name implements Check.
func (cacheCheck) Name() string { return "cluster access" }

// Inputs implements Check: the served kinds and Namespaces through Owned, plus Pods and Deployments.
func (cacheCheck) Inputs() InputSet {
	return InputSet{Owned: true, Kinds: []objects.GroupKind{{Kind: "Pod"}, {Group: "apps", Kind: "Deployment"}}}
}

// Run implements Check: one KGWUI-008 per kind that cannot be read.
func (c cacheCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	if !in.Snapshot.Synced {
		return unavailable(in, c.Name(), "cache not synced", true)
	}
	var fs []Finding
	core := []schema.GroupVersionResource{cache.NamespacesGVR, cache.PodsGVR, cache.DeploymentsGVR}
	for _, s := range in.Served {
		if !s.ListOnly { // list-only kinds are optional (D-034); the overview tile shows their access
			core = append(core, s.GVR())
		}
	}
	for _, gvr := range core {
		if a, known := in.Snapshot.Access[gvr]; known && !a.OK {
			fs = append(fs, Finding{Code: CodeSignalUnavailable, Slug: "signal-unavailable", Severity: SeverityInfo, Install: in.Install.ID(),
				Message: "No access to " + resourceName(gvr), Detail: a.Err, Key: []string{c.Name(), resourceName(gvr)},
				Basis: &Basis{Collection: true, text: accessText(a)}})
		}
	}
	if len(fs) > 0 {
		slices.SortFunc(fs, func(a, b Finding) int {
			return cmp.Or(cmp.Compare(a.Message, b.Message), cmp.Compare(a.Detail, b.Detail))
		})
		why := fmt.Sprintf("%d kinds not readable", len(fs))
		return fs, CheckResult{Name: c.Name(), Required: true, CollectedAt: in.Snapshot.TakenAt, Error: why, Collection: true, fixed: why}
	}
	return nil, ok(c.Name(), true, in.Snapshot.TakenAt)
}

// resourceName returns "resource.group", or "resource" for the core group.
func resourceName(gvr schema.GroupVersionResource) string {
	if gvr.Group == "" {
		return gvr.Resource
	}
	return gvr.Resource + "." + gvr.Group
}

// kindsListOnlyDetail is the served kinds check's note on a list-only change.
const kindsListOnlyDetail = "Kinds the UI only lists changed (%s); restart the UI to list them"

// kindsCheck: the cluster still serves exactly the watched kinds (design §10).
type kindsCheck struct{}

// Name implements Check.
func (kindsCheck) Name() string { return "served kinds" }

// Inputs implements Check.
func (kindsCheck) Inputs() InputSet { return InputSet{KindsChange: true} }

// Run implements Check: a judged kind's change is KGWUI-008 until the UI restarts
// or the served set matches again, since the cache does not re-watch. A
// list-only kind's change alone is a note on an OK check (D-034).
func (c kindsCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	if !in.KindsChange.Judged() {
		r := ok(c.Name(), true, in.Now)
		if lo := in.KindsChange.ListOnly(); lo != "" {
			r.Detail = fmt.Sprintf(kindsListOnlyDetail, lo)
		}
		return nil, r
	}
	why := "served kinds changed: " + in.KindsChange.String()
	return []Finding{{Code: CodeSignalUnavailable, Slug: "signal-unavailable", Severity: SeverityInfo, Install: in.Install.ID(),
			Message: "Served kinds changed; restart the UI to watch them", Detail: in.KindsChange.String(), Key: []string{c.Name()},
			Basis: &Basis{Collection: true, text: in.KindsChange.String()}}}, // kind names come from API discovery
		CheckResult{Name: c.Name(), Required: true, CollectedAt: in.Now, Error: why, Collection: true, fixed: why}
}

// scopeCheck: the install's scope could be determined.
type scopeCheck struct{}

// Name implements Check.
func (scopeCheck) Name() string { return "controller scope" }

// Inputs implements Check: none beyond Install, which is always an input.
func (scopeCheck) Inputs() InputSet { return InputSet{} }

// Run implements Check: an unknown scope (for example a selector env set
// through valueFrom) is KGWUI-008 with the scope's error as detail.
func (c scopeCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	if in.Install.Scope.Mode == install.ScopeUnknown {
		return unavailable(in, c.Name(), in.Install.Scope.Err, false) // install context, not collection
	}
	r := ok(c.Name(), true, in.Now)
	switch in.Install.Scope.Source {
	case install.SourceDeploymentTemplate:
		r.Detail = "scope from Deployment template; no controller Pod running"
	case install.SourceAssumed:
		r.Detail = "Scope assumed: all namespaces. Snellius cannot read this controller's discovery settings"
	}
	return nil, r
}

// controllerCheck: KGWUI-005.
type controllerCheck struct{}

// Name implements Check.
func (controllerCheck) Name() string { return "controller pods" }

// Inputs implements Check: AllInputs plus the process data its detail quotes.
func (controllerCheck) Inputs() InputSet {
	in := AllInputs()
	in.Process = true
	return in
}

// Run implements Check.
func (c controllerCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	d := in.Install.Deployment
	if d == nil {
		return nil, NotAvailable(c.Name(), AvailNotObserved, NotForThisController, in.Now)
	}
	if f, bad := notReady(d, CodeControllerNotReady, "controller-not-ready", "Controller", in.Install.ID(), in.workloads()); bad {
		r := controllerRef(d)
		f.Resource = &r
		reason := comparekey.ReasonNotReady
		if Desired(d) == 0 {
			reason = comparekey.ReasonScaledToZero
		}
		f.branch = comparekey.BranchControllerNotReady
		f.Compare = &CompareData{Key: comparekey.Key(in.Install.ID(), CodeControllerNotReady, comparekey.BranchControllerNotReady, r, ""), Reason: reason}
		if in.Process != nil {
			addNotReadyFacts(&f, &in.Process.Controller, d.Namespace, d.Status.ReadyReplicas, Desired(d))
		}
		return []Finding{f}, ok(c.Name(), true, in.Now)
	}
	return nil, ok(c.Name(), true, in.Now)
}

// workloads reports whether replica wording applies; only the zero Platform
// defaults to Kubernetes, so the platform name is never consulted.
func (in Input) workloads() bool { return in.Platform.IsZero() || in.Platform.Has(platform.Workloads) }

// notReady reports d as not ready when it has fewer ready replicas than
// desired, or 0 desired replicas (D-017 §1). The finding is an error.
func notReady(d *appsv1.Deployment, code, slug, what, inst string, workloads bool) (Finding, bool) {
	want := Desired(d)
	if want > 0 && d.Status.ReadyReplicas >= want {
		return Finding{}, false
	}
	msg := what + " not ready"
	switch {
	case workloads && want == 0:
		msg = what + " scaled to 0 replicas"
	case workloads:
		msg = fmt.Sprintf("%s not ready (%d of %d replicas)", what, d.Status.ReadyReplicas, want)
	}
	return Finding{Code: code, Slug: slug, Severity: SeverityError, Install: inst, Message: msg}, true
}

// scaledToZero reports whether d's spec asks for 0 replicas.
func scaledToZero(d *appsv1.Deployment) bool { return d.Spec.Replicas != nil && *d.Spec.Replicas == 0 }

// controllerRef is the ref of controller Deployment d.
func controllerRef(d *appsv1.Deployment) objects.Ref {
	return objects.Ref{Group: "apps", Kind: "Deployment", Namespace: d.Namespace, Name: d.Name}
}

// Desired returns d's desired replicas; an unset count defaults to 1.
func Desired(d *appsv1.Deployment) int32 {
	if d.Spec.Replicas != nil {
		return *d.Spec.Replicas
	}
	return 1
}

// Required and optional condition types per status block (design §5.2).
// Optional types are evaluated only when present.
var (
	classRequired    = []string{"Accepted"}
	gatewayRequired  = own.GatewayRequired()
	listenerRequired = own.ListenerRequired()
	listenerOptional = own.ListenerOptional()
	routeRequired    = own.RouteRequired()
	routeOptional    = []string{kgatewayProgrammed}
	policyRequired   = own.PolicyRequired()
	policyOptional   = own.PolicyOptional()
)

// conditionsCheck: KGWUI-002, 003, 013–017 and KGWUI-011's status trigger. The
// own-object findings (002 on a Gateway, ListenerSet, route or policy; 003, 013,
// 014 and 015 on a route) come from package own through runOwn (D-106). Freshness is decided before
// status (D-006): a missing status block, a missing required condition, a
// condition with reason Pending, or any stale condition makes the resource
// "not yet processed"; only current conditions are reported or count as
// success. Inside the grace period such a resource is "being processed"
// (info) and the check is not OK, so the install is unknown, never healthy.
type conditionsCheck struct{}

// Name implements Check.
func (conditionsCheck) Name() string { return "resource status" }

// Inputs implements Check.
func (conditionsCheck) Inputs() InputSet {
	s := AllInputs()
	s.Catalog = true                                  // 013 and 014 explanation 1
	s.Kinds = []objects.GroupKind{cache.ServicesKind} // 013 explanations 2 and 3
	return s
}

// Run implements Check.
func (c conditionsCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	var fs []Finding
	id := in.Install.ID()
	reported := map[objects.Ref]int{}      // index in fs of each resource's own KGWUI-003
	inGrace := map[objects.Ref]time.Time{} // resources being processed: their grace end
	grace := func(r objects.Ref, end time.Time) {
		if at, ok := inGrace[r]; !ok || end.Before(at) {
			inGrace[r] = end
		}
	}
	// notProcessed reports u once: info while u's current generation was first
	// seen less than Grace ago, warning after. A later block whose kind comes
	// first in §10.1 order replaces the evidence. A route's come from package own.
	notProcessed := func(u *unstructured.Unstructured, msg, why string, ev *FreshnessEvidence) {
		r := objects.RefOf(u)
		if i, ok := reported[r]; ok {
			if prev := fs[i].Facts.(*FreshnessEvidence); freshnessRank[ev.Freshness] < freshnessRank[prev.Freshness] {
				fs[i].Detail, fs[i].Facts = why, ev
			}
			return
		}
		reported[r] = len(fs)
		sev := SeverityWarning
		if seen := in.firstSeen(u); in.Now.Sub(seen) < Grace {
			sev, msg = SeverityInfo, "Being processed by the controller"
			grace(r, seen.Add(Grace))
		}
		fs = append(fs, Finding{Code: CodeRouteUnattached, Slug: "route-unattached", Severity: sev, Install: id, Resource: &r,
			Message: msg, Detail: why, Key: []string{ownerSelf}, Facts: ev, parent: &objects.ParentRef{}})
	}
	// pending reports a block of u that is not processed. An experimental-only kind gets a hint (D-018 §2).
	pending := func(u *unstructured.Unstructured, why, kind string, observed int64) {
		notProcessed(u, "Not yet processed by the controller", why+in.experimentalHint(u), in.freshnessEvidence(u, kind, observed))
	}
	// current reports false when the block is pending: a required condition is
	// missing or Unknown, a present condition has reason Pending, or a present
	// condition may describe an older generation (including observedGeneration 0).
	current := func(u *unstructured.Unstructured, cs []metav1.Condition, required, optional []string, extra string) bool {
		if why, kind, observed := blockFreshness(u, cs, required, optional); why != "" {
			pending(u, why+within(extra), kind, observed)
			return false
		}
		return true
	}
	// evaluate reports the derived findings of a current block: a GatewayClass's
	// 002, and a listener's 013 and 014. Package own reports the other 002s.
	// While conflict is set, 017 owns the listener's Accepted and Programmed False with that reason.
	var conflict string
	evaluate := func(u *unstructured.Unstructured, cs []metav1.Condition, required, optional []string, extra string, owner []string) {
		if !current(u, cs, required, optional, extra) {
			return
		}
		class := u.GroupVersionKind().Kind == "GatewayClass"
		for _, ts := range [2][]string{required, optional} {
			for _, t := range ts {
				if cond := objects.FindCondition(cs, t); cond != nil && cond.Status == metav1.ConditionFalse {
					if conflict != "" && cond.Reason == conflict && (t == "Accepted" || t == "Programmed") {
						continue
					}
					// 013 and 014 own their reasons; 002 takes the rest (D-030).
					if listenerName(objects.ParentRef{}, owner) != "" {
						if f, ok := in.listenerRefsFinding(u, *cond, extra, owner); ok {
							fs = append(fs, f)
						}
						continue
					}
					if class {
						fs = append(fs, Finding{Code: CodeConditionFalse, Slug: "condition-false", Severity: SeverityError, Install: id, Resource: ref(u),
							Message: message(*cond), Detail: detail(*cond, extra), Since: since(*cond), Key: append(slices.Clip(owner), cond.Type)})
					}
				}
			}
		}
	}
	self := []string{ownerSelf}
	for _, gc := range in.Owned.GatewayClasses {
		evaluate(gc, objects.Conditions(gc), classRequired, nil, "", self)
	}
	// listeners evaluates the listener status of a Gateway or ListenerSet; both
	// share the listener status shape. With all, every configured listener
	// needs a status block; otherwise only present blocks are judged.
	// A conflict's other side is any listener on the same Gateway (017); built on the first conflict.
	var sides map[objects.Ref][]listenerSide
	listeners := func(u *unstructured.Unstructured, gw objects.Ref, spec []objects.Listener, status []objects.ListenerStatus, all bool) {
		byName := map[string]objects.ListenerStatus{}
		for _, l := range status {
			byName[l.Name] = l
		}
		for _, name := range objects.GatewaySpecListeners(u) {
			l, ok := byName[name]
			if !ok {
				if all {
					pending(u, "No status for listener "+name, FreshnessNeverWritten, 0)
				}
				continue
			}
			owner := []string{ownerListener, l.Name}
			// 017 owns a current Conflicted=True and the conditions with its reason; 002 reports none (D-030, R94).
			cf := objects.FindCondition(l.Conditions, "Conflicted")
			if cf != nil && (cf.Status != metav1.ConditionTrue || objects.IsStale(u, *cf)) {
				cf = nil
			}
			if cf != nil {
				conflict = cf.Reason
			}
			evaluate(u, l.Conditions, listenerRequired, listenerOptional, "listener "+l.Name, owner)
			conflict = ""
			if cf != nil {
				if sides == nil {
					sides = in.gatewayListeners()
				}
				i := slices.IndexFunc(spec, func(s objects.Listener) bool { return s.Name == name })
				sl := objects.Listener{Name: name}
				if i >= 0 {
					sl = spec[i]
				}
				fs = append(fs, in.conflictFinding(u, sl, *cf, sides[gw], owner))
			}
		}
	}
	// ListenerSet status is required like a Gateway's (D-017 §2). The CRDs
	// default top-level conditions, so none at all is never written (§10.1). A rejected
	// ListenerSet may have no listener status (reason NotAllowed), so while it
	// is Accepted=False only the listener blocks present are judged.
	for _, ls := range in.Owned.ListenerSets {
		v := in.views().ListenerSet(ls)
		cs := v.Conditions
		if len(cs) == 0 {
			pending(ls, noControllerStatus, FreshnessNeverWritten, 0)
			continue
		}
		if !current(ls, cs, gatewayRequired, nil, "") {
			continue
		}
		evaluate(ls, cs, gatewayRequired, nil, "", self)
		listeners(ls, v.Parent.Ref(), v.Listeners, v.ListenerStatus, objects.FindCondition(cs, "Accepted").Status != metav1.ConditionFalse)
	}
	for _, gw := range in.Owned.Gateways {
		v := in.views().Gateway(gw)
		if len(v.Conditions) == 0 {
			pending(gw, noControllerStatus, FreshnessNeverWritten, 0)
		} else {
			evaluate(gw, v.Conditions, gatewayRequired, nil, "", self)
		}
		listeners(gw, objects.RefOf(gw), v.Listeners, v.ListenerStatus, true)
	}
	// Own-object findings: 003 on a route, 002 from own status, 013, 014 and 015 on a route (D-106).
	// Owned routes come first in attached; each gets one walk for its four analyzers.
	attached, routes := ownRoutes(in.Owned), len(in.Owned.Routes)
	routeFs := runOwn(ctx, []own.Kind{own.Parents, own.Status, own.Refs, own.Rules}, attached[:routes])
	parentFs := slices.Concat(routeFs[0], runOwn(ctx, []own.Kind{own.Parents}, attached[routes:])[0])
	var byRef map[objects.Ref]*unstructured.Unstructured // built for the first route in grace
	for _, f := range parentFs {
		if f.Severity == SeverityInfo {
			if byRef == nil {
				byRef = make(map[objects.Ref]*unstructured.Unstructured, len(attached))
				for _, u := range attached {
					byRef[objects.RefOf(u)] = u
				}
			}
			grace(*f.Resource, in.firstSeen(byRef[*f.Resource]).Add(Grace))
		}
	}
	fs = append(fs, parentFs...)
	status := []own.Kind{own.Status}
	fs = append(fs, runOwn(ctx, status, slices.Concat(in.Owned.Gateways, in.Owned.ListenerSets))[0]...)
	fs = append(fs, routeFs[1]...)
	fs = append(fs, runOwn(ctx, status, objectsOf(in.Owned.Policies))[0]...)
	fs = append(fs, runOwn(ctx, status, in.listedPolicies())[0]...)
	fs = append(fs, routeFs[2]...)
	fs = append(fs, routeFs[3]...)
	// Declared candidates: KGWUI-011's status trigger. Inside its grace the
	// route is being processed, so this check is pending (design §6.2).
	declared := len(fs)
	for _, d := range in.Owned.Declared {
		f := declaredFinding(in, d)
		if f.Severity == SeverityInfo {
			grace(*f.Resource, declaredGraceStart(in, d).Add(Grace))
		}
		fs = append(fs, f)
	}
	// The computed and orphan triggers never make this check pending; a
	// computed one joins the status trigger of its (route, parent) (PF13).
	fs = mergeTriggers(fs, declared, computedTriggerFindings(in))
	// Policies: ancestors written by this install's controller, for a Gateway
	// or ListenerSet it owns or for any other kind. Assign drops policies
	// processed only for another install, so none here means not yet processed;
	// on v2.3/v2.4 that includes a policy whose target is missing. A computed
	// 016 for every target replaces that 003 (design §7.6).
	// Their 002s come from package own.
	owned := map[objects.Ref]bool{}
	for _, u := range slices.Concat(in.Owned.Gateways, in.Owned.ListenerSets) {
		owned[objects.RefOf(u)] = true
	}
	targets := in.newPolicyTargets(ctx.State, ctx.Hold)
	for _, p := range in.Owned.Policies {
		tfs, allMissing := targets.findings(p.Obj)
		fs = append(fs, tfs...)
		var mine []objects.AncestorStatus
		for _, a := range objects.PolicyAncestors(p.Obj) {
			if !slices.Contains(in.Install.ControllerNames, a.ControllerName) {
				continue
			}
			// Gateway-like ancestors must be this install's; others (backends,
			// the status summary) count by controller name.
			if !in.parentKind(a.AncestorRef.Group, a.AncestorRef.Kind) || owned[a.AncestorRef.Ref()] {
				mine = append(mine, a)
			}
		}
		if len(mine) == 0 {
			if !allMissing {
				pending(p.Obj, noControllerStatus, FreshnessNoAncestor, 0)
			}
			continue
		}
		for _, a := range mine {
			extra := "ancestor " + a.AncestorRef.Kind + " " + a.AncestorRef.Ref().String()
			owner := append([]string{ownerAncestor}, refKey(a.AncestorRef.Ref())...)
			owner = append(owner, a.AncestorRef.SectionName, strconv.Itoa(int(a.AncestorRef.Port)))
			if why, kind, observed := own.PolicyFreshness(p.Obj, a.Conditions); why != "" {
				pending(p.Obj, why+within(extra), kind, observed)
				continue
			}
			// 016 owns TargetNotFound where the rule set reads it from status (D-030).
			if tnf, fromStatus := in.statusTargetFinding(p.Obj, a.Conditions, extra, owner); fromStatus {
				fs = append(fs, tnf)
			}
		}
	}
	targets.save(ctx.State)
	// Status-only owners become ranks; 002 then ranks the condition type and a computed 011 its parent.
	rankOwners(fs, ownerAncestor, ownerAncestor, ctx.sink.ownedSet())
	rankOwners(fs, ownerStatusParent, ownerParent, ctx.sink.ownedSet())
	ordinalKeys(fs, func(f *Finding) (int, bool) {
		switch {
		case policyAncestor002(f): // hashed as written, condition type included
			return 0, false
		case f.Code == CodeConditionFalse:
			return len(f.Key) - 1, true
		case f.Code == CodeRuleReplaced: // the match index is status data
			return len(f.Key) - 2, true
		case f.Code == CodeDelegatedNotAttached && len(f.Key) > 0 && f.Key[0] == computedOwner:
			return 1, true
		case f.Code == CodeComputedDisagrees: // the policy-target verifier's check key
			return 0, true
		}
		return 0, false
	}, ctx.sink.ownedSet())
	duplicateKeys(fs, policyAncestor002, ctx.sink.ownedSet())
	for _, end := range inGrace {
		ctx.Hold(end, 1, resourceHoldReason)
	}
	if n := len(inGrace); n > 0 {
		noun := "resources are"
		if n == 1 {
			noun = "resource is"
		}
		return fs, CheckResult{Name: c.Name(), Required: true, Pending: true, CollectedAt: in.Snapshot.TakenAt,
			Error: fmt.Sprintf("%d %s being processed by the controller", n, noun)}
	}
	return fs, ok(c.Name(), true, in.Snapshot.TakenAt)
}

// listenerName returns the listener a status block's owner names, "" for a
// route parent or any other owner.
func listenerName(parent objects.ParentRef, owner []string) string {
	if parent == (objects.ParentRef{}) && len(owner) == 2 && owner[0] == ownerListener {
		return owner[1]
	}
	return ""
}

// pendingReason returns why a status block of u is not current, or "" when
// it is (D-006, design §10.1).
func pendingReason(u *unstructured.Unstructured, cs []metav1.Condition, required, optional []string) string {
	why, _, _ := blockFreshness(u, cs, required, optional)
	return why
}

// RoutePending returns why one status.parents entry of route u is not
// current under the rules the resource status check applies to a kgateway
// install, or "" when it is. RoutePendingFor takes the install's own types.
func RoutePending(u *unstructured.Unstructured, cs []metav1.Condition) string {
	return pendingReason(u, cs, routeRequired, routeOptional)
}

// RoutePendingFor is RoutePending for an install whose condition types are ct.
func RoutePendingFor(u *unstructured.Unstructured, cs []metav1.Condition, ct ConditionTypes) string {
	return pendingReason(u, cs, routeRequired, ct.RouteOptional)
}

// GatewayPending is RoutePending for a Gateway or ListenerSet status block.
func GatewayPending(u *unstructured.Unstructured, cs []metav1.Condition) string {
	if len(cs) == 0 {
		return noControllerStatus
	}
	return pendingReason(u, cs, gatewayRequired, nil)
}

// PolicyPending is RoutePending for one status.ancestors entry of policy u,
// under own.PolicyFreshness: a Pending Attached alone does not hold it.
func PolicyPending(u *unstructured.Unstructured, cs []metav1.Condition) string {
	why, _, _ := own.PolicyFreshness(u, cs)
	return why
}

// experimentalKind returns u's served kind when the install's controller watches
// it, at its served version, only with experimental Gateway API features on.
func (in Input) experimentalKind(u *unstructured.Unstructured) (kinds.Served, bool) {
	gvk := u.GroupVersionKind()
	for _, k := range in.Served {
		if k.Group == gvk.Group && k.Kind == gvk.Kind {
			return k, in.Install.Experimental(k)
		}
	}
	return kinds.Served{}, false
}

// ExperimentalHint is appended to the detail of a "not processed" finding on
// an experimental-only kind (D-018 §2); %s is the kind and served version.
const ExperimentalHint = "; the controller watches %s only when its experimental Gateway API features are on, and they may be off here"

// ExperimentalSentence is the same hint as a page sentence, for an experimental-only
// object with no status (design §6.2); %s is the kind and served version.
const ExperimentalSentence = "The controller watches %s only with its experimental Gateway API features on. They may be off here."

// experimentalHint returns ExperimentalHint for u's kind, or "" for a stable kind.
func (in Input) experimentalHint(u *unstructured.Unstructured) string {
	k, exp := in.experimentalKind(u)
	if !exp {
		return ""
	}
	return fmt.Sprintf(ExperimentalHint, k.Kind+" "+k.Version)
}

// ignored reports whether route u is left unjudged: its kind is
// experimental-only and only other controllers wrote its status. A route
// with no status at all follows the normal rule (D-018 §1).
func (in Input) ignored(u *unstructured.Unstructured) bool {
	if _, exp := in.experimentalKind(u); !exp {
		return false
	}
	status := in.routeParents(u)
	for _, p := range status {
		if slices.Contains(in.Install.ControllerNames, p.ControllerName) {
			return false
		}
	}
	return len(status) > 0
}

// readable reports whether the served kind group/kind can currently be read.
// A kind missing from Served is treated as readable.
func (in Input) readable(group, kind string) bool {
	for _, k := range in.Served {
		if k.Group == group && k.Kind == kind {
			return in.Snapshot.Access[k.GVR()].OK
		}
	}
	return true
}

// parentKind reports whether group/kind is a served Gateway or ListenerSet kind.
func (in Input) parentKind(group, kind string) bool {
	for _, k := range in.Served {
		if k.Group == group && k.Kind == kind && (k.Category == kinds.CategoryGateway || k.Category == kinds.CategoryListenerSet) {
			return true
		}
	}
	return false
}

// within formats extra as a trailing " (extra)", or "" when empty.
func within(extra string) string {
	if extra == "" {
		return ""
	}
	return " (" + extra + ")"
}

// proxyCheck: KGWUI-006. Proxies are Deployments in the Gateway's namespace
// that match the install's ProxySelector, found by process.ProxyDeployment:
// by ownerReference first, then by the safe gateway-name label value.
type proxyCheck struct{}

// Name implements Check.
func (proxyCheck) Name() string { return "gateway proxies" }

// Inputs implements Check: AllInputs plus the apps Deployments the proxies are
// found in and the process data its detail quotes.
func (proxyCheck) Inputs() InputSet {
	in := AllInputs()
	in.Kinds = []objects.GroupKind{{Group: "apps", Kind: "Deployment"}}
	in.Process = true
	in.Collected = []string{ctrllogs.Key}
	return in
}

// Run implements Check. A missing proxy is reported after the grace period;
// inside it the check is pending, so the install is unknown (D-017 §3). A
// self-managed Gateway is the exception: KGWUI-010 (info) says the UI cannot
// see that proxy's readiness, so it never drives the roll-up (D-016). A proxy
// Deployment that exists is judged the same either way.
func (c proxyCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	if in.Install.ProxySelector == nil {
		return nil, NotAvailable(c.Name(), AvailNotObserved, NotForThisController, in.Snapshot.TakenAt)
	}
	var fs []Finding
	inGrace := 0
	for _, gw := range in.Owned.Gateways {
		gwRef := objects.RefOf(gw)
		d, ambiguous := process.LookupProxyDeployment(gwRef, in.Snapshot.Deployments, in.Install.ProxySelector)
		if ambiguous {
			fs = append(fs, Finding{Code: CodeProxyNotReady, Slug: "proxy-not-ready", Severity: SeverityWarning, Install: in.Install.ID(),
				Resource: ref(gw), Message: proxyAmbiguousMessage})
			continue
		}
		if d == nil {
			if in.proxyMode(gw) == proxymode.SelfManaged {
				fs = append(fs, Finding{Code: CodeSelfManagedProxy, Slug: "self-managed-proxy", Severity: SeverityInfo, Install: in.Install.ID(),
					Resource: ref(gw), Message: "Self-managed proxy: the UI cannot see its readiness"})
				continue
			}
			if seen := in.firstSeen(gw); in.Now.Sub(seen) < Grace {
				inGrace++
				ctx.Hold(seen.Add(Grace), 1, proxyHoldReason)
				continue
			}
			fs = append(fs, Finding{Code: CodeProxyNotReady, Slug: "proxy-not-ready", Severity: SeverityWarning, Install: in.Install.ID(),
				Resource: ref(gw), Message: "Proxy deployment not found"})
			continue
		}
		if f, bad := notReady(d, CodeProxyNotReady, "proxy-not-ready", "Proxy", in.Install.ID(), in.workloads()); bad {
			f.Resource = &gwRef
			if in.Process != nil {
				if set, known := in.Process.Proxies[gwRef]; known {
					addNotReadyFacts(&f, &set, gwRef.Namespace, d.Status.ReadyReplicas, Desired(d))
				}
			}
			// A proxy scaled to zero may be deliberate (D-017 §1).
			if Desired(d) == 0 {
				f.Severity = SeverityWarning
				if in.workloads() {
					f.Message = "Proxy has 0 replicas"
				}
			}
			fs = append(fs, f)
		}
	}
	if inGrace > 0 {
		msg := fmt.Sprintf("%d proxies not found yet", inGrace)
		if inGrace == 1 {
			msg = "1 proxy not found yet"
		}
		addProxyDeployerErrors(ctx, fs)
		return fs, CheckResult{Name: c.Name(), Required: true, Pending: true, CollectedAt: in.Snapshot.TakenAt, Error: msg}
	}
	addProxyDeployerErrors(ctx, fs)
	return fs, ok(c.Name(), true, in.Snapshot.TakenAt)
}

// addProxyDeployerErrors adds the deployer's errors to each 006 in fs, as a
// failed apply is often why a proxy Deployment is missing or not ready.
func addProxyDeployerErrors(ctx RunContext, fs []Finding) {
	events, logs := installLogs(ctx)
	for i := range fs {
		if fs[i].Code == CodeProxyNotReady {
			addDeployerErrors(ctx, &fs[i], events, logs)
		}
	}
}

// Hold reasons of the resource status and gateway proxies grace (D-068).
const (
	resourceHoldReason = "Waiting for the controller to process resources"
	proxyHoldReason    = "Waiting for proxy deployments to appear"
)

// proxyAmbiguousMessage is 006's message when several Deployments carry the Gateway's label.
const proxyAmbiguousMessage = "More than one proxy Deployment matches this Gateway"

// unwatchedCheck: KGWUI-004.
type unwatchedCheck struct{}

// Name implements Check.
func (unwatchedCheck) Name() string { return "watched namespaces" }

// Inputs implements Check.
func (unwatchedCheck) Inputs() InputSet { return AllInputs() }

// Run implements Check.
func (c unwatchedCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	var fs []Finding
	for _, u := range in.Assignment.Unwatched {
		if u.Install != in.Install.ID() {
			continue
		}
		r := u.Route
		fs = append(fs, Finding{Code: CodeNamespaceNotWatched, Slug: "namespace-not-watched", Severity: SeverityWarning, Install: u.Install,
			Resource: &r, Message: "Namespace not watched by the controller", Detail: "targets " + u.Gateway.Kind + " " + u.Gateway.String(),
			Key: refKey(u.Gateway)})
	}
	return fs, ok(c.Name(), false, in.Now)
}

// ambiguityCheck: KGWUI-009.
type ambiguityCheck struct{}

// Name implements Check.
func (ambiguityCheck) Name() string { return "gateway ownership" }

// Inputs implements Check.
func (ambiguityCheck) Inputs() InputSet { return AllInputs() }

// Run implements Check.
func (c ambiguityCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	var fs []Finding
	for _, a := range in.Assignment.Ambiguous {
		if !slices.Contains(a.Installs, in.Install.ID()) {
			continue
		}
		g := a.Gateway
		fs = append(fs, Finding{Code: CodeAmbiguousOwnership, Slug: "ambiguous-ownership", Severity: SeverityWarning, Install: in.Install.ID(),
			Resource: &g, Message: "Claimed by more than one controller install", Detail: fmt.Sprint(a.Installs)})
	}
	return fs, ok(c.Name(), false, in.Now)
}

// verifyCheck: KGWUI-007, and KGWUI-008 (info, not required) when it cannot run.
type verifyCheck struct{}

// Name implements Check.
func (verifyCheck) Name() string { return "scope matches controller" }

// Inputs implements Check.
func (verifyCheck) Inputs() InputSet { return AllInputs() }

// Run implements Check. It is optional: verification never decides health on its own.
func (c verifyCheck) Run(ctx RunContext) ([]Finding, CheckResult) {
	in := ctx.Input
	if !in.Verify.Available {
		return []Finding{{Code: CodeSignalUnavailable, Slug: "signal-unavailable", Severity: SeverityInfo, Install: in.Install.ID(),
			Message: "Could not verify scope against the controller", Detail: in.Verify.Reason, Key: []string{c.Name()}}}, CheckResult{Name: c.Name(), CollectedAt: in.Now, Error: in.Verify.Reason}
	}
	var fs []Finding
	for _, m := range in.Verify.Mismatches {
		s := m.Since
		fs = append(fs, Finding{Code: CodeScopeMismatch, Slug: "scope-mismatch", Severity: SeverityWarning, Install: in.Install.ID(),
			Message: "UI scope differs from the controller", Since: &s, Key: []string{m.Namespace, m.Resource},
			Detail: fmt.Sprintf("namespace %s, %s: UI counts %.0f, controller counts %.0f", m.Namespace, m.Resource, m.UI, m.Controller)})
	}
	return fs, ok(c.Name(), false, in.Now)
}
