package pegout_test

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/liquidity_provider"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/quote"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// The refund waits this long after the Bitcoin blocks are mined, so this time is not available for
// the blocks.
const testFixedRefundDelay = refundWatcherInterval + liquidity_provider.AvgRskBlockTimeSec*time.Second

// riskTestQuote uses 1 BTC, a 0.001 BTC call fee and a 0.01 BTC penalty, which give the capped
// limit of 1 in 1000. The block deadline is the latest block, so only the time deadline
// counts.
func riskTestQuote(transferConfirmations uint16, timeLeft time.Duration) quote.PegoutQuote {
	_, escrowQuote := escrowSendPegoutQuotes()
	escrowQuote.Value = entities.SatoshiToWei(100_000_000)
	escrowQuote.CallFee = entities.SatoshiToWei(100_000)
	escrowQuote.PenaltyFee = entities.SatoshiToWei(1_000_000)
	escrowQuote.TransferConfirmations = transferConfirmations
	escrowQuote.ExpireDate = uint32(escrowSendLatestBlock().Timestamp.Add(timeLeft).Unix())
	escrowQuote.ExpireBlock = uint32(escrowSendLatestBlock().Number)
	return escrowQuote
}

// runSendRiskCheck runs SendPegoutUseCase.Run and stops it right after the refund risk check. When
// the check passes, the wallet reports no BTC, so the use case returns NoLiquidityError before it
// sends anything. A check that decides differently from expectPayment makes a mock call that the
// test does not expect, and the test fails.
func runSendRiskCheck(t *testing.T, f *escrowSendRiskFixture, expectPayment bool) error {
	t.Helper()
	f.rsk.On("GetBlockByNumber", mock.Anything, (*big.Int)(nil)).Return(escrowSendLatestBlock(), nil).Once()
	if expectPayment {
		f.btcWallet.On("GetBalance").Return(entities.NewWei(0), nil).Once()
	} else {
		failed := f.retained
		failed.State = quote.PegoutStateSendPegoutFailed
		f.quoteRepository.EXPECT().UpdateRetainedQuote(test.AnyCtx, failed).Return(nil).Once()
		f.eventBus.On("Publish", mock.AnythingOfType("quote.PegoutBtcSentToUserEvent")).Return().Once()
	}

	err := f.useCase().Run(context.Background(), f.retained)

	f.assertExpectations(t)
	return err
}

func assertRiskCheckAllowsPayment(t *testing.T, escrowQuote quote.PegoutQuote) {
	t.Helper()
	err := runSendRiskCheck(t, newEscrowSendRiskFixture(escrowQuote), true)
	require.ErrorIs(t, err, usecases.NoLiquidityError)
}

// assertRiskCheckRefusesPayment returns the refusal error text, where callers check the risk, the
// deadline and the limit. A comma follows the risk and the deadline, and a period follows the
// limit. Each check ends with that character, so "limit 0.001" does not match a longer number such
// as 0.0011.
func assertRiskCheckRefusesPayment(t *testing.T, escrowQuote quote.PegoutQuote) string {
	t.Helper()
	err := runSendRiskCheck(t, newEscrowSendRiskFixture(escrowQuote), false)
	require.ErrorIs(t, err, usecases.PegoutTooCloseToExpiryError)
	return err.Error()
}

func TestSendPegoutUseCase_Run_PaysOnlyWithEnoughTimeForConfirmations(t *testing.T) {
	// Each case is the first whole minute of time left at which the risk drops below 1 in 1000.
	// Operators see these limits, so a change that moves them must be deliberate.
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
			assertRiskCheckAllowsPayment(t, riskTestQuote(c.transferConfirmations, time.Duration(c.minutesNeeded)*time.Minute))
			assertRiskCheckRefusesPayment(t, riskTestQuote(c.transferConfirmations, time.Duration(c.minutesNeeded-1)*time.Minute))
		})
	}
}

func TestSendPegoutUseCase_Run_CountsFeeAndWatcherBlocksOnTopOfConfirmations(t *testing.T) {
	// If the risk check counted too few Bitcoin blocks, the LPS would expect the refund sooner than it
	// comes, and it would pay peg-outs whose refund comes after the user can take the refund. In
	// btcBlocks, the wallet prices the fee to confirm within minimumEstimatedConfirmations blocks. The
	// block that includes the payment is its first confirmation, and the refund needs at least that
	// one, so only the rest of the confirmations come after it. The last 1 is the refund watcher's
	// block. With 90 minutes left, the LPS refuses every case, so the refusal error shows the risk.
	timeLeft := 90 * time.Minute
	timeForBlocks := timeLeft - testFixedRefundDelay
	// The LPS setting is 2. The test also runs with 3. Only a value other than 2 shows that the risk
	// check uses the configured value and not a fixed 2.
	for _, configuredMinimumEstimatedConfirmations := range []uint64{minimumEstimatedConfirmations, 3} {
		for _, transferConfirmations := range []uint16{0, 1, 6} {
			t.Run(fmt.Sprintf("fee target %d, confirmations %d", configuredMinimumEstimatedConfirmations, transferConfirmations), func(t *testing.T) {
				f := newEscrowSendRiskFixture(riskTestQuote(transferConfirmations, timeLeft))
				f.minimumEstimatedConfirmations = configuredMinimumEstimatedConfirmations
				err := runSendRiskCheck(t, f, false)
				require.ErrorIs(t, err, usecases.PegoutTooCloseToExpiryError)
				btcBlocks := configuredMinimumEstimatedConfirmations + (max(uint64(transferConfirmations), 1) - 1) + 1
				assert.Contains(t, err.Error(), fmt.Sprintf("risk %g,", quote.ProbabilityBitcoinBlocksNotMinedWithin(btcBlocks, timeForBlocks)))
			})
		}
	}
}

