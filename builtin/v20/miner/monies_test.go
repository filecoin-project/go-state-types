package miner_test

import (
	"fmt"
	"testing"

	abi "github.com/filecoin-project/go-state-types/abi"
	"github.com/filecoin-project/go-state-types/big"
	"github.com/filecoin-project/go-state-types/builtin"
	"github.com/filecoin-project/go-state-types/builtin/v20/miner"
	"github.com/filecoin-project/go-state-types/builtin/v20/util/smoothing"
)

// FIP-0081 is fully activated: additional pledge is 70% baseline and 30% simple pledge.
func TestInitialPledgeForPowerFip0081(t *testing.T) {
	const sectorPower int64 = 1 << 36
	filPrecision := big.NewInt(1_000_000_000_000_000_000)

	testCases := []struct {
		name                  string
		baselinePower         int64
		networkQAPower        int64
		epochReward           int64
		circulatingSupply     abi.TokenAmount
		expectedInitialPledge abi.TokenAmount
	}{
		{
			name:                  "70 percent baseline and 30 percent simple pledge",
			baselinePower:         2 * sectorPower,
			networkQAPower:        sectorPower,
			circulatingSupply:     filPrecision,
			expectedInitialPledge: big.NewInt(195_000_000_000_000_001),
		},
		{
			name:                  "network power exceeds baseline",
			baselinePower:         2 * sectorPower,
			networkQAPower:        4 * sectorPower,
			circulatingSupply:     filPrecision,
			expectedInitialPledge: big.NewInt(75_000_000_000_000_001),
		},
		{
			name:                  "sector power bounds both denominators",
			baselinePower:         sectorPower / 2,
			networkQAPower:        sectorPower / 4,
			circulatingSupply:     filPrecision,
			expectedInitialPledge: big.NewInt(300_000_000_000_000_001),
		},
		{
			name:              "weighted pledge terms are rounded separately",
			baselinePower:     2 * sectorPower,
			networkQAPower:    sectorPower,
			circulatingSupply: big.NewInt(16),
			// floor(1.68) + floor(1.44) + 1 attoFIL minimum reward.
			expectedInitialPledge: big.NewInt(3),
		},
		{
			name:              "projected reward is added to consensus pledge",
			baselinePower:     2 * sectorPower,
			networkQAPower:    sectorPower,
			epochReward:       1,
			circulatingSupply: filPrecision,
			// At full network power, 20 days of reward adds 57,600 attoFIL.
			expectedInitialPledge: big.NewInt(195_000_000_000_057_600),
		},
		{
			name:                  "pledge is capped",
			baselinePower:         2 * sectorPower,
			networkQAPower:        sectorPower,
			circulatingSupply:     big.Mul(filPrecision, big.NewInt(100)),
			expectedInitialPledge: big.Mul(miner.InitialPledgeMaxPerByte, big.NewInt(sectorPower)),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			initialPledge := miner.InitialPledgeForPower(
				abi.NewStoragePower(sectorPower),
				abi.NewStoragePower(tc.baselinePower),
				smoothing.NewEstimate(big.NewInt(tc.epochReward), big.Zero()),
				smoothing.NewEstimate(big.NewInt(tc.networkQAPower), big.Zero()),
				tc.circulatingSupply,
			)
			if !initialPledge.Equals(tc.expectedInitialPledge) {
				t.Fatalf("expected initial pledge %v, got %v", tc.expectedInitialPledge, initialPledge)
			}
		})
	}
}

