package init_test

import (
	"bytes"
	"testing"

	"github.com/filecoin-project/go-address"
	"github.com/filecoin-project/go-state-types/abi"
	"github.com/filecoin-project/go-state-types/big"
	"github.com/filecoin-project/go-state-types/builtin"
	init_ "github.com/filecoin-project/go-state-types/builtin/v20/init"
	"github.com/filecoin-project/go-state-types/builtin/v20/util/adt"
	"github.com/filecoin-project/go-state-types/manifest"
	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
	"github.com/stretchr/testify/require"
)

// A delegated address in init must match the address in its V6 actor record, and only three actor types may hold one.
func TestDelegatedAddressByActorType(t *testing.T) {
	delegated, err := address.NewDelegatedAddress(10, make([]byte, 20))
	require.NoError(t, err)
	other, err := address.NewDelegatedAddress(10, bytes.Repeat([]byte{1}, 20))
	require.NoError(t, err)
	for _, tc := range []struct {
		name       string
		actorType  string
		storedAddr *address.Address
		wantError  string
	}{
		{"placeholder", manifest.PlaceholderKey, &delegated, ""},
		{"evm", manifest.EvmKey, &delegated, ""},
		{"ethaccount", manifest.EthAccountKey, &delegated, ""},
		{"account", manifest.AccountKey, &delegated, "not supposed to have a delegated address"},
		{"missing actor address", manifest.EvmKey, nil, "address field in actor state differs"},
		{"mismatched actor address", manifest.EvmKey, &other, "address field in actor state differs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := adt.WrapStore(t.Context(), cbor.NewMemCborStore())
			tree, err := builtin.NewTree(store)
			require.NoError(t, err)
			st, err := init_.ConstructState(store, "delegated-test")
			require.NoError(t, err)
			id, err := st.MapAddressToNewID(store, delegated)
			require.NoError(t, err)
			head, err := builtin.MakeEmptyState()
			require.NoError(t, err)
			require.NoError(t, tree.SetActorV6(id, &builtin.ActorV6{
				Type: tc.actorType, Head: head, Balance: big.Zero(), DelegatedAddress: tc.storedAddr,
			}))
			code, err := abi.CidBuilder.Sum([]byte(tc.actorType))
			require.NoError(t, err)
			_, acc := init_.CheckStateInvariants(st, tree, map[string]cid.Cid{tc.actorType: code})
			if tc.wantError == "" {
				require.Empty(t, acc.Messages())
			} else {
				require.Len(t, acc.Messages(), 1)
				require.Contains(t, acc.Messages()[0], tc.wantError)
			}
		})
	}
}
