package pegout

import (
	"context"
	"math"
	"math/big"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/liquidity_provider"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/quote"
)

const (
	// The refund watcher tries the refund only when its Bitcoin node sees a new block. If the bridge
	// has not yet seen the confirmations at that moment, the next try waits for one more block.
	refundWatcherExtraBtcBlocks = 1
	// The highest chance the LP accepts that its refund lands after the user can take the refund.
	maxPegoutLateRisk = 0.001
	// sendsNow is the time until the send when the BTC is sent right after the check.
	sendsNow time.Duration = 0
)

// refundRisk is the chance that the LP's refund for a peg-out lands after the user can claim
// the refund instead, which deletes the quote and makes the LP lose the BTC it sent.
type refundRisk struct {
	risk     float64
	deadline time.Time
	limit    float64
}

// Acceptable is true when the risk is strictly below the limit.
func (r refundRisk) Acceptable() bool {
	return r.risk < r.limit
}

// evaluateRefundRisk reads the latest RSK block and computes the chance that the LP's refund for
// pegoutQuote comes too late if the LP sends the BTC now.
func evaluateRefundRisk(
	ctx context.Context,
	rpc blockchain.Rpc,
	pegoutQuote quote.PegoutQuote,
	refundWatcherInterval time.Duration,
	minimumEstimatedConfirmations uint64,
) (refundRisk, error) {
	latestBlock, err := rpc.Rsk.GetBlockByNumber(ctx, nil)
	if err != nil {
		return refundRisk{}, err
	}
	return refundRiskAt(latestBlock, pegoutQuote, sendsNow, refundWatcherInterval, minimumEstimatedConfirmations), nil
}

// refundRiskAt computes the risk at latestBlock. The RSK block timestamp is the clock the
// contract uses for the deadlines, so it is also the clock used here.
func refundRiskAt(
	latestBlock blockchain.BlockInfo,
	pegoutQuote quote.PegoutQuote,
	timeUntilSend time.Duration,
	refundWatcherInterval time.Duration,
	minimumEstimatedConfirmations uint64,
) refundRisk {
	now := latestBlock.Timestamp
	deadline := userRefundDeadline(pegoutQuote, latestBlock)

	// After the payment is sent, the refund needs the confirmations the contract checks, plus one
	// block because the wallet's fee may confirm one block later than the first, plus one block for
	// the refund watcher. The order of the sum keeps it from going below zero.
	btcBlocksBeforeRefund := uint64(pegoutQuote.TransferConfirmations) + minimumEstimatedConfirmations + refundWatcherExtraBtcBlocks - 1
	// Once the blocks are there, the refund still waits for one watcher tick and one RSK block.
	fixedRefundDelay := refundWatcherInterval + liquidity_provider.AvgRskBlockTimeSec*time.Second
	timeBeforeDeadline := deadline.Sub(now) - timeUntilSend - fixedRefundDelay

	return refundRisk{
		risk:     quote.ProbabilityBitcoinBlocksNotMinedWithin(btcBlocksBeforeRefund, timeBeforeDeadline),
		deadline: deadline,
		limit:    pegoutRiskLimit(pegoutQuote),
	}
}

// userRefundDeadline estimates when the user can take the refund. The contract allows it only
// after both the time deadline and the block deadline pass, so the later of the two is used. The
// block deadline is turned into a time with the average RSK block time. Pause extensions are not
// read: they only move the deadline later, so leaving them out keeps the estimate on the safe side.
func userRefundDeadline(pegoutQuote quote.PegoutQuote, latestBlock blockchain.BlockInfo) time.Time {
	deadline := pegoutQuote.ExpireTime()
	if uint64(pegoutQuote.ExpireBlock) > latestBlock.Number {
		rskBlocksLeft := uint64(pegoutQuote.ExpireBlock) - latestBlock.Number
		secondsLeft := rskBlocksLeft * liquidity_provider.AvgRskBlockTimeSec
		blockDeadline := latestBlock.Timestamp.Add(time.Duration(secondsLeft) * time.Second)
		if blockDeadline.After(deadline) {
			deadline = blockDeadline
		}
	}
	return deadline
}

// pegoutRiskLimit returns the highest risk at which sending the BTC is still worth it for the LP.
// Not sending loses the penalty P. Sending earns the call fee F when the refund is on time, and
// loses the value V and P when it is late, so sending is better when the risk is below
// (F + P) / (F + P + V). The result never exceeds maxPegoutLateRisk, so a small peg-out with a large
// penalty is not sent at a high risk.
func pegoutRiskLimit(pegoutQuote quote.PegoutQuote) float64 {
	gain := new(big.Float).Add(weiAsFloat(pegoutQuote.CallFee), weiAsFloat(pegoutQuote.PenaltyFee))
	total := new(big.Float).Add(gain, weiAsFloat(pegoutQuote.Value))
	if total.Sign() == 0 {
		return 0
	}
	ratio, _ := new(big.Float).Quo(gain, total).Float64()
	return math.Min(maxPegoutLateRisk, ratio)
}

func weiAsFloat(value *entities.Wei) *big.Float {
	if value == nil {
		return new(big.Float)
	}
	return new(big.Float).SetInt(value.AsBigInt())
}