func TestNegativeBRClamp(t *testing.T) {
	epochTargetReward := big.NewInt(1 << 50)
	qaSectorPower := abi.StoragePower(big.NewInt(1 << 36))
	networkQAPower := abi.StoragePower(big.NewInt(1 << 10))
	powerRateOfChange := big.NewInt(1 << 10).Neg()
	rewardEstimate := smoothing.FilterEstimate{
		PositionEstimate: abi.TokenAmount(epochTargetReward),
		VelocityEstimate: big.Zero(),
	}
	powerEstimate := smoothing.FilterEstimate{
		PositionEstimate: networkQAPower,
		VelocityEstimate: powerRateOfChange,
	}

	if big.Add(powerEstimate.PositionEstimate, big.Mul(powerEstimate.VelocityEstimate, big.NewInt(4))).GreaterThan(networkQAPower) {
		t.Fatalf("power estimate extrapolated incorrectly")
	}

	fourBR := miner.ExpectedRewardForPower(rewardEstimate, powerEstimate, qaSectorPower, 4)
	if !fourBR.IsZero() {
		t.Fatalf("expected zero BR, got %v", fourBR)
	}
}

func TestZeroPowerMeansZeroFaultPenalty(t *testing.T) {
	epochTargetReward := big.NewInt(1 << 50)
	zeroQAPower := abi.StoragePower(big.Zero())
	networkQAPower := abi.StoragePower(big.NewInt(1 << 10))
	powerRateOfChange := big.NewInt(1 << 10)
	rewardEstimate := smoothing.FilterEstimate{
		PositionEstimate: abi.TokenAmount(epochTargetReward),
		VelocityEstimate: big.Zero(),
	}
	powerEstimate := smoothing.FilterEstimate{
		PositionEstimate: networkQAPower,
		VelocityEstimate: powerRateOfChange,
	}

	penaltyForZeroPowerFaulted := miner.PledgePenaltyForContinuedFault(rewardEstimate, powerEstimate, zeroQAPower, 1_000_000_000_000_000_000)
	if !penaltyForZeroPowerFaulted.IsZero() {
		t.Fatalf("expected zero penalty, got %v", penaltyForZeroPowerFaulted)
	}
}

func TestAggregatePowerPledgePenaltyForContinuedFault(t *testing.T) {
	epochTargetReward := big.NewInt(1 << 50)
	networkQAPower := abi.StoragePower(big.NewInt(1 << 10))
	powerRateOfChange := big.NewInt(1 << 10)
	rewardEstimate := smoothing.NewEstimate(abi.TokenAmount(epochTargetReward), big.Zero())
	powerEstimate := smoothing.NewEstimate(networkQAPower, powerRateOfChange)

	testCases := []struct {
		sectorMultiple int64
		qaPower        abi.StoragePower
	}{
		{10, abi.StoragePower(big.NewInt(1 << 6))},
		{10, abi.StoragePower(big.NewInt(1 << 36))},
		{10, abi.StoragePower(big.NewInt(1 << 50))},
		{1000, abi.StoragePower(big.NewInt(1 << 6))},
		{1000, abi.StoragePower(big.NewInt(1 << 36))},
		{1000, abi.StoragePower(big.NewInt(1 << 50))},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("%d sectors, %s qap", tc.sectorMultiple, tc.qaPower), func(t *testing.T) {
			sectorMultiple := tc.sectorMultiple
			qaPower := tc.qaPower

			aggregatePenalty := miner.PledgePenaltyForContinuedFault(
				rewardEstimate,
				powerEstimate,
				big.Mul(qaPower, big.NewInt(sectorMultiple)),
				1_000_000_000_000_000_000,
			)

			individualPenalties := big.Zero()
			for i := int64(0); i < sectorMultiple; i++ {
				individualPenalty := miner.PledgePenaltyForContinuedFault(rewardEstimate, powerEstimate, qaPower, 1_000_000_000_000_000_000)
				individualPenalties = big.Add(individualPenalties, individualPenalty)
			}
			if aggregatePenalty.LessThanEqual(big.Zero()) {
				t.Fatalf("aggregate penalty is not positive: %s", aggregatePenalty)
			}

			diff := big.Sub(aggregatePenalty, individualPenalties).Abs()
			allowedAttoDifference := big.NewInt(sectorMultiple)
			if diff.GreaterThan(allowedAttoDifference) {
				t.Fatalf("aggregate_penalty: %v, individual_penalties: %v, diff: %v", aggregatePenalty, individualPenalties, diff)
			}
		})
	}
}

