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
// The WATCH calls set the same option through cachefacts.LabelSelector, so LIST stands for both.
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
	// Written by hand: Pods b, g (kgateway=kgateway) and d, f (app in (gw, edge),
	// tier!=canary; e is canary); proxy Pods h (exists); Deployments g and d (!skip; f has skip).
	expected := map[string]map[string][]string{
		"cluster": {
			"pods": {"infra/infra-b", "infra/infra-d", "infra/infra-f", "infra/infra-g",
				"kgateway-system/kgateway-system-b", "kgateway-system/kgateway-system-d", "kgateway-system/kgateway-system-f", "kgateway-system/kgateway-system-g",
				"shop/shop-b", "shop/shop-d", "shop/shop-f", "shop/shop-g"},
			"proxy pods":  {"infra/infra-h", "kgateway-system/kgateway-system-h", "shop/shop-h"},
			"deployments": {"infra/infra-d", "infra/infra-g", "kgateway-system/kgateway-system-d", "kgateway-system/kgateway-system-g", "shop/shop-d", "shop/shop-g"},
		},
		"scoped": {
			"pods":        {"infra/infra-b", "infra/infra-d", "infra/infra-f", "infra/infra-g", "shop/shop-b", "shop/shop-d", "shop/shop-f", "shop/shop-g"},
			"proxy pods":  {"infra/infra-h", "shop/shop-h"},
			"deployments": {"infra/infra-d", "infra/infra-g", "shop/shop-d", "shop/shop-g"},
		},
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
				if !slices.Equal(c.got, want) {
					t.Errorf("%s: listed %v, rule selects %v", kind, c.got, want)
				}
				// Both sides read LabelSelector; the hand-written list catches a shared regression.
				if exp := expected[name][kind]; !slices.Equal(want, exp) {
					t.Errorf("%s: rule selects %v, want %v", kind, want, exp)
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
