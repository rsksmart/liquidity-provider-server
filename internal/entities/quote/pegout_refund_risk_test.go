package quote_test

import (
	"math"
	"testing"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities/liquidity_provider"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/quote"
	"github.com/stretchr/testify/assert"
)

// The measured rounding error in these tests is below 1e-15. The tolerance is about 1,000 times
// that, so rounding never fails a test, and it is far below the 0.001 risk limit, so a real formula
// error does.
const roundingTolerance = 1e-12

func secondsAsDuration(seconds float64) time.Duration {
	return time.Duration(seconds * float64(time.Second))
}

func TestProbabilityBitcoinBlocksNotMinedWithin_1BlockMissingAfter69MinutesIs1In1000(t *testing.T) {
	// One block takes longer than about 69 minutes (600 s × ln 1000) only 1 time in 1,000.
	duration := secondsAsDuration(liquidity_provider.AvgBtcBlockTimeSec * math.Log(1000))
	assert.InDelta(t, 0.001, quote.ProbabilityBitcoinBlocksNotMinedWithin(1, duration), roundingTolerance)
}

func TestProbabilityBitcoinBlocksNotMinedWithin_2BlocksMissingAfter30MinutesIsAbout20Percent(t *testing.T) {
	// In 30 minutes, 3 blocks are expected (30 min / 10 min per block). Two blocks are missing when
	// 0 or 1 block is found: e^(-3) × (1 + 3), about 0.199.
	duration := 30 * time.Minute
	expectedBlocks := duration.Seconds() / liquidity_provider.AvgBtcBlockTimeSec
	expected := math.Exp(-expectedBlocks) * (1 + expectedBlocks)
	assert.InDelta(t, expected, quote.ProbabilityBitcoinBlocksNotMinedWithin(2, duration), roundingTolerance)
}

func TestProbabilityBitcoinBlocksNotMinedWithin_NoTimeLeft(t *testing.T) {
	assert.InDelta(t, 1.0, quote.ProbabilityBitcoinBlocksNotMinedWithin(3, 0), 0)
	assert.InDelta(t, 1.0, quote.ProbabilityBitcoinBlocksNotMinedWithin(3, -time.Minute), 0)
}

func TestProbabilityBitcoinBlocksNotMinedWithin_2HoursChanceGrowsFrom1To20Blocks(t *testing.T) {
	// In the same time, more blocks are more likely to still be missing.
	duration := 2 * time.Hour
	previous := 0.0
	for blocks := uint64(1); blocks <= 20; blocks++ {
		probability := quote.ProbabilityBitcoinBlocksNotMinedWithin(blocks, duration)
		assert.Greater(t, probability, previous)
		previous = probability
	}
}

func TestProbabilityBitcoinBlocksNotMinedWithin_4BlocksChanceIsLowerAfter2HoursThanAfter1Hour(t *testing.T) {
	// With more time, the same blocks are less likely to still be missing.
	assert.Greater(t,
		quote.ProbabilityBitcoinBlocksNotMinedWithin(4, time.Hour),
		quote.ProbabilityBitcoinBlocksNotMinedWithin(4, 2*time.Hour),
	)
}

func TestProbabilityBitcoinBlocksNotMinedWithin_LargeBlockCountDoesNotOverflow(t *testing.T) {
	// The largest block count possible: the quote's confirmation count is a uint16, and the LPS adds 2 blocks.
	blocks := uint64(math.MaxUint16) + 2
	expectedDuration := secondsAsDuration(float64(blocks) * liquidity_provider.AvgBtcBlockTimeSec)

	shortProbability := quote.ProbabilityBitcoinBlocksNotMinedWithin(blocks, expectedDuration/2)
	longProbability := quote.ProbabilityBitcoinBlocksNotMinedWithin(blocks, expectedDuration*2)

	assert.InDelta(t, 1.0, shortProbability, roundingTolerance)
	assert.InDelta(t, 0.0, longProbability, roundingTolerance)
}
