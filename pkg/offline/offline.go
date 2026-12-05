// Package offline runs the engine once on one capture of a cluster, such as a
// support bundle, with no cluster and no network call. Only the branches that one
// capture can prove decide; every other branch reads "could not check", and no
// offline install is healthy. Compare classifies capture-time findings against the run.
package offline

import (
	"context"
	"log/slog"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/engine"
	"github.com/DuncanDoyle/snellius/pkg/extension"
	"github.com/DuncanDoyle/snellius/pkg/health"
	"github.com/DuncanDoyle/snellius/pkg/install"
	"github.com/DuncanDoyle/snellius/pkg/kinds"
	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/setup"
)

// Input is one observation of a cluster. Completeness is per listing domain;
// anything not listed as complete is not complete.
type Input struct {
	// Start and End bound the capture; End is the engine's Now.
	Start, End time.Time
	// Observations are every usable object, each with where it came from.
	Observations []Observation
	// Lists state, per input and listing domain, whether the observations
	// that name that list are the whole population.
	Lists []List
	// Discovery is what the API server served, per group version.
	Discovery Discovery
	// Installs are the installs the capture selected, with how.
	Installs []InstallScope
	// ResourceBound is the -n bound; WorkloadNamespaces the requested
	// workload namespaces (nil for all); OutsideBound those -n left out.
	ResourceBound      string
	WorkloadNamespaces []string
	OutsideBound       []string
	// Excluded counts the objects the capture left out on purpose.
	Excluded []Exclusion
	// UnreliableMessages are objects whose messages or label values redaction
	// may have rewritten.
	UnreliableMessages map[objects.Ref]bool
	// Notes are the inputs the capture could not cover, with why.
	Notes []CoverageNote
	// Rejections are the reads and members the run cannot use. An adapter that
	// rebuilds or merges an Input must keep them: dropping one can clear more.
	Rejections []Rejection
}

// Rejection is one read or member that holds, or may hold, an object the run
// cannot use. Coverage, list completeness, UID claims and the controller
// decisions read its fields; Reason is only for people.
type Rejection struct {
	Source, Reason string
	// Domains are where an object it may hold could be; none means anywhere.
	Domains []Domain
	// NoObject marks a member whose content type holds no object, such as a
	// log: it hides no copy, and Domains are not read.
	NoObject bool
	// Lists are the IDs of the lists it leaves not complete.
	Lists []string
	// UIDs are the string metadata.uid values read from its raw bytes.
	UIDs []types.UID
}

// Domain is one place an object could be. A zero Kind is any kind; Cluster
// is cluster-scoped; an empty Namespace without Cluster is any namespace.
type Domain struct {
	Kind      objects.GroupKind
	Namespace string
	Cluster   bool
}

// Observation is one usable object and its provenance.
type Observation struct {
	Object *unstructured.Unstructured
	// Source names the read, such as a bundle path; List is the ID of the
	// list it belongs to, or "" for an independent read.
	Source, List string
	// Observed is when it was read; zero when the source does not say.
	Observed Window
}

// ListState is what one list proves about its listing domain.
type ListState string

// List states. Only Complete proves a whole population.
const (
	Complete     ListState = "complete"
	Filtered     ListState = "filtered"
	Denied       ListState = "denied"
	Failed       ListState = "failed"
	NotCollected ListState = "not-collected"
)

// List is one list read: its kind, its namespace ("" for cluster-wide) and
// what it proves.
type List struct {
	ID        string
	Kind      objects.GroupKind
	Namespace string
	State     ListState
	Reason    string
	// Since is the domain's time filter: older objects were left out on
	// purpose. Non-zero only with State Filtered.
	Since    time.Time
	Observed Window
}

// Window is a time span; both ends are zero when unknown.
type Window struct{ Start, End time.Time }

// Discovery is what the API server served, per group version.
type Discovery struct {
	// GroupVersions are keyed "group/version", or "version" for the core group.
	GroupVersions map[string]GroupVersion
	// Complete means GroupVersions accounts for every group version: one it
	// omits is absent, and its Unknown entries stay unknown. When false, an
	// omitted group version is unknown and no group is known to lack a kind.
	Complete bool
}

// GroupVersion is discovery's answer for one group version.
type GroupVersion struct {
	State DiscoveryState
	// Resources are the resources a served group version lists.
	Resources []Resource
}

// Resource is one served resource and its kind.
type Resource struct{ Name, Kind string }

// DiscoveryState says whether a group version is served.
type DiscoveryState string

// Discovery states.
const (
	GroupVersionServed  DiscoveryState = "served"
	GroupVersionAbsent  DiscoveryState = "absent"
	GroupVersionUnknown DiscoveryState = "unknown"
)

// InstallScope is one install the capture selected: its controller Deployment
// and how it was chosen, such as "flag" or "detected".
type InstallScope struct {
	Namespace, Deployment, Chosen string
}

// Exclusion counts the objects of one kind the capture left out, and why.
type Exclusion struct {
	Kind   objects.GroupKind
	Reason string
	Count  int
}

// CoverageNote names an input the run could not evaluate, and why.
type CoverageNote struct {
	Input, Reason string
}

// Options tune Run.
type Options struct {
	// Registry is the core and packs to run; nil means extension.New().
	Registry *extension.Registry
	// Pinned is one install ID; empty runs all.
	Pinned string
}

// staticSnapshot serves one snapshot.
type staticSnapshot struct{ s *cache.Snapshot }

// Snapshot implements cache.Snapshotter.
func (s staticSnapshot) Snapshot() *cache.Snapshot { return s.s }

// Run assembles the snapshot, runs a fresh engine once in offline mode and
// returns its one assessment. It makes no network call.
func Run(ctx context.Context, in Input, o Options) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, asm, err := config(in, o)
	if err != nil {
		return nil, err
	}
	return result(in, engine.New(cfg).Compute(), asm), nil
}

// config is the engine configuration of one offline run over in and its assembly.
func config(in Input, o Options) (engine.Config, *assembly, error) {
	in = screen(in) // every later step reads only the normalized observations and the rejections
	reg := o.Registry
	if reg == nil {
		reg = extension.New()
	}
	served, unknown, cat := resolve(in.Discovery, reg.Kinds, in.Observations)
	cfg, err := setup.EngineConfig(served, setup.Options{Pinned: o.Pinned}, reg)
	if err != nil {
		return engine.Config{}, nil, err
	}
	pods, deployments, proxyPods := setup.Selectors(reg)
	asm, err := assemble(in, served, unknown, pods, deployments, proxyPods)
	if err != nil {
		return engine.Config{}, nil, err
	}
	asm.notes = append(asm.notes, discoveryNotes(in.Discovery, unknown)...)
	fixed := fixedClock{at: in.End}
	cfg.Snapshots = staticSnapshot{asm.snap}
	cfg.Catalog = func() kinds.Catalog { return cat }
	cfg.Clock, cfg.Now = fixed, fixed.Now
	// The scope verifier is off: no controller metrics reach an offline run.
	cfg.Verifier = nil
	hooks := cfg.HooksFor
	cfg.HooksFor = func(i install.Install) engine.Hooks {
		h := hooks(i)
		h.Verifier = nil
		return h
	}
	cfg.Offline = &health.Offline{Controllers: asm.controllers}
	cfg.Logger = slog.New(slog.DiscardHandler)
	cfg.NoMemo = true
	return cfg, asm, nil
}
