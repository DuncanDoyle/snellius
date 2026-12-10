// Package install discovers kgateway controller installs, resolves the
// namespace scope each one watches, and assigns resources to installs.
package install

import (
	"fmt"
	"sort"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/DuncanDoyle/snellius/pkg/cache"
)

// Install is one kgateway controller deployment and what the UI knows about it.
type Install struct {
	Namespace string
	Name      string
	// CustomID, when set, is the install ID; empty means "<namespace>.<name>".
	// It must pass ValidateID, or Discover leaves the install out (D-016).
	CustomID string
	// DisplayName names the install in the UI; empty means "namespace/name".
	DisplayName string
	Version     string
	// BaseVersion is the kgateway version a downstream build is based on, set by
	// its detector; empty means unknown. Rule-set selection reads it.
	BaseVersion string
	// ReportedVersion is the version the controller reports in
	// kgateway_build_info, without a leading "v"; empty when not reported.
	// The engine sets it from the controller metrics.
	ReportedVersion string
	Edition         string
	ControllerNames []string
	// Container is the name of the controller container (the source of the env-based settings).
	Container   string
	Deployment  *appsv1.Deployment
	Pods        []*corev1.Pod
	MetricsPort int32
	// ProxySelector selects this distribution's gateway proxy Deployments; Discover
	// fills it from the detector when Detect leaves it nil.
	ProxySelector labels.Selector
	// Impl names the pack whose detector claimed the install; "" is the core.
	Impl string
}

// ID returns the opaque install ID: CustomID, else "<namespace>.<name>".
// Namespace names hold no dots, so the Kubernetes ID is unique; clients must
// not rely on its structure (D-016).
func (i Install) ID() string {
	if i.CustomID != "" {
		return i.CustomID
	}
	return i.Namespace + "." + i.Name
}

// Display returns DisplayName, else "namespace/name", else the ID when there
// is no namespace or name to show.
func (i Install) Display() string {
	if i.DisplayName != "" {
		return i.DisplayName
	}
	if i.Namespace == "" || i.Name == "" {
		return i.ID()
	}
	return i.Namespace + "/" + i.Name
}

// Detector recognises the controller Deployments of one distribution.
// Detectors are tried in order; the first that matches wins.
type Detector interface {
	Name() string
	// ControllerSelector selects controller Deployments; the cache watches only these.
	ControllerSelector() labels.Selector
	// ControllerPodSelector selects the controller Pods the cache watches. It may
	// be broader than the Pod labels of one chart version: Discover attributes
	// Pods to an install through the Deployment's spec.selector.
	ControllerPodSelector() labels.Selector
	// ProxySelector selects the gateway proxy Deployments of this distribution.
	ProxySelector() labels.Selector
	// Detect returns the Install for d, or false if d is not this distribution's controller.
	Detect(d *appsv1.Deployment) (Install, bool)
}

// ProxyPodDetector is a Detector that selects its proxy Pods; without it the
// cache starts no proxy Pod watch for that distribution.
type ProxyPodDetector interface {
	ProxyPodSelector() labels.Selector
}

// Discover returns one Install per controller Deployment in snap, sorted by ID.
// An install whose ID fails ValidateID is left out and reported in errs.
func Discover(snap *cache.Snapshot, detectors []Detector) (out []Install, errs []error) {
	for _, d := range snap.Deployments {
		for _, det := range detectors {
			if !det.ControllerSelector().Matches(labels.Set(d.Labels)) {
				continue
			}
			in, ok := det.Detect(d)
			if !ok {
				continue
			}
			if err := ValidateID(in.ID()); err != nil {
				errs = append(errs, fmt.Errorf("detector %s, Deployment %s/%s: %w", det.Name(), d.Namespace, d.Name, err))
				break
			}
			// Checks rely on both; a detector may leave them unset.
			if in.Deployment == nil {
				in.Deployment = d
			}
			if in.ProxySelector == nil {
				in.ProxySelector = det.ProxySelector()
			}
			in.Pods = podsOf(d, snap.Pods)
			out = append(out, in)
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out, errs
}

func podsOf(d *appsv1.Deployment, pods []*corev1.Pod) []*corev1.Pod {
	sel, err := metav1.LabelSelectorAsSelector(d.Spec.Selector)
	if err != nil {
		return nil
	}
	var out []*corev1.Pod
	for _, p := range pods {
		if p.Namespace == d.Namespace && sel.Matches(labels.Set(p.Labels)) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Captured is a controller Deployment as an offline capture recorded it
// (bundle library design §6.2). The zero value matches nothing.
type Captured struct{ d *appsv1.Deployment }

// NewCaptured records d as captured; the caller must not change d afterwards.
func NewCaptured(d *appsv1.Deployment) Captured { return Captured{d: d} }

// Same reports whether d is the captured copy: equal namespace, name, UID,
// resourceVersion, generation, spec.replicas and status. A detector's edited copy is not.
func (c Captured) Same(d *appsv1.Deployment) bool {
	x := c.d
	return x != nil && d != nil && x.Namespace == d.Namespace && x.Name == d.Name && x.UID == d.UID &&
		x.ResourceVersion == d.ResourceVersion && x.Generation == d.Generation &&
		equality.Semantic.DeepEqual(x.Spec.Replicas, d.Spec.Replicas) && equality.Semantic.DeepEqual(x.Status, d.Status)
}
