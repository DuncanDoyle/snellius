package frombundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"maps"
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
func rebuild(t *testing.T, archive []byte, edits map[string]func(string) string, manifest ...func(map[string]any)) []byte {
	t.Helper()
	return transform(t, archive, func(rel string, data []byte) (string, []byte) {
		edit := edits[rel]
		if edit == nil {
			return rel, data
		}
		after := edit(string(data))
		if after == string(data) {
			t.Fatalf("edit of %s changed nothing", rel)
		}
		return rel, []byte(after)
	}, manifest...)
}

// renamed returns archive with the member at from moved to to, in the archive and the manifest.
func renamed(t *testing.T, archive []byte, from, to string) []byte {
	t.Helper()
	move := func(item map[string]any) {
		for _, it := range item["items"].([]any) {
			if m := it.(map[string]any); m["path"] == from {
				m["path"] = to
			}
		}
	}
	return transform(t, archive, func(rel string, data []byte) (string, []byte) {
		if rel == from {
			return to, data
		}
		return rel, data
	}, move)
}

// transform rewrites each member through member, applies manifest to the
// manifest item, and records the new sizes of changed members.
func transform(t *testing.T, archive []byte, member func(rel string, data []byte) (string, []byte), manifest ...func(map[string]any)) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		hdr  *tar.Header
		data []byte
	}
	var ms []entry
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
		root, rel, _ := strings.Cut(h.Name, "/")
		to, after := member(rel, data)
		if to == "" {
			continue // the member is dropped from the archive
		}
		if to != rel || !bytes.Equal(after, data) {
			h.Name, data = root+"/"+to, after
			h.Format = tar.FormatUnknown // a long name needs PAX, as the writer's would
			sizes[to] = len(data)
		}
		ms = append(ms, entry{h, data})
	}
	for i, m := range ms {
		if _, rel, _ := strings.Cut(m.hdr.Name, "/"); rel == kgwbundle.ManifestFile {
			var env map[string]any
			if err := json.Unmarshal(m.data, &env); err != nil {
				t.Fatal(err)
			}
			for _, edit := range manifest {
				edit(env["item"].(map[string]any))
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

// writer/clean: 005 and the controller 021 decide with no finding, and recorded ones
// clear; other branches, including ones OK live, could not check; the install is unknown.
func TestCleanDecides005AndClears(t *testing.T) {
	in := input(t, fixture(t, "writer/clean.tar.gz"))
	if want := []offline.InstallScope{{Namespace: "kgateway-system", Deployment: "kgateway", Chosen: "detected"}}; !slices.Equal(in.Installs, want) {
		t.Fatalf("installs %+v; want %+v", in.Installs, want)
	}
	r, ir := runOn(t, in)
	if got := outcome(ir, "controller pods"); !slices.Equal(got, []string{decidedState}) || len(ir.Findings) != 0 {
		t.Fatalf("005: %v, findings %+v; want decided with none", got, ir.Findings)
	}
	// The controller 021 decides; the proxy 021 could not check.
	if got := outcome(ir, "stuck rollouts"); !slices.Equal(got, []string{decidedState, "could-not-check"}) {
		t.Errorf("021: %v; want controller decided, proxy could not check", got)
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
		recs := []offline.Recorded{recorded005(exact), recorded021(exact)}
		if got := classes(offline.Compare(recs, r)); !slices.Equal(got, []offline.DiffClass{offline.ClearedOffline, offline.ClearedOffline}) {
			t.Errorf("recorded 005 and 021 (exact %v): %v; want both cleared offline", exact, got)
		}
	}
}

// recorded021 is a recorded controller 021 on the clean controller, exact or legacy.
func recorded021(exact bool) offline.Recorded {
	r := offline.Recorded{Install: installID, Code: health.CodeRolloutStuck, Severity: health.SeverityWarning, Resource: &controllerRef}
	if exact {
		r.Key = comparekey.Key(installID, health.CodeRolloutStuck, comparekey.BranchRolloutController, controllerRef, "")
		r.Reason = comparekey.ReasonProgressDeadline
	}
	return r
}

// A field the typed schema does not know, such as a newer cluster's status field, is
// ignored: with it in both copies, writer/clean still decides 005 and 021 and clears them.
func TestUnknownFieldStillDecides(t *testing.T) {
	extra := both(replace(`(\n(\s+)readyReplicas: 1\n)`, "${1}${2}futureField: 3\n"))
	r, ir := runOn(t, input(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), extra)))
	if got := outcome(ir, "controller pods"); !slices.Equal(got, []string{decidedState}) {
		t.Errorf("005: %v; want decided", got)
	}
	if got := outcome(ir, "stuck rollouts"); !slices.Contains(got, decidedState) {
		t.Errorf("021: %v; want the controller branch decided", got)
	}
	recs := []offline.Recorded{recorded005(true), recorded021(true)}
	if got := classes(offline.Compare(recs, r)); !slices.Equal(got, []offline.DiffClass{offline.ClearedOffline, offline.ClearedOffline}) {
		t.Errorf("recorded 005 and 021 %v; want both cleared", got)
	}
}

// Members that are not usable evidence still block their UIDs, so no copy decides alone:
// a list that does not re-encode, a value that does not read back as itself at the
// first decode, and a value the typed form would narrow (step 5 re-review r7, Q8 review).
func TestUnusableEvidenceBlocks(t *testing.T) {
	truncated := manifestItems(workloadCopy, func(m map[string]any) { m["reason"] = "truncated: cut at the member limit" })
	for _, c := range []struct {
		name     string
		edits    map[string]func(string) string
		install  bool                 // whether an install is still detected
		manifest func(map[string]any) // edits the manifest; nil for none
	}{
		{".nan in the workload copy", map[string]func(string) string{workloadCopy: replace(`(\n(\s+)replicas: 1\n)`, "${1}${2}x: .nan\n")}, true, nil},
		// The evidence gate refuses a truncated member, but its intact bytes still yield its UIDs.
		{"workload list marked truncated, payload intact", nil, true, truncated},
		// A truncated copy whose bytes do not parse may hold another version: Deployment
		// evidence in its namespace is incomplete, so no read qualifies.
		{"workload list truncated and unparseable", map[string]func(string) string{workloadCopy: func(string) string { return "items: [\n" }}, true, truncated},
		// Codex r3 case 1: cut after `items:`, which parses as null and recovers no UID.
		{"workload list cut after items:", map[string]func(string) string{workloadCopy: func(string) string { return "apiVersion: v1\nitems:\n" }}, true, truncated},
		{"-0.0 in the workload copy, 0 in the install copy", map[string]func(string) string{
			workloadCopy: replace(`(\n(\s+)readyReplicas: 1\n)`, "${1}${2}unavailableReplicas: -0.0\n"),
			installCopy:  replace(`(\n(\s+)readyReplicas: 1\n)`, "${1}${2}unavailableReplicas: 0\n"),
		}, true, nil},
		// The install member reads as a List and is rejected; its own top-level UID still blocks.
		{"items: [] on the install member", map[string]func(string) string{installCopy: replace(`^`, "items: []\n")}, true, nil},
		{"spec.replicas 4294967297 in both copies", both(replace(`(\n\s+)replicas: 1\n`, "${1}replicas: 4294967297\n")), false, nil},
		{"readyReplicas 4294967296 in both copies", both(replace(`(\n\s+)readyReplicas: 1\n`, "${1}readyReplicas: 4294967296\n")), false, nil},
	} {
		var manifest []func(map[string]any)
		if c.manifest != nil {
			manifest = append(manifest, c.manifest)
		}
		in := input(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), c.edits, manifest...))
		if c.manifest != nil {
			if i := slices.IndexFunc(in.Lists, func(l offline.List) bool { return l.ID == workloadCopy }); i < 0 || in.Lists[i].State == offline.Complete {
				t.Errorf("%s: workload list %+v; want not complete", c.name, in.Lists)
			}
		}
		r, err := offline.Run(context.Background(), in, offline.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(r.Installs) == 1; got != c.install || len(r.Installs) > 1 {
			t.Errorf("%s: installs %+v; want detected %v", c.name, r.Installs, c.install)
		}
		for _, ir := range r.Installs {
			for _, check := range []string{"controller pods", "stuck rollouts"} {
				if got := outcome(ir, check); slices.Contains(got, decidedState) {
					t.Errorf("%s: %s %v; want could not check", c.name, check, got)
				}
			}
		}
		recs := []offline.Recorded{recorded005(true), recorded021(true)}
		if got := classes(offline.Compare(recs, r)); !slices.Equal(got, []offline.DiffClass{offline.UndecidedOffline, offline.UndecidedOffline}) {
			t.Errorf("%s: recorded 005 and 021 %v; want undecided offline", c.name, got)
		}
	}
}

