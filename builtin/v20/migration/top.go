package migration

import (
	"context"
	"slices"

	adt14 "github.com/filecoin-project/go-state-types/builtin/v14/util/adt"

	"github.com/filecoin-project/go-state-types/abi"
	"github.com/filecoin-project/go-state-types/actors"
	"github.com/filecoin-project/go-state-types/builtin"
	"github.com/filecoin-project/go-state-types/manifest"
	"github.com/filecoin-project/go-state-types/migration"

	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
	"golang.org/x/xerrors"
)

// MigrateStateTree returns the actors HAMT and ActorTypes CIDs for the V6 state root.
// The store must support concurrent writes (even if the configured worker count is 1).
func MigrateStateTree(ctx context.Context, store cbor.IpldStore, newManifestCID cid.Cid, actorsRootIn cid.Cid, priorEpoch abi.ChainEpoch, cfg migration.Config, log migration.Logger, cache migration.MigrationCache) (actorsRoot, actorTypes cid.Cid, err error) {
	if cfg.MaxWorkers == 0 {
		return cid.Undef, cid.Undef, xerrors.Errorf("invalid migration config with %d workers", cfg.MaxWorkers)
	}

	adtStore := adt14.WrapStore(ctx, store)
	actorsIn, err := builtin.LoadTree(adtStore, actorsRootIn)
	if err != nil {
		return cid.Undef, cid.Undef, xerrors.Errorf("loading state tree: %w", err)
	}
	systemActor, ok, err := actorsIn.GetActorV5(builtin.SystemActorAddr)
	if err != nil {
		return cid.Undef, cid.Undef, xerrors.Errorf("failed to get system actor: %w", err)
	}
	if !ok {
		return cid.Undef, cid.Undef, xerrors.New("didn't find system actor")
	}
	manifests, err := loadMigrationActorTypes(ctx, store, systemActor.Head, newManifestCID)
	if err != nil {
		return cid.Undef, cid.Undef, err
	}
	if manifests.inputNames[systemActor.Code] != manifest.SystemKey {
		return cid.Undef, cid.Undef, xerrors.Errorf("system actor code %s does not identify system in the input manifest", systemActor.Code)
	}

	// FIP-0121 removes IDs 80 and 81 even when their code is absent from the input manifest.
	if err := transferBalanceAndDeleteVerifregDataCap(actorsIn, manifests.inputNames); err != nil {
		return cid.Undef, cid.Undef, xerrors.Errorf("failed to transfer balance and cleanup fil plus actors: %w", err)
	}

	migrations := make(map[cid.Cid]migration.ActorMigration)
	var power19CID cid.Cid
	for oldCode, name := range manifests.inputNames {
		if slices.Contains(retiredActorTypes, name) {
			continue
		}
		if name == manifest.PowerKey {
			power19CID = oldCode
		}
		migrations[oldCode] = migration.CachedMigration(cache, migration.CodeMigrator{OutCodeCID: manifests.targetCodes[name]})
	}
	migrations[systemActor.Code] = systemActorMigrator{OutCodeCID: manifests.targetCodes[manifest.SystemKey]}
	if !power19CID.Defined() {
		return cid.Undef, cid.Undef, xerrors.New("code cid for power actor not found in old manifest")
	}
	migrations[power19CID] = migration.CachedMigration(cache, powerMigrator{OutCodeCID: manifests.targetCodes[manifest.PowerKey]})
	if err := manifests.checkMigrationCount(migrations); err != nil {
		return cid.Undef, cid.Undef, err
	}

	actorsOut, err := migration.RunMigrationWithActorWriter(ctx, cfg, cache, store, log, actorsIn, migrations, manifests.writeActor)
	if err != nil {
		return cid.Undef, cid.Undef, xerrors.Errorf("failed to run migration: %w", err)
	}
	actorsRoot, err = actorsOut.Flush()
	if err != nil {
		return cid.Undef, cid.Undef, xerrors.Errorf("failed to flush actorsOut: %w", err)
	}
	actorTypes, err = store.Put(ctx, &builtin.ActorTypes{
		ActorsVersion: uint64(actors.Version20),
		Manifest:      newManifestCID,
	})
	if err != nil {
		return cid.Undef, cid.Undef, xerrors.Errorf("writing ActorTypes: %w", err)
	}
	return actorsRoot, actorTypes, nil
}

// Every retained input type needs a migrator, even if the input tree has no actors of that type.
func (m *migrationManifests) checkMigrationCount(migrations map[cid.Cid]migration.ActorMigration) error {
	expected := len(m.inputNames) - len(retiredActorTypes)
	if len(migrations) != expected {
		return xerrors.Errorf("incomplete migration specification: registered %d actor code CIDs, expected %d", len(migrations), expected)
	}
	return nil
}
