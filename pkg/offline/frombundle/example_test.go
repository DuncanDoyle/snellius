package frombundle_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DuncanDoyle/kgwbundle"

	"github.com/DuncanDoyle/snellius/pkg/health"
	"github.com/DuncanDoyle/snellius/pkg/objects"
	"github.com/DuncanDoyle/snellius/pkg/offline"
	"github.com/DuncanDoyle/snellius/pkg/offline/frombundle"
)

// bundlePath is the writer/clean conformance bundle of the kgwbundle version go.mod requires.
var bundlePath = func() string {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/DuncanDoyle/kgwbundle").Output()
	if err != nil {
		return ""
	}
	return filepath.Join(strings.TrimSpace(string(dir)), "testdata", "conformance", "writer", "clean.tar.gz")
}()

// README:begin
// analyze runs the health checks on the support bundle at path, with no
// cluster, and compares the result with the findings recorded at capture time.
func analyze(path string, recorded []offline.Recorded) (*offline.Result, []offline.Difference, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }() // read only, so a close error changes nothing
	// kgwbundle checks the archive and refuses a damaged one.
	b, err := kgwbundle.Read(f, kgwbundle.ReadOptions{})
	if err != nil {
		return nil, nil, err
	}
	// Every gap in the bundle becomes "not complete", with a note in the result.
	in, err := frombundle.Input(b)
	if err != nil {
		return nil, nil, err
	}
	// One engine run at the capture's end time, with no network call.
	r, err := offline.Run(context.Background(), in, offline.Options{})
	if err != nil {
		return nil, nil, err
	}
	// One Difference per finding that is not the same in both.
	return r, offline.Compare(recorded, r), nil
}

func Example() {
	// Sample input: writer/clean's check report records no findings, so this KGWUI-005 is made up.
	ref := objects.Ref{Group: "apps", Kind: "Deployment", Namespace: "kgateway-system", Name: "kgateway"}
	recorded := []offline.Recorded{{Install: "kgateway-system.kgateway", Code: "KGWUI-005",
		Severity: health.SeverityError, Resource: &ref}}
	r, diffs, err := analyze(bundlePath, recorded)
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, ir := range r.Installs {
		// Never healthy offline: most checks could not check.
		fmt.Println(ir.Install, ir.State)
		for _, b := range ir.Branches {
			if b.State == "decided" {
				fmt.Println("decided:", b.Check, b.Branch)
			}
		}
	}
	for _, d := range diffs {
		if d.Recorded != nil { // nil for a new-offline finding
			fmt.Println(d.Class, d.Recorded.Code)
		} else {
			fmt.Println(d.Class, d.Recomputed.Code)
		}
	}
	// Output:
	// kgateway-system.kgateway unknown
	// decided: controller pods not-ready
	// decided: stuck rollouts controller
	// cleared-offline KGWUI-005
}

// README:end

// The go block in the README's "Offline runs (library)" section is the code above, character for character.
func TestReadmeExample(t *testing.T) {
	src, err := os.ReadFile("example_test.go")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok1 := strings.Cut(string(src), "// README:begin\n")
	code, _, ok2 := strings.Cut(rest, "\n// README:end")
	readme, err := os.ReadFile(filepath.Join("..", "..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok3 := strings.Cut(string(readme), "\n## Offline runs (library)\n")
	section, _, _ = strings.Cut(section, "\n## ")
	_, block, ok4 := strings.Cut(section, "```go\n")
	block, _, ok5 := strings.Cut(block, "\n```")
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || block != strings.TrimSpace(code) {
		t.Error("the go block of the README's Offline runs section differs from the example between the README markers; copy it again")
	}
}
