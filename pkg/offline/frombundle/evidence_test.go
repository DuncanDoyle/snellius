package frombundle

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/DuncanDoyle/snellius/pkg/offline"
)

// outcomes runs archive and returns the classes of a recorded exact 005 and controller 021.
func outcomes(t *testing.T, archive []byte) ([]offline.DiffClass, *offline.Result) {
	t.Helper()
	r, err := offline.Run(context.Background(), input(t, archive), offline.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return classes(offline.Compare([]offline.Recorded{recorded005(true), recorded021(true)}, r)), r
}

// notComplete reports whether the result says list id is not complete, as declared or after assembly.
func notComplete(r *offline.Result, id string) bool {
	return slices.ContainsFunc(r.Coverage, func(n offline.CoverageNote) bool {
		return n.Input == id && slices.ContainsFunc([]string{"not complete", "not-collected", "failed", "denied"}, func(p string) bool {
			return strings.HasPrefix(n.Reason, p)
		})
	})
}

// two is two of class c, the expected outcomes of the recorded 005 and 021.
func two(c offline.DiffClass) []offline.DiffClass { return []offline.DiffClass{c, c} }

// insertBefore inserts rec into the manifest items before the first record of p.
func insertBefore(p string, rec map[string]any) func(map[string]any) {
	return func(item map[string]any) {
		its := item["items"].([]any)
		i := slices.IndexFunc(its, func(it any) bool { return it.(map[string]any)["path"] == p })
		item["items"] = slices.Insert(its, max(i, 0), any(rec))
	}
}

// appendRecord adds rec to the manifest items.
func appendRecord(rec map[string]any) func(map[string]any) {
	return func(item map[string]any) { item["items"] = append(item["items"].([]any), rec) }
}

// collector applies edit to the manifest's collector entry name.
func collector(name string, edit func(map[string]any)) func(map[string]any) {
	return func(item map[string]any) {
		for _, c := range item["collectors"].([]any) {
			if m := c.(map[string]any); m["name"] == name {
				edit(m)
			}
		}
	}
}

// without drops the members and records at the given paths.
func without(t *testing.T, archive []byte, paths ...string) []byte {
	t.Helper()
	return transform(t, archive, func(rel string, data []byte) (string, []byte) {
		if slices.Contains(paths, rel) {
			return "", nil
		}
		return rel, data
	}, func(item map[string]any) {
		item["items"] = slices.DeleteFunc(item["items"].([]any), func(it any) bool { return slices.Contains(paths, it.(map[string]any)["path"].(string)) })
	})
}

// withMember adds a member at rel with an ok record of its size and content type ct ("" for none).
func withMember(t *testing.T, archive []byte, rel, ct string, data []byte) []byte {
	t.Helper()
	rec := map[string]any{"path": rel, "status": "ok", "size": len(data)}
	if ct != "" {
		rec["contentType"] = ct
	}
	return rebuild(t, addMember(t, archive, rel, data), nil, appendRecord(rec))
}

// resourcesGone drops every resources/ member and record, so no member relies on discovery.
func resourcesGone(t *testing.T, archive []byte) []byte {
	t.Helper()
	return transform(t, archive, func(rel string, data []byte) (string, []byte) {
		if strings.HasPrefix(rel, "resources/") {
			return "", nil
		}
		return rel, data
	}, func(item map[string]any) {
		item["items"] = slices.DeleteFunc(item["items"].([]any), func(it any) bool { return strings.HasPrefix(it.(map[string]any)["path"].(string), "resources/") })
	})
}

// The B.1 cases at frombundle.Input and offline.Run that fail before the evidence model
// (design §6.4, plan row B.1). Fallback records are writer-shaped: not ok, untyped, no member.
func TestEvidenceModelBundleCases(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	failedList := map[string]any{"path": workloadCopy, "status": "failed", "reason": "500 on page 2", "source": map[string]any{"operation": "list"}}
	typedDrop := map[string]any{"path": installCopy, "status": "dropped", "reason": "cut at the size cap", "contentType": "object"}
	for _, c := range []struct {
		name    string
		archive []byte
		want    offline.DiffClass
	}{
		// Phase review finding 2: a requested Deployment read whose record vanished.
		{"requested workload read with no record", without(t, clean, workloadCopy), offline.UndecidedOffline},
		{"writer/outside-bound decides", fixture(t, "writer/outside-bound.tar.gz"), offline.ClearedOffline},
		// An install GET dropped after the read, beside a usable workload copy.
		{"install GET dropped after the read", transform(t, clean, func(rel string, data []byte) (string, []byte) {
			if rel == installCopy {
				return "", nil
			}
			return rel, data
		}, manifestItems(installCopy, func(m map[string]any) { m["status"], m["reason"] = "dropped", "cut at the size cap"; delete(m, "size") })), offline.UndecidedOffline},
		{"typed drop, then a committed retry, on the install path", rebuild(t, clean, nil, insertBefore(installCopy, typedDrop)), offline.UndecidedOffline},
		{"failed Deployments LIST beside a ready install copy", rebuild(t, without(t, clean, workloadCopy), nil, appendRecord(failedList)), offline.UndecidedOffline},
		{"failed Deployments LIST, then a committed ready retry", rebuild(t, clean, nil, insertBefore(workloadCopy, failedList)), offline.UndecidedOffline},
		{"install collector timed out, nothing late, every path present", rebuild(t, clean, nil, collector("install", func(m map[string]any) { m["status"] = "timeout" })), offline.UndecidedOffline},
		{"install collector late at seal", rebuild(t, clean, nil, collector("install", func(m map[string]any) { m["late"] = 1 })), offline.UndecidedOffline},
		{"an excluded Deployment", rebuild(t, clean, nil, func(item map[string]any) {
			item["excluded"] = []any{map[string]any{"kind": "apps/Deployment", "reason": "keep", "count": 1}}
		}), offline.UndecidedOffline},
		{"the writer's folded exclusion count", rebuild(t, clean, nil, func(item map[string]any) {
			item["excluded"] = []any{map[string]any{"kind": "other", "reason": "keep", "count": 3}}
		}), offline.UndecidedOffline},
		{"a text record at an unconsumed path", withMember(t, clean, "diagnostics/report.txt", "text", []byte("all good\n")), offline.ClearedOffline},
		{"a failed discovery LIST", rebuild(t, resourcesGone(t, without(t, clean, "cluster/served.json")), nil,
			appendRecord(map[string]any{"path": "cluster/served.json", "status": "failed", "reason": "500", "source": map[string]any{"operation": "list"}})), offline.ClearedOffline},
		// A workload-only qualifying read beside an unrelated cut.
		{"replicas omitted, nil scope, failed install GET", rebuild(t, without(t, clean, installCopy), nil, func(item map[string]any) {
			item["replicasOmitted"] = 1
			delete(item["scope"].(map[string]any), "workloadNamespaces")
		}, appendRecord(map[string]any{"path": installCopy, "status": "failed", "reason": "get failed"})), offline.ClearedOffline},
		{"workload namespaces cut but N listed, failed install GET", rebuild(t, without(t, clean, installCopy), nil, func(item map[string]any) {
			item["scope"].(map[string]any)["workloadNamespacesOmitted"] = 1
		}, appendRecord(map[string]any{"path": installCopy, "status": "failed", "reason": "get failed"})), offline.ClearedOffline},
	} {
		if got, r := outcomes(t, c.archive); !slices.Equal(got, two(c.want)) {
			t.Errorf("%s: recorded 005 and 021 %v; want %s (coverage %+v)", c.name, got, c.want, r.Coverage)
		}
	}
}

// Gate review P1: a ready controller whose only change is apiVersion apps/ is not evidence
// on the workload or install path, so it never clears 005 and 021.
func TestPartialAPIVersionIsNotEvidence(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	partial := replace(`apiVersion: apps/v1`, "apiVersion: apps/")
	failedGet := appendRecord(map[string]any{"path": installCopy, "status": "failed", "reason": "get failed"})
	for name, archive := range map[string][]byte{
		"both copies":        rebuild(t, clean, both(partial)),
		"workload copy only": rebuild(t, without(t, clean, installCopy), map[string]func(string) string{workloadCopy: partial}, failedGet),
	} {
		if got, r := outcomes(t, archive); !slices.Equal(got, two(offline.UndecidedOffline)) {
			t.Errorf("%s: recorded 005 and 021 %v; want undecided (coverage %+v)", name, got, r.Coverage)
		}
	}
}

// The failed LIST case above, writer-shaped, beside the ready install copy: its list reads
// failed, and the LIST rejection blocks even with a committed retry.
func TestFailedDeploymentsListIsWriterShaped(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	in := input(t, rebuild(t, without(t, clean, workloadCopy), nil,
		appendRecord(map[string]any{"path": workloadCopy, "status": "denied", "reason": "403", "source": map[string]any{"operation": "list"}})))
	if i := slices.IndexFunc(in.Lists, func(l offline.List) bool { return l.ID == workloadCopy }); i < 0 || in.Lists[i].State != offline.Denied {
		t.Errorf("lists %+v; want %s denied", in.Lists, workloadCopy)
	}
	if got, _ := outcomes(t, rebuild(t, without(t, clean, workloadCopy), nil,
		appendRecord(map[string]any{"path": workloadCopy, "status": "denied", "reason": "403", "source": map[string]any{"operation": "list"}}))); !slices.Equal(got, two(offline.UndecidedOffline)) {
		t.Errorf("denied LIST: %v; want undecided", got)
	}
}

// Phase review finding 3: two ok records for one workload list leave it not complete in the
// result, and a rejected .yml member carrying the controller's UID conflicts the copies.
func TestRejectionsReachListsAndUIDs(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	dupRecord := func(item map[string]any) {
		for _, it := range item["items"].([]any) {
			if m := it.(map[string]any); m["path"] == workloadCopy {
				dup := map[string]any{}
				for k, v := range m {
					dup[k] = v
				}
				dup["size"] = float64(3)
				item["items"] = append(item["items"].([]any), dup)
				return
			}
		}
	}
	_, r := outcomes(t, rebuild(t, clean, nil, dupRecord))
	if !notComplete(r, workloadCopy) {
		t.Errorf("two ok records: coverage %+v; want %s not complete", r.Coverage, workloadCopy)
	}
	yml := "install/kgateway-system/kgateway.yml"
	archive := rebuild(t, renamed(t, clean, routeList+"/default/example.yaml", yml), map[string]func(string) string{yml: func(string) string {
		return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: kgateway\n  namespace: kgateway-system\n  resourceVersion: \"999\"\n" +
			"  uid: 16b25fc6-b4bc-49f0-bc05-50da8efe828d\n"
	}})
	_, r = outcomes(t, archive)
	for _, want := range []string{"Deployment " + controllerRef.String(), workloadCopy} {
		if !slices.ContainsFunc(r.Coverage, func(n offline.CoverageNote) bool { return n.Input == want }) {
			t.Errorf(".yml member: coverage %+v; want a note for %s (conflicted, list not complete)", r.Coverage, want)
		}
	}
}

// Phase review finding 5: a failed cluster-wide LIST, and a failed -n namespace LIST of a
// resource kind, keep their listing domains in their mapped state.
func TestFailureRecordsSetTheirDomain(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	in := input(t, rebuild(t, clean, nil, func(item map[string]any) {
		delete(item["scope"].(map[string]any), "workloadNamespaces")
	}, appendRecord(map[string]any{"path": "workloads/deployments.yaml", "status": "failed", "reason": "500", "source": map[string]any{"operation": "list"}})))
	if i := slices.IndexFunc(in.Lists, func(l offline.List) bool { return l.ID == "workloads/deployments.yaml" }); i < 0 ||
		in.Lists[i].State != offline.Failed || in.Lists[i].Namespace != "" || in.Lists[i].Kind != workloadKinds["deployments.yaml"] {
		t.Errorf("lists %+v; want a failed cluster-wide Deployments list", in.Lists)
	}
	in = input(t, rebuild(t, clean, nil, func(item map[string]any) { item["scope"].(map[string]any)["namespace"] = "default" },
		appendRecord(map[string]any{"path": routeList + "/default", "status": "denied", "reason": "403", "source": map[string]any{"operation": "list"}})))
	if i := slices.IndexFunc(in.Lists, func(l offline.List) bool { return l.ID == routeList+"/default" }); i < 0 || in.Lists[i].State != offline.Denied {
		t.Errorf("lists %+v; want the -n HTTPRoute list denied", in.Lists)
	}
}

// CollectorsOmitted with N listed: N's Deployments list is not complete (design §5.3), and both
// recorded outcomes stay undecided (a regression: the baseline already blocks them).
func TestCollectorsOmittedLeavesListNotComplete(t *testing.T) {
	got, r := outcomes(t, rebuild(t, fixture(t, "writer/clean.tar.gz"), nil, func(item map[string]any) { item["collectorsOmitted"] = 1 }))
	if !notComplete(r, workloadCopy) {
		t.Errorf("coverage %+v; want %s not complete", r.Coverage, workloadCopy)
	}
	if !slices.Equal(got, two(offline.UndecidedOffline)) {
		t.Errorf("recorded 005 and 021 %v; want undecided", got)
	}
}

// Controls, which may pass before the evidence model: reads with no response leave the other
// copy free to decide; object-capable unconsumed members and unknown collectors block.
func TestEvidenceModelControls(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	failedGet := func(status string) []byte {
		return rebuild(t, without(t, clean, installCopy), nil, appendRecord(map[string]any{"path": installCopy, "status": status, "reason": status}))
	}
	yml := []byte("apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: kgateway\n  namespace: kgateway-system\n")
	for _, c := range []struct {
		name    string
		archive []byte
		want    offline.DiffClass
	}{
		{"denied install GET beside a complete workload list", failedGet("denied"), offline.ClearedOffline},
		{"failed install GET beside a complete workload list", failedGet("failed"), offline.ClearedOffline},
		{"untyped failed GET before a committed retry", rebuild(t, clean, nil, insertBefore(installCopy, map[string]any{"path": installCopy, "status": "failed", "reason": "timeout"})), offline.ClearedOffline},
		{"logs collector late at seal", rebuild(t, clean, nil, collector("logs", func(m map[string]any) { m["late"] = 2 })), offline.ClearedOffline},
		// Untyped LIST failures outside the Deployments read domain (design §6.4.1 table).
		{"a failed proxy inventory under -n", rebuild(t, clean, nil, func(item map[string]any) {
			item["scope"].(map[string]any)["namespace"] = "kgateway-system"
		}, appendRecord(map[string]any{"path": "proxies/kgateway-system", "status": "failed", "reason": "500", "source": map[string]any{"operation": "list"}})), offline.ClearedOffline},
		{"a failed CRD metadata LIST", rebuild(t, without(t, clean, "cluster/crds.json"), nil,
			appendRecord(map[string]any{"path": "cluster/crds.json", "status": "failed", "reason": "500", "source": map[string]any{"operation": "list"}})), offline.ClearedOffline},
		{"ok .yml member with no content type", withMember(t, clean, "install/kgateway-system/kgateway.yml", "", yml), offline.UndecidedOffline},
		{"ok .yml member of content type object", withMember(t, clean, "install/kgateway-system/kgateway.yml", "object", yml), offline.UndecidedOffline},
		{"an unknown collector", rebuild(t, clean, nil, func(item map[string]any) {
			item["collectors"] = append(item["collectors"].([]any), map[string]any{"name": "diagnostics", "status": "ok"})
		}), offline.UndecidedOffline},
	} {
		if got, r := outcomes(t, c.archive); !slices.Equal(got, two(c.want)) {
			t.Errorf("%s: recorded 005 and 021 %v; want %s (coverage %+v)", c.name, got, c.want, r.Coverage)
		}
	}
}

// Refusal counts at the offline.Run boundary (Codex B.1 #7): one coverage note per lost
// response, and an untyped LIST error beside a refusal gives one of each.
func TestRefusalCountsInCoverage(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	refusal := map[string]any{"path": workloadCopy, "status": "dropped", "reason": "member limit", "contentType": "object"}
	listErr := map[string]any{"path": workloadCopy, "status": "failed", "reason": "500", "source": map[string]any{"operation": "list"}}
	count := func(r *offline.Result, prefix string) int {
		n := 0
		for _, c := range r.Coverage {
			if c.Input == workloadCopy && strings.HasPrefix(c.Reason, prefix) {
				n++
			}
		}
		return n
	}
	base := without(t, clean, workloadCopy)
	_, r := outcomes(t, rebuild(t, base, nil, appendRecord(listErr), appendRecord(refusal)))
	if l, f := count(r, "Deployments list"), count(r, "dropped"); l != 1 || f != 1 {
		t.Errorf("LIST error and refusal: %d LIST, %d refusal notes; want one each", l, f)
	}
	_, r = outcomes(t, rebuild(t, base, nil, appendRecord(refusal), appendRecord(refusal)))
	if f := count(r, "dropped"); f != 2 {
		t.Errorf("two refusals: %d refusal notes; want 2", f)
	}
}
