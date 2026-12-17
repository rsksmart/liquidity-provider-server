package quote

import (
	"math"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities/liquidity_provider"
)

// ProbabilityBitcoinBlocksNotMinedWithin returns the chance that the next btcBlocks Bitcoin blocks
// are not all mined within duration. For example, ProbabilityBitcoinBlocksNotMinedWithin(4, 2*time.Hour)
// is the chance that fewer than 4 blocks are mined in the next 2 hours. btcBlocks must be at
// least 1. A duration of zero or less gives 1, because no block can be mined in no time.
//
// Bitcoin blocks are found at random moments at a fixed average rate of one per
// AvgBtcBlockTimeSec, so the number of blocks found in a period follows a Poisson distribution.
// The result is the chance that fewer than btcBlocks are found within duration, which is the
// Poisson sum e^(-x) * (1 + x + x^2/2! + ... + x^(btcBlocks-1)/(btcBlocks-1)!), where x is the
// expected number of blocks in duration. Each term is computed in log space so a
// large btcBlocks does not overflow the factorial or the power.
func ProbabilityBitcoinBlocksNotMinedWithin(btcBlocks uint64, duration time.Duration) float64 {
	if duration <= 0 {
		return 1
	}
	expectedBlocks := duration.Seconds() / liquidity_provider.AvgBtcBlockTimeSec
	logExpectedBlocks := math.Log(expectedBlocks)
	var probability float64
	for i := uint64(0); i < btcBlocks; i++ {
		logFactorial, _ := math.Lgamma(float64(i) + 1)
		probability += math.Exp(float64(i)*logExpectedBlocks - expectedBlocks - logFactorial)
	}
	return math.Min(probability, 1)
}
