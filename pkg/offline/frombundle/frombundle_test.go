package frombundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/DuncanDoyle/kgwbundle"

	"github.com/DuncanDoyle/snellius/internal/comparekey"
	"github.com/DuncanDoyle/snellius/pkg/health"
	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/offline"
)

// Paths and keys of the writer/clean fixture's controller Deployment.
const (
	installCopy  = "install/kgateway-system/kgateway.yaml"
	workloadCopy = "workloads/kgateway-system/deployments.yaml"
	installID    = "kgateway-system.kgateway"
)

// decidedState is a decided branch outcome.
const decidedState = "decided"

var controllerRef = objects.Ref{Group: "apps", Kind: "Deployment", Namespace: "kgateway-system", Name: "kgateway"}

// fixture returns the bytes of a kgwbundle conformance archive, located through the module cache.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/DuncanDoyle/kgwbundle").Output()
	if err != nil {
		t.Fatalf("locate kgwbundle: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "testdata", "conformance", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// rebuild returns archive with each member whose bundle path edits names
// rewritten, and the manifest's recorded sizes updated to match.
func rebuild(t *testing.T, archive []byte, edits map[string]func(string) string) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	type member struct {
		hdr  *tar.Header
		data []byte
	}
	var ms []member
	sizes := map[string]int{}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		_, rel, _ := strings.Cut(h.Name, "/")
		if edit := edits[rel]; edit != nil {
			if after := edit(string(data)); after != string(data) {
				data = []byte(after)
				sizes[rel] = len(data)
			} else {
				t.Fatalf("edit of %s changed nothing", rel)
			}
		}
		ms = append(ms, member{h, data})
	}
	for i, m := range ms {
		if _, rel, _ := strings.Cut(m.hdr.Name, "/"); rel == kgwbundle.ManifestFile {
			var env map[string]any
			if err := json.Unmarshal(m.data, &env); err != nil {
				t.Fatal(err)
			}
			for _, it := range env["item"].(map[string]any)["items"].([]any) {
				if n, ok := sizes[it.(map[string]any)["path"].(string)]; ok {
					it.(map[string]any)["size"] = n
				}
			}
			if ms[i].data, err = json.MarshalIndent(env, "", "  "); err != nil {
				t.Fatal(err)
			}
		}
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, m := range ms {
		m.hdr.Size = int64(len(m.data))
		if err := tw.WriteHeader(m.hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(m.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// replace is an edit that replaces each match of re with repl.
func replace(re, repl string) func(string) string {
	r := regexp.MustCompile(re)
	return func(s string) string { return r.ReplaceAllString(s, repl) }
}

// both applies edit to both copies of the controller Deployment.
func both(edit func(string) string) map[string]func(string) string {
	return map[string]func(string) string{installCopy: edit, workloadCopy: edit}
}

// input reads archive and converts it.
func input(t *testing.T, archive []byte) offline.Input {
	t.Helper()
	b, err := kgwbundle.Read(bytes.NewReader(archive), kgwbundle.ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	in, err := Input(b)
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// runOn runs in and returns its one install.
func runOn(t *testing.T, in offline.Input) (*offline.Result, offline.InstallResult) {
	t.Helper()
	r, err := offline.Run(context.Background(), in, offline.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Installs) != 1 || r.Installs[0].Install != installID {
		t.Fatalf("installs %+v; want %s", r.Installs, installID)
	}
	return r, r.Installs[0]
}

// outcome returns check's branch outcomes.
func outcome(ir offline.InstallResult, check string) []string {
	var out []string
	for _, b := range ir.Branches {
		if b.Check == check {
			out = append(out, b.State)
		}
	}
	return out
}

// recorded005 is a recorded 005 on the clean controller, exact or legacy.
func recorded005(exact bool) offline.Recorded {
	r := offline.Recorded{Install: installID, Code: health.CodeControllerNotReady, Severity: health.SeverityError, Resource: &controllerRef}
	if exact {
		r.Key = comparekey.Key(installID, health.CodeControllerNotReady, comparekey.BranchControllerNotReady, controllerRef, "")
		r.Reason = comparekey.ReasonNotReady
	}
	return r
}

func classes(ds []offline.Difference) []offline.DiffClass {
	var out []offline.DiffClass
	for _, d := range ds {
		out = append(out, d.Class)
	}
	return out
}

// writer/clean: 005 decides; a recorded 005 on the ready controller with current
// status clears; other branches, including ones OK live, could not check; the install is unknown.
func TestCleanDecides005AndClears(t *testing.T) {
	in := input(t, fixture(t, "writer/clean.tar.gz"))
	if want := []offline.InstallScope{{Namespace: "kgateway-system", Deployment: "kgateway", Chosen: "detected"}}; !slices.Equal(in.Installs, want) {
		t.Fatalf("installs %+v; want %+v", in.Installs, want)
	}
	r, ir := runOn(t, in)
	if got := outcome(ir, "controller pods"); !slices.Equal(got, []string{decidedState}) || len(ir.Findings) != 0 {
		t.Fatalf("005: %v, findings %+v; want decided with none", got, ir.Findings)
	}
	for _, check := range []string{"backend status", "status progress"} {
		if got := outcome(ir, check); len(got) == 0 || slices.Contains(got, decidedState) {
			t.Errorf("%s: %v; want could not check", check, got)
		}
	}
	if ir.State != health.StateUnknown {
		t.Errorf("state %s; want unknown", ir.State)
	}
	for _, exact := range []bool{true, false} {
		if got := classes(offline.Compare([]offline.Recorded{recorded005(exact)}, r)); !slices.Equal(got, []offline.DiffClass{offline.ClearedOffline}) {
			t.Errorf("recorded 005 (exact %v): %v; want cleared offline", exact, got)
		}
	}
}

// Stale or unset generations read could not check and do not clear, even when
// the old status shows every replica ready (design §7.2).
func TestStaleStatusCouldNotCheck(t *testing.T) {
	for name, edits := range map[string]map[string]func(string) string{
		"generation 2, observed 1": both(replace(`(\n\s+)generation: 1\n`, "${1}generation: 2\n")),
		"generation 0":             both(replace(`(\n\s+)(generation|observedGeneration): 1\n`, "${1}${2}: 0\n")),
	} {
		r, ir := runOn(t, input(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), edits)))
		if got := outcome(ir, "controller pods"); slices.Contains(got, decidedState) || len(ir.Findings) != 0 {
			t.Errorf("%s: 005 %v, findings %+v; want could not check", name, got, ir.Findings)
		}
		if got := classes(offline.Compare([]offline.Recorded{recorded005(true)}, r)); !slices.Equal(got, []offline.DiffClass{offline.UndecidedOffline}) {
			t.Errorf("%s: recorded 005 %v; want undecided offline", name, got)
		}
	}
}

// A legacy 005 with the same severity and no reason token is undecided offline, not changed.
func TestLegacy005SameSeverityIsUndecided(t *testing.T) {
	notReady := both(replace(`(\n\s+)readyReplicas: 1\n`, "${1}readyReplicas: 0\n"))
	r, ir := runOn(t, input(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), notReady)))
	if len(ir.Findings) != 1 {
		t.Fatalf("findings %+v; want the 005", ir.Findings)
	}
	if got := classes(offline.Compare([]offline.Recorded{recorded005(false)}, r)); !slices.Equal(got, []offline.DiffClass{offline.UndecidedOffline}) {
		t.Errorf("legacy 005: %v; want undecided offline", got)
	}
	if got := classes(offline.Compare([]offline.Recorded{recorded005(true)}, r)); len(got) != 0 {
		t.Errorf("exact 005 with the same reason: %v; want no difference", got)
	}
}

// A bundle whose install/ and workloads/ copies of the controller differ reads
// could not check and does not clear (review r3 #7).
func TestDifferingCopiesCouldNotCheck(t *testing.T) {
	edits := map[string]func(string) string{installCopy: replace(`resourceVersion: "287"`, `resourceVersion: "286"`)}
	r, ir := runOn(t, input(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), edits)))
	if got := outcome(ir, "controller pods"); slices.Contains(got, decidedState) {
		t.Errorf("005 %v; want could not check", got)
	}
	if got := classes(offline.Compare([]offline.Recorded{recorded005(true)}, r)); !slices.Equal(got, []offline.DiffClass{offline.UndecidedOffline}) {
		t.Errorf("recorded 005 %v; want undecided offline", got)
	}
}

// An install Input.Installs does not list reads could not check, with a note.
func TestUnlistedInstallCouldNotCheck(t *testing.T) {
	in := input(t, fixture(t, "writer/clean.tar.gz"))
	in.Installs = nil
	r, ir := runOn(t, in)
	if got := outcome(ir, "controller pods"); slices.Contains(got, decidedState) || ir.State != health.StateUnknown {
		t.Errorf("005 %v, state %s; want could not check and unknown", got, ir.State)
	}
	if !slices.ContainsFunc(r.Coverage, func(n offline.CoverageNote) bool { return n.Input == "install "+installID }) {
		t.Errorf("coverage %+v; want a note for the install", r.Coverage)
	}
}

// Boundary: only frombundle imports kgwbundle, and pkg/offline imports no client-go package.
func TestImportBoundary(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}}{{range .Imports}} {{.}}{{end}}`, "github.com/DuncanDoyle/snellius/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		pkg, imports := fields[0], fields[1:]
		for _, imp := range imports {
			if strings.HasPrefix(imp, "github.com/DuncanDoyle/kgwbundle") && pkg != "github.com/DuncanDoyle/snellius/pkg/offline/frombundle" {
				t.Errorf("%s imports %s", pkg, imp)
			}
			if strings.HasPrefix(pkg, "github.com/DuncanDoyle/snellius/pkg/offline") && strings.HasPrefix(imp, "k8s.io/client-go/") {
				t.Errorf("%s imports %s", pkg, imp)
			}
		}
	}
}
