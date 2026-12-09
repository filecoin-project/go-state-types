package migration

import (
	"context"
	"fmt"

	"github.com/filecoin-project/go-state-types/builtin"
	"github.com/filecoin-project/go-state-types/manifest"
	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
)

// MigrateCodeOnly installs a bundle on a V6 state. actorsRoot and actorTypesRoot
// are the two links from the input state root. The target bundle must retain every
// input type. The only block written is target, even when the manifest CID is reused.
func MigrateCodeOnly(ctx context.Context, store cbor.IpldStore, actorsRoot, actorTypesRoot cid.Cid, target builtin.ActorTypes) (actorsOut, actorTypesOut cid.Cid, err error) {
	if !actorsRoot.Defined() {
		return cid.Undef, cid.Undef, fmt.Errorf("undefined actors root")
	}
	var current builtin.ActorTypes
	if err := store.Get(ctx, actorTypesRoot, &current); err != nil {
		return cid.Undef, cid.Undef, fmt.Errorf("reading input ActorTypes %s: %w", actorTypesRoot, err)
	}
	input, err := manifest.LoadForStateTreeV6(ctx, store, current.Manifest)
	if err != nil {
		return cid.Undef, cid.Undef, fmt.Errorf("loading input manifest: %w", err)
	}
	if current.Manifest != target.Manifest {
		next, err := manifest.LoadForStateTreeV6(ctx, store, target.Manifest)
		if err != nil {
			return cid.Undef, cid.Undef, fmt.Errorf("loading target manifest: %w", err)
		}
		for name := range input.ByName {
			if _, ok := next.ByName[name]; !ok {
				return cid.Undef, cid.Undef, fmt.Errorf("code-only upgrade removes actor type %q", name)
			}
		}
	}
	actorTypesOut, err = store.Put(ctx, &target)
	if err != nil {
		return cid.Undef, cid.Undef, fmt.Errorf("writing ActorTypes: %w", err)
	}
	return actorsRoot, actorTypesOut, nil
}
