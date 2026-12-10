package pegin_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	geth "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock"
	bindings "github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/bindings/pegin"
	commitFirstBindings "github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/bindings/pegin_commit_first"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/mocks"
	"github.com/rsksmart/liquidity-provider-server/test/rootstocktest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	requestPegInKnownCallData = "fc73bbd3" +
		"00000000000000000000000079568c2989232dca1840087d73d403602364c0d4" +
		"00000000000000000000000000000000000000000000000000000000000000a0" +
		"1111111111111111111111111111111111111111111111111111111111111111" +
		"0000000000000000000000000000000000000000000000000000000000000005" +
		"00000000000000000000000000000000000000000000000000000000000000e0" +
		"0000000000000000000000000000000000000000000000000000000000000005" +
		"0102030405000000000000000000000000000000000000000000000000000000" +
		"0000000000000000000000000000000000000000000000000000000000000002" +
		"2222222222222222222222222222222222222222222222222222222222222222" +
		"3333333333333333333333333333333333333333333333333333333333333333"
	revertWordPadding         = "0000000000000000000000000000000000000000000000000000000000000000"
	requestPegInRevertMessage = "execution reverted"
)

type requestPegInHarness struct {
	contract     blockchain.PeginContract
	contractMock rootstocktest.BoundContractMock
	client       *mocks.RpcClientBindingMock
	signer       *mocks.TransactionSignerMock
	key          *ecdsa.PrivateKey
	from         common.Address
}

func newRequestPegInHarness(t *testing.T) requestPegInHarness {
	t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	contractMock := rootstocktest.NewBoundContractMock()
	client := &mocks.RpcClientBindingMock{}
	signer := &mocks.TransactionSignerMock{}
	contract := rootstock.NewPeginContractImpl(
		rootstock.NewRskClient(client),
		test.AnyRskAddress,
		contractMock.Contract,
		signer,
		rootstock.RetryParams{Retries: 2},
		time.Duration(1),
		bindings.NewPeginContract(),
		commitFirstBindings.NewPeginCommitFirstContract(),
		rootstocktest.Abis,
	)
	return requestPegInHarness{
		contract:     contract,
		contractMock: contractMock,
		client:       client,
		signer:       signer,
		key:          key,
		from:         crypto.PubkeyToAddress(key.PublicKey),
	}
}

type sentTransaction struct {
	tx *geth.Transaction
}

func (h requestPegInHarness) expectSignedSend(t *testing.T, gasLimit uint64, value *big.Int) *sentTransaction {
	t.Helper()
	sent := &sentTransaction{}
	h.signer.EXPECT().Address().Return(h.from)
	h.signer.EXPECT().Sign(mock.Anything, mock.Anything).
		RunAndReturn(func(_ common.Address, tx *geth.Transaction) (*geth.Transaction, error) {
			return geth.SignTx(tx, geth.HomesteadSigner{}, h.key)
		}).Once()
	h.contractMock.Transactor.EXPECT().SendTransaction(
		mock.Anything,
		rootstocktest.MatchTransaction(h.contractMock.Transactor, common.HexToAddress(test.AnyRskAddress), gasLimit, value, rootstocktest.MustDecodeHex(t, requestPegInKnownCallData)),
	).RunAndReturn(func(_ context.Context, tx *geth.Transaction) error {
		sent.tx = tx
		return nil
	}).Once()
	return sent
}

