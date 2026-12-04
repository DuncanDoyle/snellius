package cache

import (
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/DuncanDoyle/snellius/internal/cachefacts"
)

// KindPrint summarises one kind's objects: their count and the wrapping sum
// of each object's (uid, resourceVersion) hash, so order does not matter.
type KindPrint = cachefacts.KindPrint

// Fingerprint identifies the source data of a snapshot (D-019 §2). Keys are
// GVR.String(), including NamespacesGVR, PodsGVR and DeploymentsGVR; every
// kind with an Access entry has a Kinds entry, empty kinds included.
type Fingerprint = cachefacts.Fingerprint

// Fingerprinter returns the fingerprint of the live source data.
type Fingerprinter interface{ Fingerprint() Fingerprint }

// Fingerprint walks the stores as Snapshot does, without copying or decoding
// anything, so it equals the Source of a snapshot taken from the same data.
func (c *Cache) Fingerprint() Fingerprint {
	var p cachefacts.Printer
	access, _ := c.walk(func(gvr schema.GroupVersionResource, o any) { p.Add(gvr, o) })
	return p.Finish(access.all, access.byNS)
}
