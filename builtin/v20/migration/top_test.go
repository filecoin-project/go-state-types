package migration

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/filecoin-project/go-address"
	"github.com/filecoin-project/go-state-types/abi"
	"github.com/filecoin-project/go-state-types/big"
	"github.com/filecoin-project/go-state-types/builtin"
	account19 "github.com/filecoin-project/go-state-types/builtin/v19/account"
	datacap19 "github.com/filecoin-project/go-state-types/builtin/v19/datacap"
	init19 "github.com/filecoin-project/go-state-types/builtin/v19/init"
	power19 "github.com/filecoin-project/go-state-types/builtin/v19/power"
	system19 "github.com/filecoin-project/go-state-types/builtin/v19/system"
	verifreg19 "github.com/filecoin-project/go-state-types/builtin/v19/verifreg"
	init20 "github.com/filecoin-project/go-state-types/builtin/v20/init"
	power20 "github.com/filecoin-project/go-state-types/builtin/v20/power"
	system20 "github.com/filecoin-project/go-state-types/builtin/v20/system"
	adt20 "github.com/filecoin-project/go-state-types/builtin/v20/util/adt"
	"github.com/filecoin-project/go-state-types/manifest"
	"github.com/filecoin-project/go-state-types/migration"
	"github.com/filecoin-project/go-state-types/rt"
	"github.com/filecoin-project/go-state-types/test_util"
	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
	"github.com/stretchr/testify/require"
	cbg "github.com/whyrusleeping/cbor-gen"
)

// Keep these expectations independent of GetBuiltinActorsKeys, so a mistake in
// that helper cannot silently change both the migration fixture and its oracle.
var fip121OldActorNames = []string{
	manifest.AccountKey, manifest.CronKey, manifest.InitKey, manifest.MarketKey,
	manifest.MinerKey, manifest.MultisigKey, manifest.PaychKey, manifest.PowerKey,
	manifest.RewardKey, manifest.SystemKey, manifest.VerifregKey, manifest.DatacapKey,
	manifest.EvmKey, manifest.EamKey, manifest.PlaceholderKey, manifest.EthAccountKey,
}

var fip121NewActorNames = []string{
	manifest.AccountKey, manifest.CronKey, manifest.InitKey, manifest.MarketKey,
	manifest.MinerKey, manifest.MultisigKey, manifest.PaychKey, manifest.PowerKey,
	manifest.RewardKey, manifest.SystemKey, manifest.EvmKey, manifest.EamKey,
	manifest.PlaceholderKey, manifest.EthAccountKey,
}

type fip121MigrationFixture struct {
	t                  *testing.T
	ctx                context.Context
	store              cbor.IpldStore
	adtStore           adt20.Store
	actors             *builtin.ActorTree
	oldCodes           map[string]cid.Cid
	newCodes           map[string]cid.Cid
	oldManifestData    cid.Cid
	newManifestData    cid.Cid
	newManifest        cid.Cid
	newManifestEntries manifest.ManifestData
	expectedPowerHead  cid.Cid
}

