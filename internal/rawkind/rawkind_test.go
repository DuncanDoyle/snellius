package rawkind

import (
	"testing"

	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// Only a readable apiVersion with a version and a non-empty kind names a group and kind.
func TestGroupKind(t *testing.T) {
	deployment := objects.GroupKind{Group: "apps", Kind: "Deployment"}
	for _, c := range []struct {
		name     string
		av, kind any
		want     objects.GroupKind
	}{
		{"apps/v1 Deployment", "apps/v1", "Deployment", deployment},
		{"core v1 Pod", "v1", "Pod", objects.GroupKind{Kind: "Pod"}},
		{"no apiVersion", nil, "Deployment", objects.GroupKind{}},
		{"empty apiVersion", "", "Deployment", objects.GroupKind{}},
		{"apiVersion not a string", int64(1), "Deployment", objects.GroupKind{}},
		{"unparseable apiVersion", "a/b/c", "Deployment", objects.GroupKind{}},
		{"group without version", "apps/", "Deployment", objects.GroupKind{}},
		{"no kind", "apps/v1", nil, objects.GroupKind{}},
		{"kind not a string", "apps/v1", int64(7), objects.GroupKind{}},
	} {
		if got := GroupKind(c.av, c.kind); got != c.want {
			t.Errorf("%s: %+v; want %+v", c.name, got, c.want)
		}
	}
}

// A Deployment is readable only as apps/v1; other kinds need any readable apiVersion.
func TestReadable(t *testing.T) {
	for _, c := range []struct {
		av, kind any
		want     bool
	}{
		{"apps/v1", "Deployment", true},
		{"apps/", "Deployment", false},
		{"apps/v2", "Deployment", false},
		{"apps/v1beta2", "Deployment", false},
		{"v1", "Deployment", true}, // core Deployment is another kind, not apps/Deployment
		{"v1", "Pod", true},
		{"", "Pod", false},
		{"apps/v1", nil, false},
	} {
		if got := Readable(c.av, c.kind); got != c.want {
			t.Errorf("%v %v: %v; want %v", c.av, c.kind, got, c.want)
		}
	}
}
