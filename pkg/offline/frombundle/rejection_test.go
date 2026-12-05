package frombundle

import (
	"strings"
	"testing"

	"github.com/DuncanDoyle/snellius/pkg/offline"
)

// fileName matches the writer's names: unchanged when short, shortened with a hash when long.
func TestFileNameMatchesWriter(t *testing.T) {
	if got := fileName("kgateway", ".yaml"); got != "kgateway.yaml" {
		t.Errorf("short name: %q", got)
	}
	if got, want := fileName(longName, ".yaml"), shortened(longName); got != want {
		t.Errorf("long name: %q; want %q", got, want)
	}
}

// One rejection per lost response: an untyped LIST error and a typed refusal at one path
// give exactly two, and two refused members at one path give two (design §6.4.1).
func TestOneRejectionPerLostResponse(t *testing.T) {
	clean := fixture(t, "writer/clean.tar.gz")
	refusal := map[string]any{"path": workloadCopy, "status": "dropped", "reason": "member limit", "contentType": "object"}
	listErr := map[string]any{"path": workloadCopy, "status": "failed", "reason": "500", "source": map[string]any{"operation": "list"}}
	count := func(in offline.Input) (lists, refusals int) {
		for _, r := range in.Rejections {
			switch {
			case r.Source == workloadCopy && strings.HasPrefix(r.Reason, "Deployments list"):
				lists++
			case r.Source == workloadCopy && strings.HasPrefix(r.Reason, "dropped"):
				refusals++
			}
		}
		return lists, refusals
	}
	base := without(t, clean, workloadCopy)
	if l, f := count(input(t, rebuild(t, base, nil, appendRecord(listErr), appendRecord(refusal)))); l != 1 || f != 1 {
		t.Errorf("LIST error and refusal: %d LIST, %d refusal rejections; want one each", l, f)
	}
	if l, f := count(input(t, rebuild(t, base, nil, appendRecord(refusal), appendRecord(refusal)))); l != 0 || f != 2 {
		t.Errorf("two refusals: %d LIST, %d refusal rejections; want 0 and 2", l, f)
	}
}
