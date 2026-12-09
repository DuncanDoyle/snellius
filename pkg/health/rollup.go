package health

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"reflect"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

var sevRank = map[Severity]int{SeverityError: 0, SeverityWarning: 1, SeverityInfo: 2}

// rank orders severities; one outside the known set ranks last.
func rank(s Severity) int {
	if r, ok := sevRank[s]; ok {
		return r
	}
	return len(sevRank)
}

// RollUp computes the state: error > unknown > warning > healthy (design §5.3).
// A not-available check result never makes the state unknown.
func RollUp(fs []Finding, cs []CheckResult) State {
	for _, f := range fs {
		if f.Severity == SeverityError {
			return StateError
		}
	}
	for _, c := range cs {
		if c.Required && !c.OK && c.Unavailable == "" {
			return StateUnknown
		}
	}
	for _, f := range fs {
		if f.Severity == SeverityWarning {
			return StateWarning
		}
	}
	return StateHealthy
}

// ShownTo reports whether a viewer without the full read sees f (D-106): an
// own-object finding when its resource and every object it named are
// readable, a collection finding when its resource, if any, is. A named
// object also counts when a NamedReadable may read it by name; a strict basis needs both. A derived
// finding needs the full read, under which Project is not called.
func (f *Finding) ShownTo(rd Readable) bool {
	switch {
	case f.class == ClassOwn:
		if f.Resource == nil || !rd.Ref(*f.Resource) {
			return false
		}
		nr, named := rd.(NamedReadable)
		lr, lists := rd.(ListReadable)
		strict := f.Basis != nil && f.Basis.Strict
		for _, r := range f.Basis.refs() {
			switch {
			// A strict basis asks list on the kind in the namespace, then the name. A reader
			// that cannot answer one of them answers it with Ref, as canNamed falls back to can.
			case strict && lists && !lr.List(objects.GroupKind{Group: r.Group, Kind: r.Kind}, r.Namespace),
				strict && !lists && !rd.Ref(r),
				strict && named && !nr.Named(r),
				strict && !named && !rd.Ref(r):
				return false
			case !strict && !rd.Ref(r) && (!named || !nr.Named(r)):
				return false
			}
		}
		return true
	case f.Basis.collection():
		return f.Resource == nil || rd.Ref(*f.Resource)
	}
	return false
}

// Project is rep as a viewer without the full read sees it: the findings
// ShownTo them, in order and without Group, counted again; each check result
// whole when it is a collection failure, else "Not checked"; and the state
// rolled up from those. So install-wide unknown comes only from collection
// failures. A nil rd is the full read and returns rep unchanged.
func Project(rep Report, rd Readable) Report {
	if rd == nil {
		return rep
	}
	out := rep
	out.Findings = make([]Finding, 0, len(rep.Findings))
	out.Counts = map[Severity]int{}
	for i := range rep.Findings {
		if f := rep.Findings[i]; f.ShownTo(rd) {
			f.Group = "" // the viewer's grouping is set per viewer
			if f.class != ClassOwn {
				f.Detail = f.Basis.fixedText() // the API server's text may name objects or namespaces
			}
			out.Findings = append(out.Findings, f)
			out.Counts[f.Severity]++
		}
	}
	out.Checks = make([]CheckResult, len(rep.Checks))
	for i, c := range rep.Checks {
		if c.Collection {
			c.Error, c.Detail = c.fixed, ""
		} else {
			c = CheckResult{Name: c.Name, Required: c.Required, CollectedAt: c.CollectedAt, OK: true, NotAssessed: true}
		}
		out.Checks[i] = c
	}
	out.State = RollUp(out.Findings, out.Checks)
	return out
}

// FromEvents reports whether f comes from Kubernetes Events: KGWUI-020's probe failures.
func (f *Finding) FromEvents() bool { return f.Code == CodeProbeFailing }

// OnCRD reports whether f is on a CustomResourceDefinition: KGWUI-022's bundle skew quotes its annotations.
func (f *Finding) OnCRD() bool {
	return f.Resource != nil && f.Resource.Group == cache.CRDsKind.Group && f.Resource.Kind == cache.CRDsKind.Kind
}