func requestPegInTestParams() blockchain.RequestPegInParams {
	return blockchain.RequestPegInParams{
		RskAddress:         "0x79568c2989232dCa1840087D73d403602364c0D4",
		BtcRawTx:           []byte{1, 2, 3, 4, 5},
		BtcBlockHeaderHash: [32]byte(common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111")),
		MerkleBranchPath:   big.NewInt(5),
		MerkleBranchHashes: [][32]byte{
			[32]byte(common.HexToHash("0x2222222222222222222222222222222222222222222222222222222222222222")),
			[32]byte(common.HexToHash("0x3333333333333333333333333333333333333333333333333333333333333333")),
		},
	}
}

func matchRequestPegInCallMsg(t *testing.T, from common.Address, value, gasPrice *big.Int) any {
	return matchRequestPegInCallMsgWithGas(t, from, value, gasPrice, 0)
}

func matchRequestPegInCallMsgWithGas(t *testing.T, from common.Address, value, gasPrice *big.Int, gas uint64) any {
	expectedData := rootstocktest.MustDecodeHex(t, requestPegInKnownCallData)
	contract := common.HexToAddress(test.AnyRskAddress)
	return mock.MatchedBy(func(msg ethereum.CallMsg) bool {
		return msg.From == from && msg.To != nil && *msg.To == contract &&
			bytes.Equal(msg.Data, expectedData) && msg.Value != nil && msg.Value.Cmp(value) == 0 &&
			msg.GasPrice != nil && msg.GasPrice.Cmp(gasPrice) == 0 && msg.Gas == gas
	})
}

func revertSelector(id common.Hash) string {
	return id.Hex()[:10]
}

func uint256Word(value int64) string {
	return common.BigToHash(big.NewInt(value)).Hex()[2:]
}

func pegInRequestedLog(t *testing.T, emitter common.Address, event commitFirstBindings.PeginCommitFirstContractPegInRequested) *geth.Log {
	t.Helper()
	abiEvent := rootstocktest.Abis.PegInCommitFirst.Events[commitFirstBindings.PeginCommitFirstContractPegInRequestedEventName]
	data, err := abiEvent.Inputs.NonIndexed().Pack(event.Amount, event.NetToUser, event.CallSuccess, event.Destination, event.GasFee)
	require.NoError(t, err)
	return &geth.Log{
		Address: emitter,
		Topics: []common.Hash{
			abiEvent.ID,
			common.Hash(event.PegInId),
			common.BytesToHash(event.Claimer.Bytes()),
			common.BytesToHash(event.RskAddr.Bytes()),
		},
		Data: data,
	}
}

func pegInRequestedTestEvent() commitFirstBindings.PeginCommitFirstContractPegInRequested {
	return commitFirstBindings.PeginCommitFirstContractPegInRequested{
		PegInId:     [32]byte(common.HexToHash("0x6c0c1c2ba8a9cd4f0a3f0e15cc1d0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b")),
		Claimer:     common.HexToAddress("0x9D93929A9099be4355fC2389FbF253982F9dF47c"),
		RskAddr:     common.HexToAddress("0x79568c2989232dCa1840087D73d403602364c0D4"),
		Amount:      big.NewInt(5000000000000000),
		NetToUser:   big.NewInt(4880000000000000),
		CallSuccess: true,
		Destination: common.HexToAddress("0x5B38Da6a701c568545dCfcB03FcB875f56beddC4"),
		GasFee:      big.NewInt(20000000000000),
	}
}

func pegInRequestedTransactionLog(t *testing.T, emitter common.Address, event commitFirstBindings.PeginCommitFirstContractPegInRequested) blockchain.TransactionLog {
	t.Helper()
	gethLog := pegInRequestedLog(t, emitter, event)
	topics := make([][32]byte, len(gethLog.Topics))
	for i, topic := range gethLog.Topics {
		topics[i] = topic
	}
	return blockchain.TransactionLog{Address: gethLog.Address.String(), Topics: topics, Data: gethLog.Data}
}

func requestPegInTestReceipt(status uint64, logs ...*geth.Log) *geth.Receipt {
	return &geth.Receipt{
		Status:            status,
		TxHash:            common.HexToHash("0x7a3c5e8f9b1d2a4c6e8f0a2b4c6d8e0f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1d"),
		BlockNumber:       big.NewInt(123),
		BlockHash:         common.HexToHash("0x456"),
		GasUsed:           210000,
		CumulativeGasUsed: 300000,
		EffectiveGasPrice: big.NewInt(60000000),
		Logs:              logs,
	}
}

// nolint:funlen
func TestPeginContractImpl_RequiredPegInFronting(t *testing.T) {
	value := entities.NewWei(4880000000000000)
	gasPrice := entities.NewWei(65000000)
	txConfig := blockchain.TransactionConfig{Value: value, GasPrice: gasPrice}

	t.Run("returns the given value when the call at the given gas price does not revert", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().CallContract(mock.Anything, matchRequestPegInCallMsg(t, h.from, value.AsBigInt(), gasPrice.AsBigInt()), (*big.Int)(nil)).
			Return(nil, nil).Once()

		fronting, err := h.contract.RequiredPegInFronting(txConfig, requestPegInTestParams())
		require.NoError(t, err)
		assert.Equal(t, value, fronting)
		h.client.AssertExpectations(t)
		h.signer.AssertExpectations(t)
	})

	t.Run("returns the value an IncorrectFronting revert expects", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().CallContract(mock.Anything, matchRequestPegInCallMsg(t, h.from, value.AsBigInt(), gasPrice.AsBigInt()), (*big.Int)(nil)).
			Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage, "0x4c0c9bd9"+uint256Word(4860000000000000)+uint256Word(4880000000000000))).Once()

		fronting, err := h.contract.RequiredPegInFronting(txConfig, requestPegInTestParams())
		require.NoError(t, err)
		assert.Equal(t, entities.NewWei(4860000000000000), fronting)
		h.client.AssertExpectations(t)
	})

	t.Run("maps an IncorrectFronting revert whose arguments can't be decoded", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().CallContract(mock.Anything, mock.Anything, (*big.Int)(nil)).
			Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage, "0x4c0c9bd9")).Once()

		fronting, err := h.contract.RequiredPegInFronting(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, blockchain.IncorrectFrontingError)
		assert.Nil(t, fronting)
		h.client.AssertExpectations(t)
	})

	t.Run("returns a revert without data as a call error", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().CallContract(mock.Anything, mock.Anything, (*big.Int)(nil)).
			Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage, "0x")).Once()

		fronting, err := h.contract.RequiredPegInFronting(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, rootstock.ErrShortRevertData)
		assert.Nil(t, fronting)
		h.client.AssertExpectations(t)
	})

	t.Run("names a contract revert the claim has no outcome for", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().CallContract(mock.Anything, mock.Anything, (*big.Int)(nil)).
			Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage, "0xf3a8c4ee"+revertWordPadding)).Once()

		fronting, err := h.contract.RequiredPegInFronting(txConfig, requestPegInTestParams())
		require.EqualError(t, err, "request pegin reverted with: AddressNotRegistered")
		assert.Nil(t, fronting)
		h.client.AssertExpectations(t)
	})

	t.Run("returns a call error that carries no revert", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().CallContract(mock.Anything, mock.Anything, (*big.Int)(nil)).Return(nil, assert.AnError).Once()

		fronting, err := h.contract.RequiredPegInFronting(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, assert.AnError)
		assert.Nil(t, fronting)
		h.client.AssertExpectations(t)
	})

	t.Run("rejects an invalid rsk address without calling the node", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		params := requestPegInTestParams()
		params.RskAddress = test.AnyString

		fronting, err := h.contract.RequiredPegInFronting(txConfig, params)
		require.ErrorIs(t, err, blockchain.InvalidAddressError)
		assert.Nil(t, fronting)
		h.client.AssertNotCalled(t, "CallContract")
	})
}

