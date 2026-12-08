package migration

import (
	"context"
	"slices"
	"testing"

	"github.com/filecoin-project/go-state-types/builtin"
	"github.com/filecoin-project/go-state-types/manifest"
	"github.com/filecoin-project/go-state-types/migration"
	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
	"github.com/stretchr/testify/require"
	cbg "github.com/whyrusleeping/cbor-gen"
)

// Fail on any attempt to open the actor HAMT or write a block other than ActorTypes.
type codeOnlyStore struct {
	cbor.IpldStore
	t      *testing.T
	actors cid.Cid
	writes int
}

func (s *codeOnlyStore) Get(ctx context.Context, key cid.Cid, out any) error {
	s.t.Helper()
	require.NotEqual(s.t, s.actors, key, "code-only upgrade opened the actors HAMT")
	return s.IpldStore.Get(ctx, key, out)
}

func (s *codeOnlyStore) Put(ctx context.Context, value any) (cid.Cid, error) {
	s.t.Helper()
	require.IsType(s.t, &builtin.ActorTypes{}, value)
	s.writes++
	return s.IpldStore.Put(ctx, value)
}

// Start from the activation migration's V6 output. The same miner record
// resolves through each state's own bundle, even if both reuse one manifest.
func TestCodeOnlyBundleUpgrade(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	actors, actorTypes, err := f.migrate(f.root(), 2, migration.NewMemMigrationCache())
	require.NoError(t, err)
	var previous builtin.ActorTypes
	require.NoError(t, f.store.Get(f.ctx, actorTypes, &previous))
	tree, err := builtin.LoadTree(f.adtStore, actors)
	require.NoError(t, err)
	miner, found, err := tree.GetActorV6(f.id(101))
	require.NoError(t, err)
	require.True(t, found)

	newCode := cbg.CborInt(5000)
	newMinerCode := f.put(&newCode)
	entries := slices.Clone(f.newManifestEntries.Entries)
	for i := range entries {
		if entries[i].Name == manifest.MinerKey {
			entries[i].Code = newMinerCode
		}
	}
	entries = append(entries, manifest.ManifestEntry{Name: "newtype", Code: f.oldCodes[manifest.MinerKey]})
	newData := f.put(&manifest.ManifestData{Entries: entries})
	newManifest := f.put(&manifest.Manifest{Version: 1, Data: newData})

	for _, tc := range []struct {
		name     string
		manifest cid.Cid
		code     cid.Cid
	}{
		{"changed manifest", newManifest, newMinerCode},
		{"reused manifest", previous.Manifest, f.newCodes[manifest.MinerKey]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &codeOnlyStore{IpldStore: f.store, t: t, actors: actors}
			target := builtin.ActorTypes{ActorsVersion: previous.ActorsVersion + 1, Manifest: tc.manifest}
			outActors, outTypes, err := migration.MigrateCodeOnly(f.ctx, store, actors, actorTypes, target)
			require.NoError(t, err)
			require.Equal(t, 1, store.writes)
			require.Equal(t, actors, outActors)
			require.NotEqual(t, actorTypes, outTypes)

			for _, expected := range []struct {
				root  cid.Cid
				types builtin.ActorTypes
				code  cid.Cid
			}{
				{actorTypes, previous, f.newCodes[manifest.MinerKey]},
				{outTypes, target, tc.code},
			} {
				var got builtin.ActorTypes
				require.NoError(t, f.store.Get(f.ctx, expected.root, &got))
				require.Equal(t, expected.types, got)
				var bundle manifest.Manifest
				require.NoError(t, f.store.Get(f.ctx, got.Manifest, &bundle))
				require.NoError(t, bundle.Load(f.ctx, f.adtStore))
				code, found := bundle.Get(miner.Type)
				require.True(t, found)
				require.Equal(t, expected.code, code)
			}
		})
	}
}

// A bundle that drops the miner type would leave the existing miner without
// executable code. Reject it before writing the new bundle metadata.
func TestCodeOnlyBundleUpgradeRejectsRemovedType(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	actors, actorTypes, err := f.migrate(f.root(), 2, migration.NewMemMigrationCache())
	require.NoError(t, err)
	entries := slices.DeleteFunc(slices.Clone(f.newManifestEntries.Entries), func(e manifest.ManifestEntry) bool {
		return e.Name == manifest.MinerKey
	})
	data := f.put(&manifest.ManifestData{Entries: entries})
	target := builtin.ActorTypes{ActorsVersion: 21, Manifest: f.put(&manifest.Manifest{Version: 1, Data: data})}
	store := &codeOnlyStore{IpldStore: f.store, t: t, actors: actors}
	outActors, outTypes, err := migration.MigrateCodeOnly(f.ctx, store, actors, actorTypes, target)
	require.ErrorContains(t, err, manifest.MinerKey)
	require.Equal(t, cid.Undef, outActors)
	require.Equal(t, cid.Undef, outTypes)
	require.Zero(t, store.writes)
}
