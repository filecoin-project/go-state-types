package system

import (
	"bytes"
	"testing"

	"github.com/filecoin-project/go-state-types/builtin"
	system19 "github.com/filecoin-project/go-state-types/builtin/v19/system"
	"github.com/stretchr/testify/require"
)

// The V6 state root carries the manifest, so constructing f00 needs no store and
// its state must encode as the single byte for an empty CBOR array.
func TestSystemStateEncoding(t *testing.T) {
	state, err := ConstructState(nil)
	require.NoError(t, err)

	var buf bytes.Buffer
	require.NoError(t, state.MarshalCBOR(&buf))
	require.Equal(t, []byte{0x80}, buf.Bytes())
	var decoded State
	require.NoError(t, decoded.UnmarshalCBOR(&buf))

	manifestData, err := builtin.MakeEmptyState()
	require.NoError(t, err)
	legacy := system19.State{BuiltinActors: manifestData}
	require.NoError(t, legacy.MarshalCBOR(&buf))
	require.Error(t, decoded.UnmarshalCBOR(&buf))
}
