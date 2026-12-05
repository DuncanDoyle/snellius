package offline

import (
	"cmp"
	"slices"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// anyNamespace reports whether d is in any namespace, cluster scope included.
func (d Domain) anyNamespace() bool { return !d.Cluster && d.Namespace == "" }

// overlaps reports whether d and e can hold the same object: their kinds match
// or one is any kind, and their namespaces match or one is any namespace.
func (d Domain) overlaps(e Domain) bool {
	kind := d.Kind == objects.GroupKind{} || e.Kind == objects.GroupKind{} || d.Kind == e.Kind
	ns := d.anyNamespace() || e.anyNamespace() || d.Cluster && e.Cluster || !d.Cluster && !e.Cluster && d.Namespace == e.Namespace
	return kind && ns
}

// touches reports whether r may hide an object in d (design §6.4.1).
func (r Rejection) touches(d Domain) bool {
	if r.NoObject {
		return false
	}
	return len(r.Domains) == 0 || slices.ContainsFunc(r.Domains, d.overlaps)
}

// listDomain is the domain l lists: Namespace lists are cluster-scoped, and a list
// with no namespace is cluster-wide, so in any namespace.
func listDomain(l List) Domain {
	if l.Kind == namespaceKind {
		return Domain{Kind: namespaceKind, Cluster: true}
	}
	return Domain{Kind: l.Kind, Namespace: l.Namespace}
}

// listDomains are the domains of every declaration of list id.
func listDomains(ls []List, id string) []Domain {
	var out []Domain
	for _, l := range ls {
		if l.ID == id && id != "" {
			out = append(out, listDomain(l))
		}
	}
	return out
}

// rawDomain is the kind and namespace read from u's raw fields without trusting
// the rest; a field that cannot be read is any.
func rawDomain(u *unstructured.Unstructured) Domain {
	if u == nil {
		return Domain{}
	}
	meta, _ := u.Object["metadata"].(map[string]any)
	ns, _ := meta["namespace"].(string)
	return Domain{Kind: rawGroupKind(u.Object["apiVersion"], u.Object["kind"]), Namespace: ns}
}

// rawGroupKind is the group and kind of raw apiVersion and kind values. Either one missing,
// empty, not a string or unparseable is any kind: never the core group (design §6.4.1).
func rawGroupKind(apiVersion, kind any) objects.GroupKind {
	av, _ := apiVersion.(string)
	k, _ := kind.(string)
	gv, err := schema.ParseGroupVersion(av)
	if av == "" || k == "" || err != nil || gv.Version == "" {
		return objects.GroupKind{}
	}
	return objects.GroupKind{Group: gv.Group, Kind: k}
}

// objectDomain is a usable object's own kind and namespace.
func objectDomain(u *unstructured.Unstructured) Domain {
	r := objects.RefOf(u)
	return Domain{Kind: objects.GroupKind{Group: r.Group, Kind: r.Kind}, Namespace: r.Namespace}
}

// belongs reports whether u is in l's domain (design §6.4.5). A Namespace object
// belongs to a Namespace list of its own name, as the projected Namespace files are.
func belongs(u *unstructured.Unstructured, l List) bool {
	r := objects.RefOf(u)
	if (objects.GroupKind{Group: r.Group, Kind: r.Kind}) != l.Kind {
		return false
	}
	if l.Kind == namespaceKind {
		return l.Namespace == "" || r.Name == l.Namespace
	}
	return l.Namespace == "" || r.Namespace == l.Namespace
}

// screen returns in with every observation as Kubernetes would read it back (design
// §10). An observation with no object, kind or name, or that does not round-trip,
// becomes a rejection with its raw UID and domain. in is not changed.
func screen(in Input) Input {
	obs := in.Observations
	in.Observations = make([]Observation, 0, len(obs))
	in.Rejections = slices.Clone(in.Rejections)
	for _, o := range obs {
		why := "observation without a kind or name"
		if o.Object != nil && o.Object.GetKind() != "" && o.Object.GetName() != "" {
			if u := normalized(o.Object); u != nil {
				o.Object = u
				in.Observations = append(in.Observations, o)
				continue
			}
			why = "observation does not read back as itself"
		}
		r := Rejection{Source: cmp.Or(o.Source, "an observation without a source"), Reason: why,
			Domains: append([]Domain{rawDomain(o.Object)}, listDomains(in.Lists, o.List)...)}
		if o.List != "" {
			r.Lists = []string{o.List}
		}
		if uid := rawUID(o.Object); uid != "" {
			r.UIDs = append(r.UIDs, uid)
		}
		in.Rejections = append(in.Rejections, r)
	}
	return in
}

// membership is assembly's own rejections for list IDs and members (design §6.4.5):
// an empty or repeated list ID, a member naming an undeclared list, and a member
// outside its list's domain.
func membership(in Input) []Rejection {
	var out []Rejection
	count := map[string]int{}
	for _, l := range in.Lists {
		count[l.ID]++
	}
	reported := map[string]bool{}
	for _, l := range in.Lists {
		if (count[l.ID] > 1 || l.ID == "") && !reported[l.ID] {
			reported[l.ID] = true
			var ds []Domain
			for _, d := range in.Lists {
				if d.ID == l.ID {
					ds = append(ds, listDomain(d))
				}
			}
			out = append(out, Rejection{Source: "list " + l.ID, Reason: "list ID empty or repeated", Domains: ds, Lists: []string{l.ID}})
		}
	}
	for _, o := range in.Observations {
		if o.List == "" || count[o.List] > 1 {
			continue // an independent read, or a repeated ID already rejected
		}
		i := slices.IndexFunc(in.Lists, func(l List) bool { return l.ID == o.List })
		switch {
		case i < 0:
			out = append(out, Rejection{Source: o.Source, Reason: "names a list that is not declared", Domains: []Domain{objectDomain(o.Object)}})
		case !belongs(o.Object, in.Lists[i]):
			out = append(out, Rejection{Source: o.Source, Reason: "member outside its list's domain",
				Domains: []Domain{listDomain(in.Lists[i]), objectDomain(o.Object)}, Lists: []string{o.List}})
		}
	}
	return out
}
