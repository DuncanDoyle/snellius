package cache

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/DuncanDoyle/snellius/internal/testutil"
)

var updateSnapshot = flag.Bool("update-snapshot", false, "rewrite the snapshot goldens under testdata")

// Access keeps its wire names; notCollected appears only when set.
func TestAccessJSON(t *testing.T) {
	for _, c := range []struct {
		a    Access
		want string
	}{
		{Access{OK: true}, `{"ok":true}`},
		{Access{}, `{"ok":false}`},
		{Access{Err: "boom"}, `{"ok":false,"error":"boom"}`},
		{Access{Err: "forbidden: no", Denied: true}, `{"ok":false,"error":"forbidden: no","denied":true}`},
		{Access{NotCollected: true}, `{"ok":false,"notCollected":true}`},
	} {
		b, err := json.Marshal(c.a)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != c.want {
			t.Errorf("%+v: got %s, want %s", c.a, b, c.want)
		}
	}
}

// gvrKeys keys m by GVR.String(), which encoding/json can marshal.
func gvrKeys[V any](m map[schema.GroupVersionResource]V) map[string]V {
	if m == nil {
		return nil
	}
	out := make(map[string]V, len(m))
	for g, v := range m {
		out[g.String()] = v
	}
	return out
}

// snapshotJSON is s as indented JSON, typed objects sorted by key since store order varies.
func snapshotJSON(t *testing.T, s *Snapshot, fp Fingerprint) []byte {
	t.Helper()
	b, err := json.MarshalIndent(map[string]any{
		"objects": gvrKeys(s.Objects), "access": gvrKeys(s.Access), "namespaceAccess": gvrKeys(s.NamespaceAccess),
		"namespaces": byKey(s.Namespaces), "pods": byKey(s.Pods), "deployments": byKey(s.Deployments), "proxyPods": byKey(s.ProxyPods),
		"events": s.Events, "eventDeltas": s.EventDeltas, "eventHistoryUnknown": s.EventHistoryUnknown, "eventsCapped": s.EventsCapped,
		"crds": s.CRDs, "services": s.Services, "endpointSlices": s.EndpointSlices, "synced": s.Synced, "takenAt": s.TakenAt,
		"source": s.Source, "fingerprint": fp, "mode": s.Mode, "requestedNamespaces": s.RequestedNamespaces,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// TestSnapshotGolden pins the informer path's snapshot and fingerprint of a
// fixed world, cluster-wide and scoped, so moving the transforms changes no byte.
func TestSnapshotGolden(t *testing.T) {
	for name, namespaces := range map[string][]string{"cluster": nil, "scoped": {"shop", "infra", "kgateway-system"}} {
		t.Run(name, func(t *testing.T) {
			w := newListWorld(t)
			w.cfg.Namespaces = namespaces
			// A series Event at start time gives the snapshot an observed delta.
			ev := testutil.WarningEvent(proxyPod(), "p2", "BackOff", testutil.Now)
			ev.Series = &corev1.EventSeries{Count: 1, LastObservedTime: metav1.NewMicroTime(testutil.Now)}
			if _, err := w.kube.CoreV1().Events(ev.Namespace).Create(context.Background(), ev, metav1.CreateOptions{}); err != nil {
				t.Fatal(err)
			}
			listed, err := ListOnce(context.Background(), w.cfg)
			if err != nil {
				t.Fatal(err)
			}
			c := New(w.cfg)
			ctx, cancel := context.WithCancel(context.Background())
			defer func() { cancel(); c.Wait() }()
			c.Start(ctx)
			var s *Snapshot
			waitFor(t, "every input settled with its objects", func() bool {
				s = c.Snapshot()
				return s.Synced && s.Source.Equal(listed.Source)
			})
			fp := c.Fingerprint()
			if !fp.Equal(s.Source) {
				t.Fatalf("Fingerprint %+v differs from Source %+v", fp, s.Source)
			}
			got := snapshotJSON(t, s, fp)
			path := filepath.Join("testdata", "snapshot-"+name+".json")
			if *updateSnapshot {
				if err := os.MkdirAll("testdata", 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("snapshot differs from %s (rerun with -update-snapshot only for an intended change):\n%s", path, got)
			}
		})
	}
}
