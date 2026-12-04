package offline

import (
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/DuncanDoyle/snellius/pkg/cache"
	"github.com/DuncanDoyle/snellius/pkg/kinds"
)

// Assembled returns the snapshot access and Catalog of one offline run over in, for external tests.
func Assembled(in Input) (map[schema.GroupVersionResource]cache.Access, kinds.Catalog, error) {
	cfg, asm, err := config(in, Options{})
	if err != nil {
		return nil, kinds.Catalog{}, err
	}
	return asm.snap.Access, cfg.Catalog(), nil
}