// Withhold is rep for a full reader who may not list Events or CRDs, as
// events and crds say (D-110): without findings from them and, for Events,
// the probe check "Not checked" unless a collection failure, as Project shows
// them, and for CRDs no CRD comparison note; counted and rolled up again.
func Withhold(rep Report, events, crds bool) Report {
	out := rep
	out.Findings = slices.DeleteFunc(slices.Clone(rep.Findings), func(f Finding) bool { return events && f.FromEvents() || crds && f.OnCRD() })
	out.Counts = map[Severity]int{}
	for _, f := range out.Findings {
		out.Counts[f.Severity]++
	}
	out.Checks = slices.Clone(rep.Checks)
	for i, c := range out.Checks {
		if events && c.Name == probesCheckName && !c.Collection {
			out.Checks[i] = CheckResult{Name: c.Name, Required: c.Required, CollectedAt: c.CollectedAt, OK: true, NotAssessed: true}
		}
		if crds && c.crdNoted {
			out.Checks[i].Detail, out.Checks[i].crdNoted = c.noCRDNote, false
		}
	}
	out.State = RollUp(out.Findings, out.Checks)
	return out
}

// Evaluate runs checks and assembles a Report. Findings are in a fixed
// order (severity, code, resource, parentRef, message, detail), so a list
// does not reorder between polls. A finding with a severity outside error,
// warning and info becomes a warning whose detail names the original, so a
// check can neither hide a problem from the roll-up nor invent a severity.
// Checks run in order, each with its Store from rt.States; a grace read
// inside the grace period wakes the report at the grace end (Report.Next).
// A check without Clock reuses its memo while its input print holds and its wake time is not due (§16.2).
// Every finding gets its ID; one without Since gets its first-seen time from its check's Store (design §5.1).
// When every check returns the same findings slice as in the last Evaluate (a memo hit,
// or a rerun with equal findings), the findings are that report's slice, shared and
// with the Group values diagnose.Build set on it.
// Without a PolicyInterpreter, checks that include the kgateway checks read kgateway's policies as its pack does.
func Evaluate(in Input, checks []Check, rt Runtime) Report {
	in = in.withPolicyInterpreter(checks)
	r := Report{Install: in.Install.ID(), Counts: map[Severity]int{}, CollectedAt: in.Now}
	if in.Offline != nil {
		r.Offline = &OfflineReport{}
	}
	memoize := rt.Print != nil && rt.States != nil && in.Offline == nil
	var outputs map[string]CheckOutput
	var outPrints map[string]uint64 // output prints of the checks a later check reads
	inputs := make([]InputSet, len(checks))
	for i, c := range checks {
		if inputs[i] = c.Inputs(); len(inputs[i].Checks) > 0 && outputs == nil {
			outputs = make(map[string]CheckOutput, len(checks))
		}
		if memoize && len(inputs[i].Checks) > 0 {
			if outPrints == nil {
				outPrints = map[string]uint64{}
			}
			for _, dep := range inputs[i].Checks {
				outPrints[dep] = 0
			}
		}
	}
	// Run every check first so the findings are allocated once.
	runs := make([][]Finding, len(checks))
	held := memoize // every run is its check's memo findings, read-only and kept by the memo
	n := 0
	for i, c := range checks {
		var fs []Finding
		var cr CheckResult
		var wake time.Time
		var out uint64
		skip := false
		if in.Offline != nil { // offline, a check with no decide-now branch does not run (design §6.4.4)
			cr, skip = offlineDisabled(c, in, r.Offline)
		}
		if !skip {
			fs, cr, wake, out = evaluateOne(in, c, inputs[i], rt, memoize, outputs, outPrints)
			if in.Offline != nil { // before dependent checks read the output and before roll-up (design §7.1)
				fs, cr = offlineRewrite(c, in, fs, cr, r.Offline)
			}
		}
		if held {
			m := rt.States.memos[c.Name()]
			held = m != nil && sameSlice(m.findings, fs)
		}
		runs[i] = fs
		n += len(fs)
		r.Checks = append(r.Checks, cr)
		if outputs != nil {
			outputs[c.Name()] = CheckOutput{Findings: fs, Result: cr}
		}
		if _, read := outPrints[c.Name()]; read {
			outPrints[c.Name()] = out
		}
		if !wake.IsZero() && (r.Next.IsZero() || wake.Before(r.Next)) {
			r.Next = wake
		}
	}
	if held && sameRuns(runs, rt.States.merged.runs) {
		r.Findings = rt.States.merged.findings
	} else {
		r.Findings = merge(runs, n)
		if memoize {
			rt.States.merged = merged{findings: r.Findings}
			if held { // runs are memos' findings, held anyway; a Clock check's slice is never kept alive
				rt.States.merged.runs = runs
			}
		}
	}
	for _, f := range r.Findings {
		r.Counts[f.Severity]++
	}
	r.State = RollUp(r.Findings, r.Checks)
	if in.Offline != nil {
		r.State = rollUpOffline(r.Findings, r.Checks)
	}
	return r
}

