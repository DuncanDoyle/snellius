package cache

import (
	"context"
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/metadata"

	"github.com/DuncanDoyle/snellius/internal/cachefacts"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// CRDsGVR is the Access key of the Gateway API CRD metadata watch.
var CRDsGVR = schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}

// CRDsKind is the kind a check declares in its InputSet to read Snapshot.CRDs.
var CRDsKind = objects.GroupKind{Group: "apiextensions.k8s.io", Kind: "CustomResourceDefinition"}

// Annotations the Gateway API bundle sets on each of its CRDs.
const (
	BundleVersionAnnotation = cachefacts.BundleVersionAnnotation
	ChannelAnnotation       = cachefacts.ChannelAnnotation
)

// CRDMeta is the metadata of one Gateway API CRD.
type CRDMeta = cachefacts.CRDMeta

// crdInformer watches CRD metadata and keeps only the Gateway API groups.
// The API server cannot select CRDs by group, so the filter runs client-side.
func (c *Cache) crdInformer(md metadata.Interface) tracked {
	ri := md.Resource(CRDsGVR)
	t := c.informer(md, &metav1.PartialObjectMetadata{},
		func(ctx context.Context, o metav1.ListOptions) (runtime.Object, error) {
			l, err := ri.List(ctx, o)
			if err != nil {
				return nil, err
			}
			l.Items = slices.DeleteFunc(l.Items, func(m metav1.PartialObjectMetadata) bool { return !cachefacts.GatewayCRD(m.Name) })
			return l, nil
		},
		func(ctx context.Context, o metav1.ListOptions) (watch.Interface, error) {
			w, err := ri.Watch(ctx, o)
			if err != nil {
				return nil, err
			}
			return newFilterWatch(w, &c.running, func(e watch.Event) []watch.Event {
				if m, ok := e.Object.(*metav1.PartialObjectMetadata); ok && e.Type != watch.Bookmark && e.Type != watch.Error && !cachefacts.GatewayCRD(m.Name) {
					return nil
				}
				return []watch.Event{e}
			}), nil
		})
	t.setTransform(cachefacts.StripCRD)
	return t
}