func TestPledgePenaltyForContinuedFaultWeight(t *testing.T) {
	const fullWeight uint64 = 1_000_000_000_000_000_000
	rewardEstimate := smoothing.NewEstimate(big.NewInt(1), big.Zero())
	qaPower := abi.NewStoragePower(1)

	// At one attoFIL per epoch and full network power, the continued-fault
	// projection is 10,108 attoFIL. The 65% case floors 6,570.2 to 6,570.
	testCases := []struct {
		name           string
		weight         uint64
		networkQAPower int64
		expected       int64
	}{
		{"zero weight", 0, 1, 0},
		{"full weight preserves projected reward", fullWeight, 1, 10_108},
		{"half weight", fullWeight / 2, 1, 5_054},
		{"partial weight rounds down", fullWeight / 100 * 65, 1, 6_570},
		{"tiny positive weight rounds to zero", 1, 1, 0},
		// A one-third power share first floors the projection to 3,369.
		// Scaling this by 65% yields 2,189, rather than a combined floor of 2,190.
		{"projected reward is rounded before scaling", fullWeight / 100 * 65, 3, 2_189},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			powerEstimate := smoothing.NewEstimate(big.NewInt(tc.networkQAPower), big.Zero())
			penalty := miner.PledgePenaltyForContinuedFault(rewardEstimate, powerEstimate, qaPower, tc.weight)
			if !penalty.Equals(abi.NewTokenAmount(tc.expected)) {
				t.Fatalf("expected fault penalty %d, got %v", tc.expected, penalty)
			}
		})
	}
}

func TestPledgePenaltyForContinuedFaultBigIntegerPrecision(t *testing.T) {
	epochReward := big.Lsh(big.NewInt(1), 200)
	rewardEstimate := smoothing.NewEstimate(epochReward, big.Zero())
	powerEstimate := smoothing.NewEstimate(big.NewInt(1), big.Zero())

	// A quarter of the 10,108-epoch projection is 2,527 times 2^200.
	// Both the projected reward and its weighted product exceed 128 bits.
	expected := big.MustFromString("4060732437842468426294538207346117896573606965289117494806577152")
	penalty := miner.PledgePenaltyForContinuedFault(
		rewardEstimate, powerEstimate, abi.NewStoragePower(1), 250_000_000_000_000_000,
	)
	if !penalty.Equals(expected) {
		t.Fatalf("expected fault penalty %v, got %v", expected, penalty)
	}
}

func TestPledgePenaltyForTerminationWithScaledFaultFee(t *testing.T) {
	const fullWeight uint64 = 1_000_000_000_000_000_000
	rewardEstimate := smoothing.NewEstimate(big.NewInt(1), big.Zero())
	powerEstimate := smoothing.NewEstimate(big.NewInt(1), big.Zero())
	initialPledge := abi.NewTokenAmount(10_000)
	maxAge := miner.TerminationLifetimeCap * builtin.EpochsInDay

	// The 2% pledge minimum and age-adjusted 8.5% pledge fee remain in effect.
	// At larger weights, 105% of the scaled fault fee dominates these bounds.
	testCases := []struct {
		name     string
		weight   uint64
		age      abi.ChainEpoch
		expected int64
	}{
		{"zero weight preserves pledge minimum", 0, 0, 200},
		{"zero weight preserves age adjustment", 0, maxAge / 2, 425},
		{"zero weight preserves full pledge fee", 0, maxAge, 850},
		{"small nonzero weight preserves pledge minimum", fullWeight / 100, 0, 200},
		{"partial weight scales fault fee bound", fullWeight / 100 * 65, maxAge, 6_898},
		{"full weight preserves fault fee bound", fullWeight, maxAge, 10_613},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			faultFee := miner.PledgePenaltyForContinuedFault(rewardEstimate, powerEstimate, abi.NewStoragePower(1), tc.weight)
			penalty := miner.PledgePenaltyForTermination(initialPledge, tc.age, faultFee)
			if !penalty.Equals(abi.NewTokenAmount(tc.expected)) {
				t.Fatalf("expected termination penalty %d, got %v", tc.expected, penalty)
			}
		})
	}
}