// sameRuns reports whether every run is the same slice as in last: memo findings are
// read-only, so the same slice means the same findings. An empty run matches an empty one.
func sameRuns(runs, last [][]Finding) bool {
	if len(runs) != len(last) {
		return false
	}
	for i, fs := range runs {
		if !sameSlice(fs, last[i]) {
			return false
		}
	}
	return true
}

// sameSlice reports whether a and b are the same slice; two empty ones are.
func sameSlice(a, b []Finding) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// merge returns runs' n findings in one sorted slice, an unknown severity made a warning.
func merge(runs [][]Finding, n int) []Finding {
	all := make([]Finding, 0, n)
	for _, fs := range runs {
		for _, f := range fs {
			if _, known := sevRank[f.Severity]; !known {
				note := fmt.Sprintf("unrecognised severity %q", f.Severity)
				f.Detail = strings.TrimSuffix(note+": "+f.Detail, ": ")
				f.Severity = SeverityWarning
			}
			all = append(all, f)
		}
	}
	return sortFindings(all)
}

// evaluateOne runs c, or reuses its memo, and returns its findings, result,
// wake time and, when a later check reads it (outPrints has its name), its
// output print. A rerun whose findings equal its memo's returns the memo's slice.
func evaluateOne(in Input, c Check, set InputSet, rt Runtime, memoize bool, outputs map[string]CheckOutput,
	outPrints map[string]uint64,
) (fs []Finding, cr CheckResult, wake time.Time, out uint64) {
	var key uint64
	keyed := false
	if memoize && !set.Clock {
		if key, keyed = rt.Print(set); keyed {
			for _, dep := range set.Checks {
				key = mix(key, outPrints[dep])
			}
		}
	}
	if keyed {
		if m := rt.States.memos[c.Name()]; m != nil && m.print == key && (m.wake.IsZero() || m.wake.After(in.Now) && m.times == timesPrint(in, set, rt.Collected)) {
			if at, fresh := m.stamp.restamp(in, set, rt.Collected, m.result.CollectedAt); fresh {
				cr = m.result
				cr.CollectedAt = at
				// Run did not execute, so the memo's kept IDs stand in for its Retain calls.
				pruneSince(rt.States.stores[c.Name()], m.keep)
				if _, read := outPrints[c.Name()]; read {
					out = stampPrint(m.out, at)
				}
				return m.findings, cr, m.wake, out
			}
		}
	}
	ctx := runContext(in, c, set, rt, outputs)
	fs, cr = c.Run(ctx)
	fs, cr = confine(c, fs, cr, ctx.sink.owned)
	if ctx.sink.hold != nil {
		cr.Hold = ctx.sink.hold
	}
	wake = ctx.sink.wake
	sinces := identify(in.Install.ID(), in.Now, fs, ctx.State, rt.States.checkIDs(c.Name()))
	var keep map[string]bool
	// When every since entry was just read and none is retained, none is stale.
	if keyed || len(ctx.sink.retained) > 0 || sinceEntries(ctx.State) != sinces {
		keep = keepOf(fs, ctx.sink.retained)
		pruneSince(ctx.State, keep)
	}
	if keyed {
		if m := rt.States.memos[c.Name()]; m != nil && len(m.findings) == len(fs) && reflect.DeepEqual(m.findings, fs) {
			fs = m.findings // equal findings keep their slice, so the merged report and diagnosis stay reused
		}
	}
	var base uint64
	if _, read := outPrints[c.Name()]; read {
		base = outputPrint(fs, cr)
		out = stampPrint(base, cr.CollectedAt)
	}
	if keyed {
		m := &memo{print: key, findings: fs, result: cr, wake: wake, stamp: stampOf(in, set, rt.Collected, cr.CollectedAt), out: base, keep: keep}
		if !wake.IsZero() {
			m.times = timesPrint(in, set, rt.Collected)
		}
		rt.States.memos[c.Name()] = m
	} else if memoize {
		delete(rt.States.memos, c.Name())
	}
	return fs, cr, wake, out
}

