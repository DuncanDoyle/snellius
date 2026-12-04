package cachefacts

import (
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

// Namespaces deduplicates and sorts namespaces, dropping empty names; nil,
// meaning cluster-wide, when none is left.
func Namespaces(namespaces []string) []string {
	out := slices.DeleteFunc(slices.Clone(namespaces), func(ns string) bool { return ns == "" })
	slices.Sort(out)
	if out = slices.Compact(out); len(out) == 0 {
		return nil
	}
	return out
}

// LabelSelector is the LIST and WATCH label selector option a watch of sel sends.
func LabelSelector(sel labels.Selector) string { return sel.String() }

// Selection is the Pods or Deployments a set of label-selected watches reads:
// objects in a requested namespace that match one of the selectors.
type Selection struct {
	namespaces []string
	selectors  []labels.Selector
}

// NewSelection builds the selection of watches with selectors in namespaces
// (cluster-wide when none). Each selector is parsed from its LabelSelector
// option, as the API server does, so both paths read one rule.
func NewSelection(selectors []labels.Selector, namespaces []string) (Selection, error) {
	s := Selection{namespaces: Namespaces(namespaces)}
	for _, sel := range selectors {
		p, err := labels.Parse(LabelSelector(sel))
		if err != nil {
			return Selection{}, err
		}
		s.selectors = append(s.selectors, p)
	}
	return s, nil
}

// Matches reports whether o is in a requested namespace and matches one selector.
func (s Selection) Matches(o metav1.Object) bool {
	if s.namespaces != nil && !slices.Contains(s.namespaces, o.GetNamespace()) {
		return false
	}
	set := labels.Set(o.GetLabels())
	return slices.ContainsFunc(s.selectors, func(sel labels.Selector) bool { return sel.Matches(set) })
}