func TestPledgePenaltyForTermination(t *testing.T) {
	t.Run("when sector age exceeds cap returns percentage of initial pledge", func(t *testing.T) {
		sectorAgeInDays := miner.TerminationLifetimeCap + 1
		sectorAge := sectorAgeInDays * builtin.EpochsInDay

		initialPledge := abi.NewTokenAmount(1 << 10)
		faultFee := abi.NewTokenAmount(0)
		fee := miner.PledgePenaltyForTermination(initialPledge, sectorAge, faultFee)

		expectedFee := big.Div(big.Mul(initialPledge, miner.TermFeePledgeMultiple.Numerator), miner.TermFeePledgeMultiple.Denominator)
		if !fee.Equals(abi.TokenAmount(expectedFee)) {
			t.Fatalf("expected fee %v, got %v", expectedFee, fee)
		}
	})

	t.Run("when sector age below cap returns percentage of initial pledge percentage", func(t *testing.T) {
		sectorAgeInDays := miner.TerminationLifetimeCap / 2
		sectorAge := sectorAgeInDays * builtin.EpochsInDay

		initialPledge := abi.NewTokenAmount(1 << 10)
		faultFee := abi.NewTokenAmount(0)
		fee := miner.PledgePenaltyForTermination(initialPledge, sectorAge, faultFee)

		simpleTerminationFee := big.Div(big.Mul(initialPledge, miner.TermFeePledgeMultiple.Numerator), miner.TermFeePledgeMultiple.Denominator)
		expectedFee := big.Div(big.Mul(simpleTerminationFee, big.NewInt(int64(sectorAgeInDays))), big.NewInt(int64(miner.TerminationLifetimeCap)))

		if !fee.Equals(abi.TokenAmount(expectedFee)) {
			t.Fatalf("expected fee %v, got %v", expectedFee, fee)
		}
	})

	t.Run("when termination fee less than fault fee returns multiple of fault fee", func(t *testing.T) {
		sectorAgeInDays := miner.TerminationLifetimeCap + 1
		sectorAge := sectorAgeInDays * builtin.EpochsInDay

		initialPledge := abi.NewTokenAmount(1 << 10)
		faultFee := abi.NewTokenAmount(1 << 10)
		fee := miner.PledgePenaltyForTermination(initialPledge, sectorAge, faultFee)

		expectedFee := big.Div(big.Mul(faultFee, miner.TermFeeMaxFaultFeeMultiple.Numerator), miner.TermFeeMaxFaultFeeMultiple.Denominator)
		if !fee.Equals(abi.TokenAmount(expectedFee)) {
			t.Fatalf("expected fee %v, got %v", expectedFee, fee)
		}
	})

	t.Run("when termination fee less than minimum returns minimum", func(t *testing.T) {
		sectorAge := abi.ChainEpoch(0)

		initialPledge := abi.NewTokenAmount(1 << 10)
		faultFee := abi.NewTokenAmount(0)
		fee := miner.PledgePenaltyForTermination(initialPledge, sectorAge, faultFee)

		expectedFee := big.Div(big.Mul(initialPledge, miner.TermFeeMinPledgeMultiple.Numerator), miner.TermFeeMinPledgeMultiple.Denominator)
		if !fee.Equals(abi.TokenAmount(expectedFee)) {
			t.Fatalf("expected fee %v, got %v", expectedFee, fee)
		}
	})
}
