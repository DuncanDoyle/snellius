// Package cachefacts holds the snapshot transforms: how a watched object
// becomes the facts and fingerprint a snapshot carries. pkg/cache applies them
// to its informer stores; an offline snapshot applies them to plain objects.
package cachefacts

import (
	"maps"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

// Access reports whether a kind can currently be read.
type Access struct {
	OK  bool   `json:"ok"`
	Err string `json:"error,omitempty"`
	// Denied marks an Err the API server returned as 403 Forbidden.
	Denied bool `json:"denied,omitempty"`
	// NotCollected marks an input an offline capture did not collect. Offline only; live never sets it.
	NotCollected bool `json:"notCollected,omitempty"`
}

// KindPrint summarises one kind's objects: their count and the wrapping sum
// of ObjHash over each object's (uid, resourceVersion), so order does not matter.
type KindPrint struct {
	Count int
	Hash  uint64
}

// addPrint counts one object in k. It is a function, not a method, so the
// pkg/cache alias of KindPrint gains no method.
func addPrint(k *KindPrint, uid types.UID, rv string) {
	k.Count++
	k.Hash += ObjHash(uid, rv)
}

// Fingerprint identifies the source data of a snapshot (D-019 §2). Keys are
// GVR.String(), including NamespacesGVR, PodsGVR and DeploymentsGVR; every
// kind with an Access entry has a Kinds entry, empty kinds included.
type Fingerprint struct {
	Kinds  map[string]KindPrint
	Access map[string]Access
	// NamespaceAccess is Snapshot.NamespaceAccess by GVR.String(); nil when cluster-wide.
	NamespaceAccess map[string]map[string]Access
}

// Equal reports whether f and o describe the same objects and access states.
func (f Fingerprint) Equal(o Fingerprint) bool {
	return maps.Equal(f.Kinds, o.Kinds) && maps.Equal(f.Access, o.Access) &&
		maps.EqualFunc(f.NamespaceAccess, o.NamespaceAccess, func(a, b map[string]Access) bool { return maps.Equal(a, b) })
}

// FNV-64a parameters and the splitmix64 increment.
const (
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
	golden    = 0x9e3779b97f4a7c15
)

// ObjHash mixes FNV-64a of uid, a NUL, and resourceVersion through splitmix64.
// FNV is inlined so the walk allocates nothing per object.
func ObjHash(uid types.UID, rv string) uint64 {
	h := uint64(fnvOffset)
	for i := 0; i < len(uid); i++ {
		h = (h ^ uint64(uid[i])) * fnvPrime
	}
	h *= fnvPrime // XOR with the NUL separator is a no-op
	for i := 0; i < len(rv); i++ {
		h = (h ^ uint64(rv[i])) * fnvPrime
	}
	x := h + golden
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// Printed is a store entry that carries its own ObjHash.
type Printed interface{ ObjPrint() uint64 }

// Printer accumulates KindPrints during a walk. The walk visits one kind's
// objects together, so the last kind's entry is cached.
type Printer struct {
	kinds map[schema.GroupVersionResource]*KindPrint
	last  schema.GroupVersionResource
	cur   *KindPrint
}

// Add counts o, a metav1.Object or a Printed entry.
func (p *Printer) Add(gvr schema.GroupVersionResource, o any) {
	if p.cur == nil || gvr != p.last {
		if p.kinds == nil {
			p.kinds = map[schema.GroupVersionResource]*KindPrint{}
		}
		if p.cur = p.kinds[gvr]; p.cur == nil {
			p.cur = &KindPrint{}
			p.kinds[gvr] = p.cur
		}
		p.last = gvr
	}
	if e, ok := o.(Printed); ok {
		p.cur.Count++
		p.cur.Hash += e.ObjPrint()
		return
	}
	m := o.(metav1.Object)
	addPrint(p.cur, m.GetUID(), m.GetResourceVersion())
}

// Finish keys the result by GVR.String() and gives every kind in access an
// entry; byNS is the per-namespace access, nil when cluster-wide.
func (p *Printer) Finish(access map[schema.GroupVersionResource]Access, byNS map[schema.GroupVersionResource]map[string]Access) Fingerprint {
	f := Fingerprint{Kinds: make(map[string]KindPrint, len(access)), Access: make(map[string]Access, len(access))}
	for gvr, a := range access {
		f.Access[gvr.String()] = a
		f.Kinds[gvr.String()] = KindPrint{}
	}
	if byNS != nil {
		f.NamespaceAccess = make(map[string]map[string]Access, len(byNS))
		for gvr, m := range byNS {
			f.NamespaceAccess[gvr.String()] = maps.Clone(m)
		}
	}
	for gvr, k := range p.kinds {
		f.Kinds[gvr.String()] = *k
	}
	return f
}