func newFIP121MigrationFixture(t *testing.T) *fip121MigrationFixture {
	t.Helper()
	f := &fip121MigrationFixture{
		t: t, ctx: context.Background(),
		store:    cbor.NewCborStore(test_util.NewSyncBlockStoreInMemory()),
		oldCodes: make(map[string]cid.Cid), newCodes: make(map[string]cid.Cid),
	}
	f.adtStore = adt20.WrapStore(f.ctx, f.store)
	var err error
	f.actors, err = builtin.NewTree(f.adtStore)
	require.NoError(t, err)

	var oldData manifest.ManifestData
	for i, name := range fip121OldActorNames {
		tag := cbg.CborInt(1000 + i)
		code := f.put(&tag)
		f.oldCodes[name] = code
		oldData.Entries = append(oldData.Entries, manifest.ManifestEntry{Name: name, Code: code})
	}
	for i, name := range fip121NewActorNames {
		tag := cbg.CborInt(2000 + i)
		code := f.put(&tag)
		if name == manifest.PlaceholderKey {
			code = f.oldCodes[name] // The placeholder Wasm can be identical across bundles.
		}
		f.newCodes[name] = code
		f.newManifestEntries.Entries = append(f.newManifestEntries.Entries, manifest.ManifestEntry{Name: name, Code: code})
	}
	f.oldManifestData = f.put(&oldData)
	f.newManifestData = f.put(&f.newManifestEntries)
	f.newManifest = f.put(&manifest.Manifest{Version: 1, Data: f.newManifestData})

	// The multisig at f0102 and the account at f082 must survive deletion of f080 and f081.
	for _, actor := range []struct {
		id   uint64
		name string
	}{
		{0, manifest.SystemKey}, {1, manifest.InitKey}, {2, manifest.RewardKey},
		{3, manifest.CronKey}, {4, manifest.PowerKey}, {5, manifest.MarketKey},
		{6, manifest.VerifregKey}, {7, manifest.DatacapKey}, {10, manifest.EamKey},
		{80, manifest.MultisigKey}, {81, manifest.AccountKey}, {82, manifest.AccountKey},
		{99, manifest.AccountKey}, {100, manifest.AccountKey},
		{101, manifest.MinerKey}, {102, manifest.MultisigKey}, {103, manifest.PaychKey},
		{104, manifest.PlaceholderKey}, {105, manifest.EvmKey}, {106, manifest.EthAccountKey},
	} {
		tag := cbg.CborInt(3000 + actor.id)
		record := &builtin.ActorV5{
			Code: f.oldCodes[actor.name], Head: f.put(&tag),
			Balance: abi.NewTokenAmount(int64(actor.id + 1)),
		}
		if actor.name == manifest.AccountKey {
			record.CallSeqNum = actor.id + 10
		}
		if actor.name == manifest.EvmKey || actor.name == manifest.EthAccountKey || actor.name == manifest.PlaceholderKey {
			delegated, err := address.NewDelegatedAddress(10, []byte{byte(actor.id)})
			require.NoError(t, err)
			record.DelegatedAddress = &delegated
		}
		require.NoError(t, f.actors.SetActorV5(f.id(actor.id), record))
	}
	f.setHead(0, f.put(&system19.State{BuiltinActors: f.oldManifestData}))
	initState, err := init19.ConstructState(f.adtStore, "fip121-test")
	require.NoError(t, err)
	f.setHead(1, f.put(initState))
	oldPower, err := power19.ConstructState(f.adtStore)
	require.NoError(t, err)
	oldPower.RampStartEpoch = 10
	oldPower.RampDurationEpochs = 20
	oldPower.TotalPledgeCollateral = abi.NewTokenAmount(42)
	f.setHead(4, f.put(oldPower))
	newPower, err := power20.ConstructState(f.adtStore)
	require.NoError(t, err)
	newPower.TotalPledgeCollateral = oldPower.TotalPledgeCollateral
	f.expectedPowerHead = f.put(newPower)
	verifregState, err := verifreg19.ConstructState(f.adtStore, f.id(80))
	require.NoError(t, err)
	verifiers, err := adt20.AsMap(f.adtStore, verifregState.Verifiers, builtin.DefaultHamtBitwidth)
	require.NoError(t, err)
	allowance := abi.NewStoragePower(456)
	require.NoError(t, verifiers.Put(abi.AddrKey(f.id(100)), &allowance))
	verifregState.Verifiers, err = verifiers.Root()
	require.NoError(t, err)
	f.setHead(6, f.put(verifregState))
	datacapState, err := datacap19.ConstructState(f.adtStore, f.id(6), builtin.DefaultHamtBitwidth)
	require.NoError(t, err)
	f.setHead(7, f.put(datacapState))
	return f
}

func (f *fip121MigrationFixture) id(id uint64) address.Address {
	f.t.Helper()
	a, err := address.NewIDAddress(id)
	require.NoError(f.t, err)
	return a
}

func (f *fip121MigrationFixture) put(value interface{}) cid.Cid {
	f.t.Helper()
	c, err := f.store.Put(f.ctx, value)
	require.NoError(f.t, err)
	return c
}

func (f *fip121MigrationFixture) actor(id uint64) *builtin.ActorV5 {
	f.t.Helper()
	a, found, err := f.actors.GetActorV5(f.id(id))
	require.NoError(f.t, err)
	require.True(f.t, found)
	return a
}

