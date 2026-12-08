package pegin_test

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	geth "github.com/ethereum/go-ethereum/core/types"
	commitFirstBindings "github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/bindings/pegin_commit_first"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/rootstocktest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const requestTxHashBlock = uint64(4321)

var requestTxHash = common.HexToHash("0x3e5f7a9b1c3d5e7f9a1b3c5d7e9f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1d3e5f")

func requestEventFilterQuery() ethereum.FilterQuery {
	requestedId := rootstocktest.Abis.PegInCommitFirst.Events[commitFirstBindings.PeginCommitFirstContractPegInRequestedEventName].ID
	claimerTopic := common.BytesToHash(common.LeftPadBytes(getPegInClaimClaimer.Bytes(), common.HashLength))
	return ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(requestTxHashBlock),
		ToBlock:   new(big.Int).SetUint64(requestTxHashBlock),
		Addresses: []common.Address{common.HexToAddress(test.AnyRskAddress)},
		Topics:    [][]common.Hash{{requestedId}, {common.HexToHash(getPegInClaimID)}, {claimerTopic}},
	}
}

func getRequestTxHash(h requestPegInHarness) (string, error) {
	return h.contract.GetPegInRequestTxHash(context.Background(), getPegInClaimID, getPegInClaimClaimer.String(), requestTxHashBlock)
}

func TestPeginContractImpl_GetPegInRequestTxHash(t *testing.T) {
	t.Run("returns the transaction of the PegInRequested event of the claimer in the block", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.client.EXPECT().FilterLogs(mock.Anything, requestEventFilterQuery()).Return([]geth.Log{{TxHash: requestTxHash}}, nil).Once()

		txHash, err := getRequestTxHash(h)
		require.NoError(t, err)
		assert.Equal(t, requestTxHash.String(), txHash)
		h.client.AssertExpectations(t)
	})

	t.Run("returns a not found error when the block has no such event", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.client.EXPECT().FilterLogs(mock.Anything, requestEventFilterQuery()).Return([]geth.Log{}, nil).Once()

		txHash, err := getRequestTxHash(h)
		require.ErrorIs(t, err, blockchain.PegInRequestNotFoundError)
		require.ErrorContains(t, err, "pegin "+getPegInClaimID+" by "+getPegInClaimClaimer.String()+" in block 4321")
		assert.Empty(t, txHash)
		h.client.AssertExpectations(t)
	})

	t.Run("returns the filter error", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.client.EXPECT().FilterLogs(mock.Anything, requestEventFilterQuery()).Return(nil, assert.AnError).Once()

		txHash, err := getRequestTxHash(h)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "request event of pegin "+getPegInClaimID)
		assert.Empty(t, txHash)
		h.client.AssertExpectations(t)
	})
}
