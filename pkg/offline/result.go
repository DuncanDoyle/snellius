package offline

import (
	"cmp"
	"slices"
	"time"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/pkg/engine"
	"github.com/DuncanDoyle/snellius/pkg/health"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// Convergence values; an offline run never knows whether config converged.
const convergenceUnknown = "unknown"

// Branch outcome states.
const (
	branchDecided       = "decided"
	branchCouldNotCheck = "could-not-check"
)

// Result is the one assessment of an offline run.
type Result struct {
	// Snellius is the module version that computed it.
	Snellius   string
	CapturedAt time.Time
	// Convergence is "unknown" for every Gateway in this release.
	Convergence string
	Installs    []InstallResult
	Coverage    []CoverageNote
	// assessed are the comparison keys decide-now branches assessed; only Compare reads them.
	assessed map[string]bool
}

// InstallResult is one install's offline outcome.
type InstallResult struct {
	Install string
	// State is never healthy offline.
	State health.State
	// Findings are the findings decided offline.
	Findings []health.Finding
	Branches []BranchOutcome
}

// BranchOutcome is whether one branch of one check decided offline.
type BranchOutcome struct {
	Check, Branch string
	Codes         []string
	// State is "decided" or "could-not-check".
	State string
	// Reason is generic text that names no object.
	Reason string
}

// Recorded is one capture-time finding. The caller decodes its own report.
type Recorded struct {
	Install, ID, Code string
	// Key and Reason are the comparison data; empty in reports that carry none.
	Key, Reason string
	Severity    health.Severity
	Resource    *objects.Ref
}

// DiffClass classifies a recorded or recomputed finding.
type DiffClass string

// The four difference classes.
const (
	// Changed: the exact key matches a decided finding whose severity, or reason token when both have one, differs.
	Changed DiffClass = "changed"
	// ClearedOffline: the exact key was assessed in this run and is not among the decided findings.
	ClearedOffline DiffClass = "cleared-offline"
	// UndecidedOffline: any other recorded entry, including a legacy match whose reason cannot be compared.
	UndecidedOffline DiffClass = "undecided-offline"
	// NewOffline: a decided finding whose key no recorded entry has.
	NewOffline DiffClass = "new-offline"
)

// Difference is one recorded or recomputed finding that is not the same in both.
type Difference struct {
	Class      DiffClass
	Key        string
	Recorded   *Recorded
	Recomputed *health.Finding
}

// result builds the Result of model m over in.
func result(in Input, m *engine.Model, asm *assembly) *Result {
	r := &Result{Snellius: Version(), CapturedAt: in.End, Convergence: convergenceUnknown, assessed: map[string]bool{},
		Coverage: slices.Concat(in.Notes, asm.notes)}
	// Every list that is not complete, as given or after assembly, says why.
	for _, l := range in.Lists {
		switch st := asm.lists[l.ID]; {
		case l.State != Complete:
			why := string(cmp.Or(l.State, NotCollected))
			if l.Reason != "" {
				why += ": " + l.Reason
			}
			r.Coverage = append(r.Coverage, CoverageNote{Input: l.ID, Reason: why})
		case st == nil || !st.complete:
			r.Coverage = append(r.Coverage, CoverageNote{Input: l.ID, Reason: "not complete: a rejection touches it, or a member conflicts or does not decode"})
		}
	}
	for _, im := range m.Installs {
		ir := InstallResult{Install: im.Resolved.ID(), State: im.Health.State, Findings: slices.Clone(im.Health.Findings)}
		if ir.State == health.StateHealthy { // rollUpOffline never gives it; fail closed regardless
			ir.State = health.StateUnknown
		}
		if off := im.Health.Offline; off != nil {
			for _, k := range off.Assessed {
				r.assessed[k] = true
			}
			for _, b := range off.Branches {
				o := BranchOutcome{Check: b.Check, Branch: b.Branch, Codes: slices.Clone(b.Codes), State: branchCouldNotCheck, Reason: b.Reason}
				if b.Decided {
					o.State = branchDecided
				}
				ir.Branches = append(ir.Branches, o)
			}
		}
		d := im.Resolved.Deployment
		if d != nil && !slices.ContainsFunc(in.Installs, func(s InstallScope) bool { return s.Namespace == d.Namespace && s.Deployment == d.Name }) {
			r.Coverage = append(r.Coverage, CoverageNote{Input: "install " + ir.Install, Reason: "the capture did not select this install"})
		}
		r.Installs = append(r.Installs, ir)
	}
	return r
}

// Compare classifies recorded against r per finding on exact comparison keys.
// A recorded entry without comparison data matches on install, code and
// resource for KGWUI-005 and the controller KGWUI-021 only; every other one is undecided offline.
func Compare(recorded []Recorded, r *Result) []Difference {
	decided := map[string]*health.Finding{}
	var order []string
	for i := range r.Installs {
		for j := range r.Installs[i].Findings {
			f := &r.Installs[i].Findings[j]
			if f.Compare != nil {
				if _, dup := decided[f.Compare.Key]; !dup {
					order = append(order, f.Compare.Key)
				}
				decided[f.Compare.Key] = f
			}
		}
	}
	keys := make([]string, len(recorded))
	count := map[string]int{}
	for i, rec := range recorded {
		keys[i] = keyOf(rec)
		if keys[i] != "" {
			count[keys[i]]++
		}
	}
	var out []Difference
	for i := range recorded {
		rec, k := recorded[i], keys[i]
		d := Difference{Class: UndecidedOffline, Key: k, Recorded: &rec}
		f, found := decided[k]
		switch {
		case k == "" || count[k] > 1: // missing or ambiguous
		case found:
			d.Recomputed = f
			switch {
			case f.Severity != rec.Severity:
				d.Class = Changed
			case rec.Reason == "": // a legacy entry's reason cannot be compared
			case rec.Reason != f.Compare.Reason:
				d.Class = Changed
			default:
				continue // the same finding
			}
		case r.assessed[k]:
			d.Class = ClearedOffline
		}
		out = append(out, d)
	}
	for _, k := range order {
		if count[k] == 0 {
			out = append(out, Difference{Class: NewOffline, Key: k, Recomputed: decided[k]})
		}
	}
	return out
}

// keyOf is rec's comparison key: its own, or for a legacy KGWUI-005 or a legacy
// KGWUI-021 on a Deployment the key of its install and resource; "" when it has
// none or its key contradicts its install, code or resource.
func keyOf(rec Recorded) string {
	switch {
	case rec.Key != "":
		p, ok := comparekey.Parse(rec.Key)
		if !ok || p.Install() != rec.Install || p.Code() != rec.Code || rec.Resource != nil && p.Subject() != *rec.Resource {
			return ""
		}
		return rec.Key
	case rec.Resource == nil:
	case rec.Code == health.CodeControllerNotReady:
		return comparekey.Key(rec.Install, rec.Code, comparekey.BranchControllerNotReady, *rec.Resource, "")
	case rec.Code == health.CodeRolloutStuck && rec.Resource.Group == "apps" && rec.Resource.Kind == "Deployment":
		// A proxy 021 sits on its Gateway, so a Deployment is the controller's.
		return comparekey.Key(rec.Install, rec.Code, comparekey.BranchRolloutController, *rec.Resource, "")
	}
	return ""
}