// The Q8 rows under the evidence model (design §6.4): a rejection in the controller's
// evidence domain leaves both branches undecided, even beside a complete workload list;
// one that holds no Deployment there, or a read with no response, does not.
func TestQ8EvidenceRows(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	const resPath = "resources/apps/Deployment/kgateway-system/kgateway.yaml"
	const otherRes = "resources/apps/Deployment/kgateway-system/other.yaml"
	const ctrlLog = "controller/kgateway-system/kgateway-7d9f8b6c5-abcde/logs/other.log"
	const nsMember = "workloads/kgateway-system/namespace.yaml"
	wrongSize := func(p string) func(map[string]any) {
		return manifestItems(p, func(m map[string]any) { m["size"] = float64(7) })
	}
	for _, c := range []struct {
		name    string
		archive []byte
		decides bool
	}{
		{"install member size mismatch", rebuild(t, clean, nil, wrongSize(installCopy)), false},
		{"blind resources/apps/Deployment member", rebuild(t, renamed(t, clean, installCopy, resPath), nil, wrongSize(resPath)), false},
		// Codex q8 r4: an ordinary Deployment whose redacted boolean fails typed conversion,
		// beside the healthy controller with an intact install/ copy.
		{"ordinary Deployment with a redacted boolean", rebuild(t, clean, map[string]func(string) string{workloadCopy: replace(`items:\n`,
			"items:\n- apiVersion: apps/v1\n  kind: Deployment\n  metadata:\n    name: other\n    namespace: kgateway-system\n    resourceVersion: \"5\"\n    uid: other-uid\n"+
				"  spec:\n    template:\n      spec:\n        automountServiceAccountToken: \"[redacted]\"\n")}), false},
		// Changed in B.1: a denied Deployments LIST, writer-shaped, may have lost pages, so it blocks its namespace.
		{"denied workload list blocks", transform(t, clean, func(rel string, data []byte) (string, []byte) {
			if rel == workloadCopy {
				return "", nil
			}
			return rel, data
		}, manifestItems(workloadCopy, writerFailure("denied", "403"))), false},
		// Codex q8 r5 #1: a resources/ Deployment that discovery rejects (served.json unusable)
		// still counts, through its path-implied kind and namespace.
		{"resources Deployment rejected on discovery", rebuild(t, renamed(t, clean, routeList+"/default/example.yaml", otherRes), map[string]func(string) string{
			otherRes: func(string) string {
				return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: other\n  namespace: kgateway-system\n  resourceVersion: \"5\"\n  uid: other-uid\n" +
					"spec:\n  template:\n    spec:\n      automountServiceAccountToken: \"[redacted]\"\n"
			},
			kgwbundle.ServedPath: func(string) string { return "{" },
		}), false},
		// Codex q8 r6 #1: the same rejection with no UID to recover still blocks.
		{"uid-less resources Deployment rejected on discovery", rebuild(t, renamed(t, clean, routeList+"/default/example.yaml", otherRes), map[string]func(string) string{
			otherRes: func(string) string {
				return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: other\n  namespace: kgateway-system\n  resourceVersion: \"5\"\n" +
					"spec:\n  template:\n    spec:\n      automountServiceAccountToken: \"[redacted]\"\n"
			},
			kgwbundle.ServedPath: func(string) string { return "{" },
		}), false},
		// A uid-less member rejected for a path mismatch: its rejection is the only gap.
		{"uid-less resources Deployment that does not match its path", rebuild(t, renamed(t, clean, routeList+"/default/example.yaml", otherRes), map[string]func(string) string{
			otherRes: func(string) string {
				return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: another\n  namespace: kgateway-system\n  resourceVersion: \"5\"\n"
			},
		}), false},
		// Codex q8 r6 P3: a manifest that is not whole, with every member committed.
		{"manifest not whole, all members committed", rebuild(t, clean, nil, func(item map[string]any) { item["itemsOmitted"] = 1 }), false},
		// Changed in B.1: a size-mismatched log holds no object, so it is coverage only (design §6.4.1).
		{"controller log size mismatch", rebuild(t, clean, nil, wrongSize("controller/kgateway-system/kgateway-7d9f8b6c5-abcde/logs/kgateway.log")), true},
		// Changed in B.1: with a writer-shaped failed GET, the complete workload list qualifies;
		// InstallsOmitted no longer makes the nil-scope lists incomplete (design §5.3).
		{"installs omitted, nil workload scope, failed install GET", transform(t, clean, func(rel string, data []byte) (string, []byte) {
			if rel == installCopy {
				return "", nil
			}
			return rel, data
		}, manifestItems(installCopy, writerFailure("failed", "get failed")), func(item map[string]any) {
			s := item["scope"].(map[string]any)
			s["installsOmitted"] = 2
			delete(s, "workloadNamespaces")
		}), true},
		// Codex q8 r5 #2: the install record is cut from the manifest; its payload stays and disagrees.
		{"install copy unlisted and disagreeing", rebuild(t, clean, map[string]func(string) string{installCopy: replace(`(\n\s+)readyReplicas: 1\n`, "${1}readyReplicas: 0\n")},
			func(item map[string]any) {
				item["items"] = slices.DeleteFunc(item["items"].([]any), func(it any) bool { return it.(map[string]any)["path"] == installCopy })
			}), false},
		// Changed in B.1: CRD metadata that is invalid, or has a clipped annotation, holds no Deployment.
		{"CRD metadata invalid", rebuild(t, clean, map[string]func(string) string{kgwbundle.CRDsPath: func(string) string { return "{}" }}), true},
		{"CRD annotation clipped", rebuild(t, clean, map[string]func(string) string{kgwbundle.CRDsPath: replace(`"channel": "standard"`,
			`"channel": "standard", "clippedAnnotations": ["gateway.networking.k8s.io/bundle-version"]`)}), true},
		// Changed in B.1: a discovery failure is a note; with no resources/ copies, nothing it leaves unproven blocks.
		{"unattributed discovery failure, no resources copies", transform(t, clean, func(rel string, data []byte) (string, []byte) {
			switch {
			case strings.HasPrefix(rel, "resources/"):
				return "", nil
			case rel == kgwbundle.ServedPath:
				return rel, []byte(strings.Replace(string(data), `"failures": []`, `"failures": [{"group": "", "version": "", "status": "failed", "reason": "timeout"}]`, 1))
			}
			return rel, data
		}, func(item map[string]any) {
			item["items"] = slices.DeleteFunc(item["items"].([]any), func(it any) bool { return strings.HasPrefix(it.(map[string]any)["path"].(string), "resources/") })
		}), true},
		// Codex q8 r7 #3: two ok records for one path; kgwbundle commits at most one.
		{"two ok records for the install path", rebuild(t, clean, nil, func(item map[string]any) {
			for _, it := range item["items"].([]any) {
				if m := it.(map[string]any); m["path"] == installCopy {
					dup := maps.Clone(m)
					dup["size"] = float64(3)
					item["items"] = append(item["items"].([]any), dup)
					return
				}
			}
		}), false},
		// Codex q8 r7 #4: a conflicting copy at install/<ns>/<name>.yml, which no reader consumes.
		{"install copy at a .yml path", rebuild(t, renamed(t, clean, routeList+"/default/example.yaml", "install/kgateway-system/kgateway.yml"), map[string]func(string) string{
			"install/kgateway-system/kgateway.yml": func(string) string {
				return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: kgateway\n  namespace: kgateway-system\n  resourceVersion: \"999\"\n" +
					"  uid: 16b25fc6-b4bc-49f0-bc05-50da8efe828d\nstatus:\n  readyReplicas: 0\n"
			},
		}), false},
		// Codex q8 r8 #1: an object at a log path; the record's content type is object, not text.
		{"object at a controller log path", rebuild(t, renamed(t, clean, routeList+"/default/example.yaml", ctrlLog), map[string]func(string) string{
			ctrlLog: func(string) string {
				return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: kgateway\n  namespace: kgateway-system\n  resourceVersion: \"999\"\n" +
					"  uid: 16b25fc6-b4bc-49f0-bc05-50da8efe828d\n"
			},
		}), false},
		// Changed in B.1: a discovery failure with a group and no version is a note, as above.
		{"discovery failure with a group and no version", transform(t, clean, func(rel string, data []byte) (string, []byte) {
			switch {
			case strings.HasPrefix(rel, "resources/"):
				return "", nil
			case rel == kgwbundle.ServedPath:
				return rel, []byte(strings.Replace(string(data), `"failures": []`, `"failures": [{"group": "apps", "version": "", "status": "failed", "reason": "timeout"}]`, 1))
			}
			return rel, data
		}, func(item map[string]any) {
			item["items"] = slices.DeleteFunc(item["items"].([]any), func(it any) bool { return strings.HasPrefix(it.(map[string]any)["path"].(string), "resources/") })
		}), true},
		// Codex q8 r8 #3: a Deployment with the controller's UID whose items hold the Namespace.
		{"Namespace member that is a Deployment with items", rebuild(t, clean, map[string]func(string) string{nsMember: func(string) string {
			return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: kgateway\n  namespace: kgateway-system\n  resourceVersion: \"999\"\n" +
				"  uid: 16b25fc6-b4bc-49f0-bc05-50da8efe828d\nitems:\n- apiVersion: v1\n  kind: Namespace\n  metadata:\n    name: kgateway-system\n"
		}}), false},
		// Codex q8 r8 #4: a failed attempt that wrote no copy, then a committed retry at the same path.
		{"failed attempt before a committed retry", rebuild(t, clean, nil, func(item map[string]any) {
			item["items"] = append(item["items"].([]any), map[string]any{"path": routeList + "/default/example.yaml", "status": "failed", "reason": "timeout"})
		}), true},
	} {
		r, err := offline.Run(context.Background(), input(t, c.archive), offline.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Installs) != 1 {
			t.Fatalf("%s: installs %+v; want one", c.name, r.Installs)
		}
		for _, check := range []string{"controller pods", "stuck rollouts"} {
			if got := slices.Contains(outcome(r.Installs[0], check), decidedState); got != c.decides {
				t.Errorf("%s: %s %v; want decided %v", c.name, check, outcome(r.Installs[0], check), c.decides)
			}
		}
		want := offline.UndecidedOffline
		if c.decides {
			want = offline.ClearedOffline
		}
		recs := []offline.Recorded{recorded005(true), recorded021(true)}
		if got := classes(offline.Compare(recs, r)); !slices.Equal(got, []offline.DiffClass{want, want}) {
			t.Errorf("%s: recorded 005 and 021 %v; want %s", c.name, got, want)
		}
		// The install's evidence note names what blocked it (design §6.4.3).
		if noted := slices.ContainsFunc(r.Coverage, func(n offline.CoverageNote) bool { return n.Input == "install "+installID }); noted == c.decides {
			t.Errorf("%s: install note %v; want %v (coverage %+v)", c.name, noted, !c.decides, r.Coverage)
		}
	}
}