func TestPeginContractImpl_RequiredPegInFronting_Reverts(t *testing.T) {
	value := entities.NewWei(4880000000000000)
	gasPrice := entities.NewWei(65000000)
	txConfig := blockchain.TransactionConfig{Value: value, GasPrice: gasPrice}
	revertCases := []struct {
		name     string
		data     string
		expected error
	}{
		{name: "PegInAlreadyProcessed", data: "0x61ef2833" + revertWordPadding, expected: blockchain.PegInAlreadyProcessedError},
		{name: "PegInBelowMinimum", data: "0x2571dcd5" + revertWordPadding + revertWordPadding, expected: blockchain.PegInBelowMinimumError},
		{name: "DepositBelowBridgeMinimum", data: "0x4c93adb8" + revertWordPadding + revertWordPadding, expected: blockchain.DepositBelowBridgeMinimumError},
		{name: "InsufficientConfirmations", data: "0x22c53f1f" + revertWordPadding + revertWordPadding, expected: blockchain.InsufficientConfirmationsError},
		{name: "UnableToGetConfirmations", data: "0xd06e366a" + revertWordPadding, expected: blockchain.UnableToGetConfirmationsError},
		{name: "GasFeeTooHigh", data: "0xa00b8ba3" + revertWordPadding + revertWordPadding, expected: blockchain.GasFeeTooHighError},
		{name: "InvalidOpReturn", data: revertSelector(commitFirstBindings.PeginCommitFirstContractInvalidOpReturnErrorID()) + uint256Word(3), expected: blockchain.InvalidOpReturnError},
		{name: "CallGasOutOfRange", data: revertSelector(commitFirstBindings.PeginCommitFirstContractCallGasOutOfRangeErrorID()) + uint256Word(600000) + uint256Word(500000), expected: blockchain.CallGasOutOfRangeError},
		{name: "InsufficientCallGas", data: revertSelector(commitFirstBindings.PeginCommitFirstContractInsufficientCallGasErrorID()) + uint256Word(500000) + uint256Word(540000), expected: blockchain.InsufficientCallGasError},
		{name: "EnforcedPause", data: "0xd93c0665", expected: blockchain.ContractPausedError},
	}
	for _, testCase := range revertCases {
		t.Run("maps the "+testCase.name+" revert", func(t *testing.T) {
			h := newRequestPegInHarness(t)
			h.signer.EXPECT().Address().Return(h.from)
			h.client.EXPECT().CallContract(mock.Anything, matchRequestPegInCallMsg(t, h.from, value.AsBigInt(), gasPrice.AsBigInt()), (*big.Int)(nil)).
				Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage, testCase.data)).Once()

			fronting, err := h.contract.RequiredPegInFronting(txConfig, requestPegInTestParams())
			require.ErrorIs(t, err, testCase.expected)
			assert.Nil(t, fronting)
			h.client.AssertExpectations(t)
		})
	}
}

