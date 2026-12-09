package migration

import (
	"context"
	"fmt"
	"slices"

	"github.com/filecoin-project/go-address"
	"github.com/filecoin-project/go-state-types/builtin"
	system19 "github.com/filecoin-project/go-state-types/builtin/v19/system"
	"github.com/filecoin-project/go-state-types/manifest"
	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
)

var retiredActorTypes = []string{manifest.VerifregKey, manifest.DatacapKey}

type migrationManifests struct {
	inputNames  map[cid.Cid]string
	targetCodes map[string]cid.Cid
}

// V5 system state stores the CID of the manifest entries.
// V6 ActorTypes stores the CID of the manifest root, which links to the entries.
func loadMigrationActorTypes(ctx context.Context, store cbor.IpldStore, systemHead, newManifestCID cid.Cid) (*migrationManifests, error) {
	var systemState system19.State
	if err := store.Get(ctx, systemHead, &systemState); err != nil {
		return nil, fmt.Errorf("reading V5 system actor state %s: %w", systemHead, err)
	}
	var oldData manifest.ManifestData
	if err := store.Get(ctx, systemState.BuiltinActors, &oldData); err != nil {
		return nil, fmt.Errorf("reading old manifest data %s: %w", systemState.BuiltinActors, err)
	}
	oldIndex, err := oldData.Index()
	if err != nil {
		return nil, fmt.Errorf("old manifest data %s: %w", systemState.BuiltinActors, err)
	}

	newIndex, err := manifest.LoadForStateTreeV6(ctx, store, newManifestCID)
	if err != nil {
		return nil, fmt.Errorf("loading new manifest: %w", err)
	}
	for _, name := range retiredActorTypes {
		if _, ok := newIndex.ByName[name]; ok {
			return nil, fmt.Errorf("code for deleted actor %s found in new manifest", name)
		}
		if _, ok := oldIndex.ByName[name]; !ok {
			return nil, fmt.Errorf("code for deleted actor %s missing from old manifest", name)
		}
	}
	for _, entry := range oldData.Entries {
		if slices.Contains(retiredActorTypes, entry.Name) {
			continue
		}
		if _, ok := newIndex.ByName[entry.Name]; !ok {
			return nil, fmt.Errorf("code cid for %s actor not found in new manifest", entry.Name)
		}
	}
	return &migrationManifests{inputNames: oldIndex.ByCode, targetCodes: newIndex.ByName}, nil
}

// An actor keeps the name identified by its input code. The target bundle must
// resolve that same name to the code selected by the actor's migrator.
func (m *migrationManifests) writeActor(tree *builtin.ActorTree, addr address.Address, inputCode cid.Cid, migrated *builtin.ActorV5) error {
	name, ok := m.inputNames[inputCode]
	if !ok {
		return fmt.Errorf("actor %s code %s absent from input manifest", addr, inputCode)
	}
	targetCode, ok := m.targetCodes[name]
	if !ok {
		return fmt.Errorf("actor %s type %s absent from target manifest", addr, name)
	}
	if migrated.Code != targetCode {
		return fmt.Errorf("actor %s type %s migrated to code %s, target manifest specifies %s", addr, name, migrated.Code, targetCode)
	}
	return tree.SetActorV6(addr, &builtin.ActorV6{
		Type:             name,
		Head:             migrated.Head,
		CallSeqNum:       migrated.CallSeqNum,
		Balance:          migrated.Balance,
		DelegatedAddress: migrated.DelegatedAddress,
	})
}