// writerFailure makes a record what the writer records for an API error: not ok, with
// no content type and no member (design §6.4.1 class 2).
func writerFailure(status, reason string) func(map[string]any) {
	return func(m map[string]any) {
		m["status"], m["reason"] = status, reason
		delete(m, "contentType")
		delete(m, "size")
	}
}

// Every writer conformance fixture has its expected outcome: 005 and the controller 021
// both decide, or the install's note names what blocked it (design §6.4.3).
// Changed in B.1: outside-bound, identity-changed and truncated-ok-log now decide.
func TestFixturesDecideOrNameTheirGap(t *testing.T) {
	// The fixtures that read could not check; every other one decides.
	gaps := map[string]bool{
		"bounded-manifest": true, // records cut from the manifest
		"cut-manifest":     true, // records cut, and a collector this release does not know
		"v0.1.1":           true, // format 0: no member limit recorded
	}
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/DuncanDoyle/kgwbundle").Output()
	if err != nil {
		t.Fatal(err)
	}
	names, err := filepath.Glob(filepath.Join(strings.TrimSpace(string(out)), "testdata", "conformance", "writer", "*.tar.gz"))
	if err != nil || len(names) == 0 {
		t.Fatalf("fixtures %v, %v", names, err)
	}
	for _, f := range names {
		base := strings.TrimSuffix(filepath.Base(f), ".tar.gz")
		name := "writer/" + base + ".tar.gz"
		r, err := offline.Run(context.Background(), input(t, fixture(t, name)), offline.Options{})
		if err != nil {
			t.Fatal(err)
		}
		decides := func(check string) bool {
			return slices.ContainsFunc(r.Installs, func(ir offline.InstallResult) bool { return slices.Contains(outcome(ir, check), decidedState) })
		}
		gap := slices.ContainsFunc(r.Coverage, func(n offline.CoverageNote) bool { return n.Input == "install "+installID })
		want := !gaps[base]
		if decides("controller pods") != want || decides("stuck rollouts") != want || gap == want {
			t.Errorf("%s: 005 %v, 021 %v, gap %v; want decided %v", name, decides("controller pods"), decides("stuck rollouts"), gap, want)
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
		recs := []offline.Recorded{recorded005(true), recorded021(true)}
		if got := classes(offline.Compare(recs, r)); !slices.Equal(got, []offline.DiffClass{offline.UndecidedOffline, offline.UndecidedOffline}) {
			t.Errorf("%s: recorded 005 and 021 %v; want undecided offline", name, got)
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

// indentAsList wraps a one-object YAML member in a List envelope.
func indentAsList(s string) string {
	return "apiVersion: v1\nkind: List\nitems:\n- " + strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\n  ") + "\n"
}

// Malformed members never qualify the controller Deployment: a workload file
// whose envelope is not a List, and an install/ member that is not the object
// its path names, each with the other qualifying read absent (review #2).
func TestMalformedMembersDoNotQualify(t *testing.T) {
	for name, edits := range map[string]map[string]func(string) string{
		"workload envelope not a List": {
			workloadCopy: replace(`(?m)^kind: List$`, "kind: ConfigMap"),
			installCopy: func(s string) string { // another object, so only the workload list could qualify
				return replace(`uid: 16b25fc6`, "uid: 26b25fc6")(replace(`(?m)^kind: Deployment$`, "kind: ConfigMap")(s))
			},
		},
		"install member is a List": {
			workloadCopy: replace(`(\n\s+)namespace: kgateway-system\n`, "${1}namespace: other\n"),
			installCopy:  indentAsList,
		},
	} {
		r, err := offline.Run(context.Background(), input(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), edits)), offline.Options{})
		if err != nil {
			t.Fatal(err)
		}
		// A rejected member may leave no install at all; none may decide.
		for _, ir := range r.Installs {
			if got := outcome(ir, "controller pods"); slices.Contains(got, decidedState) {
				t.Errorf("%s: %s 005 %v; want could not check", name, ir.Install, got)
			}
		}
		if got := classes(offline.Compare([]offline.Recorded{recorded005(true)}, r)); !slices.Equal(got, []offline.DiffClass{offline.UndecidedOffline}) {
			t.Errorf("%s: recorded 005 %v; want undecided offline", name, got)
		}
	}
}

// A denied workload record reads Denied, with its reason in the result's coverage (review #6).
func TestDeniedWorkloadRecord(t *testing.T) {
	deny := func(item map[string]any) {
		for _, it := range item["items"].([]any) {
			if m := it.(map[string]any); m["path"] == workloadCopy {
				m["status"], m["reason"] = "denied", "forbidden"
			}
		}
	}
	in := input(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), nil, deny))
	i := slices.IndexFunc(in.Lists, func(l offline.List) bool { return l.ID == workloadCopy })
	if i < 0 || in.Lists[i].State != offline.Denied {
		t.Fatalf("lists %+v; want %s denied", in.Lists, workloadCopy)
	}
	r, _ := runOn(t, in)
	if !slices.ContainsFunc(r.Coverage, func(n offline.CoverageNote) bool {
		return n.Input == workloadCopy && strings.HasPrefix(n.Reason, "denied")
	}) {
		t.Errorf("coverage %+v; want the denied list", r.Coverage)
	}
}