// runContext returns c's RunContext: its Store, a fresh sink, and in with
// FirstSeen wrapped so a read inside the grace period wakes at its end.
func runContext(in Input, c Check, inputs InputSet, rt Runtime, outputs map[string]CheckOutput) RunContext {
	var st *Store
	if rt.States != nil {
		st = rt.States.store(c.Name())
	} else {
		st = NewStore()
	}
	ctx := RunContext{Input: in, State: st, sink: &runSink{}, inputs: inputs, outputs: outputs, collected: rt.Collected}
	// The closure captures only what it reads, not a heap copy of in.
	sink, seen, now := ctx.sink, in.FirstSeen, in.Now
	ctx.FirstSeen = func(u *unstructured.Unstructured) time.Time {
		t := firstSeenBy(seen, u)
		if end := t.Add(Grace); now.Before(end) { // in grace while now − t < Grace
			if sink.wake.IsZero() || end.Before(sink.wake) {
				sink.wake = end
			}
		}
		return t
	}
	return ctx
}

// sortFindings sorts fs stably by compareFindings, in place. It sorts indexes
// and then moves each Finding once, as moving whole Findings per swap dominated a large report's sort.
func sortFindings(fs []Finding) []Finding {
	perm := make([]int32, len(fs))
	for i := range perm {
		perm[i] = int32(i) // #nosec G115 -- a finding count fits in int32
	}
	slices.SortStableFunc(perm, func(a, b int32) int { return compareFindings(fs[a], fs[b]) })
	// Apply perm one cycle at a time: fs[k] takes fs[perm[k]].
	for k := range perm {
		if perm[k] < 0 {
			continue
		}
		tmp, j := fs[k], k
		for int(perm[j]) != k {
			next := int(perm[j])
			fs[j], perm[j] = fs[next], -1
			j = next
		}
		fs[j], perm[j] = tmp, -1
	}
	return fs
}

// compareFindings orders by severity, code, resource, parentRef, message and
// detail. Each key is compared only when the earlier ones tie.
func compareFindings(a, b Finding) int {
	if a.Severity != b.Severity {
		if c := cmp.Compare(rank(a.Severity), rank(b.Severity)); c != 0 {
			return c
		}
	}
	if c := cmp.Compare(a.Code, b.Code); c != 0 {
		return c
	}
	if c := compareOptRefs(a.Resource, b.Resource); c != 0 {
		return c
	}
	if a.parent != nil || b.parent != nil {
		if c := compareParents(a.parent, b.parent); c != 0 {
			return c
		}
	}
	if c := cmp.Compare(a.Message, b.Message); c != 0 {
		return c
	}
	return cmp.Compare(a.Detail, b.Detail)
}

