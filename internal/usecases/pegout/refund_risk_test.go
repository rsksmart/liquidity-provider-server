package pegout

import (
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/liquidity_provider"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/quote"
	"github.com/stretchr/testify/assert"
)

const (
	testRefundWatcherInterval         = 3 * time.Minute
	testMinimumEstimatedConfirmations = 2
	testCurrentBlock                  = 10_000
	// The measured rounding error in these tests is below 1e-15. The tolerance is far above it and
	// far below the 0.001 risk limit.
	riskRoundingTolerance = 1e-12
)

// After the Bitcoin blocks are mined, the refund still waits for one refund watcher tick
// (3 minutes) and for one RSK block to include the refund transaction (30 seconds).
const testFixedRefundDelay = testRefundWatcherInterval + liquidity_provider.AvgRskBlockTimeSec*time.Second

var testLatestBlock = blockchain.BlockInfo{
	Number:    testCurrentBlock,
	Timestamp: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
}

// riskTestQuote returns a 1 BTC peg-out with a 0.001 BTC call fee and a 0.01 BTC penalty, so its
// limit is the fixed 1 in 1,000. Its block deadline has passed, so only the time deadline counts.
func riskTestQuote(transferConfirmations uint16, timeLeft time.Duration) quote.PegoutQuote {
	return quote.PegoutQuote{
		Value:                 entities.NewWei(1_000_000_000_000_000_000),
		CallFee:               entities.NewWei(1_000_000_000_000_000),
		PenaltyFee:            entities.NewWei(10_000_000_000_000_000),
		TransferConfirmations: transferConfirmations,
		ExpireDate:            uint32(testLatestBlock.Timestamp.Add(timeLeft).Unix()),
		ExpireBlock:           testCurrentBlock,
	}
}

func riskAt(pegoutQuote quote.PegoutQuote) refundRisk {
	return refundRiskAt(testLatestBlock, pegoutQuote, sendsNow, testRefundWatcherInterval, testMinimumEstimatedConfirmations)
}

func TestRefundRiskAt_PaysOnlyWithEnoughTimeForConfirmations(t *testing.T) {
	// These are the time limits operators see. Any change to the formula, the extra blocks or the
	// fixed delay that moves the moment the LPS stops paying makes this test fail. Each case is the
	// first whole minute of time left at which the risk drops below 1 in 1,000.
	cases := []struct {
		transferConfirmations uint16
		minutesNeeded         int
	}{
		{transferConfirmations: 1, minutesNeeded: 116},
		{transferConfirmations: 2, minutesNeeded: 135},
		{transferConfirmations: 3, minutesNeeded: 152},
		{transferConfirmations: 6, minutesNeeded: 200},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%d confirmations", c.transferConfirmations), func(t *testing.T) {
			enoughTime := riskAt(riskTestQuote(c.transferConfirmations, time.Duration(c.minutesNeeded)*time.Minute))
			oneMinuteShort := riskAt(riskTestQuote(c.transferConfirmations, time.Duration(c.minutesNeeded-1)*time.Minute))
			assert.True(t, enoughTime.Acceptable())
			assert.False(t, oneMinuteShort.Acceptable())
		})
	}
}

func TestRefundRiskAt_CountsFeeAndWatcherBlocksOnTopOfConfirmations(t *testing.T) {
	// If the fee block or the watcher block were missing, or the fee block ignored the wallet's fee
	// target, the LPS would think it has more time than it has and would pay peg-outs whose refund
	// comes after the user can take the refund. Blocks counted: the quote's confirmations, plus
	// (fee target - 1) blocks for a fee that may confirm late, plus 1 block for the refund watcher.
	timeLeft := 2 * time.Hour
	timeForBlocks := timeLeft - testFixedRefundDelay
	for _, minimumEstimatedConfirmations := range []uint64{2, 3} {
		for _, transferConfirmations := range []uint16{0, 1, 6} {
			pegoutQuote := riskTestQuote(transferConfirmations, timeLeft)
			risk := refundRiskAt(testLatestBlock, pegoutQuote, sendsNow, testRefundWatcherInterval, minimumEstimatedConfirmations)
			btcBlocks := uint64(transferConfirmations) + (minimumEstimatedConfirmations - 1) + 1
			expected := quote.ProbabilityBitcoinBlocksNotMinedWithin(btcBlocks, timeForBlocks)
			assert.InDelta(t, expected, risk.risk, riskRoundingTolerance,
				"fee target %d, confirmations %d", minimumEstimatedConfirmations, transferConfirmations)
		}
	}
}

func TestRefundRiskAt_UsesConfirmationsContractChecks(t *testing.T) {
	// The contract checks the quote's confirmation count at refund. Using any other count would
	// compute the risk for the wrong number of blocks.
	timeLeft := 140 * time.Minute
	assert.True(t, riskAt(riskTestQuote(2, timeLeft)).Acceptable())
	assert.False(t, riskAt(riskTestQuote(3, timeLeft)).Acceptable())
}

func TestRefundRiskAt_NeverPaysWhenRefundCannotLandBeforeDeadline(t *testing.T) {
	// Close to or after the deadline, the refund cannot land in time whatever Bitcoin does, so the
	// LPS must never pay.
	for _, timeLeft := range []time.Duration{-time.Hour, 0, testFixedRefundDelay} {
		risk := riskAt(riskTestQuote(2, timeLeft))
		assert.InDelta(t, 1.0, risk.risk, 0)
		assert.False(t, risk.Acceptable())
	}
}

