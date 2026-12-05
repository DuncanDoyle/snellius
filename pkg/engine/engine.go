// Package engine computes the UI's model from the cache, the collected values
// and the registered checks, when triggers or deadlines call for it (D-019).
package engine

import (
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/clock"

	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/collect"
	"github.com/DuncanDoyle/snellius/pkg/computed"
	"github.com/DuncanDoyle/snellius/pkg/computed/rulesets"
	"github.com/DuncanDoyle/snellius/pkg/ctrlmetrics"
	"github.com/DuncanDoyle/snellius/pkg/diagnose"
	"github.com/DuncanDoyle/snellius/pkg/explore"
	"github.com/DuncanDoyle/snellius/pkg/health"
	"github.com/DuncanDoyle/snellius/pkg/install"
	"github.com/DuncanDoyle/snellius/pkg/kinds"
	"github.com/DuncanDoyle/snellius/pkg/limits"
	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/overview"
	"github.com/DuncanDoyle/snellius/pkg/platform"
	"github.com/DuncanDoyle/snellius/pkg/policy"
	"github.com/DuncanDoyle/snellius/pkg/process"
	"github.com/DuncanDoyle/snellius/pkg/proxymode"
	"github.com/DuncanDoyle/snellius/pkg/scopeverify"
	"github.com/DuncanDoyle/snellius/pkg/trigger"
)

// Config wires the engine.
type Config struct {
	Snapshots cache.Snapshotter
	// Served is the one served-kind list given to assignment, checks, the
	// scope verifier and the overview.
	Served []kinds.Served
	// KindsChange, if set, reports how the kinds served now differ from Served.
	KindsChange func() kinds.Change
	// Catalog, if set, returns every kind the API server serves.
	Catalog   func() kinds.Catalog
	Detectors []install.Detector
	Scope     install.ScopeProvider
	// Verifier checks scope against the controller; its persistence should be
	// 2 × the metrics interval (design §4.4).
	Verifier scopeverify.Verifier
	Checks   []health.Check
	// Pinned restricts the UI to one install ID; empty shows all.
	Pinned string
	// Platform is the platform the snapshots come from; zero means platform.Kubernetes().
	Platform platform.Info
	// ProxyMode decides whether a Gateway is self-managed; nil means proxymode.GatewayParameters{}.
	ProxyMode proxymode.Resolver
	// Process reports each install's processes; nil means process.Kube{}.
	Process process.Source
	// RulesFor selects each install's computed rule set from its kgateway version; nil means rulesets.Select.
	RulesFor func(controllerVersion string) computed.Selection
	// HooksFor returns the hooks of the pack that claimed an install. Nil gives every install Scope,
	// RulesFor, Verifier, Process, ProxyMode and kgateway's settings, version, reported version and experimental kinds.
	HooksFor func(install.Install) Hooks
	// ClassOnly adds a class-only install per GatewayClass controllerName no
	// detected install lists (install.ClassOnly); set HooksFor with it.
	ClassOnly bool
	// DelegationBounds caps views B and C per install; zero means computed.DefaultBounds.
	DelegationBounds computed.Bounds
	// Logger receives install rejections; nil means slog.Default().
	Logger *slog.Logger
	// Limits counts and logs compute-bound hits; nil means a recorder on Logger and Now.
	Limits *limits.Recorder
	// Now stamps computations; nil means Clock.Now. It must agree with Clock,
	// or Run sees deadlines due that Compute does not.
	Now func() time.Time
	// OnCompute, if set, receives each model Run publishes, on Run's goroutine.
	// Confirmations do not call it.
	OnCompute func(*Model)
	// Triggers starts recomputes; nil means only deadlines, the safety timer
	// and the confirm tick do.
	Triggers *trigger.Signal
	// Clock drives Run's timers; nil means clock.RealClock{}.
	Clock clock.WithTicker
	// ConfirmEvery is the confirm tick interval; zero means ConfirmEvery.
	ConfirmEvery time.Duration
	// OnLoop, if set, is called on Run's goroutine after each loop transition (tests).
	OnLoop func(LoopEvent)
	// Collected, if set, returns the collector values, controller metrics
	// included; checks read them and the confirm tick compares their print (D-019).
	Collected func() collect.Snapshot
	// NoMemo turns per-check memoization off, so every check runs on every
	// recompute (tests compare against it).
	NoMemo bool
	// Offline, if set, evaluates every install in offline mode (bundle library design §6.1); nil is live.
	Offline *health.Offline
}