func TestPeginContractImpl_RequiredPegInFronting_NamesWhyTheCallDataIsRejected(t *testing.T) {
	txConfig := blockchain.TransactionConfig{Value: entities.NewWei(4880000000000000), GasPrice: entities.NewWei(65000000)}
	invalidOpReturn := revertSelector(commitFirstBindings.PeginCommitFirstContractInvalidOpReturnErrorID())
	cases := []struct {
		data     string
		expected error
		message  string
	}{
		{data: invalidOpReturn + uint256Word(1), expected: blockchain.InvalidOpReturnError, message: "deposit OP_RETURN is not a valid contract call: BadPush"},
		{data: invalidOpReturn + uint256Word(2), expected: blockchain.InvalidOpReturnError, message: "deposit OP_RETURN is not a valid contract call: TooShort"},
		{data: invalidOpReturn + uint256Word(3), expected: blockchain.InvalidOpReturnError, message: "deposit OP_RETURN is not a valid contract call: WrongMagic"},
		{data: invalidOpReturn + uint256Word(4), expected: blockchain.InvalidOpReturnError, message: "deposit OP_RETURN is not a valid contract call: WrongVersion"},
		{data: invalidOpReturn + uint256Word(5), expected: blockchain.InvalidOpReturnError, message: "deposit OP_RETURN is not a valid contract call: ZeroDestination"},
		{data: invalidOpReturn + uint256Word(9), expected: blockchain.InvalidOpReturnError, message: "deposit OP_RETURN is not a valid contract call: fault 9"},
		{data: invalidOpReturn, expected: blockchain.InvalidOpReturnError, message: "deposit OP_RETURN is not a valid contract call"},
		{
			data:     revertSelector(commitFirstBindings.PeginCommitFirstContractCallGasOutOfRangeErrorID()) + uint256Word(600000) + uint256Word(500000),
			expected: blockchain.CallGasOutOfRangeError,
			message:  "deposit contract call gas out of range: 600000 requested, 500000 allowed",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.message, func(t *testing.T) {
			h := newRequestPegInHarness(t)
			h.signer.EXPECT().Address().Return(h.from)
			h.client.EXPECT().CallContract(mock.Anything, mock.Anything, (*big.Int)(nil)).
				Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage, testCase.data)).Once()

			fronting, err := h.contract.RequiredPegInFronting(txConfig, requestPegInTestParams())
			require.ErrorIs(t, err, testCase.expected)
			require.EqualError(t, err, testCase.message)
			assert.Nil(t, fronting)
			h.client.AssertExpectations(t)
		})
	}
}

