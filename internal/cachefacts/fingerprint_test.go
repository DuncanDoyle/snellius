package cachefacts

import (
	"hash/fnv"
	"testing"

	"k8s.io/apimachinery/pkg/types"
)

// ObjHash must stay FNV-64a of uid, NUL, resourceVersion, mixed by splitmix64,
// so every fingerprint provider agrees.
func TestObjHashIsFNVThroughSplitmix(t *testing.T) {
	ref := func(uid, rv string) uint64 {
		h := fnv.New64a()
		_, _ = h.Write([]byte(uid))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(rv))
		x := h.Sum64() + 0x9e3779b97f4a7c15
		x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
		x = (x ^ (x >> 27)) * 0x94d049bb133111eb
		return x ^ (x >> 31)
	}
	for _, c := range [][2]string{{"", ""}, {"u1", "5"}, {"pod/kgw/kgateway-1", "123456"}, {"a", "b\x00c"}} {
		if got, want := ObjHash(types.UID(c[0]), c[1]), ref(c[0], c[1]); got != want {
			t.Errorf("ObjHash(%q, %q) = %x, want %x", c[0], c[1], got, want)
		}
	}
	if ObjHash("ab", "c") == ObjHash("a", "bc") {
		t.Fatal("the NUL separator must keep uid and resourceVersion apart")
	}
}

type obj struct{ uid, rv string }

func printOf(objs []obj) KindPrint {
	var k KindPrint
	for _, o := range objs {
		addPrint(&k, types.UID(o.uid), o.rv)
	}
	return k
}

func TestFingerprintIsOrderIndependent(t *testing.T) {
	a := printOf([]obj{{"u1", "5"}, {"u2", "7"}})
	b := printOf([]obj{{"u2", "7"}, {"u1", "5"}})
	if a != b {
		t.Fatal("order changed the hash")
	}
	if printOf([]obj{{"u1", "6"}, {"u2", "7"}}) == a {
		t.Fatal("rv change not detected")
	}
	if a.Count != 2 {
		t.Fatalf("count %d", a.Count)
	}
}
