// Package rawkind reads the group and kind of an object from its raw fields, for the
// offline evidence model (bundle library design §6.4.1). It trusts nothing else in the object.
package rawkind

import (
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// GroupKind is the group and kind of raw apiVersion and kind values. Either one missing,
// empty, not a string, unparseable or without a version is any kind (the zero GroupKind):
// an unreadable apiVersion never reads as the core group.
func GroupKind(apiVersion, kind any) objects.GroupKind {
	av, _ := apiVersion.(string)
	k, _ := kind.(string)
	gv, err := schema.ParseGroupVersion(av)
	if av == "" || k == "" || err != nil || gv.Version == "" {
		return objects.GroupKind{}
	}
	return objects.GroupKind{Group: gv.Group, Kind: k}
}

// deployment is the kind whose served version Readable checks: offline evidence decides on it.
var deployment = objects.GroupKind{Group: "apps", Kind: "Deployment"}

// Readable reports whether apiVersion and kind name a group, version and kind, and a
// Deployment names apps/v1, the only version a cluster serves for it.
func Readable(apiVersion, kind any) bool {
	gk := GroupKind(apiVersion, kind)
	return gk != (objects.GroupKind{}) && (gk != deployment || apiVersion == "apps/v1")
}
