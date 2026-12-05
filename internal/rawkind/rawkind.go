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
