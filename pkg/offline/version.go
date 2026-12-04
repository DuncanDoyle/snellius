package offline

import (
	"runtime/debug"

	"github.com/DuncanDoyle/snellius/pkg/version"
)

// modulePath is the Snellius module.
const modulePath = "github.com/DuncanDoyle/snellius"

// Version returns the Snellius module version of the running binary: the main
// module's when the binary is Snellius, else the dependency's, else
// version.Version, else "unknown".
func Version() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		if v := bi.Main.Version; bi.Main.Path == modulePath && known(v) {
			return v
		}
		for _, d := range bi.Deps {
			if d.Path != modulePath {
				continue
			}
			if d.Replace != nil && known(d.Replace.Version) {
				return d.Replace.Version
			}
			if known(d.Version) {
				return d.Version
			}
		}
	}
	if version.Version != "" {
		return version.Version
	}
	return "unknown"
}

// known reports whether v is a module version, not empty or "(devel)".
func known(v string) bool { return v != "" && v != "(devel)" }
