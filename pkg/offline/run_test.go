package offline

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/DuncanDoyle/snellius/pkg/extension"
	"github.com/DuncanDoyle/snellius/pkg/health"
)

// holding is a downstream check that holds one item for a minute and raises a
// finding; it records the clock it saw and how often it ran.
type holding struct {
	seen *[]time.Time
}

func (holding) Name() string            { return "downstream hold" }
func (holding) Inputs() health.InputSet { return health.InputSet{Clock: true} }
func (h holding) Run(ctx health.RunContext) ([]health.Finding, health.CheckResult) {
	*h.seen = append(*h.seen, ctx.Now)
	ctx.Hold(ctx.Now.Add(time.Minute), 1, "waiting")
	return []health.Finding{{Code: "DOWN-001", Severity: health.SeverityWarning, Message: "held"}},
		health.CheckResult{Name: "downstream hold", OK: true, CollectedAt: ctx.Now}
}

// reading is a downstream check that reads the holding check's output.
type reading struct {
	got *[]health.CheckResult
}

func (reading) Name() string            { return "downstream reader" }
func (reading) Inputs() health.InputSet { return health.InputSet{Checks: []string{"downstream hold"}} }
func (r reading) Run(ctx health.RunContext) ([]health.Finding, health.CheckResult) {
	if out, ok := ctx.Output("downstream hold"); ok {
		*r.got = append(*r.got, out.Result)
	}
	return nil, health.CheckResult{Name: "downstream reader", OK: true, CollectedAt: ctx.Now}
}

// A downstream check registered through a pack, with a Hold, reads could not
// check; its dependants see no hold; the clock stays at the capture end (design §1, §13.2).
func TestDownstreamHoldCouldNotCheck(t *testing.T) {
	var seen []time.Time
	var got []health.CheckResult
	reg := extension.New(extension.WithChecks("DOWN-", holding{seen: &seen}, reading{got: &got}))
	in := plain(t, controller(1, 1), true)
	for range 2 {
		r, err := Run(t.Context(), in, Options{Registry: reg})
		if err != nil {
			t.Fatal(err)
		}
		ir := r.Installs[0]
		for _, check := range []string{"downstream hold", "downstream reader"} {
			i := slices.IndexFunc(ir.Branches, func(b BranchOutcome) bool { return b.Check == check })
			if i < 0 || ir.Branches[i].State != branchCouldNotCheck {
				t.Errorf("%s: branches %+v; want could not check", check, ir.Branches)
			}
		}
		if slices.ContainsFunc(ir.Findings, func(f health.Finding) bool { return f.Code == "DOWN-001" }) || ir.State != health.StateUnknown {
			t.Errorf("findings %+v, state %s; want no downstream finding and unknown", ir.Findings, ir.State)
		}
	}
	// One Compute per run, each at the capture end: the hold never matures.
	if len(seen) != 2 || !seen[0].Equal(end) || !seen[1].Equal(end) {
		t.Errorf("the check saw %v; want the capture end once per run", seen)
	}
	// The dependant reads the rewritten output: could not check, with no hold.
	if len(got) != 2 {
		t.Fatalf("the dependant read the output %d times; want once per run", len(got))
	}
	for _, cr := range got {
		if cr.OK || cr.Unavailable != health.AvailNotCollected || cr.Hold != nil {
			t.Errorf("the dependant saw %+v; want not collected and no hold", cr)
		}
	}
}

// Two runs on the same input give equal results (design §13.2).
func TestTwoRunsAreEqual(t *testing.T) {
	d := stuck(1, 1)
	in := plain(t, d, true)
	r1, r2 := run(t, in), run(t, in)
	if !reflect.DeepEqual(r1, r2) {
		t.Errorf("runs differ:\n%+v\n%+v", r1, r2)
	}
	if len(r1.Installs[0].Findings) == 0 || len(r1.assessed) == 0 {
		t.Errorf("run %+v; want a decided finding and assessed keys, so the comparison means something", r1.Installs[0])
	}
}
