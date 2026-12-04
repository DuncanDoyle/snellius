package offline_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DuncanDoyle/kgwbundle"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/DuncanDoyle/snellius/pkg/offline"
	"github.com/DuncanDoyle/snellius/pkg/offline/frombundle"
)

// assembled converts one kgwbundle conformance fixture and returns its assembled access and Catalog.
func assembled(t *testing.T, name string) (map[schema.GroupVersionResource]bool, func(string) bool) {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/DuncanDoyle/kgwbundle").Output()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "testdata", "conformance", name))
	if err != nil {
		t.Fatal(err)
	}
	b, err := kgwbundle.Read(bytes.NewReader(data), kgwbundle.ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	in, err := frombundle.Input(b)
	if err != nil {
		t.Fatal(err)
	}
	access, cat, err := offline.Assembled(in)
	if err != nil {
		t.Fatal(err)
	}
	ok := map[schema.GroupVersionResource]bool{}
	for gvr, a := range access {
		ok[gvr] = a.OK
	}
	return ok, cat.Known
}

// Assembled coverage of the converted fixtures (design §13.1): which kinds an offline snapshot can read, and the Catalog.
func TestFixtureAssembly(t *testing.T) {
	gvr := func(r string) schema.GroupVersionResource {
		return schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: r}
	}
	kinds := []string{"gateways", "gatewayclasses", "httproutes"}

	// Resource kinds are never complete in this release (D-158), so no snapshot reads them.
	for _, f := range []string{"writer/clean.tar.gz", "writer/outside-bound.tar.gz"} {
		ok, known := assembled(t, f)
		for _, r := range kinds {
			if ok[gvr(r)] {
				t.Errorf("%s: %s readable", f, r)
			}
		}
		if !known("gateway.networking.k8s.io") || !known("apps") {
			t.Errorf("%s: a group unknown to the Catalog of a complete discovery", f)
		}
	}

	ok, known := assembled(t, "writer/partial-discovery.tar.gz")
	if known("batch") || !known("apps") || ok[gvr("gateways")] {
		t.Errorf("partial-discovery: batch known %v, apps known %v, gateways readable %v", known("batch"), known("apps"), ok[gvr("gateways")])
	}

	if _, known = assembled(t, "writer/v0.1.1.tar.gz"); known("apps") {
		t.Error("v0.1.1: the Catalog knows a group")
	}
}
