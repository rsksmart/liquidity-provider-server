package pegin_test

import (
	"testing"

	"github.com/rsksmart/liquidity-provider-server/internal/usecases/pegin"
	"github.com/stretchr/testify/assert"
)

func TestLogPegInResolvePending(t *testing.T) {
	t.Run("with a stored hash", func(t *testing.T) {
		assert.Equal(t,
			"PegIn deposit dep for rsk has a pending resolve; checking again after the mining wait; last resolve transaction: 0x01",
			pegin.LogPegInResolvePending("rsk", "dep", "0x01"),
		)
	})
	t.Run("without a stored hash", func(t *testing.T) {
		assert.Equal(t,
			"PegIn deposit dep for rsk has a pending resolve; checking again after the mining wait",
			pegin.LogPegInResolvePending("rsk", "dep", ""),
		)
	})
}

func TestLogPegInResolveResent(t *testing.T) {
	t.Run("with a stored hash", func(t *testing.T) {
		assert.Equal(t,
			"PegIn deposit dep for rsk is still unresolved after the mining wait; sending the resolve again; last resolve transaction: 0x01",
			pegin.LogPegInResolveResent("rsk", "dep", "0x01"),
		)
	})
	t.Run("without a stored hash", func(t *testing.T) {
		assert.Equal(t,
			"PegIn deposit dep for rsk is still unresolved after the mining wait; sending the resolve again",
			pegin.LogPegInResolveResent("rsk", "dep", ""),
		)
	})
}