// nolint:funlen
func TestPeginContractImpl_EstimateRequestPegInGas(t *testing.T) {
	value := entities.NewWei(4880000000000000)
	gasPrice := entities.NewWei(65000000)
	txConfig := blockchain.TransactionConfig{Value: value, GasPrice: gasPrice}

	t.Run("returns the node estimate at the given gas price plus a 20% buffer when the call fits in it", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().EstimateGas(mock.Anything, matchRequestPegInCallMsg(t, h.from, value.AsBigInt(), gasPrice.AsBigInt())).
			Return(uint64(250000), nil).Once()
		h.client.EXPECT().CallContract(mock.Anything, matchRequestPegInCallMsgWithGas(t, h.from, value.AsBigInt(), gasPrice.AsBigInt(), 300000), (*big.Int)(nil)).
			Return(nil, nil).Once()

		gas, err := h.contract.EstimateRequestPegInGas(txConfig, requestPegInTestParams())
		require.NoError(t, err)
		assert.Equal(t, uint64(300000), gas)
		h.client.AssertExpectations(t)
	})

	t.Run("adds the gas the contract call is missing at the estimated limit", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().EstimateGas(mock.Anything, mock.Anything).Return(uint64(250000), nil).Once()
		h.client.EXPECT().CallContract(mock.Anything, matchRequestPegInCallMsgWithGas(t, h.from, value.AsBigInt(), gasPrice.AsBigInt(), 300000), (*big.Int)(nil)).
			Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage,
				revertSelector(commitFirstBindings.PeginCommitFirstContractInsufficientCallGasErrorID())+uint256Word(500000)+uint256Word(540000))).Once()

		gas, err := h.contract.EstimateRequestPegInGas(txConfig, requestPegInTestParams())
		require.NoError(t, err)
		assert.Equal(t, uint64(340000), gas)
		h.client.AssertExpectations(t)
	})

	t.Run("maps a revert of the call at the estimated limit", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().EstimateGas(mock.Anything, mock.Anything).Return(uint64(250000), nil).Once()
		h.client.EXPECT().CallContract(mock.Anything, mock.Anything, (*big.Int)(nil)).
			Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage, "0x61ef2833"+revertWordPadding)).Once()

		gas, err := h.contract.EstimateRequestPegInGas(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, blockchain.PegInAlreadyProcessedError)
		assert.Zero(t, gas)
		h.client.AssertExpectations(t)
	})

	t.Run("returns the error of the call at the estimated limit", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().EstimateGas(mock.Anything, mock.Anything).Return(uint64(250000), nil).Once()
		h.client.EXPECT().CallContract(mock.Anything, mock.Anything, (*big.Int)(nil)).Return(nil, assert.AnError).Once()

		gas, err := h.contract.EstimateRequestPegInGas(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, assert.AnError)
		assert.Zero(t, gas)
		h.client.AssertExpectations(t)
	})

	t.Run("returns the estimate error", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().EstimateGas(mock.Anything, mock.Anything).Return(uint64(0), assert.AnError).Once()

		gas, err := h.contract.EstimateRequestPegInGas(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, assert.AnError)
		assert.Zero(t, gas)
		h.client.AssertExpectations(t)
		h.client.AssertNotCalled(t, "CallContract", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("names the rejected call data of an estimate revert", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.client.EXPECT().EstimateGas(mock.Anything, mock.Anything).
			Return(uint64(0), rootstocktest.NewRskRpcError(requestPegInRevertMessage,
				revertSelector(commitFirstBindings.PeginCommitFirstContractInvalidOpReturnErrorID())+uint256Word(3))).Once()

		gas, err := h.contract.EstimateRequestPegInGas(txConfig, requestPegInTestParams())
		require.EqualError(t, err, "deposit OP_RETURN is not a valid contract call: WrongMagic")
		assert.Zero(t, gas)
		h.client.AssertNumberOfCalls(t, "EstimateGas", 1)
		h.client.AssertNotCalled(t, "CallContract", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("rejects an invalid rsk address without calling the node", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		params := requestPegInTestParams()
		params.RskAddress = test.AnyString

		gas, err := h.contract.EstimateRequestPegInGas(txConfig, params)
		require.ErrorIs(t, err, blockchain.InvalidAddressError)
		assert.Zero(t, gas)
		h.client.AssertNotCalled(t, "EstimateGas")
	})
}

// nolint:funlen
func TestPeginContractImpl_RequestPegIn(t *testing.T) {
	value := entities.NewWei(4880000000000000)
	gasLimit := uint64(300000)
	txConfig := blockchain.TransactionConfig{Value: value, GasLimit: &gasLimit}
	pegInContractAddress := common.HexToAddress(test.AnyRskAddress)
	event := pegInRequestedTestEvent()

	t.Run("sends the value with the gas limit and returns the receipt", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		sent := h.expectSignedSend(t, gasLimit, value.AsBigInt())
		receipt := requestPegInTestReceipt(1, pegInRequestedLog(t, pegInContractAddress, event))
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).Return(receipt, nil).Once()

		result, err := h.contract.RequestPegIn(txConfig, requestPegInTestParams())
		require.NoError(t, err)
		expectedReceipt, parseErr := rootstock.ParseReceipt(sent.tx, receipt)
		require.NoError(t, parseErr)
		assert.Equal(t, expectedReceipt, result)
		assert.Equal(t, h.from.String(), result.From)
		h.contractMock.Transactor.AssertExpectations(t)
		h.client.AssertExpectations(t)
	})

	t.Run("lets the node estimate the gas when no limit is given", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.contractMock.Transactor.EXPECT().PendingCodeAt(mock.Anything, pegInContractAddress).Return([]byte{1}, nil).Once()
		h.contractMock.Transactor.EXPECT().EstimateGas(mock.Anything, mock.Anything).Return(uint64(280000), nil).Once()
		sent := h.expectSignedSend(t, 0, value.AsBigInt())
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).
			Return(requestPegInTestReceipt(1, pegInRequestedLog(t, pegInContractAddress, event)), nil).Once()

		_, err := h.contract.RequestPegIn(blockchain.TransactionConfig{Value: value}, requestPegInTestParams())
		require.NoError(t, err)
		assert.Equal(t, uint64(280000), sent.tx.Gas())
		h.contractMock.Transactor.AssertExpectations(t)
	})

	t.Run("signs with the given gas price without asking the node for one", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		gasPrice := entities.NewWei(65000000)
		h.signer.EXPECT().Address().Return(h.from)
		h.signer.EXPECT().Sign(mock.Anything, mock.Anything).
			RunAndReturn(func(_ common.Address, tx *geth.Transaction) (*geth.Transaction, error) {
				return geth.SignTx(tx, geth.HomesteadSigner{}, h.key)
			}).Once()
		h.contractMock.Transactor.EXPECT().PendingNonceAt(mock.Anything, mock.Anything).Return(uint64(1), nil).Once()
		var sentTx *geth.Transaction
		h.contractMock.Transactor.EXPECT().SendTransaction(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, tx *geth.Transaction) error {
				sentTx = tx
				return nil
			}).Once()
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).
			Return(requestPegInTestReceipt(1, pegInRequestedLog(t, pegInContractAddress, event)), nil).Once()

		_, err := h.contract.RequestPegIn(blockchain.TransactionConfig{Value: value, GasLimit: &gasLimit, GasPrice: gasPrice}, requestPegInTestParams())
		require.NoError(t, err)
		require.NotNil(t, sentTx)
		assert.Equal(t, gasPrice.AsBigInt(), sentTx.GasPrice())
		h.contractMock.Transactor.AssertNotCalled(t, "SuggestGasPrice", mock.Anything)
		h.contractMock.Transactor.AssertNotCalled(t, "HeaderByNumber", mock.Anything, mock.Anything)
	})

	t.Run("returns no transaction hash when nothing was broadcast", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.signer.EXPECT().Address().Return(h.from)
		h.signer.EXPECT().Sign(mock.Anything, mock.Anything).
			RunAndReturn(func(_ common.Address, tx *geth.Transaction) (*geth.Transaction, error) {
				return geth.SignTx(tx, geth.HomesteadSigner{}, h.key)
			}).Once()
		h.contractMock.Transactor.EXPECT().SendTransaction(
			mock.Anything,
			rootstocktest.MatchTransaction(h.contractMock.Transactor, pegInContractAddress, gasLimit, value.AsBigInt(), rootstocktest.MustDecodeHex(t, requestPegInKnownCallData)),
		).Return(assert.AnError).Once()

		result, err := h.contract.RequestPegIn(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, assert.AnError)
		assert.Equal(t, blockchain.TransactionReceipt{}, result)
		h.client.AssertNotCalled(t, "TransactionReceipt", mock.Anything, mock.Anything)
	})

	t.Run("keeps the transaction hash when the receipt can't be read", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		sent := h.expectSignedSend(t, gasLimit, value.AsBigInt())
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()

		result, err := h.contract.RequestPegIn(txConfig, requestPegInTestParams())
		require.ErrorContains(t, err, "request pegin error")
		assert.Equal(t, blockchain.TransactionReceipt{TransactionHash: sent.tx.Hash().String()}, result)
		h.contractMock.Transactor.AssertNumberOfCalls(t, "SendTransaction", 1)
	})

	t.Run("keeps the transaction hash when the node returns no receipt", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		sent := h.expectSignedSend(t, gasLimit, value.AsBigInt())
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).Return(nil, nil).Once()

		result, err := h.contract.RequestPegIn(txConfig, requestPegInTestParams())
		require.EqualError(t, err, "request pegin error: incomplete receipt")
		assert.Equal(t, blockchain.TransactionReceipt{TransactionHash: sent.tx.Hash().String()}, result)
		h.contractMock.Transactor.AssertNumberOfCalls(t, "SendTransaction", 1)
	})

	t.Run("decodes the revert of a mined transaction at its block and gas price", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		sent := h.expectSignedSend(t, gasLimit, value.AsBigInt())
		receipt := requestPegInTestReceipt(0)
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).Return(receipt, nil).Once()
		h.client.EXPECT().CallContract(mock.Anything, matchRequestPegInCallMsg(t, h.from, value.AsBigInt(), big.NewInt(1)), big.NewInt(123)).
			Return(nil, rootstocktest.NewRskRpcError(requestPegInRevertMessage, "0x61ef2833"+revertWordPadding)).Once()

		result, err := h.contract.RequestPegIn(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, blockchain.PegInAlreadyProcessedError)
		require.ErrorIs(t, err, blockchain.TxFailedError)
		expectedReceipt, parseErr := rootstock.ParseReceipt(sent.tx, receipt)
		require.NoError(t, parseErr)
		assert.Equal(t, expectedReceipt, result)
		h.client.AssertExpectations(t)
	})

	t.Run("reports a mined revert the replay can't explain as a failed transaction", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		h.expectSignedSend(t, gasLimit, value.AsBigInt())
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).Return(requestPegInTestReceipt(0), nil).Once()
		h.client.EXPECT().CallContract(mock.Anything, mock.Anything, big.NewInt(123)).Return(nil, nil).Once()

		_, err := h.contract.RequestPegIn(txConfig, requestPegInTestParams())
		require.ErrorIs(t, err, blockchain.TxFailedError)
		require.NotErrorIs(t, err, blockchain.PegInAlreadyProcessedError)
		h.client.AssertExpectations(t)
	})

	t.Run("returns the receipt of a mined transaction without a PegInRequested event", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		sent := h.expectSignedSend(t, gasLimit, value.AsBigInt())
		receipt := requestPegInTestReceipt(1)
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).Return(receipt, nil).Once()

		result, err := h.contract.RequestPegIn(txConfig, requestPegInTestParams())
		require.NoError(t, err)
		expectedReceipt, parseErr := rootstock.ParseReceipt(sent.tx, receipt)
		require.NoError(t, parseErr)
		assert.Equal(t, expectedReceipt, result)
	})

	t.Run("keeps the transaction hash when the receipt is incomplete", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		sent := h.expectSignedSend(t, gasLimit, value.AsBigInt())
		receipt := requestPegInTestReceipt(1)
		receipt.BlockNumber = nil
		h.client.EXPECT().TransactionReceipt(mock.Anything, mock.Anything).Return(receipt, nil).Once()

		result, err := h.contract.RequestPegIn(txConfig, requestPegInTestParams())
		require.EqualError(t, err, "request pegin error: receipt without block number")
		assert.Equal(t, blockchain.TransactionReceipt{TransactionHash: sent.tx.Hash().String()}, result)
	})

	t.Run("rejects an invalid rsk address without sending", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		params := requestPegInTestParams()
		params.RskAddress = test.AnyString

		result, err := h.contract.RequestPegIn(txConfig, params)
		require.ErrorIs(t, err, blockchain.InvalidAddressError)
		assert.Equal(t, blockchain.TransactionReceipt{}, result)
		h.contractMock.Transactor.AssertNotCalled(t, "SendTransaction", mock.Anything, mock.Anything)
	})
}