func (f *fip121MigrationFixture) setHead(id uint64, head cid.Cid) {
	f.t.Helper()
	a := f.actor(id)
	a.Head = head
	require.NoError(f.t, f.actors.SetActorV5(f.id(id), a))
}

func (f *fip121MigrationFixture) root() cid.Cid {
	f.t.Helper()
	root, err := f.actors.Flush()
	require.NoError(f.t, err)
	return root
}

func (f *fip121MigrationFixture) snapshot(root cid.Cid) map[address.Address]builtin.ActorV5 {
	f.t.Helper()
	tree, err := builtin.LoadTree(f.adtStore, root)
	require.NoError(f.t, err)
	actors := make(map[address.Address]builtin.ActorV5)
	require.NoError(f.t, tree.ForEachV5(func(addr address.Address, actor *builtin.ActorV5) error {
		actors[addr] = *actor
		return nil
	}))
	return actors
}

func (f *fip121MigrationFixture) migrate(root cid.Cid, workers uint, cache migration.MigrationCache) (cid.Cid, cid.Cid, error) {
	f.t.Helper()
	return MigrateStateTree(f.ctx, f.store, f.newManifest, root, 100,
		migration.Config{MaxWorkers: workers}, fip121MigrationLogger{f.t}, cache)
}

type fip121MigrationLogger struct{ t *testing.T }

func (l fip121MigrationLogger) Log(_ rt.LogLevel, format string, args ...interface{}) {
	l.t.Logf(format, args...)
}

func (f *fip121MigrationFixture) requireMigrated(root, outRoot, actorTypesCID cid.Cid, before map[address.Address]builtin.ActorV5) {
	f.t.Helper()
	var actorTypes builtin.ActorTypes
	require.NoError(f.t, f.store.Get(f.ctx, actorTypesCID, &actorTypes))
	require.Equal(f.t, builtin.ActorTypes{ActorsVersion: 20, Manifest: f.newManifest}, actorTypes)
	var bundle manifest.Manifest
	require.NoError(f.t, f.store.Get(f.ctx, actorTypes.Manifest, &bundle))
	require.NoError(f.t, bundle.Load(f.ctx, f.adtStore))
	tree, err := builtin.LoadTree(f.adtStore, outRoot)
	require.NoError(f.t, err)
	after := make(map[address.Address]builtin.ActorV6)
	require.NoError(f.t, tree.ForEachV6(func(addr address.Address, actor *builtin.ActorV6) error {
		after[addr] = *actor
		return nil
	}))
	removed := make(map[address.Address]bool)
	burnt := before[f.id(99)].Balance
	for _, id := range []uint64{6, 7, 80, 81} {
		addr := f.id(id)
		if actor, found := before[addr]; found {
			burnt = big.Add(burnt, actor.Balance)
			removed[addr] = true
		}
		require.NotContains(f.t, after, addr)
	}
	require.Len(f.t, after, len(before)-len(removed))
	oldTotal, newTotal := big.Zero(), big.Zero()
	for addr, oldActor := range before {
		oldTotal = big.Add(oldTotal, oldActor.Balance)
		if removed[addr] {
			continue
		}
		newActor, found := after[addr]
		require.True(f.t, found, "surviving actor %s is missing", addr)
		require.Equal(f.t, oldActor.Code, f.oldCodes[newActor.Type], "wrong type for %s", addr)
		code, found := bundle.Get(newActor.Type)
		require.True(f.t, found, "type %q missing from output manifest", newActor.Type)
		require.Equal(f.t, f.newCodes[newActor.Type], code)
		expectedHead, expectedBalance := oldActor.Head, oldActor.Balance
		if addr == f.id(99) {
			expectedBalance = burnt
		}
		if addr == f.id(0) {
			var state cbg.Deferred
			require.NoError(f.t, f.store.Get(f.ctx, newActor.Head, &state))
			require.Equal(f.t, []byte{0x80}, state.Raw, "system state must be an empty tuple")
			expectedHead = newActor.Head
		}
		if addr == builtin.StoragePowerActorAddr {
			expectedHead = f.expectedPowerHead
		}
		require.Equal(f.t, expectedHead, newActor.Head, "state head of %s", addr)
		require.Equal(f.t, expectedBalance, newActor.Balance, "balance of %s", addr)
		require.Equal(f.t, oldActor.CallSeqNum, newActor.CallSeqNum, "nonce of %s", addr)
		require.Equal(f.t, oldActor.DelegatedAddress, newActor.DelegatedAddress, "delegated address of %s", addr)
	}
	for _, actor := range after {
		newTotal = big.Add(newTotal, actor.Balance)
	}
	require.True(f.t, oldTotal.Equals(newTotal), "total FIL changed: %s -> %s", oldTotal, newTotal)
	var data manifest.ManifestData
	require.NoError(f.t, f.store.Get(f.ctx, bundle.Data, &data))
	for _, entry := range data.Entries {
		require.NotEqual(f.t, manifest.VerifregKey, entry.Name)
		require.NotEqual(f.t, manifest.DatacapKey, entry.Name)
	}
	f.requireHistory(root, before)
}