func TestRefundRiskAt_DeadlineIsWhenUserRefundOpens(t *testing.T) {
	// The user refund opens only after both the time and the block deadline. An earlier deadline
	// refuses safe peg-outs; a later one pays unsafe ones.
	t.Run("180 blocks left and time deadline in 60 minutes gives 90 minutes", func(t *testing.T) {
		pegoutQuote := riskTestQuote(2, 60*time.Minute)
		pegoutQuote.ExpireBlock = testCurrentBlock + 180
		assert.WithinDuration(t, testLatestBlock.Timestamp.Add(90*time.Minute), riskAt(pegoutQuote).deadline, 0)
	})
	t.Run("0 blocks left and time deadline in 3 hours gives 3 hours", func(t *testing.T) {
		pegoutQuote := riskTestQuote(2, 3*time.Hour)
		assert.WithinDuration(t, testLatestBlock.Timestamp.Add(3*time.Hour), riskAt(pegoutQuote).deadline, 0)
	})
	t.Run("block deadline already passed is ignored", func(t *testing.T) {
		pegoutQuote := riskTestQuote(2, 3*time.Hour)
		pegoutQuote.ExpireBlock = testCurrentBlock - 100
		assert.WithinDuration(t, testLatestBlock.Timestamp.Add(3*time.Hour), riskAt(pegoutQuote).deadline, 0)
	})
}

func TestRefundRiskAt_PaysWhileEitherDeadlineIsStillFar(t *testing.T) {
	// One deadline far away keeps the user refund closed, so the LP's BTC is still safe. Checking
	// only the time deadline would refuse peg-outs the block deadline still protects.
	t.Run("time deadline passed but many blocks left is acceptable", func(t *testing.T) {
		pegoutQuote := riskTestQuote(2, -time.Hour)
		pegoutQuote.ExpireBlock = testCurrentBlock + 3_000
		assert.True(t, riskAt(pegoutQuote).Acceptable())
	})
	t.Run("blocks passed but much time left is acceptable", func(t *testing.T) {
		assert.True(t, riskAt(riskTestQuote(2, 24*time.Hour)).Acceptable())
	})
	t.Run("both close is not acceptable", func(t *testing.T) {
		pegoutQuote := riskTestQuote(2, 30*time.Minute)
		pegoutQuote.ExpireBlock = testCurrentBlock + 60
		assert.False(t, riskAt(pegoutQuote).Acceptable())
	})
}

func TestRefundRisk_RefusesAtExactlyLimit(t *testing.T) {
	// The rule is "below the limit": a risk equal to the limit is not paid.
	assert.False(t, refundRisk{risk: 0.001, limit: 0.001}.Acceptable())
	assert.True(t, refundRisk{risk: 0.000999, limit: 0.001}.Acceptable())
}

func TestPegoutRiskLimit(t *testing.T) {
	// The limit protects large peg-outs more, because the LP loses more when one is late, and never
	// accepts more than 1 in 1,000.
	oneBtc := new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
	btc := func(thousandths int64) *entities.Wei {
		return entities.NewBigWei(new(big.Int).Div(new(big.Int).Mul(oneBtc, big.NewInt(thousandths)), big.NewInt(1000)))
	}
	t.Run("small peg-outs are capped at 1 in 1,000", func(t *testing.T) {
		// 1 BTC, 0.001 BTC fee, 0.01 BTC penalty: (0.001 + 0.01) / (0.001 + 0.01 + 1) is about
		// 0.0109, above the cap.
		pegoutQuote := quote.PegoutQuote{Value: btc(1_000), CallFee: btc(1), PenaltyFee: btc(10)}
		assert.InDelta(t, maxPegoutLateRisk, pegoutRiskLimit(pegoutQuote), 0)
	})
	t.Run("larger peg-outs need lower risk", func(t *testing.T) {
		// 100 BTC with the same fee and penalty: about 1.1 in 10,000.
		pegoutQuote := quote.PegoutQuote{Value: btc(100_000), CallFee: btc(1), PenaltyFee: btc(10)}
		assert.InDelta(t, 0.011/100.011, pegoutRiskLimit(pegoutQuote), riskRoundingTolerance)
	})
	t.Run("no amounts refuses everything", func(t *testing.T) {
		assert.InDelta(t, 0.0, pegoutRiskLimit(quote.PegoutQuote{}), 0)
	})
}

func TestRefundRiskAt_LaterSendNeedsMoreTimeLeft(t *testing.T) {
	// A claim is followed by the send only after some time. If the claim check ignored that time, a
	// peg-out claimed at the limit would fail the send check, and the LP would lose the penalty.
	timeUntilSend := 90 * time.Second
	atSendLimit := riskTestQuote(2, 135*time.Minute)
	assert.True(t, riskAt(atSendLimit).Acceptable())
	assert.False(t, refundRiskAt(testLatestBlock, atSendLimit, timeUntilSend, testRefundWatcherInterval, testMinimumEstimatedConfirmations).Acceptable())

	withTimeForSend := riskTestQuote(2, 137*time.Minute)
	assert.True(t, refundRiskAt(testLatestBlock, withTimeForSend, timeUntilSend, testRefundWatcherInterval, testMinimumEstimatedConfirmations).Acceptable())
}
