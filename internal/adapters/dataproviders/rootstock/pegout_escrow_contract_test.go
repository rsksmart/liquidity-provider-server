package rootstock_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"math"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	geth "github.com/ethereum/go-ethereum/core/types"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock"
	pegoutBindings "github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/bindings/pegout"
	escrowBindings "github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/bindings/pegout_escrow"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/rootstocktest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPegOutEscrowContractImpl_RestrictedUntil(t *testing.T) {
	cases := []struct {
		name     string
		returned []byte
		expected uint64
	}{
		{name: "not restricted", returned: make([]byte, 32), expected: 0},
		{name: "timed restriction", returned: common.LeftPadBytes(big.NewInt(1_700_000_000).Bytes(), 32), expected: 1_700_000_000},
		{name: "admin revoke", returned: bytes.Repeat([]byte{0xff}, 32), expected: math.MaxUint64},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			contractMock := rootstocktest.NewBoundContractMock()
			binding := escrowBindings.NewPegOutEscrowContract()
			escrow := rootstock.NewPegOutEscrowContractImpl(rootstocktest.DummyClient, test.AnyAddress, contractMock.Contract, nil, rootstock.RetryParams{}, time.Duration(1), binding, rootstocktest.Abis)
			contractMock.Caller.EXPECT().CallContract(
				mock.Anything,
				rootstocktest.MatchCallData(binding.PackRestrictedUntil(common.HexToAddress(test.AnyRskAddress))),
				mock.Anything,
			).Return(c.returned, nil).Once()

			result, err := escrow.RestrictedUntil(test.AnyRskAddress)
			require.NoError(t, err)
			assert.Equal(t, c.expected, result)
			contractMock.Caller.AssertExpectations(t)
		})
	}
}

func TestPegOutEscrowContractImpl_GetPegOutQuote_QuoteHashUsesStoredQuote(t *testing.T) {
	// If this breaks, the quote the LP signs is not the quote the escrow stored, and the escrow rejects
	// every claim signature.
	storedScript, err := hex.DecodeString("0014751e76e8199196d454941c45d1b3a323f1433bd6")
	require.NoError(t, err)
	stored := escrowBindings.QuotesPegOutQuote{
		ChainId:               big.NewInt(31),
		CallFee:               big.NewInt(1),
		PenaltyFee:            big.NewInt(2),
		Value:                 big.NewInt(3),
		GasFee:                big.NewInt(4),
		LbcAddress:            common.HexToAddress(test.AnyRskAddress),
		LpRskAddress:          common.HexToAddress(test.AnyRskAddress),
		RskRefundAddress:      common.HexToAddress(test.AnyRskAddress),
		Nonce:                 5,
		AgreementTimestamp:    6,
		DepositDateLimit:      7,
		TransferTime:          8,
		ExpireDate:            9,
		ExpireBlock:           10,
		TransferConfirmations: 11,
		DepositScript:         storedScript,
		BtcRefundAddress:      []byte{},
		LpBtcAddress:          []byte{},
	}
	escrowAbi, err := escrowBindings.PegOutEscrowContractMetaData.ParseABI()
	require.NoError(t, err)
	encodedStored, err := escrowAbi.Methods["getPegOutQuote"].Outputs.Pack(stored)
	require.NoError(t, err)

	escrowMock := rootstocktest.NewBoundContractMock()
	escrowBinding := escrowBindings.NewPegOutEscrowContract()
	escrow := rootstock.NewPegOutEscrowContractImpl(rootstocktest.DummyClient, test.AnyAddress, escrowMock.Contract, nil, rootstock.RetryParams{}, time.Duration(1), escrowBinding, rootstocktest.Abis)
	escrowMock.Caller.EXPECT().CallContract(mock.Anything, mock.Anything, mock.Anything).Return(encodedStored, nil).Once()
	pegoutQuote, err := escrow.GetPegOutQuote(test.AnyHash)
	require.NoError(t, err)
	assert.Equal(t, "0014751e76e8199196d454941c45d1b3a323f1433bd6", pegoutQuote.DepositScript)

	pegoutMock := rootstocktest.NewBoundContractMock()
	pegoutBinding := pegoutBindings.NewPegoutContract()
	pegoutContract := rootstock.NewPegoutContractImpl(rootstocktest.DummyClient, test.AnyAddress, pegoutMock.Contract, nil, rootstock.RetryParams{}, time.Duration(1), pegoutBinding, rootstocktest.Abis)
	hash := [32]byte{1, 2, 3}
	pegoutMock.Caller.EXPECT().CallContract(
		mock.Anything,
		rootstocktest.MatchCallData(pegoutBinding.PackHashPegOutQuote(pegoutBindings.QuotesPegOutQuote(stored))),
		mock.Anything,
	).Return(mustPackBytes32(t, hash), nil).Once()
	quoteHash, err := pegoutContract.HashPegoutQuote(pegoutQuote)
	require.NoError(t, err)
	assert.Equal(t, hex.EncodeToString(hash[:]), quoteHash)
	escrowMock.Caller.AssertExpectations(t)
	pegoutMock.Caller.AssertExpectations(t)
}

func TestPegOutEscrowContractImpl_GetPegOutRequestedEvents_ReturnsRequestAsEmitted(t *testing.T) {
	// If this breaks, the watcher records a request that differs from the one the user made, and the LP
	// claims it under a wrong hash or amount, or misses it.
	escrowAbi, err := escrowBindings.PegOutEscrowContractMetaData.ParseABI()
	require.NoError(t, err)
	event := escrowAbi.Events["PegOutRequested"]
	requestHash := common.HexToHash("aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899")
	refundAddress := common.HexToAddress(test.AnyRskAddress)
	destinationScript, err := hex.DecodeString("0014751e76e8199196d454941c45d1b3a323f1433bd6")
	require.NoError(t, err)
	data, err := event.Inputs.NonIndexed().Pack(destinationScript)
	require.NoError(t, err)
	logs := []geth.Log{{
		TxHash:      common.Hash{7},
		BlockNumber: 10,
		Topics: []common.Hash{
			event.ID,
			requestHash,
			common.BytesToHash(refundAddress.Bytes()),
			common.BigToHash(big.NewInt(1_000_000)),
		},
		Data: data,
	}}

	contractMock := rootstocktest.NewBoundContractMock()
	binding := escrowBindings.NewPegOutEscrowContract()
	escrow := rootstock.NewPegOutEscrowContractImpl(rootstocktest.DummyClient, test.AnyAddress, contractMock.Contract, nil, rootstock.RetryParams{}, time.Duration(1), binding, rootstocktest.Abis)
	var from, to uint64 = 5, 20
	contractMock.Filterer.EXPECT().FilterLogs(mock.Anything, mock.MatchedBy(filterMatchFunc(from, to))).Return(logs, nil).Once()

	result, err := escrow.GetPegOutRequestedEvents(context.Background(), from, &to)
	require.NoError(t, err)
	assert.Equal(t, []blockchain.PegOutRequested{{
		RequestHash:       "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
		RefundAddress:     refundAddress.String(),
		Amount:            entities.NewWei(1_000_000),
		DestinationScript: destinationScript,
		TxHash:            common.Hash{7}.String(),
		BlockNumber:       10,
	}}, result)
	contractMock.Filterer.AssertExpectations(t)
}