func (f *fip121MigrationFixture) requireHistory(root cid.Cid, before map[address.Address]builtin.ActorV5) {
	f.t.Helper()
	require.Equal(f.t, before, f.snapshot(root), "migration changed the original state tree")
	for addr, actor := range before {
		var state cbg.Deferred
		require.NoError(f.t, f.store.Get(f.ctx, actor.Head, &state), "historical state for %s is unreadable", addr)
	}
	var systemState system19.State
	require.NoError(f.t, f.store.Get(f.ctx, before[f.id(0)].Head, &systemState))
	require.Equal(f.t, f.oldManifestData, systemState.BuiltinActors)
	var oldData manifest.ManifestData
	require.NoError(f.t, f.store.Get(f.ctx, systemState.BuiltinActors, &oldData))
	require.Len(f.t, oldData.Entries, len(fip121OldActorNames))
	for i, entry := range oldData.Entries {
		require.Equal(f.t, fip121OldActorNames[i], entry.Name)
		require.Equal(f.t, f.oldCodes[entry.Name], entry.Code)
	}
	if actor, found := before[f.id(6)]; found {
		var state verifreg19.State
		require.NoError(f.t, f.store.Get(f.ctx, actor.Head, &state))
		verifiers, err := adt20.AsMap(f.adtStore, state.Verifiers, builtin.DefaultHamtBitwidth)
		require.NoError(f.t, err)
		var allowance abi.StoragePower
		found, err := verifiers.Get(abi.AddrKey(f.id(100)), &allowance)
		require.NoError(f.t, err)
		require.True(f.t, found)
		require.Equal(f.t, abi.NewStoragePower(456), allowance)
	}
	if actor, found := before[f.id(7)]; found {
		var state datacap19.State
		require.NoError(f.t, f.store.Get(f.ctx, actor.Head, &state))
		_, err := adt20.AsMap(f.adtStore, state.Token.Balances, int(state.Token.HamtBitWidth))
		require.NoError(f.t, err)
	}
}

func (f *fip121MigrationFixture) requireMigrationError(root cid.Cid, wantError string) {
	f.t.Helper()
	out, types, err := f.migrate(root, 2, migration.NewMemMigrationCache())
	require.ErrorContains(f.t, err, wantError)
	require.Equal(f.t, cid.Undef, out)
	require.Equal(f.t, cid.Undef, types)
}

func (f *fip121MigrationFixture) requireFailure(wantError string) {
	f.t.Helper()
	root := f.root()
	before := f.snapshot(root)
	f.requireMigrationError(root, wantError)
	f.requireHistory(root, before)
}

// f099 must gain exactly the balances held by the four retired IDs.
func TestFIP121MigrationBalancesAndState(t *testing.T) {
	for _, tc := range []struct {
		name     string
		balances [5]int64 // IDs 6, 7, 80, 81, 99.
	}{
		{"nonzero balances", [5]int64{11, 23, 37, 53, 101}},
		{"zero retired balances", [5]int64{0, 0, 0, 0, 101}},
		{"zero burn balance", [5]int64{11, 23, 37, 53, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFIP121MigrationFixture(t)
			for i, id := range []uint64{6, 7, 80, 81, 99} {
				actor := f.actor(id)
				actor.Balance = abi.NewTokenAmount(tc.balances[i])
				require.NoError(t, f.actors.SetActorV5(f.id(id), actor))
			}
			root := f.root()
			before := f.snapshot(root)
			out, types, err := f.migrate(root, 2, migration.NewMemMigrationCache())
			require.NoError(t, err)
			f.requireMigrated(root, out, types, before)
		})
	}
}

