package builtin

import (
	stabi "github.com/filecoin-project/go-state-types/abi"
	"golang.org/x/xerrors"
)

// Policy values associated with a seal proof type.
type SealProofPolicy struct {
	SectorMaxLifetime stabi.ChainEpoch
}

// For V1 Stacked DRG sectors, the max is 540 days since Network Version 11
//
//	according to https://github.com/filecoin-project/FIPs/blob/master/FIPS/fip-0014.md
const EpochsIn540Days = stabi.ChainEpoch(540 * EpochsInDay)

// EpochsInFiveYears counts five 365-day years for the network version 11 policy.
const EpochsInFiveYears = stabi.ChainEpoch(5 * EpochsInYear)

// FIP-0119 rounds each year down to whole epochs before multiplying by ten.
const sealProofEpochsInYear = stabi.ChainEpoch(31_556_925 / EpochDurationSeconds)

// SealProofPoliciesV11 is the Go policy for network versions 11 through 29.
var SealProofPoliciesV11 = sealProofPolicies(EpochsInFiveYears)

// SealProofPoliciesV30 applies from network version 30 (FIP-0119).
var SealProofPoliciesV30 = sealProofPolicies(10 * sealProofEpochsInYear)

func sealProofPolicies(postV1Lifetime stabi.ChainEpoch) map[stabi.RegisteredSealProof]*SealProofPolicy {
	return map[stabi.RegisteredSealProof]*SealProofPolicy{
		stabi.RegisteredSealProof_StackedDrg2KiBV1:   {SectorMaxLifetime: EpochsIn540Days},
		stabi.RegisteredSealProof_StackedDrg8MiBV1:   {SectorMaxLifetime: EpochsIn540Days},
		stabi.RegisteredSealProof_StackedDrg512MiBV1: {SectorMaxLifetime: EpochsIn540Days},
		stabi.RegisteredSealProof_StackedDrg32GiBV1:  {SectorMaxLifetime: EpochsIn540Days},
		stabi.RegisteredSealProof_StackedDrg64GiBV1:  {SectorMaxLifetime: EpochsIn540Days},

		stabi.RegisteredSealProof_StackedDrg2KiBV1_1:   {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg8MiBV1_1:   {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg512MiBV1_1: {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg32GiBV1_1:  {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg64GiBV1_1:  {SectorMaxLifetime: postV1Lifetime},

		stabi.RegisteredSealProof_StackedDrg2KiBV1_1_Feat_SyntheticPoRep:   {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg8MiBV1_1_Feat_SyntheticPoRep:   {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg512MiBV1_1_Feat_SyntheticPoRep: {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg32GiBV1_1_Feat_SyntheticPoRep:  {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg64GiBV1_1_Feat_SyntheticPoRep:  {SectorMaxLifetime: postV1Lifetime},

		stabi.RegisteredSealProof_StackedDrg2KiBV1_2_Feat_NiPoRep:   {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg8MiBV1_2_Feat_NiPoRep:   {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg512MiBV1_2_Feat_NiPoRep: {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg32GiBV1_2_Feat_NiPoRep:  {SectorMaxLifetime: postV1Lifetime},
		stabi.RegisteredSealProof_StackedDrg64GiBV1_2_Feat_NiPoRep:  {SectorMaxLifetime: postV1Lifetime},
	}
}

// SealProofSectorMaximumLifetime returns the activation-to-expiration limit from [SealProofPoliciesV11].
// For network version 30 and later, use [SealProofPoliciesV30].
func SealProofSectorMaximumLifetime(p stabi.RegisteredSealProof) (stabi.ChainEpoch, error) {
	info, ok := SealProofPoliciesV11[p]
	if !ok {
		return 0, xerrors.Errorf("unsupported proof type: %v", p)
	}
	return info.SectorMaxLifetime, nil
}

// The minimum power of an individual miner to meet the threshold for leader election (in bytes).
// Motivation:
// - Limits sybil generation
// - Improves consensus fault detection
// - Guarantees a minimum fee for consensus faults
// - Ensures that a specific soundness for the power table
// Note: We may be able to reduce this in the future, addressing consensus faults with more complicated penalties,
// sybil generation with crypto-economic mechanism, and PoSt soundness by increasing the challenges for small miners.
func ConsensusMinerMinPower(p stabi.RegisteredPoStProof) (stabi.StoragePower, error) {
	info, ok := PoStProofPolicies[p]
	if !ok {
		return stabi.NewStoragePower(0), xerrors.Errorf("unsupported proof type: %v", p)
	}
	return info.ConsensusMinerMinPower, nil
}

// Policy values associated with a PoSt proof type.
type PoStProofPolicy struct {
	WindowPoStPartitionSectors uint64
	ConsensusMinerMinPower     stabi.StoragePower
}

// Partition sizes must match those used by the proofs library.
// See https://github.com/filecoin-project/rust-fil-proofs/blob/master/filecoin-proofs/src/constants.rs#L85
var PoStProofPolicies = map[stabi.RegisteredPoStProof]*PoStProofPolicy{
	stabi.RegisteredPoStProof_StackedDrgWindow2KiBV1: {
		WindowPoStPartitionSectors: 2,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow2KiBV1_1: {
		WindowPoStPartitionSectors: 2,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow8MiBV1: {
		WindowPoStPartitionSectors: 2,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow8MiBV1_1: {
		WindowPoStPartitionSectors: 2,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow512MiBV1: {
		WindowPoStPartitionSectors: 2,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow512MiBV1_1: {
		WindowPoStPartitionSectors: 2,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow32GiBV1: {
		WindowPoStPartitionSectors: 2349,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow32GiBV1_1: {
		WindowPoStPartitionSectors: 2349,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow64GiBV1: {
		WindowPoStPartitionSectors: 2300,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	stabi.RegisteredPoStProof_StackedDrgWindow64GiBV1_1: {
		WindowPoStPartitionSectors: 2300,
		ConsensusMinerMinPower:     stabi.NewStoragePower(10 << 40),
	},
	// Winning PoSt proof types omitted.
}

// Returns the partition size, in sectors, associated with a Window PoSt proof type.
// The partition size is the number of sectors proved in a single PoSt proof.
func PoStProofWindowPoStPartitionSectors(p stabi.RegisteredPoStProof) (uint64, error) {
	info, ok := PoStProofPolicies[p]
	if !ok {
		return 0, xerrors.Errorf("unsupported proof type: %v", p)
	}
	return info.WindowPoStPartitionSectors, nil
}
