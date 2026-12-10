package cache

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"

	"github.com/DuncanDoyle/snellius/internal/cachefacts"
	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// Access keys of the Service and EndpointSlice watches.
var (
	ServicesGVR       = schema.GroupVersionResource{Version: "v1", Resource: "services"}
	EndpointSlicesGVR = schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}
)

// The kinds a check declares in its InputSet to read Snapshot.Services and Snapshot.EndpointSlices.
var (
	ServicesKind       = objects.GroupKind{Kind: "Service"}
	EndpointSlicesKind = objects.GroupKind{Group: "discovery.k8s.io", Kind: "EndpointSlice"}
)

// ServiceFact is what the cache keeps of a Service.
type ServiceFact = cachefacts.ServiceFact

// ServicePort is one Service port. Target is the numeric target port, the
// port itself when unset, and 0 when the target port is a name; TargetName
// is that name. Protocol is "TCP" when unset.
type ServicePort = cachefacts.ServicePort

// SlicePort is one EndpointSlice port; an unnamed port has the name "".
type SlicePort = cachefacts.SlicePort

// SliceFact is what the cache keeps of an EndpointSlice. A Service may have
// several, so slices are never merged. Ready[i] counts the slice's ready
// endpoints for Ports[i]; an endpoint with ready unset counts as ready.
// Total counts every endpoint, ready or not. AddressType is the slice's
// family, such as "IPv4"; a dual-stack Service has a slice per family.
type SliceFact = cachefacts.SliceFact

// serviceEntry is what a Service store holds: the fact, the resource version
// the informer compares, and the fingerprint hash of (uid, resourceVersion).
type serviceEntry struct {
	print uint64
	rv    string
	fact  ServiceFact
}

// sliceEntry is serviceEntry for an EndpointSlice, with the slice's own name.
type sliceEntry struct {
	print    uint64
	rv, name string
	fact     SliceFact
}

// GetObjectMeta gives the informer the key and resource version it reads; it has no UID.
func (e *serviceEntry) GetObjectMeta() metav1.Object {
	return &metav1.ObjectMeta{Namespace: e.fact.Namespace, Name: e.fact.Name, ResourceVersion: e.rv}
}

// GetObjectMeta gives the informer the key and resource version it reads; it has no UID.
func (e *sliceEntry) GetObjectMeta() metav1.Object {
	return &metav1.ObjectMeta{Namespace: e.fact.Namespace, Name: e.name, ResourceVersion: e.rv}
}

// ObjPrint implements cachefacts.Printed.
func (e *serviceEntry) ObjPrint() uint64 { return e.print }

// ObjPrint implements cachefacts.Printed.
func (e *sliceEntry) ObjPrint() uint64 { return e.print }

// stripService keeps only a Service's fact; labels, selector and IPs never reach the store.
func stripService(o any) (any, error) {
	svc, ok := o.(*corev1.Service)
	if !ok {
		return o, nil
	}
	return &serviceEntry{print: cachefacts.ObjHash(svc.UID, svc.ResourceVersion), rv: svc.ResourceVersion, fact: cachefacts.ServiceFactOf(svc)}, nil
}

// stripSlice keeps only an EndpointSlice's fact; addresses, nodes and targets never reach the store.
func stripSlice(o any) (any, error) {
	es, ok := o.(*discoveryv1.EndpointSlice)
	if !ok {
		return o, nil
	}
	return &sliceEntry{print: cachefacts.ObjHash(es.UID, es.ResourceVersion), rv: es.ResourceVersion, name: es.Name, fact: cachefacts.SliceFactOf(es)}, nil
}

// serviceInformer watches the Services of namespace ns ("" for all), cut down to a ServiceFact's fields.
func (c *Cache) serviceInformer(kube kubernetes.Interface, ns string) tracked {
	svcs := kube.CoreV1().Services(ns)
	t := c.informer(kube, &corev1.Service{},
		func(ctx context.Context, o metav1.ListOptions) (runtime.Object, error) { return svcs.List(ctx, o) },
		func(ctx context.Context, o metav1.ListOptions) (watch.Interface, error) { return svcs.Watch(ctx, o) })
	t.namespace = ns
	t.setTransform(stripService)
	return t
}

// sliceInformer watches the EndpointSlices of namespace ns ("" for all), cut down to a SliceFact's fields.
func (c *Cache) sliceInformer(kube kubernetes.Interface, ns string) tracked {
	es := kube.DiscoveryV1().EndpointSlices(ns)
	t := c.informer(kube, &discoveryv1.EndpointSlice{},
		func(ctx context.Context, o metav1.ListOptions) (runtime.Object, error) { return es.List(ctx, o) },
		func(ctx context.Context, o metav1.ListOptions) (watch.Interface, error) { return es.Watch(ctx, o) })
	t.namespace = ns
	t.setTransform(stripSlice)
	return t
}