// f080 is retired by ID even when its code has no migration.
func TestFIP121MigrationRootActorVariants(t *testing.T) {
	for _, kind := range []string{"unknown code", "absent"} {
		t.Run(kind, func(t *testing.T) {
			f := newFIP121MigrationFixture(t)
			if kind == "absent" {
				require.NoError(t, f.actors.Map.Delete(abi.AddrKey(f.id(80))))
			} else {
				actor := f.actor(80)
				tag := cbg.CborInt(9000)
				actor.Code = f.put(&tag)
				require.NoError(t, f.actors.SetActorV5(f.id(80), actor))
			}
			root := f.root()
			before := f.snapshot(root)
			out, types, err := f.migrate(root, 1, migration.NewMemMigrationCache())
			require.NoError(t, err)
			f.requireMigrated(root, out, types, before)
		})
	}
}

// These failures must leave the original state readable and return no new root.
func TestFIP121MigrationRejectsMissingRequiredActor(t *testing.T) {
	for _, tc := range []struct {
		id        uint64
		wantError string
	}{
		{6, "Verifreg actor not found"},
		{7, "Datacap actor not found"},
		{99, "burnt funds actor not found"},
	} {
		t.Run(fmt.Sprint(tc.id), func(t *testing.T) {
			f := newFIP121MigrationFixture(t)
			require.NoError(t, f.actors.Map.Delete(abi.AddrKey(f.id(tc.id))))
			f.requireFailure(tc.wantError)
		})
	}
}

// A second instance would survive deletion of the reserved IDs.
func TestFIP121MigrationRejectsRetiredCodeAtOtherAddress(t *testing.T) {
	for _, name := range []string{manifest.VerifregKey, manifest.DatacapKey} {
		t.Run(name, func(t *testing.T) {
			f := newFIP121MigrationFixture(t)
			tag := cbg.CborInt(9001)
			require.NoError(t, f.actors.SetActorV5(f.id(200), &builtin.ActorV5{
				Code: f.oldCodes[name], Head: f.put(&tag), Balance: abi.NewTokenAmount(47),
			}))
			f.requireFailure(fmt.Sprintf("actor with code %s has no registered migration function", f.oldCodes[name]))
		})
	}
}

// After removing the fixture's only payment channel (ID 103), every live actor can
// migrate even if the registration table omits a type required by the manifest.
func TestMigrationRequiresRegistrationForUnusedActorType(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	manifests, err := loadMigrationActorTypes(f.ctx, f.store, f.actor(0).Head, f.newManifest)
	require.NoError(t, err)
	require.NoError(t, f.actors.Map.Delete(abi.AddrKey(f.id(103))))
	require.NoError(t, transferBalanceAndDeleteVerifregDataCap(f.actors))

	migrations := make(map[cid.Cid]migration.ActorMigration)
	require.NoError(t, f.actors.ForEachV5(func(_ address.Address, actor *builtin.ActorV5) error {
		name := manifests.inputNames[actor.Code]
		migrations[actor.Code] = migration.CodeMigrator{OutCodeCID: f.newCodes[name]}
		return nil
	}))
	paychCode := f.oldCodes[manifest.PaychKey]
	require.NotContains(t, migrations, paychCode)
	require.ErrorContains(t, manifests.checkMigrationCount(migrations), "registered 13 actor code CIDs, expected 14")

	migrations[paychCode] = migration.CodeMigrator{OutCodeCID: f.newCodes[manifest.PaychKey]}
	require.NoError(t, manifests.checkMigrationCount(migrations))
}

// The new manifest must include every surviving type and neither retired type.
func TestFIP121MigrationRejectsInvalidManifest(t *testing.T) {
	for _, tc := range []struct {
		name      string
		add       string
		remove    string
		wantError string
	}{
		{"retains verifreg", manifest.VerifregKey, "", "code for deleted actor verifiedregistry found in new manifest"},
		{"retains datacap", manifest.DatacapKey, "", "code for deleted actor datacap found in new manifest"},
		{"missing retained type", "", manifest.MinerKey, "code cid for storageminer actor not found in new manifest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFIP121MigrationFixture(t)
			var data manifest.ManifestData
			for _, entry := range f.newManifestEntries.Entries {
				if entry.Name != tc.remove {
					data.Entries = append(data.Entries, entry)
				}
			}
			if tc.add != "" {
				data.Entries = append(data.Entries, manifest.ManifestEntry{Name: tc.add, Code: f.oldCodes[tc.add]})
			}
			f.newManifest = f.put(&manifest.Manifest{Version: 1, Data: f.put(&data)})
			f.requireFailure(tc.wantError)
		})
	}
}