// nolint:funlen
func TestPeginContractImpl_PegInRequestedEvent(t *testing.T) {
	pegInContractAddress := common.HexToAddress(test.AnyRskAddress)
	txHash := "0x7a3c5e8f9b1d2a4c6e8f0a2b4c6d8e0f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1d"
	event := pegInRequestedTestEvent()
	receiptWith := func(logs ...blockchain.TransactionLog) blockchain.TransactionReceipt {
		return blockchain.TransactionReceipt{TransactionHash: txHash, Logs: logs}
	}

	t.Run("decodes the PegInRequested event of the pegin contract", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		unrelated := blockchain.TransactionLog{Address: pegInContractAddress.String()}

		result, err := h.contract.PegInRequestedEvent(receiptWith(unrelated, pegInRequestedTransactionLog(t, pegInContractAddress, event)))
		require.NoError(t, err)
		assert.Equal(t, blockchain.PegInRequestedEvent{
			PegInID:     "6c0c1c2ba8a9cd4f0a3f0e15cc1d0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b",
			Claimer:     "0x9D93929A9099be4355fC2389FbF253982F9dF47c",
			RskAddress:  "0x79568c2989232dCa1840087D73d403602364c0D4",
			Amount:      entities.NewWei(5000000000000000),
			NetToUser:   entities.NewWei(4880000000000000),
			CallSuccess: true,
			Destination: "0x5B38Da6a701c568545dCfcB03FcB875f56beddC4",
			GasFee:      entities.NewWei(20000000000000),
		}, result)
	})

	t.Run("fails when the receipt has no PegInRequested event", func(t *testing.T) {
		h := newRequestPegInHarness(t)

		result, err := h.contract.PegInRequestedEvent(receiptWith())
		require.EqualError(t, err, "PegInRequested event not found in transaction "+txHash)
		assert.Equal(t, blockchain.PegInRequestedEvent{}, result)
	})

	t.Run("ignores a PegInRequested log from another contract", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		otherContract := common.HexToAddress("0x5555555555555555555555555555555555555555")

		result, err := h.contract.PegInRequestedEvent(receiptWith(pegInRequestedTransactionLog(t, otherContract, event)))
		require.EqualError(t, err, "PegInRequested event not found in transaction "+txHash)
		assert.Equal(t, blockchain.PegInRequestedEvent{}, result)
	})

	t.Run("rejects a PegInRequested log with empty data instead of panicking", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		emptyData := pegInRequestedTransactionLog(t, pegInContractAddress, event)
		emptyData.Data = nil

		result, err := h.contract.PegInRequestedEvent(receiptWith(emptyData))
		require.EqualError(t, err, "PegInRequested event in transaction "+txHash+" has 0 data bytes, expected 160")
		assert.Equal(t, blockchain.PegInRequestedEvent{}, result)
	})

	t.Run("returns the unpack error of a PegInRequested log without its indexed topics", func(t *testing.T) {
		h := newRequestPegInHarness(t)
		malformed := pegInRequestedTransactionLog(t, pegInContractAddress, event)
		malformed.Topics = malformed.Topics[:1]

		result, err := h.contract.PegInRequestedEvent(receiptWith(malformed))
		require.ErrorContains(t, err, "PegInRequested event in transaction "+txHash+": ")
		assert.Equal(t, blockchain.PegInRequestedEvent{}, result)
	})
}

func TestPeginContractImpl_PegInRequestedEvent_RejectsTheEventWithoutDestinationAndGasFee(t *testing.T) {
	h := newRequestPegInHarness(t)
	txHash := "0x7a3c5e8f9b1d2a4c6e8f0a2b4c6d8e0f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1d"
	oldEvent := pegInRequestedTransactionLog(t, common.HexToAddress(test.AnyRskAddress), pegInRequestedTestEvent())
	oldEvent.Data = oldEvent.Data[:96]

	result, err := h.contract.PegInRequestedEvent(blockchain.TransactionReceipt{TransactionHash: txHash, Logs: []blockchain.TransactionLog{oldEvent}})
	require.EqualError(t, err, "PegInRequested event in transaction "+txHash+" has 96 data bytes, expected 160")
	assert.Equal(t, blockchain.PegInRequestedEvent{}, result)
}
