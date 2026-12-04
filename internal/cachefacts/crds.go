package cachefacts

import (
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Annotations the Gateway API bundle sets on each of its CRDs.
const (
	BundleVersionAnnotation = "gateway.networking.k8s.io/bundle-version"
	ChannelAnnotation       = "gateway.networking.k8s.io/channel"
)

// gatewayAPIGroups are the API groups whose CRDs the cache keeps.
var gatewayAPIGroups = []string{"gateway.networking.k8s.io", "gateway.networking.x-k8s.io"}

// CRDMeta is the metadata of one Gateway API CRD.
type CRDMeta struct {
	Name, Group, BundleVersion, Channel string
}

// crdGroup is the group part of a CRD name, "<plural>.<group>".
func crdGroup(name string) string {
	_, g, _ := strings.Cut(name, ".")
	return g
}

// GatewayCRD reports whether the CRD called name is in a Gateway API group.
func GatewayCRD(name string) bool { return slices.Contains(gatewayAPIGroups, crdGroup(name)) }

// StripCRD keeps the name, identity and the two bundle annotations.
func StripCRD(o any) (any, error) {
	m, ok := o.(*metav1.PartialObjectMetadata)
	if !ok {
		return o, nil
	}
	out := &metav1.PartialObjectMetadata{TypeMeta: m.TypeMeta,
		ObjectMeta: metav1.ObjectMeta{Name: m.Name, UID: m.UID, ResourceVersion: m.ResourceVersion}}
	for _, k := range []string{BundleVersionAnnotation, ChannelAnnotation} {
		if v, ok := m.Annotations[k]; ok {
			if out.Annotations == nil {
				out.Annotations = map[string]string{}
			}
			out.Annotations[k] = v
		}
	}
	return out, nil
}

// CRDMetaOf projects a CRD's metadata.
func CRDMetaOf(m *metav1.PartialObjectMetadata) CRDMeta {
	return CRDMeta{Name: m.Name, Group: crdGroup(m.Name), BundleVersion: m.Annotations[BundleVersionAnnotation], Channel: m.Annotations[ChannelAnnotation]}
}