// An old actor can only be identified by the manifest linked from its own f00,
// even if the same address, state head and code were seen during pre-migration.
func TestFIP123MigrationUsesInputSystemManifest(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	cache := migration.NewMemMigrationCache()
	firstRoot := f.root()
	before := f.snapshot(firstRoot)
	firstActors, firstTypes, err := f.migrate(firstRoot, 2, cache)
	require.NoError(t, err)
	f.requireMigrated(firstRoot, firstActors, firstTypes, before)

	var oldData manifest.ManifestData
	require.NoError(t, f.store.Get(f.ctx, f.oldManifestData, &oldData))
	f.oldCodes[manifest.EvmKey], f.oldCodes[manifest.EthAccountKey] = f.oldCodes[manifest.EthAccountKey], f.oldCodes[manifest.EvmKey]
	for i, entry := range oldData.Entries {
		oldData.Entries[i].Code = f.oldCodes[entry.Name]
	}
	f.oldManifestData = f.put(&oldData)
	f.setHead(0, f.put(&system19.State{BuiltinActors: f.oldManifestData}))
	secondRoot := f.root()
	before = f.snapshot(secondRoot)
	secondActors, secondTypes, err := f.migrate(secondRoot, 2, cache)
	require.NoError(t, err)
	f.requireMigrated(secondRoot, secondActors, secondTypes, before)
	require.NotEqual(t, firstActors, secondActors)
	require.Equal(t, firstTypes, secondTypes)
}

// A code CID known only to the output bundle cannot identify a surviving V5 actor.
func TestFIP123MigrationRejectsCodeAbsentFromInputManifest(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	actor := f.actor(101)
	actor.Code = f.newCodes[manifest.MinerKey]
	require.NoError(t, f.actors.SetActorV5(f.id(101), actor))
	f.requireFailure(actor.Code.String())
}

// Duplicate codes make the input code-to-name lookup ambiguous, and duplicate names
// prevent an output type from identifying one bundle entry.
func TestFIP123MigrationRejectsAmbiguousManifest(t *testing.T) {
	for _, side := range []string{"input", "target"} {
		for _, duplicate := range []string{"name", "code"} {
			t.Run(side+"/"+duplicate, func(t *testing.T) {
				f := newFIP121MigrationFixture(t)
				dataCID := f.oldManifestData
				if side == "target" {
					dataCID = f.newManifestData
				}
				var data manifest.ManifestData
				require.NoError(t, f.store.Get(f.ctx, dataCID, &data))
				entry := data.Entries[0]
				wantError := "duplicate actor name"
				if duplicate == "name" {
					tag := cbg.CborInt(4000)
					entry.Code = f.put(&tag)
				} else {
					entry.Name = "extra"
					wantError = "duplicate code CID"
				}
				data.Entries = append(data.Entries, entry)
				dataCID = f.put(&data)
				if side == "input" {
					f.setHead(0, f.put(&system19.State{BuiltinActors: dataCID}))
				} else {
					f.newManifest = f.put(&manifest.Manifest{Version: 1, Data: dataCID})
				}
				f.requireMigrationError(f.root(), wantError)
			})
		}
	}
}