func TestSendPegoutUseCase_Run_UsesConfirmationsContractChecks(t *testing.T) {
	// The contract checks the quote's confirmation count at refund. Using any other count would
	// compute the risk for the wrong number of blocks. 140 minutes is enough for 2 confirmations
	// (135 minutes) and not enough for 3 (152 minutes).
	timeLeft := 140 * time.Minute
	assertRiskCheckAllowsPayment(t, riskTestQuote(2, timeLeft))
	assertRiskCheckRefusesPayment(t, riskTestQuote(3, timeLeft))
}

func TestSendPegoutUseCase_Run_NeverPaysWhenRefundCannotLandBeforeDeadline(t *testing.T) {
	// Close to or after the deadline, the refund cannot land in time whatever Bitcoin does, so the
	// LPS must never pay. When the time left is only the fixed refund delay, no time is left for the
	// Bitcoin blocks.
	for _, timeLeft := range []time.Duration{-time.Hour, 0, testFixedRefundDelay} {
		t.Run(fmt.Sprintf("%s left", timeLeft), func(t *testing.T) {
			assert.Contains(t, assertRiskCheckRefusesPayment(t, riskTestQuote(2, timeLeft)), "risk 1,")
		})
	}
}

func TestSendPegoutUseCase_Run_DeadlineIsWhenUserRefundOpens(t *testing.T) {
	// The user refund opens only after both the time and the block deadline. An earlier deadline
	// refuses safe peg-outs; a later one pays unsafe ones. Each case leaves too little time, so the
	// refusal error shows the deadline. The latest block is at 2026-01-01 12:00:00 UTC.
	latest := escrowSendLatestBlock()
	t.Run("180 blocks left and time deadline in 60 minutes gives 90 minutes", func(t *testing.T) {
		escrowQuote := riskTestQuote(2, 60*time.Minute)
		escrowQuote.ExpireBlock = uint32(latest.Number) + 180
		assert.Contains(t, assertRiskCheckRefusesPayment(t, escrowQuote), "deadline 2026-01-01T13:30:00Z,")
	})
	t.Run("0 blocks left and time deadline in 3 hours gives 3 hours", func(t *testing.T) {
		escrowQuote := riskTestQuote(6, 3*time.Hour)
		assert.Contains(t, assertRiskCheckRefusesPayment(t, escrowQuote), "deadline 2026-01-01T15:00:00Z,")
	})
	t.Run("block deadline already passed is ignored", func(t *testing.T) {
		escrowQuote := riskTestQuote(6, 3*time.Hour)
		escrowQuote.ExpireBlock = uint32(latest.Number) - 100
		assert.Contains(t, assertRiskCheckRefusesPayment(t, escrowQuote), "deadline 2026-01-01T15:00:00Z,")
	})
}

func TestSendPegoutUseCase_Run_PaysWhileEitherDeadlineIsStillFar(t *testing.T) {
	// One deadline far away keeps the user refund closed, so the LP's BTC is still safe. Checking
	// only the time deadline would refuse peg-outs the block deadline still protects.
	latest := escrowSendLatestBlock()
	t.Run("time deadline passed but many blocks left pays", func(t *testing.T) {
		escrowQuote := riskTestQuote(2, -time.Hour)
		escrowQuote.ExpireBlock = uint32(latest.Number) + 3_000
		assertRiskCheckAllowsPayment(t, escrowQuote)
	})
	t.Run("blocks passed but much time left pays", func(t *testing.T) {
		assertRiskCheckAllowsPayment(t, riskTestQuote(2, 24*time.Hour))
	})
	t.Run("both close refuses", func(t *testing.T) {
		escrowQuote := riskTestQuote(2, 30*time.Minute)
		escrowQuote.ExpireBlock = uint32(latest.Number) + 60
		assertRiskCheckRefusesPayment(t, escrowQuote)
	})
}

func TestSendPegoutUseCase_Run_LimitProtectsLargePegoutsMore(t *testing.T) {
	// The LP loses more when a large peg-out is late, so the limit is lower for large peg-outs. It
	// never accepts more than 1 in 1000.
	t.Run("small peg-outs are capped at 1 in 1000", func(t *testing.T) {
		// 1 BTC, 0.001 BTC fee, 0.01 BTC penalty: (0.001 + 0.01) / (0.001 + 0.01 + 1) is about
		// 0.0109, above the cap.
		assert.Contains(t, assertRiskCheckRefusesPayment(t, riskTestQuote(2, 30*time.Minute)), "limit 0.001.")
	})
	t.Run("larger peg-outs need lower risk", func(t *testing.T) {
		// With 140 minutes left, the 1 BTC peg-out pays. 100 BTC with the same fee and penalty has a
		// limit of (0.001 + 0.01) / (0.001 + 0.01 + 100) = 11 / 100011, about 1.1 in 10000, so the
		// same time is not enough.
		assertRiskCheckAllowsPayment(t, riskTestQuote(2, 140*time.Minute))
		large := riskTestQuote(2, 140*time.Minute)
		large.Value = entities.SatoshiToWei(10_000_000_000)
		assert.Contains(t, assertRiskCheckRefusesPayment(t, large), fmt.Sprintf("limit %g.", 11.0/100011.0))
	})
	t.Run("0 amounts refuses even with a day left", func(t *testing.T) {
		empty := riskTestQuote(2, 24*time.Hour)
		empty.Value = entities.NewWei(0)
		empty.CallFee = entities.NewWei(0)
		empty.PenaltyFee = entities.NewWei(0)
		assertRiskCheckRefusesPayment(t, empty)
	})
}
