package cache

import (
	"context"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	"github.com/DuncanDoyle/snellius/internal/cachefacts"
	"github.com/DuncanDoyle/snellius/internal/testutil"
)

// TestSelectionMatchesListOptions checks the plain-object selection rule against
// what the watches' LIST options select, for equality, set-based and multiple selectors.
func TestSelectionMatchesListOptions(t *testing.T) {
	must := func(s string) labels.Selector {
		sel, err := labels.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return sel
	}
	podSels := []labels.Selector{podSel, must("app in (gw, edge),tier!=canary")}
	proxySels := []labels.Selector{must("gateway.networking.k8s.io/gateway-name")}
	deploySels := []labels.Selector{deploySel, must("!skip,app=gw")}
	lbls := []map[string]string{
		nil, {"kgateway": "kgateway"}, {"kgateway": "other"}, {"app": "gw"}, {"app": "edge", "tier": "canary"},
		{"app": "gw", "skip": ""}, {"kgateway": "kgateway", "app.kubernetes.io/component": "controller"},
		{"gateway.networking.k8s.io/gateway-name": "edge"},
	}
	var objs []runtime.Object
	var all []metav1.Object
	for _, ns := range []string{"kgateway-system", "infra", "shop"} {
		for i, l := range lbls {
			name := ns + "-" + string(rune('a'+i))
			meta := metav1.ObjectMeta{Namespace: ns, Name: name, Labels: l, UID: types.UID("uid/" + name)}
			p, d := &corev1.Pod{ObjectMeta: meta}, &appsv1.Deployment{ObjectMeta: meta}
			d.UID += "-d"
			objs, all = append(objs, p, d), append(all, p, d)
		}
	}
	for name, namespaces := range map[string][]string{"cluster": nil, "scoped": {"shop", "infra", ""}} {
		t.Run(name, func(t *testing.T) {
			dyn, kube := testutil.Clients(t, objs...)
			s, err := ListOnce(context.Background(), Config{Dynamic: dyn, Kube: kube, Served: testutil.ServedUpstream(), Namespaces: namespaces,
				PodSelectors: podSels, ProxyPodSelectors: proxySels, DeploymentSelectors: deploySels})
			if err != nil {
				t.Fatal(err)
			}
			for kind, c := range map[string]struct {
				sels []labels.Selector
				got  []string
				pods bool
			}{
				"pods": {podSels, keys(s.Pods), true}, "proxy pods": {proxySels, keys(s.ProxyPods), true},
				"deployments": {deploySels, keys(s.Deployments), false},
			} {
				sel, err := cachefacts.NewSelection(c.sels, namespaces)
				if err != nil {
					t.Fatal(err)
				}
				var want []string
				for _, o := range all {
					if _, isPod := o.(*corev1.Pod); isPod == c.pods && sel.Matches(o) {
						want = append(want, o.GetNamespace()+"/"+o.GetName())
					}
				}
				slices.Sort(want)
				if len(want) == 0 || len(want) == len(all)/2 || !slices.Equal(c.got, want) {
					t.Errorf("%s: listed %v, rule selects %v", kind, c.got, want)
				}
			}
		})
	}
}

func keys[T metav1.Object](objs []T) []string {
	out := make([]string, len(objs))
	for i, o := range objs {
		out[i] = o.GetNamespace() + "/" + o.GetName()
	}
	slices.Sort(out)
	return out
}