// The activation bundle must be valid even for manifest entries with no live actor.
func TestFIP123MigrationRejectsInvalidActivationBundle(t *testing.T) {
	t.Run("unsupported manifest version", func(t *testing.T) {
		f := newFIP121MigrationFixture(t)
		f.newManifest = f.put(&manifest.Manifest{Version: 2, Data: f.newManifestData})
		f.requireFailure("manifest version")
	})
	t.Run("invalid unused name", func(t *testing.T) {
		f := newFIP121MigrationFixture(t)
		tag := cbg.CborInt(4000)
		data := f.newManifestEntries
		data.Entries = append(data.Entries, manifest.ManifestEntry{Name: "BAD", Code: f.put(&tag)})
		f.newManifest = f.put(&manifest.Manifest{Version: 1, Data: f.put(&data)})
		f.requireFailure("invalid actor name")
	})
	t.Run("missing required type without a live actor", func(t *testing.T) {
		f := newFIP121MigrationFixture(t)
		require.NoError(t, f.actors.Map.Delete(abi.AddrKey(f.id(104))))
		withoutPlaceholder := func(dataCID cid.Cid) cid.Cid {
			var data manifest.ManifestData
			require.NoError(t, f.store.Get(f.ctx, dataCID, &data))
			data.Entries = slices.DeleteFunc(data.Entries, func(e manifest.ManifestEntry) bool {
				return e.Name == manifest.PlaceholderKey
			})
			return f.put(&data)
		}
		f.setHead(0, f.put(&system19.State{BuiltinActors: withoutPlaceholder(f.oldManifestData)}))
		f.newManifest = f.put(&manifest.Manifest{Version: 1, Data: withoutPlaceholder(f.newManifestData)})
		f.requireMigrationError(f.root(), manifest.PlaceholderKey)
	})
}

// Keeping the former root key mapped to f080 prevents a send from creating a new account.
func TestFIP121MigrationPreservesRootAccountMapping(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	stableAddr, err := address.NewSecp256k1Address([]byte("fip121 root account"))
	require.NoError(t, err)
	rootActor := f.actor(80)
	rootActor.Code = f.oldCodes[manifest.AccountKey]
	rootActor.Head = f.put(&account19.State{Address: stableAddr})
	require.NoError(t, f.actors.SetActorV5(f.id(80), rootActor))

	var state init19.State
	require.NoError(t, f.store.Get(f.ctx, f.actor(1).Head, &state))
	addressMap, err := adt20.AsMap(f.adtStore, state.AddressMap, builtin.DefaultHamtBitwidth)
	require.NoError(t, err)
	value := cbg.CborInt(80)
	require.NoError(t, addressMap.Put(abi.AddrKey(stableAddr), &value))
	state.AddressMap, err = addressMap.Root()
	require.NoError(t, err)
	f.setHead(1, f.put(&state))

	root := f.root()
	before := f.snapshot(root)
	out, types, err := f.migrate(root, 2, migration.NewMemMigrationCache())
	require.NoError(t, err)
	f.requireMigrated(root, out, types, before)
	tree, err := builtin.LoadTree(f.adtStore, out)
	require.NoError(t, err)
	initActor, found, err := tree.GetActorV6(f.id(1))
	require.NoError(t, err)
	require.True(t, found)
	var migrated init20.State
	require.NoError(t, f.store.Get(f.ctx, initActor.Head, &migrated))
	require.Equal(t, state.AddressMap, migrated.AddressMap)
	resolved, found, err := migrated.ResolveAddress(f.adtStore, stableAddr)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, f.id(80), resolved)
	_, found, err = tree.GetActorV6(resolved)
	require.NoError(t, err)
	require.False(t, found)
	_, messages := init20.CheckStateInvariants(&migrated, tree, f.newCodes)
	require.Equal(t, []string{"unexpected singleton ID value 80"}, messages.Messages())
}

func TestFIP121MigrationDeterministicAcrossWorkersAndCache(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	root := f.root()
	before := f.snapshot(root)
	cache := migration.NewMemMigrationCache()
	expected, expectedTypes, err := f.migrate(root, 1, cache)
	require.NoError(t, err)
	f.requireMigrated(root, expected, expectedTypes, before)
	for _, tc := range []struct {
		name    string
		workers uint
		cache   migration.MigrationCache
	}{
		{"one worker warm cache", 1, cache},
		{"four workers warm cache", 4, cache},
		{"four workers fresh cache", 4, migration.NewMemMigrationCache()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := *f
			fixture.t = t
			out, types, err := fixture.migrate(root, tc.workers, tc.cache)
			require.NoError(t, err)
			require.Equal(t, expected, out)
			require.Equal(t, expectedTypes, types)
			fixture.requireMigrated(root, out, types, before)
		})
	}
}