// Installs left out of the manifest do not block the listed ones; the result says others may exist (design §6.2).
func TestInstallsOmittedStillDecides(t *testing.T) {
	omit := func(item map[string]any) { item["scope"].(map[string]any)["installsOmitted"] = 2 }
	r, ir := runOn(t, input(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), nil, omit)))
	if got := outcome(ir, "controller pods"); !slices.Equal(got, []string{decidedState}) {
		t.Errorf("005 %v; want decided", got)
	}
	if !slices.ContainsFunc(r.Coverage, func(n offline.CoverageNote) bool { return n.Input == "installs" }) {
		t.Errorf("coverage %+v; want a note that other installs may exist", r.Coverage)
	}
}

// P3 cases of the step 3 re-review: a ready controller under another install/
// filename cannot clear 005; items: null is not a List; record status only
// decides for an unusable member; Events say they are not evaluated yet.
func TestReviewR2Coverage(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	noWorkload := map[string]func(string) string{workloadCopy: replace(`(\n\s+)namespace: kgateway-system\n`, "${1}namespace: other\n")}
	r, err := offline.Run(context.Background(), input(t, renamed(t, rebuild(t, clean, noWorkload), installCopy, "install/kgateway-system/other.yaml")), offline.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ir := range r.Installs {
		if slices.Contains(outcome(ir, "controller pods"), decidedState) {
			t.Errorf("wrong filename: %s 005 decided", ir.Install)
		}
	}
	if got := classes(offline.Compare([]offline.Recorded{recorded005(true)}, r)); !slices.Equal(got, []offline.DiffClass{offline.UndecidedOffline}) {
		t.Errorf("wrong filename: recorded 005 %v; want undecided offline", got)
	}

	list := func(in offline.Input, id string) offline.List {
		i := slices.IndexFunc(in.Lists, func(l offline.List) bool { return l.ID == id })
		if i < 0 {
			t.Fatalf("no list %s", id)
		}
		return in.Lists[i]
	}
	nullItems := map[string]func(string) string{workloadCopy: func(string) string { return "apiVersion: v1\nitems: null\nkind: List\nmetadata: {}\n" }}
	if l := list(input(t, rebuild(t, clean, nullItems)), workloadCopy); l.State == offline.Complete {
		t.Errorf("items: null: %+v; want not complete", l)
	}

	records := func(statuses ...string) func(map[string]any) {
		return func(item map[string]any) {
			items := item["items"].([]any)
			for _, it := range items {
				if m := it.(map[string]any); m["path"] == workloadCopy && statuses[0] != "" {
					m["status"] = statuses[0]
				}
			}
			for _, st := range statuses[1:] {
				items = append(items, map[string]any{"path": workloadCopy, "status": st, "reason": st})
			}
			item["items"] = items
		}
	}
	// Changed in B.1: an untyped failure at a Deployments list path is a failed LIST, so it blocks (design §6.4.1).
	if l := list(input(t, rebuild(t, clean, nil, records("", "dropped"))), workloadCopy); l.State == offline.Complete {
		t.Errorf("committed plus dropped: %+v; want not complete", l)
	}
	const pods = "workloads/kgateway-system/pods.yaml"
	podsDropped := func(item map[string]any) {
		item["items"] = append(item["items"].([]any), map[string]any{"path": pods, "status": "dropped", "reason": "dropped"})
	}
	if l := list(input(t, rebuild(t, clean, nil, podsDropped)), pods); l.State != offline.Complete {
		t.Errorf("committed Pods plus an untyped dropped record: %+v; want complete", l)
	}
	if l := list(input(t, rebuild(t, clean, nil, records("denied", "failed"))), workloadCopy); l.State != offline.Denied {
		t.Errorf("denied and failed: %+v; want denied", l)
	}
}
