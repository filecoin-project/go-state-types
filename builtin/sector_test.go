package builtin

import (
	"testing"

	"github.com/filecoin-project/go-state-types/abi"
	"github.com/stretchr/testify/require"
)

// Pre-NV30 lookups must keep their original limits, and NV30 must use the limits in FIP-0119.
func TestSealProofSectorLifetimes(t *testing.T) {
	const (
		legacyFiveYears abi.ChainEpoch = 5_256_000
		tenYears        abi.ChainEpoch = 10_518_970
	)
	for _, group := range []struct {
		first, last abi.RegisteredSealProof
		v11, v30    abi.ChainEpoch
	}{
		{abi.RegisteredSealProof_StackedDrg2KiBV1, abi.RegisteredSealProof_StackedDrg64GiBV1, 1_555_200, 1_555_200},
		{abi.RegisteredSealProof_StackedDrg2KiBV1_1, abi.RegisteredSealProof_StackedDrg64GiBV1_1, legacyFiveYears, tenYears},
		{abi.RegisteredSealProof_StackedDrg2KiBV1_1_Feat_SyntheticPoRep, abi.RegisteredSealProof_StackedDrg64GiBV1_1_Feat_SyntheticPoRep, legacyFiveYears, tenYears},
		{abi.RegisteredSealProof_StackedDrg2KiBV1_2_Feat_NiPoRep, abi.RegisteredSealProof_StackedDrg64GiBV1_2_Feat_NiPoRep, legacyFiveYears, tenYears},
	} {
		for proof := group.first; proof <= group.last; proof++ {
			require.Equal(t, &SealProofPolicy{SectorMaxLifetime: group.v11}, SealProofPoliciesV11[proof], "NV11 seal proof %d", proof)
			require.Equal(t, &SealProofPolicy{SectorMaxLifetime: group.v30}, SealProofPoliciesV30[proof], "NV30 seal proof %d", proof)
		}
	}
	require.NotContains(t, SealProofPoliciesV30, abi.RegisteredSealProof(42))
}