// An independently built V6 tree must have the same root regardless of the order
// in which migration workers finish the actors.
func TestFIP123MigrationMatchesRebuiltHAMT(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	account := f.actor(100)
	for id := uint64(200); id < 2200; id++ {
		account.CallSeqNum = id
		require.NoError(t, f.actors.SetActorV5(f.id(id), account))
	}
	root := f.root()
	before := f.snapshot(root)
	burnAddr := f.id(99)
	burnt := before[burnAddr].Balance
	for _, id := range []uint64{6, 7, 80, 81} {
		addr := f.id(id)
		burnt = big.Add(burnt, before[addr].Balance)
		delete(before, addr)
	}

	names := make(map[cid.Cid]string)
	for name, code := range f.oldCodes {
		names[code] = name
	}
	expected, err := builtin.NewTree(f.adtStore)
	require.NoError(t, err)
	for addr, old := range before {
		actor := builtin.ActorV6{
			Type: names[old.Code], Head: old.Head, CallSeqNum: old.CallSeqNum,
			Balance: old.Balance, DelegatedAddress: old.DelegatedAddress,
		}
		switch addr {
		case builtin.SystemActorAddr:
			actor.Head = f.put(&system20.State{})
		case builtin.StoragePowerActorAddr:
			actor.Head = f.expectedPowerHead
		case burnAddr:
			actor.Balance = burnt
		}
		require.NoError(t, expected.SetActorV6(addr, &actor))
	}
	expectedRoot, err := expected.Flush()
	require.NoError(t, err)

	for _, workers := range []uint{1, 4} {
		out, _, err := f.migrate(root, workers, migration.NewMemMigrationCache())
		require.NoError(t, err)
		require.Equal(t, expectedRoot, out, "canonical actor HAMT with %d workers", workers)
	}
}

type failActorTypesStore struct {
	cbor.IpldStore
	writeErr error
}

func (s failActorTypesStore) Put(ctx context.Context, v any) (cid.Cid, error) {
	if err := ctx.Err(); err != nil {
		return cid.Undef, err
	}
	if _, ok := v.(*builtin.ActorTypes); ok {
		return cid.Undef, s.writeErr
	}
	return s.IpldStore.Put(ctx, v)
}

// The V6 HAMT must flush with a live context after the workers exit. If the
// following ActorTypes write fails, the caller can retry from the same V5 root.
func TestFIP123MigrationRetriesAfterActorTypesWriteFailure(t *testing.T) {
	f := newFIP121MigrationFixture(t)
	root := f.root()
	before := f.snapshot(root)
	cache := migration.NewMemMigrationCache()
	writeErr := errors.New("ActorTypes write failed")
	failing := *f
	failing.store = failActorTypesStore{IpldStore: f.store, writeErr: writeErr}
	out, types, err := failing.migrate(root, 2, cache)
	require.ErrorIs(t, err, writeErr)
	require.Equal(t, cid.Undef, out)
	require.Equal(t, cid.Undef, types)
	f.requireHistory(root, before)

	out, types, err = f.migrate(root, 2, cache)
	require.NoError(t, err)
	f.requireMigrated(root, out, types, before)
}

// f081 is optional and its code has no bearing on removal.
func TestFIP121MigrationActor81Variants(t *testing.T) {
	for _, kind := range []string{manifest.MultisigKey, "unknown code", "absent", "both 80 and 81 absent"} {
		t.Run(kind, func(t *testing.T) {
			f := newFIP121MigrationFixture(t)
			actor := f.actor(81)
			switch kind {
			case "absent", "both 80 and 81 absent":
				require.NoError(t, f.actors.Map.Delete(abi.AddrKey(f.id(81))))
				if kind == "both 80 and 81 absent" {
					require.NoError(t, f.actors.Map.Delete(abi.AddrKey(f.id(80))))
				}
			case "unknown code":
				tag := cbg.CborInt(9002)
				actor.Code = f.put(&tag)
				require.NoError(t, f.actors.SetActorV5(f.id(81), actor))
			default:
				actor.Code = f.oldCodes[kind]
				require.NoError(t, f.actors.SetActorV5(f.id(81), actor))
			}
			root := f.root()
			before := f.snapshot(root)
			out, types, err := f.migrate(root, 2, migration.NewMemMigrationCache())
			require.NoError(t, err)
			f.requireMigrated(root, out, types, before)
		})
	}
}
