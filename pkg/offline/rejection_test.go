package offline

import (
	"testing"

	"k8s.io/apimachinery/pkg/types"

	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// A caller's rejection reaches the same rules as assembly's own (design §6.4.5): it blocks the
// installs whose evidence domain it touches, and its list and UIDs, and nothing else.
func TestCallerRejections(t *testing.T) {
	base := func() Input {
		in := installsIn("a", "b")
		in.Lists = []List{{ID: "deps-b", Kind: deploymentKind, Namespace: "b", State: Complete}}
		in.Observations = []Observation{{Object: toU(t, ctrlIn("a")), Source: "get a"}, {Object: toU(t, ctrlIn("b")), Source: "list b", List: "deps-b"}}
		return in
	}
	for _, c := range []struct {
		name string
		rej  Rejection
		want map[string][]DiffClass
	}{
		{"a Deployment response in A", Rejection{Source: "page 2 of a", Domains: []Domain{{Kind: deploymentKind, Namespace: "a"}}}, map[string][]DiffClass{"a": undecided, "b": cleared}},
		{"anywhere", Rejection{Source: "lost"}, map[string][]DiffClass{"a": undecided, "b": undecided}},
		{"a log", Rejection{Source: "log", NoObject: true}, map[string][]DiffClass{"a": cleared, "b": cleared}},
		{"Pods in A", Rejection{Source: "pods a", Domains: []Domain{{Kind: objects.GroupKind{Kind: "Pod"}, Namespace: "a"}}}, map[string][]DiffClass{"a": cleared, "b": cleared}},
		{"any kind, cluster-scoped", Rejection{Source: "classes", Domains: []Domain{{Cluster: true}}}, map[string][]DiffClass{"a": cleared, "b": cleared}},
		{"B's list", Rejection{Source: "pods b", NoObject: true, Lists: []string{"deps-b"}}, map[string][]DiffClass{"a": cleared, "b": undecided}},
		{"A's UID", Rejection{Source: "unusable", NoObject: true, UIDs: []types.UID{ctrlIn("a").UID}}, map[string][]DiffClass{"a": undecided, "b": cleared}},
	} {
		in := base()
		in.Rejections = []Rejection{c.rej}
		got, _ := classesIn(t, in, "a", "b")
		wantClasses(t, c.name, got, c.want)
	}
}
