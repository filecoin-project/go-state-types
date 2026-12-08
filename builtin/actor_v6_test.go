package builtin

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/filecoin-project/go-address"
	"github.com/filecoin-project/go-state-types/big"
	"github.com/filecoin-project/go-state-types/builtin/v8/util/adt"
	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
	"github.com/stretchr/testify/require"
)

// The fixtures from ref-fvm/shared/tests/fixtures pin the bytes used by both implementations.
// A V5 reader must reject the type name in the slot where it expects a code CID.
func TestActorV6WireFixtures(t *testing.T) {
	head := cid.MustParse("bafy2bzacebc3bt6cedhoyw34drrmjvazhu4oj25er2ebk4u445pzycvq4ta4a")
	raw, err := hex.DecodeString("040a000102030405060708090a0b0c0d0e0f10111213")
	require.NoError(t, err)
	delegated, err := address.NewFromBytes(raw)
	require.NoError(t, err)
	for _, tc := range []struct {
		actor ActorV6
		hex   string
	}{
		{
			actor: ActorV6{Type: "storageminer", Head: head, CallSeqNum: 42, Balance: big.NewInt(515)},
			hex:   "856c73746f726167656d696e6572d82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c0182a43000203f6",
		},
		{
			actor: ActorV6{Type: "ethaccount", Head: head, Balance: big.Zero(), DelegatedAddress: &delegated},
			hex:   "856a6574686163636f756e74d82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c0004056040a000102030405060708090a0b0c0d0e0f10111213",
		},
	} {
		t.Run(tc.actor.Type, func(t *testing.T) {
			wire, err := hex.DecodeString(tc.hex)
			require.NoError(t, err)
			var encoded bytes.Buffer
			require.NoError(t, tc.actor.MarshalCBOR(&encoded))
			require.Equal(t, wire, encoded.Bytes())

			var decoded ActorV6
			require.NoError(t, decoded.UnmarshalCBOR(bytes.NewReader(wire)))
			require.Equal(t, tc.actor, decoded)
			var legacy ActorV5
			require.Error(t, legacy.UnmarshalCBOR(bytes.NewReader(wire)))
		})
	}
}

// Both implementations reject malformed actor tuples, including an indefinite-length type name.
func TestActorV6InvalidWireFixtures(t *testing.T) {
	for _, tc := range []struct{ name, hex string }{
		{"V5 code CID in type field", "85d82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c0d82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c0182a43000203f6"},
		{"map", "a5657374617465d82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c06762616c616e6365430002036873657175656e6365182a69747970655f6e616d656c73746f726167656d696e65727164656c6567617465645f61646472657373f6"},
		{"byte string type", "854c73746f726167656d696e6572d82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c0182a43000203f6"},
		{"indefinite text type", "857f6773746f72616765656d696e6572ffd82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c0182a43000203f6"},
		{"missing delegated address field", "846c73746f726167656d696e6572d82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c0182a43000203"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := hex.DecodeString(tc.hex)
			require.NoError(t, err)
			var actor ActorV6
			require.Error(t, actor.UnmarshalCBOR(bytes.NewReader(wire)))
		})
	}
}

// FIP-0123 type names can occupy up to 16 bytes on both write and read.
func TestActorV6TypeLength(t *testing.T) {
	head, err := MakeEmptyState()
	require.NoError(t, err)
	actor := ActorV6{Type: "abcdefghijklmnop", Head: head, Balance: big.Zero()}
	var buf bytes.Buffer
	require.NoError(t, actor.MarshalCBOR(&buf))
	var decoded ActorV6
	require.NoError(t, decoded.UnmarshalCBOR(bytes.NewReader(buf.Bytes())))
	require.Equal(t, actor, decoded)

	actor.Type += "q"
	require.Error(t, actor.MarshalCBOR(&bytes.Buffer{}))
	// Keep the remaining four fields and replace the CBOR text item with one of length 17.
	overlong := append([]byte{0x85, 0x71}, actor.Type...)
	overlong = append(overlong, buf.Bytes()[2+16:]...)
	require.Error(t, decoded.UnmarshalCBOR(bytes.NewReader(overlong)))
}

// The ref-fvm ActorTypes vector puts version 20 before the CID of the empty CBOR array.
func TestActorTypesWireFormat(t *testing.T) {
	manifest, err := MakeEmptyState()
	require.NoError(t, err)
	types := ActorTypes{ActorsVersion: 20, Manifest: manifest}
	wire, err := hex.DecodeString("8214d82a5827000171a0e4022045b0cfc220ceec5b7c1c62c4d4193d38e4eba48e8815729ce75f9c0ab0e4c1c0")
	require.NoError(t, err)

	var encoded bytes.Buffer
	require.NoError(t, types.MarshalCBOR(&encoded))
	require.Equal(t, wire, encoded.Bytes())
	var decoded ActorTypes
	require.NoError(t, decoded.UnmarshalCBOR(bytes.NewReader(wire)))
	require.Equal(t, types, decoded)
}

// A V6 record written under an ID must survive a flush and be readable by both lookup and iteration.
func TestActorTreeV6(t *testing.T) {
	store := adt.WrapStore(t.Context(), cbor.NewMemCborStore())
	tree, err := NewTree(store)
	require.NoError(t, err)
	id, err := address.NewIDAddress(100)
	require.NoError(t, err)
	head, err := MakeEmptyState()
	require.NoError(t, err)
	actor := ActorV6{Type: "account", Head: head, CallSeqNum: 1, Balance: big.NewInt(7)}
	require.NoError(t, tree.SetActorV6(id, &actor))
	root, err := tree.Flush()
	require.NoError(t, err)

	tree, err = LoadTree(store, root)
	require.NoError(t, err)
	got, found, err := tree.GetActorV6(id)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, actor, *got)
	var ids []address.Address
	require.NoError(t, tree.ForEachV6(func(addr address.Address, got *ActorV6) error {
		ids = append(ids, addr)
		require.Equal(t, actor, *got)
		return nil
	}))
	require.Equal(t, []address.Address{id}, ids)
}
