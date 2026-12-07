package pegin_test

import (
	"encoding/hex"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock"
	bindings "github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/bindings/pegin"
	commitFirstBindings "github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/bindings/pegin_commit_first"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/rootstocktest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const getPegInClaimID = "3f32e6864ca536da70ae7ada3a0cb9c2a11b97c8a0ef9458d0f2eee6756ff8f0"

var getPegInClaimClaimer = common.HexToAddress("0x9D93929A9099be4355fC2389FbF253982F9dF47c")

func claimedPegInRecord() blockchain.PegInClaimRecord {
	return blockchain.PegInClaimRecord{
		Claimer:       "0x9D93929A9099be4355fC2389FbF253982F9dF47c",
		Success:       true,
		FrontedAmount: entities.NewWei(4000),
		FeeAtClaim:    entities.NewWei(50),
		GasFeeAtClaim: entities.NewWei(7),
		RequestBlock:  4321,
	}
}

func packPegInClaim(t *testing.T, claimer common.Address, success bool, amounts [3]int64, requestBlock int64) []byte {
	t.Helper()
	packed, err := rootstocktest.Abis.PegInCommitFirst.Methods["getPegInClaim"].Outputs.Pack(commitFirstBindings.IPegInCommitFirstPegInClaim{
		Claimer:       claimer,
		Success:       success,
		FrontedAmount: big.NewInt(amounts[0]),
		FeeAtClaim:    big.NewInt(amounts[1]),
		GasFeeAtClaim: big.NewInt(amounts[2]),
		RequestBlock:  big.NewInt(requestBlock),
	})
	require.NoError(t, err)
	return packed
}

func newGetPegInClaimContract() (blockchain.PeginContract, rootstocktest.BoundContractMock, *commitFirstBindings.PeginCommitFirstContract) {
	contractMock := rootstocktest.NewBoundContractMock()
	commitFirst := commitFirstBindings.NewPeginCommitFirstContract()
	contract := rootstock.NewPeginContractImpl(
		rootstocktest.DummyClient, test.AnyAddress, contractMock.Contract, nil, rootstock.RetryParams{}, time.Duration(1),
		bindings.NewPeginContract(), commitFirst, rootstocktest.Abis,
	)
	return contract, contractMock, commitFirst
}

func getPegInClaimCallData(commitFirst *commitFirstBindings.PeginCommitFirstContract) []byte {
	return commitFirst.PackGetPegInClaim([32]byte(common.HexToHash(getPegInClaimID)))
}

func TestPeginContractImpl_GetPegInClaim(t *testing.T) {
	t.Run("returns the claim record", func(t *testing.T) {
		contract, contractMock, commitFirst := newGetPegInClaimContract()
		contractMock.Caller.EXPECT().CallContract(mock.Anything, rootstocktest.MatchCallData(getPegInClaimCallData(commitFirst)), mock.Anything).
			Return(packPegInClaim(t, getPegInClaimClaimer, true, [3]int64{4000, 50, 7}, 4321), nil).Once()

		record, err := contract.GetPegInClaim(getPegInClaimID)
		require.NoError(t, err)
		assert.Equal(t, claimedPegInRecord(), record)
		contractMock.Caller.AssertExpectations(t)
	})
	t.Run("returns no claimer for a peg-in nobody claimed", func(t *testing.T) {
		contract, contractMock, commitFirst := newGetPegInClaimContract()
		contractMock.Caller.EXPECT().CallContract(mock.Anything, rootstocktest.MatchCallData(getPegInClaimCallData(commitFirst)), mock.Anything).
			Return(packPegInClaim(t, common.Address{}, false, [3]int64{0, 0, 0}, 0), nil).Once()

		record, err := contract.GetPegInClaim(getPegInClaimID)
		require.NoError(t, err)
		assert.Equal(t, blockchain.PegInClaimRecord{
			FrontedAmount: entities.NewWei(0),
			FeeAtClaim:    entities.NewWei(0),
			GasFeeAtClaim: entities.NewWei(0),
		}, record)
		contractMock.Caller.AssertExpectations(t)
	})
	t.Run("accepts a 0x prefixed pegInId", func(t *testing.T) {
		contract, contractMock, commitFirst := newGetPegInClaimContract()
		contractMock.Caller.EXPECT().CallContract(mock.Anything, rootstocktest.MatchCallData(getPegInClaimCallData(commitFirst)), mock.Anything).
			Return(packPegInClaim(t, getPegInClaimClaimer, true, [3]int64{4000, 50, 7}, 4321), nil).Once()

		record, err := contract.GetPegInClaim("0x" + getPegInClaimID)
		require.NoError(t, err)
		assert.Equal(t, claimedPegInRecord(), record)
		contractMock.Caller.AssertExpectations(t)
	})
	t.Run("returns the call error", func(t *testing.T) {
		contract, contractMock, commitFirst := newGetPegInClaimContract()
		contractMock.Caller.EXPECT().CallContract(mock.Anything, rootstocktest.MatchCallData(getPegInClaimCallData(commitFirst)), mock.Anything).
			Return(nil, assert.AnError).Once()

		record, err := contract.GetPegInClaim(getPegInClaimID)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "get pegin claim error")
		assert.Empty(t, record)
		contractMock.Caller.AssertExpectations(t)
	})
	t.Run("rejects a pegInId that is not hex", func(t *testing.T) {
		contract, _, _ := newGetPegInClaimContract()
		record, err := contract.GetPegInClaim("not hex")
		var invalidByte hex.InvalidByteError
		require.ErrorAs(t, err, &invalidByte)
		assert.Equal(t, hex.InvalidByteError('n'), invalidByte)
		assert.Empty(t, record)
	})
	t.Run("rejects a pegInId that is not 32 bytes", func(t *testing.T) {
		contract, _, _ := newGetPegInClaimContract()
		record, err := contract.GetPegInClaim("3f32e6")
		require.ErrorContains(t, err, "pegInId 3f32e6 has 3 bytes, expected 32")
		assert.Empty(t, record)
	})
}