// compareOptRefs orders findings without a resource first.
func compareOptRefs(a, b *objects.Ref) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return compareRefs(*a, *b)
}

// compareRefs orders by group, kind, namespace and name.
func compareRefs(a, b objects.Ref) int { return a.Compare(b) }

func compareParents(pa, pb *objects.ParentRef) int {
	var a, b objects.ParentRef
	if pa != nil {
		a = *pa
	}
	if pb != nil {
		b = *pb
	}
	return cmp.Or(compareRefs(a.Ref(), b.Ref()), cmp.Compare(a.SectionName, b.SectionName), cmp.Compare(a.Port, b.Port))
}

// mix folds v into h: an FNV-1a step, then the splitmix64 finaliser.
func mix(h, v uint64) uint64 {
	x := (h^v)*1099511628211 + 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// stampPrint folds CollectedAt into an output print, so a restamp reruns the checks that read it.
func stampPrint(base uint64, at time.Time) uint64 {
	return mix(mix(base, uint64(at.UnixNano())), fnvString(at.Location().String())) //nolint:gosec // hashed bits
}

// fnvString is FNV-64a of s.
func fnvString(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

// outputPrint is FNV-64a over every field of fs and of cr but CollectedAt,
// which stampPrint adds so a memo can restamp it.
func outputPrint(fs []Finding, cr CheckResult) uint64 {
	h := fnv.New64a()
	var b [8]byte
	u64 := func(v uint64) {
		binary.LittleEndian.PutUint64(b[:], v)
		_, _ = h.Write(b[:])
	}
	str := func(s string) {
		u64(uint64(len(s))) // length prefix keeps adjacent strings apart
		_, _ = h.Write([]byte(s))
	}
	flag := func(v bool) {
		if v {
			u64(1)
		} else {
			u64(0)
		}
	}
	ref := func(r objects.Ref) { str(r.Group); str(r.Kind); str(r.Namespace); str(r.Name) }
	at := func(t *time.Time) {
		if flag(t != nil); t != nil {
			u64(uint64(t.UnixNano()))
			str(t.Location().String())
		}
	}
	u64(uint64(len(fs)))
	for _, f := range fs {
		str(f.ID)
		str(f.Group)
		str(f.Code)
		str(f.Slug)
		str(string(f.Severity))
		str(f.Install)
		if flag(f.Resource != nil); f.Resource != nil {
			ref(*f.Resource)
		}
		str(f.Message)
		str(f.Detail)
		at(f.Since)
		flag(f.Restricted)
		u64(uint64(len(f.Evidence)))
		for _, e := range f.Evidence {
			ref(e)
		}
		at(f.ResourceSince)
		if flag(f.Facts != nil); f.Facts != nil {
			js, _ := json.Marshal(f.Facts) // evidence types marshal without error
			str(string(js))
		}
		if flag(f.parent != nil); f.parent != nil {
			ref(f.parent.Ref())
			str(f.parent.SectionName)
			u64(uint64(f.parent.Port)) //nolint:gosec // hashed bits; the sign does not matter
		}
		if flag(f.Compare != nil); f.Compare != nil {
			str(f.Compare.Key)
			str(f.Compare.Reason)
		}
	}
	str(cr.Name)
	flag(cr.OK)
	flag(cr.Required)
	str(cr.Error)
	str(cr.Detail)
	flag(cr.Pending)
	str(string(cr.Unavailable))
	u64(uint64(len(cr.Gaps)))
	for _, g := range cr.Gaps {
		ref(g.Gateway)
		str(string(g.Unavailable))
		str(g.Reason)
	}
	u64(uint64(len(cr.Withheld)))
	for _, w := range cr.Withheld {
		ref(w.Gateway)
		at(&w.First)
		at(&w.Last)
	}
	str(cr.ControllerLogs)
	if flag(cr.Hold != nil); cr.Hold != nil {
		at(&cr.Hold.Until)
		u64(uint64(cr.Hold.Count)) //nolint:gosec // hashed bits
		str(cr.Hold.Reason)
	}
	return h.Sum64()
}