// Hooks are one install's pack hooks (extension.Impl). A nil Scope assumes all
// namespaces, nil Settings reads none, nil Version is "", nil Reported reports
// none, nil ExperimentalOnly marks no kind, nil RulesFor is Config.RulesFor and
// nil Checks is Config.Checks. A nil Verifier runs no verification, nil
// Process reports no processes and nil ProxyMode treats every proxy as
// managed. A RulesFor that returns no Rules gives the install no rule set: no
// computed views. One without a computed.Delegator gives it no delegation
// (install.Resolved.NoDelegation). A class-only install never has a rule set.
type Hooks struct {
	Scope    install.ScopeProvider
	Settings func(install.Install) install.Settings
	RulesFor func(version string) computed.Selection
	Version  func(install.Install) string
	// Reported reads the version the controller reports from the collected
	// values; false keeps the last one, so the rule set does not flip.
	Reported         func(install.Install, collect.Snapshot) (string, bool)
	ExperimentalOnly func(kinds.Served, install.Install) bool
	// Checks run on the install, in registration order: the core's and its pack's.
	Checks []health.Check
	// Conditions are the install's condition types beyond Gateway API's.
	Conditions health.ConditionTypes
	// PolicyInterpreter is the pack's reading of its own policy kinds; nil is health.PolicyInterpreterFor the checks.
	PolicyInterpreter policy.Interpreter
	// Verifier checks the install's scope against its controller.
	Verifier scopeverify.Verifier
	// Process reports the install's controller and proxy processes.
	Process process.Source
	// ProxyMode decides whether one of the install's Gateways is self-managed.
	ProxyMode proxymode.Resolver
}

// InstallModel is everything the API serves about one install.
type InstallModel struct {
	Resolved install.Resolved
	Owned    *install.Owned
	Overview overview.Overview
	Health   health.Report
	// Diagnosis groups and ranks Health's findings; Build set each finding's Group.
	Diagnosis *diagnose.Diagnosis
	// Index is the explorer's immutable index; handlers never decode objects.
	Index *explore.Index
	// Rules is the computed rule set selected for this install's controller (D-020).
	Rules computed.Selection
	// Computed are the install's computed views with their check states.
	Computed *computed.Views
	// Process is the install's controller and proxy processes.
	Process *health.ProcessData
	// PolicyInterpreter is the one the findings used: the hooks' value, else
	// health.PolicyInterpreterFor the install's checks; nil reads none.
	PolicyInterpreter policy.Interpreter
}

// Model is one consistent computation over a snapshot.
type Model struct {
	Snapshot   *cache.Snapshot
	Served     []kinds.Served
	Installs   []InstallModel
	Pinned     string
	ComputedAt time.Time
	// Rejected are this computation's install rejections (invalid IDs); /readyz reports them.
	Rejected []string
	// Seq orders computations; it strictly increases.
	Seq uint64
	// Next is the earliest deadline not yet due at ComputedAt: a grace expiry,
	// a check's wake time, such as metrics staleness, or a scope mismatch maturing.
	Next Deadline
	// Collected are the collector values this computation read; the API shows
	// the same evidence as the checks from them.
	Collected collect.Snapshot
}

// Engine computes Models.
type Engine struct {
	cfg Config
	cur atomic.Pointer[Published]
	// computeMu serialises Compute; seq, seen and rejected are only touched under it.
	computeMu sync.Mutex
	seq       uint64
	seen      map[generation]time.Time
	rejected  map[string]bool // install errors already logged
	// decode caches typed views by (uid, resourceVersion); only touched under computeMu.
	decode *decodeCache
	// persist holds the KGWUI-012 windows; only touched under computeMu.
	persist persistence
	// views holds each install's last view inputs and results; only touched under computeMu.
	views map[string]*viewsMemo
	// states holds each install's check Stores, keyed by install ID; only touched under computeMu.
	states map[string]*health.States
	// reported holds each install's last reported version, kept while the
	// collected values do not tell, so the rule set does not flip; only touched under computeMu.
	reported map[string]string
	// diags holds each install's last diagnosis; only touched under computeMu.
	diags map[string]*diagMemo
	// kindKeys and ownedKeys name the kinds input prints read; see kindKeys.
	kindKeys  map[objects.GroupKind]kindKey
	ownedKeys []kindKey
	// beforeConfirmSwap, if set, runs in confirm between its read and its swap (tests).
	beforeConfirmSwap func()
}

// generation identifies one spec version of one object.
type generation struct {
	uid types.UID
	gen int64
}

// New returns an Engine.
func New(cfg Config) *Engine {
	if cfg.Clock == nil {
		cfg.Clock = clock.RealClock{}
	}
	if cfg.Now == nil {
		cfg.Now = cfg.Clock.Now
	}
	if cfg.ConfirmEvery <= 0 {
		cfg.ConfirmEvery = ConfirmEvery
	}
	if cfg.Platform.IsZero() {
		cfg.Platform = platform.Kubernetes()
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.RulesFor == nil {
		cfg.RulesFor = rulesets.Select
	}
	if cfg.Process == nil {
		cfg.Process = process.Kube{}
	}
	if cfg.HooksFor == nil {
		legacy := Hooks{Scope: cfg.Scope, Settings: install.ReadSettings, RulesFor: cfg.RulesFor, Version: install.Install.KgatewayVersion,
			Reported: func(i install.Install, col collect.Snapshot) (string, bool) {
				return ctrlmetrics.ReportedVersion(col, i.ID())
			},
			ExperimentalOnly: install.UpstreamExperimentalOnly, Conditions: health.KgatewayConditions(),
			Verifier: cfg.Verifier, Process: cfg.Process, ProxyMode: cfg.ProxyMode}
		if legacy.ProxyMode == nil {
			legacy.ProxyMode = proxymode.GatewayParameters{}
		}
		cfg.HooksFor = func(install.Install) Hooks { return legacy }
	}
	if cfg.DelegationBounds == (computed.Bounds{}) {
		cfg.DelegationBounds = computed.DefaultBounds
	}
	if cfg.Limits == nil {
		cfg.Limits = limits.New(nil, cfg.Logger, cfg.Now)
	}
	e := &Engine{cfg: cfg, seen: map[generation]time.Time{}, rejected: map[string]bool{}, reported: map[string]string{},
		decode: newDecodeCache(), persist: newPersistence(), diags: map[string]*diagMemo{}}
	e.kindKeys, e.ownedKeys = kindKeys(cfg.Served)
	return e
}

// Platform returns the platform the engine computes models for.
func (e *Engine) Platform() platform.Info { return e.cfg.Platform }

// observe records when each (uid, generation) in snap was first seen and
// forgets the ones that are gone. The grace period runs from that moment: a
// generation bump restarts it, a label or annotation update does not, and
// objects present at the first computation get grace from UI start.
func (e *Engine) observe(snap *cache.Snapshot, now time.Time) {
	current := map[generation]bool{}
	live := map[types.UID]string{}
	for _, objs := range snap.Objects {
		for _, u := range objs {
			k := generation{u.GetUID(), u.GetGeneration()}
			current[k] = true
			if uid := u.GetUID(); uid != "" {
				live[uid] = u.GetResourceVersion()
			}
			if _, ok := e.seen[k]; !ok {
				e.seen[k] = now
			}
		}
	}
	for k := range e.seen {
		if !current[k] {
			delete(e.seen, k)
		}
	}
	e.decode.prune(live)
}

// firstSeen returns when the engine first saw u's current generation; an
// object it has not observed counts as seen now. Called under computeMu.
func (e *Engine) firstSeen(now time.Time) func(u *unstructured.Unstructured) time.Time {
	return func(u *unstructured.Unstructured) time.Time {
		if t, ok := e.seen[generation{u.GetUID(), u.GetGeneration()}]; ok {
			return t
		}
		return now
	}
}

// graceEnd returns a missing child entry's grace end (rules §9.3 step 3):
// Grace after the latest first-seen time of the current generation of the
// routes on its contributing paths, the child and P included; zero for any
// other check. HTTPRoutes are indexed on the first call. Called under computeMu.
func (e *Engine) graceEnd(snap *cache.Snapshot, served []kinds.Served, firstSeen func(*unstructured.Unstructured) time.Time) func(computed.CheckResult) time.Time {
	var routes map[objects.Ref]*unstructured.Unstructured
	return func(c computed.CheckResult) time.Time {
		if c.ID.Kind != computed.KindChildEntry {
			return time.Time{}
		}
		if routes == nil {
			routes = httpRoutes(snap, served)
		}
		var t time.Time
		for _, r := range c.Contributors {
			if u := routes[r]; u != nil {
				if s := firstSeen(u); s.After(t) {
					t = s
				}
			}
		}
		if t.IsZero() {
			return t
		}
		return t.Add(health.Grace)
	}
}

// Compute builds a new Model and publishes it. Once Run has started, only
// Run's loop computes and publishes.
func (e *Engine) Compute() *Model {
	p := e.compute()
	e.publish(p)
	return p.Model
}

// compute builds a new Model and returns it with its source, unpublished.
func (e *Engine) compute() *Published {
	e.computeMu.Lock()
	defer e.computeMu.Unlock()
	snap := e.cfg.Snapshots.Snapshot()
	now := e.cfg.Now()
	e.observe(snap, now)
	e.seq++
	served := e.cfg.Served
	m := &Model{Snapshot: snap, Served: served, Pinned: e.cfg.Pinned, ComputedAt: now, Seq: e.seq}
	var kc kinds.Change
	if e.cfg.KindsChange != nil {
		kc = e.cfg.KindsChange()
	}
	var cat kinds.Catalog
	if e.cfg.Catalog != nil {
		cat = e.cfg.Catalog()
	}
	found, errs := install.Discover(snap, e.cfg.Detectors)
	for _, err := range errs {
		m.Rejected = append(m.Rejected, err.Error())
		// Logged once per distinct error, not on every recompute.
		if msg := err.Error(); !e.rejected[msg] {
			e.rejected[msg] = true
			e.cfg.Logger.Error("install rejected", "err", err)
		}
	}
	classOnly := map[string]bool{}
	if e.cfg.ClassOnly {
		var classes []*unstructured.Unstructured
		for _, k := range kinds.ByCategory(served, kinds.CategoryGatewayClass) {
			classes = append(classes, snap.Objects[k.GVR()]...)
		}
		co := install.ClassOnly(classes, found)
		for _, i := range co {
			classOnly[i.ID()] = true
		}
		found = append(found, co...)
		slices.SortFunc(found, func(a, b install.Install) int { return strings.Compare(a.ID(), b.ID()) })
	}
	all := install.ResolveWith(found, func(i install.Install) (install.ScopeProvider, func(install.Install) install.Settings) {
		h := e.cfg.HooksFor(i)
		return h.Scope, h.Settings
	})
	// A scoped snapshot may hide a controller; a class-only install's is never seen (design §12.2).
	if len(snap.RequestedNamespaces) > 0 {
		for i := range all {
			if classOnly[all[i].ID()] && all[i].Scope.Source == install.SourceAssumed {
				all[i].Scope.Source = install.SourceNotObserved
			}
		}
	}
	next := deadlines{now: now}
	// Read once: the version, the verifier, health and the source print share this evidence.
	var col collect.Snapshot
	if e.cfg.Collected != nil {
		col = e.cfg.Collected()
		for _, v := range col.Values {
			if v.State == collect.OK && !v.Expires.IsZero() {
				next.add(v.Expires, false) // unavailable once now ≥ Expires
			}
		}
	}
	m.Collected = col
	// The rule set decides delegation, so it is chosen before assignment. A
	// class-only install has none, whatever its hooks (design §8.2).
	sels := make([]computed.Selection, len(all))
	for i := range all {
		all[i].ExperimentalOnly = e.cfg.HooksFor(all[i].Install).ExperimentalOnly
		all[i].ReportedVersion = e.reportedVersion(all[i].Install, col)
		if !classOnly[all[i].ID()] {
			sels[i] = e.rulesFor(all[i].Install)
		}
		all[i].NoDelegation = sels[i].Delegator() == nil
	}
	// Assignment runs over all installs so ambiguity is detected even when pinned.
	asg := install.Assign(snap, served, all, e.decode)
	firstSeen := e.firstSeen(now)
	// Views first: one persistence step over every install's checks precedes health.
	type run struct {
		res    install.Resolved
		owned  *install.Owned
		sel    computed.Selection
		checks []health.Check
		conds  health.ConditionTypes
		hooks  Hooks
	}
	var runs []run
	var views []*computed.Views
	memos := make(map[string]*viewsMemo, len(all))
	for i, res := range all {
		if e.cfg.Pinned != "" && res.ID() != e.cfg.Pinned {
			continue
		}
		h := e.cfg.HooksFor(res.Install)
		r := run{res: res, owned: asg.PerInstall[res.ID()], sel: sels[i], checks: h.Checks, conds: h.Conditions, hooks: h}
		if r.checks == nil {
			r.checks = e.cfg.Checks
		}
		runs = append(runs, r)
		m := e.views[res.ID()]
		if m == nil {
			m = &viewsMemo{}
		}
		memos[res.ID()] = m
		var v *computed.Views
		if r.sel.Rules != nil {
			gen := m.gen
			v = computeViews(m, r.sel, res, r.owned, snap, served, e.decode, e.cfg.DelegationBounds)
			if v.Generation != gen {
				e.boundHits(res.ID(), v.Delegation)
			}
		}
		views = append(views, v)
	}
	e.views = memos // a vanished install's memo is dropped
	maps.DeleteFunc(e.reported, func(id string, _ string) bool { return memos[id] == nil })
	states := make(map[string]*health.States, len(runs))
	for _, r := range runs {
		st := e.states[r.res.ID()]
		if st == nil {
			st = health.NewStates()
		}
		states[r.res.ID()] = st
	}
	e.states = states // a vanished install's Stores are dropped
	if at := e.persist.persist(now, views, e.graceEnd(snap, served, firstSeen)); !at.IsZero() {
		next.add(at, false) // mature once now − since ≥ Window, or at a missing entry's grace end
	}
	for i, r := range runs {
		res, owned := r.res, r.owned
		var ver scopeverify.Result
		if r.hooks.Verifier != nil {
			ver = r.hooks.Verifier.Verify(scopeverify.Input{Install: res, Snapshot: snap, Served: served, Collected: col, Now: now, Views: e.decode})
		}
		if !ver.Matures.IsZero() {
			next.add(ver.Matures, true) // reported once now − since > persist
		}
		proc := processes(r.hooks.Process, res, owned, snap)
		mode := r.hooks.ProxyMode
		if mode == nil {
			mode = managed{}
		}
		rt := health.Runtime{States: states[res.ID()], Collected: col}
		var pc *printCtx
		if !e.cfg.NoMemo {
			pc = &printCtx{snap: snap, res: res, all: all, ver: &ver, views: views[i], kc: kc, cat: cat, col: col, proc: proc}
			rt.Print = func(set health.InputSet) (uint64, bool) { return e.inputPrint(set, pc) }
		}
		// The one interpreter both the findings and the API's policy reads use.
		interp := r.hooks.PolicyInterpreter
		if interp == nil {
			interp = health.PolicyInterpreterFor(r.checks)
		}
		rep := health.Evaluate(health.Input{Install: res, Owned: owned, Assignment: asg, Snapshot: snap, Served: served, KindsChange: kc, Catalog: cat,
			FirstSeen: firstSeen, Verify: ver, Now: now, Platform: e.cfg.Platform, ProxyMode: mode,
			Computed: views[i], Views: e.decode, Process: proc, GatewayAPI: gatewayAPI(r.sel), Rules: r.sel, Conditions: &r.conds,
			PolicyInterpreter: interp, Offline: offlineFor(e.cfg.Offline, r.hooks.Process)}, r.checks, rt)
		if !rep.Next.IsZero() {
			next.add(rep.Next, false) // a grace end or a check's WakeAt
		}
		diag := e.diagnosis(&rep, diagnose.Input{Install: res, Owned: owned, Snapshot: snap, Served: served, Views: e.decode, IDs: rt.States.GroupIDs()}, pc)
		// The index decodes through the cache, so it runs here under computeMu.
		ix := explore.Build(explore.Input{Install: res, Owned: owned, Assignment: asg, Snapshot: snap, Served: served, Health: rep, Views: e.decode,
			Computed: views[i], Conditions: &r.conds})
		m.Installs = append(m.Installs, InstallModel{Resolved: res, Owned: owned, Health: rep, Diagnosis: diag, Index: ix, Overview: overview.Build(res, owned, snap, served, rep, e.cfg.Platform),
			Rules: r.sel, Computed: views[i], Process: proc, PolicyInterpreter: interp})
	}
	maps.DeleteFunc(e.diags, func(id string, _ *diagMemo) bool { return states[id] == nil })
	m.Next = next.next
	p := &Published{Model: m, Source: Source{Cache: snap.Source, Kinds: kc.String(), Catalog: cat.Key(), Collected: col.Print, Stale: col.StalePrint(now)},
		ConfirmedAt: snap.TakenAt}
	return p
}

// reportedVersion is the version i's controller reports through its pack's
// Reported hook, without a leading "v". The last one is kept while col does not
// tell, such as a failed scrape, so the rule set does not flip; a value that is
// not a version, such as "undefined", is none.
func (e *Engine) reportedVersion(i install.Install, col collect.Snapshot) string {
	id, h := i.ID(), e.cfg.HooksFor(i)
	if h.Reported == nil {
		return e.reported[id]
	}
	v, told := h.Reported(i, col)
	switch v = strings.TrimPrefix(v, "v"); {
	case !told:
	case rulesets.IsVersion(v):
		e.reported[id] = v
	default:
		delete(e.reported, id)
	}
	return e.reported[id]
}

// capLimits maps a DelegationResult.Cap to its limit.
var capLimits = map[string]limits.Limit{computed.CapEdges: limits.DelegationEdges, computed.CapContexts: limits.DelegationContexts,
	computed.CapMatchers: limits.DelegationMatchers, computed.CapDepth: limits.DelegationDepth}

// boundHits records the bounds a fresh delegation computation of install id
// hit (rules §5.7): its first compute cap and the retention cap.
func (e *Engine) boundHits(id string, d computed.DelegationResult) {
	if l, ok := capLimits[d.Cap]; ok {
		e.cfg.Limits.Hit(l, id, "")
	}
	if d.RetentionCut {
		e.cfg.Limits.Hit(limits.DelegationRetained, id, "")
	}
}

// rulesFor selects i's rule set with its pack's hooks.
func (e *Engine) rulesFor(i install.Install) computed.Selection {
	h := e.cfg.HooksFor(i)
	var v string
	if h.Version != nil {
		v = h.Version(i)
	}
	if h.RulesFor == nil {
		return e.cfg.RulesFor(v)
	}
	return h.RulesFor(v)
}

// gatewayAPI is sel's Gateway API table, else the upstream one.
func gatewayAPI(sel computed.Selection) func(string) (string, bool) {
	if sel.GatewayAPI != nil {
		return sel.GatewayAPI
	}
	return rulesets.ExpectedGatewayAPI
}

// processes asks src for res's controller and the proxies of each Gateway it
// owns, and prints the result. A nil src reports no processes: every set is
// empty, not applicable.
func processes(src process.Source, res install.Resolved, owned *install.Owned, snap *cache.Snapshot) *health.ProcessData {
	d := &health.ProcessData{}
	if src != nil {
		d.Controller = src.Controller(res, snap)
	}
	if owned != nil && len(owned.Gateways) > 0 {
		d.Proxies = make(map[objects.Ref]process.Set, len(owned.Gateways))
		for _, gw := range owned.Gateways {
			ref := objects.RefOf(gw)
			if src != nil {
				d.Proxies[ref] = src.Proxies(res, ref, snap)
			} else {
				d.Proxies[ref] = process.Set{}
			}
		}
	}
	d.Print = processPrint(d)
	return d
}

// offlineFor is off for one install whose process source is src; nil live.
// Only the built-in process.Kube lets the controller 021 decide (bundle library design §6.3).
func offlineFor(off *health.Offline, src process.Source) *health.Offline {
	if off == nil {
		return nil
	}
	o := *off
	_, o.BuiltInProcess = src.(process.Kube)
	return &o
}

// managed is the proxy mode of an install whose pack has none: every proxy is
// run by the controller.
type managed struct{}

// Resolve implements proxymode.Resolver.
func (managed) Resolve(*unstructured.Unstructured, *cache.Snapshot, []kinds.Served) proxymode.Mode {
	return proxymode.Managed
}

// deadlines collects the earliest deadline not yet due at now.
type deadlines struct {
	now  time.Time
	next Deadline
}

// add considers a deadline at at; strict marks an "after at" predicate.
func (d *deadlines) add(at time.Time, strict bool) {
	if c := (Deadline{At: at, Strict: strict}); !c.Due(d.now) {
		d.next = Earliest(d.next, c)
	}
}

// Current returns the latest publication, or nil before the first.
func (e *Engine) Current() *Published { return e.cur.Load() }

// Installs returns the installs of the current model; the pack collectors read these.
func (e *Engine) Installs() []install.Install {
	p := e.Current()
	if p == nil {
		return nil
	}
	out := make([]install.Install, 0, len(p.Model.Installs))
	for _, i := range p.Model.Installs {
		out = append(out, i.Resolved.Install)
	}
	return out
}
