package pegout_test

import (
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/quote"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases/pegout"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	// Same values as the refund watcher interval and the wallet's fee target in production.
	sendWatcherInterval           = 1 * time.Minute
	refundWatcherInterval         = 3 * time.Minute
	minimumEstimatedConfirmations = 2
)

var sendPegoutRetainedQuote = quote.RetainedPegoutQuote{
	QuoteHash:          "e64215867af36cad04e8c2e3e8336618b358f68923529f2a1e5dbc6dd4af4df1",
	DepositAddress:     "0x654321",
	Signature:          "0x112a3b",
	RequiredLiquidity:  entities.NewWei(1000),
	State:              quote.PegoutStateWaitingForDepositConfirmations,
	UserRskTxHash:      "0x3c2b1a",
	LpBtcTxHash:        "",
	RefundPegoutTxHash: "",
	BridgeRefundTxHash: "",
}

var sendPegoutTestQuote = quote.PegoutQuote{
	LbcAddress:            "0x5678",
	LpRskAddress:          "0x1234",
	BtcRefundAddress:      test.AnyAddress,
	RskRefundAddress:      "0x1234",
	LpBtcAddress:          "0x1234",
	CallFee:               entities.NewWei(3000),
	PenaltyFee:            entities.NewWei(2),
	Nonce:                 3,
	DepositScript:         sendPegoutRetainedQuote.DepositAddress,
	Value:                 entities.NewWei(4000),
	AgreementTimestamp:    now,
	DepositDateLimit:      now + 60,
	DepositConfirmations:  10,
	TransferConfirmations: 10,
	TransferTime:          60,
	ExpireDate:            now + 60,
	ExpireBlock:           500,
	GasFee:                entities.NewWei(1000),
}

func TestSendPegoutUseCase_Run_Paused(t *testing.T) {
	mutex := new(mocks.MutexMock)
	eventBus := new(mocks.EventBusMock)
	quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
	btcWallet := new(mocks.BitcoinWalletMock)
	rsk := new(mocks.RootstockRpcServerMock)
	pegoutContract := new(mocks.PegoutContractMock)
	pegoutContract.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: true, Since: 5, Reason: "test"}, nil)
	pegoutContract.EXPECT().GetAddress().Return("test-contract")
	rpc := blockchain.Rpc{Rsk: rsk}
	useCase := pegout.NewSendPegoutUseCase(btcWallet, quoteRepository, rpc, eventBus, blockchain.RskContracts{PegOut: pegoutContract}, mutex, rootstock.ParseDepositEventByQuoteHash, refundWatcherInterval, minimumEstimatedConfirmations)
	err := useCase.Run(context.Background(), sendPegoutRetainedQuote)
	require.ErrorIs(t, err, blockchain.ContractPausedError)
}

func TestSendPegoutUseCase_Run_NeverPaysWithoutEscrowContract(t *testing.T) {
	// Without this guard, a claimed quote left in the database after the escrow address is removed
	// makes send call a missing escrow contract and panic.
	retained := sendPegoutRetainedQuote
	retained.State = quote.PegoutStateClaimed
	pegoutContract := new(mocks.PegoutContractMock)
	pegoutContract.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	btcWallet := mocks.NewBitcoinWalletMock(t)
	quoteRepository := mocks.NewPegoutQuoteRepositoryMock(t)
	eventBus := new(mocks.EventBusMock)
	useCase := pegout.NewSendPegoutUseCase(btcWallet, quoteRepository, blockchain.Rpc{}, eventBus, blockchain.RskContracts{PegOut: pegoutContract}, new(mocks.MutexMock), rootstock.ParseDepositEventByQuoteHash, refundWatcherInterval, minimumEstimatedConfirmations)

	err := useCase.Run(context.Background(), retained)

	require.ErrorIs(t, err, usecases.WrongStateError)
	eventBus.AssertNotCalled(t, "Publish", mock.Anything)
}

func TestSendPegoutUseCase_Run_PaysOnlyClaimedQuote(t *testing.T) {
	// Without this check the LP pays a quote whose claim is not mined yet, or pays an already settled quote again.
	states := []quote.PegoutState{quote.PegoutStateClaimPending, quote.PegoutStateSendPegoutSucceeded, quote.PegoutStateSendPegoutFailed}
	for _, state := range states {
		t.Run(string(state), func(t *testing.T) {
			retained, _ := escrowSendPegoutQuotes()
			retained.State = state
			pegoutContract := new(mocks.PegoutContractMock)
			pegoutContract.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
			contracts := blockchain.RskContracts{PegOut: pegoutContract, PegOutEscrow: mocks.NewPegOutEscrowContractMock(t)}
			eventBus := new(mocks.EventBusMock)
			useCase := pegout.NewSendPegoutUseCase(mocks.NewBitcoinWalletMock(t), mocks.NewPegoutQuoteRepositoryMock(t), blockchain.Rpc{}, eventBus, contracts, new(mocks.MutexMock), rootstock.ParseDepositEventByQuoteHash, refundWatcherInterval, minimumEstimatedConfirmations)

			err := useCase.Run(context.Background(), retained)

			require.ErrorIs(t, err, usecases.WrongStateError)
			eventBus.AssertNotCalled(t, "Publish", mock.Anything)
		})
	}
}

func TestSendPegoutUseCase_Step8_OpReturnCarriesEscrowId(t *testing.T) {
	retained, escrowQuote := escrowSendPegoutQuotes()
	escrowId := retained.QuoteHash
	quoteHashBytes, err := hex.DecodeString(escrowId)
	require.NoError(t, err)
	encodedDest := escrowSendPegoutDestination

	btcTxHash := "0xescrowbtctx"
	btcFee := entities.NewWei(100)
	unfundedTx := []byte{0x0a, 0x0b}
	btcWallet := new(mocks.BitcoinWalletMock)
	btcWallet.EXPECT().FindPaymentWithOpReturn(encodedDest, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinWalletPayment{}, false, nil).Once()
	btcWallet.On("GetBalance").Return(entities.NewWei(100_000), nil).Once()
	btcWallet.On("CreateUnfundedTransactionWithOpReturn", encodedDest, escrowQuote.Value, quoteHashBytes).Return(unfundedTx, nil).Once()
	btcWallet.On("SendWithOpReturn", encodedDest, escrowQuote.Value, quoteHashBytes).Return(
		blockchain.BitcoinTransactionResult{Hash: btcTxHash, Fee: btcFee}, nil,
	).Once()

	quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
	quoteRepository.EXPECT().GetPegoutCreationData(test.AnyCtx, escrowId).Return(quote.PegoutCreationDataZeroValue()).Once()
	updated := retained
	updated.LpBtcTxHash = btcTxHash
	updated.SendPegoutBtcFee = btcFee
	updated.State = quote.PegoutStateSendPegoutSucceeded
	quoteRepository.On("UpdateRetainedQuote", test.AnyCtx, updated).Return(nil).Once()

	eventBus := new(mocks.EventBusMock)
	eventBus.On("Publish", mock.Anything).Return().Once()

	pegoutContract := new(mocks.PegoutContractMock)
	pegoutContract.On("ValidatePegout", escrowId, unfundedTx).Return(nil).Once()

	rsk := new(mocks.RootstockRpcServerMock)
	rsk.On("GetBlockByNumber", mock.Anything, (*big.Int)(nil)).Return(escrowSendLatestBlock(), nil).Once()

	err = newEscrowSendPegoutUseCase(t, btcWallet, quoteRepository, eventBus, pegoutContract, rsk).Run(context.Background(), retained)
	require.NoError(t, err)

	btcWallet.AssertCalled(t, "SendWithOpReturn", encodedDest, escrowQuote.Value, quoteHashBytes)
	btcWallet.AssertCalled(t, "CreateUnfundedTransactionWithOpReturn", encodedDest, escrowQuote.Value, quoteHashBytes)
	btcWallet.AssertExpectations(t)
	quoteRepository.AssertExpectations(t)
	rsk.AssertExpectations(t)
}

func TestSendPegoutUseCase_Run_EscrowEarlierPayment(t *testing.T) {
	retained, escrowQuote := escrowSendPegoutQuotes()
	escrowId := retained.QuoteHash
	quoteHashBytes, err := hex.DecodeString(escrowId)
	require.NoError(t, err)

	cases := []struct {
		name          string
		confirmations int64
		expectedState quote.PegoutState
		expectedError error
	}{
		{name: "records the payment the wallet already sent instead of paying again", confirmations: 2, expectedState: quote.PegoutStateSendPegoutSucceeded},
		{name: "records a payment that can never confirm as failed instead of paying again", confirmations: -1, expectedState: quote.PegoutStateSendPegoutFailed, expectedError: pegout.ConflictedPaymentError},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			payment := blockchain.BitcoinWalletPayment{Hash: "earlierbtctx", Fee: entities.NewWei(300), Confirmations: testCase.confirmations}
			btcWallet := new(mocks.BitcoinWalletMock)
			btcWallet.EXPECT().FindPaymentWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(payment, true, nil).Once()
			quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
			quoteRepository.EXPECT().GetPegoutCreationData(test.AnyCtx, escrowId).Return(quote.PegoutCreationDataZeroValue()).Once()
			recorded := retained
			recorded.LpBtcTxHash = payment.Hash
			recorded.SendPegoutBtcFee = payment.Fee
			recorded.State = testCase.expectedState
			quoteRepository.EXPECT().UpdateRetainedQuote(test.AnyCtx, recorded).Return(nil).Once()
			eventBus := new(mocks.EventBusMock)
			eventBus.On("Publish", mock.MatchedBy(func(event quote.PegoutBtcSentToUserEvent) bool {
				return assert.ObjectsAreEqual(recorded, event.RetainedQuote) && errors.Is(event.Error, testCase.expectedError)
			})).Return().Once()
			logged := test.LogContains(t, pegout.LogSendPegoutConflictedPayment(escrowId, payment.Hash))

			err := newEscrowSendPegoutUseCase(t, btcWallet, quoteRepository, eventBus, new(mocks.PegoutContractMock), new(mocks.RootstockRpcServerMock)).Run(context.Background(), retained)

			if testCase.expectedError != nil {
				require.ErrorIs(t, err, testCase.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, testCase.confirmations < 0, logged())
			btcWallet.AssertExpectations(t)
			quoteRepository.AssertExpectations(t)
			eventBus.AssertExpectations(t)
		})
	}

	t.Run("returns a recoverable error and does not pay when the wallet search fails", func(t *testing.T) {
		btcWallet := new(mocks.BitcoinWalletMock)
		btcWallet.EXPECT().FindPaymentWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinWalletPayment{}, false, assert.AnError).Once()

		err := newEscrowSendPegoutUseCase(t, btcWallet, new(mocks.PegoutQuoteRepositoryMock), new(mocks.EventBusMock), new(mocks.PegoutContractMock), new(mocks.RootstockRpcServerMock)).Run(context.Background(), retained)

		require.ErrorIs(t, err, assert.AnError)
		require.NotErrorIs(t, err, usecases.NonRecoverableError)
		btcWallet.AssertExpectations(t)
	})
}

func TestSendPegoutUseCase_Run_EscrowNeverPaysWithoutBalanceForValueAndFee(t *testing.T) {
	// Without this check the LP starts a payment its wallet cannot fund, and the user waits for BTC that never comes.
	retained, escrowQuote := escrowSendPegoutQuotes()
	quoteHashBytes, err := hex.DecodeString(retained.QuoteHash)
	require.NoError(t, err)
	required := new(entities.Wei).Add(escrowQuote.Value, escrowQuote.GasFee)

	cases := []struct {
		name          string
		balance       *entities.Wei
		balanceError  error
		expectedError error
	}{
		{name: "balance 1 wei below value plus gas fee", balance: new(entities.Wei).Sub(required, entities.NewWei(1)), expectedError: usecases.NoLiquidityError},
		{name: "balance unknown", balance: nil, balanceError: assert.AnError, expectedError: assert.AnError},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			btcWallet := new(mocks.BitcoinWalletMock)
			btcWallet.EXPECT().FindPaymentWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinWalletPayment{}, false, nil).Once()
			btcWallet.EXPECT().GetBalance().Return(testCase.balance, testCase.balanceError).Once()
			quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
			eventBus := new(mocks.EventBusMock)

			err := newEscrowSendPegoutUseCase(t, btcWallet, quoteRepository, eventBus, new(mocks.PegoutContractMock), escrowSendRskNode(t)).Run(context.Background(), retained)

			require.ErrorIs(t, err, testCase.expectedError)
			require.NotErrorIs(t, err, usecases.NonRecoverableError)
			btcWallet.AssertExpectations(t)
			btcWallet.AssertNotCalled(t, "SendWithOpReturn", mock.Anything, mock.Anything, mock.Anything)
			quoteRepository.AssertNotCalled(t, "UpdateRetainedQuote", mock.Anything, mock.Anything)
			eventBus.AssertNotCalled(t, "Publish", mock.Anything)
		})
	}
}

func TestSendPegoutUseCase_Run_EscrowNeverPaysTransactionContractDidNotAccept(t *testing.T) {
	// Without this check the LP pays a transaction the contract would reject at refund, and loses the BTC it sent.
	retained, escrowQuote := escrowSendPegoutQuotes()
	quoteHashBytes, err := hex.DecodeString(retained.QuoteHash)
	require.NoError(t, err)
	unfundedTx := []byte{0x01, 0x02, 0x03, 0x04}
	revertError := errors.New("validatePegout reverted with: InvalidDestination")
	unbuildableError := errors.New("failed to create transaction")
	callError := errors.New("error validating pegout: connection timeout")
	cases := []struct {
		name            string
		unfundedError   error
		validationError error
		expectedError   error
		failed          bool
	}{
		{name: "contract revert marks payment failed", validationError: revertError, expectedError: revertError, failed: true},
		{name: "unbuildable transaction marks payment failed", unfundedError: unbuildableError, expectedError: unbuildableError, failed: true},
		{name: "contract call error keeps payment for retry", validationError: callError, expectedError: callError, failed: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			btcWallet := new(mocks.BitcoinWalletMock)
			btcWallet.EXPECT().FindPaymentWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinWalletPayment{}, false, nil).Once()
			btcWallet.EXPECT().GetBalance().Return(entities.NewWei(100_000), nil).Once()
			pegoutContract := new(mocks.PegoutContractMock)
			if testCase.unfundedError != nil {
				btcWallet.EXPECT().CreateUnfundedTransactionWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(nil, testCase.unfundedError).Once()
			} else {
				btcWallet.EXPECT().CreateUnfundedTransactionWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(unfundedTx, nil).Once()
				pegoutContract.EXPECT().ValidatePegout(retained.QuoteHash, unfundedTx).Return(testCase.validationError).Once()
			}
			quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
			eventBus := new(mocks.EventBusMock)
			failedQuote := retained
			failedQuote.State = quote.PegoutStateSendPegoutFailed
			if testCase.failed {
				quoteRepository.EXPECT().UpdateRetainedQuote(test.AnyCtx, failedQuote).Return(nil).Once()
				eventBus.On("Publish", mock.MatchedBy(func(event quote.PegoutBtcSentToUserEvent) bool {
					return assert.ObjectsAreEqual(failedQuote, event.RetainedQuote) &&
						assert.ObjectsAreEqual(escrowQuote, event.PegoutQuote) &&
						errors.Is(event.Error, usecases.NonRecoverableError)
				})).Return().Once()
			}

			err := newEscrowSendPegoutUseCase(t, btcWallet, quoteRepository, eventBus, pegoutContract, escrowSendRskNode(t)).Run(context.Background(), retained)

			require.ErrorIs(t, err, testCase.expectedError)
			assert.Equal(t, testCase.failed, errors.Is(err, usecases.NonRecoverableError))
			btcWallet.AssertExpectations(t)
			btcWallet.AssertNotCalled(t, "SendWithOpReturn", mock.Anything, mock.Anything, mock.Anything)
			pegoutContract.AssertExpectations(t)
			quoteRepository.AssertExpectations(t)
			eventBus.AssertExpectations(t)
			if !testCase.failed {
				quoteRepository.AssertNotCalled(t, "UpdateRetainedQuote", mock.Anything, mock.Anything)
				eventBus.AssertNotCalled(t, "Publish", mock.Anything)
			}
		})
	}
}

func TestSendPegoutUseCase_Run_EscrowScriptWithoutAddressIsSavedAsFailed(t *testing.T) {
	// If this breaks, the LPS pays an address that does not pay the stored script, or retries on every run a
	// payment it can never make.
	retained, escrowQuote := escrowSendPegoutQuotes()
	escrow := mocks.NewPegOutEscrowContractMock(t)
	escrow.EXPECT().GetPegOutQuote(retained.QuoteHash).Return(escrowQuote, nil).Once()
	escrow.EXPECT().GetPegOutState(retained.QuoteHash).Return(blockchain.EscrowedPegOutStateClaimed, nil).Once()
	btcRpc := new(mocks.BtcRpcMock)
	btcRpc.On("OutputScriptToAddress", escrowSendPegoutScriptBytes(t)).Return("", blockchain.BtcAddressNotSupportedError).Once()
	pegoutContract := new(mocks.PegoutContractMock)
	pegoutContract.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	failedQuote := retained
	failedQuote.State = quote.PegoutStateSendPegoutFailed
	quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
	quoteRepository.EXPECT().UpdateRetainedQuote(test.AnyCtx, failedQuote).Return(nil).Once()
	eventBus := new(mocks.EventBusMock)
	eventBus.On("Publish", mock.MatchedBy(func(event quote.PegoutBtcSentToUserEvent) bool {
		return assert.ObjectsAreEqual(failedQuote, event.RetainedQuote) &&
			assert.ObjectsAreEqual(quote.PegoutQuote{}, event.PegoutQuote) &&
			errors.Is(event.Error, blockchain.BtcAddressNotSupportedError) &&
			errors.Is(event.Error, usecases.NonRecoverableError)
	})).Return().Once()
	btcWallet := new(mocks.BitcoinWalletMock)
	useCase := pegout.NewSendPegoutUseCase(
		btcWallet,
		quoteRepository,
		blockchain.Rpc{Btc: btcRpc},
		eventBus,
		blockchain.RskContracts{PegOut: pegoutContract, PegOutEscrow: escrow},
		new(mocks.MutexMock),
		rootstock.ParseDepositEventByQuoteHash,
		refundWatcherInterval,
		minimumEstimatedConfirmations,
	)

	err := useCase.Run(context.Background(), retained)

	require.ErrorIs(t, err, blockchain.BtcAddressNotSupportedError)
	require.ErrorIs(t, err, usecases.NonRecoverableError)
	btcRpc.AssertExpectations(t)
	pegoutContract.AssertExpectations(t)
	quoteRepository.AssertExpectations(t)
	eventBus.AssertExpectations(t)
	btcWallet.AssertNotCalled(t, "FindPaymentWithOpReturn", mock.Anything, mock.Anything, mock.Anything)
	btcWallet.AssertNotCalled(t, "SendWithOpReturn", mock.Anything, mock.Anything, mock.Anything)
}

func TestSendPegoutUseCase_Run_AlreadySettledQuoteIsNotPaid(t *testing.T) {
	// The escrow returns a settled quote with every field empty. If the state is not checked first, the empty
	// script fails the conversion, and the quote is saved as failed for an unsupported address.
	retained, _ := escrowSendPegoutQuotes()
	failedQuote := retained
	failedQuote.State = quote.PegoutStateSendPegoutFailed
	cases := []struct {
		name          string
		state         blockchain.EscrowedPegOutState
		expectedError error
		failed        bool
	}{
		{name: "refunded peg-out is saved as failed because the user has the money back", state: blockchain.EscrowedPegOutStateRefunded, expectedError: pegout.EscrowRefundedError, failed: true},
		{name: "fulfilled peg-out keeps its state because the LP already paid it", state: blockchain.EscrowedPegOutStateFulfilled, expectedError: usecases.WrongStateError, failed: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			escrow := mocks.NewPegOutEscrowContractMock(t)
			escrow.EXPECT().GetPegOutQuote(retained.QuoteHash).Return(quote.PegoutQuote{}, nil).Once()
			escrow.EXPECT().GetPegOutState(retained.QuoteHash).Return(testCase.state, nil).Once()
			pegoutContract := new(mocks.PegoutContractMock)
			pegoutContract.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
			btcRpc := new(mocks.BtcRpcMock)
			btcWallet := new(mocks.BitcoinWalletMock)
			quoteRepository := mocks.NewPegoutQuoteRepositoryMock(t)
			eventBus := new(mocks.EventBusMock)
			if testCase.failed {
				quoteRepository.EXPECT().UpdateRetainedQuote(test.AnyCtx, failedQuote).Return(nil).Once()
				eventBus.On("Publish", mock.MatchedBy(func(event quote.PegoutBtcSentToUserEvent) bool {
					return assert.ObjectsAreEqual(failedQuote, event.RetainedQuote) &&
						assert.ObjectsAreEqual(quote.PegoutQuote{}, event.PegoutQuote) &&
						assert.ObjectsAreEqual(quote.PegoutCreationDataZeroValue(), event.CreationData) &&
						errors.Is(event.Error, testCase.expectedError) &&
						errors.Is(event.Error, usecases.NonRecoverableError)
				})).Return().Once()
			}
			useCase := pegout.NewSendPegoutUseCase(
				btcWallet,
				quoteRepository,
				blockchain.Rpc{Btc: btcRpc},
				eventBus,
				blockchain.RskContracts{PegOut: pegoutContract, PegOutEscrow: escrow},
				new(mocks.MutexMock),
				rootstock.ParseDepositEventByQuoteHash,
				refundWatcherInterval,
				minimumEstimatedConfirmations,
			)

			err := useCase.Run(context.Background(), retained)

			require.ErrorIs(t, err, testCase.expectedError)
			assert.Equal(t, testCase.failed, errors.Is(err, usecases.NonRecoverableError))
			eventBus.AssertExpectations(t)
			if !testCase.failed {
				eventBus.AssertNotCalled(t, "Publish", mock.Anything)
			}
			btcRpc.AssertNotCalled(t, "OutputScriptToAddress", mock.Anything)
			btcWallet.AssertNotCalled(t, "FindPaymentWithOpReturn", mock.Anything, mock.Anything, mock.Anything)
			btcWallet.AssertNotCalled(t, "SendWithOpReturn", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func TestSendPegoutUseCase_Run_EscrowFailedSendIsSavedAsFailed(t *testing.T) {
	// Without this the quote stays Claimed after the wallet refused to send, and nobody sees that the user is unpaid.
	retained, escrowQuote := escrowSendPegoutQuotes()
	quoteHashBytes, err := hex.DecodeString(retained.QuoteHash)
	require.NoError(t, err)
	unfundedTx := []byte{0x01, 0x02, 0x03, 0x04}
	btcWallet := new(mocks.BitcoinWalletMock)
	btcWallet.EXPECT().FindPaymentWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinWalletPayment{}, false, nil).Once()
	btcWallet.EXPECT().GetBalance().Return(entities.NewWei(100_000), nil).Once()
	btcWallet.EXPECT().CreateUnfundedTransactionWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(unfundedTx, nil).Once()
	btcWallet.EXPECT().SendWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinTransactionResult{}, assert.AnError).Once()
	pegoutContract := new(mocks.PegoutContractMock)
	pegoutContract.EXPECT().ValidatePegout(retained.QuoteHash, unfundedTx).Return(nil).Once()
	failedQuote := retained
	failedQuote.State = quote.PegoutStateSendPegoutFailed
	quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
	quoteRepository.EXPECT().UpdateRetainedQuote(test.AnyCtx, failedQuote).Return(nil).Once()
	quoteRepository.EXPECT().GetPegoutCreationData(test.AnyCtx, retained.QuoteHash).Return(quote.PegoutCreationDataZeroValue()).Once()
	eventBus := new(mocks.EventBusMock)
	eventBus.On("Publish", mock.MatchedBy(func(event quote.PegoutBtcSentToUserEvent) bool {
		return assert.ObjectsAreEqual(failedQuote, event.RetainedQuote) && errors.Is(event.Error, assert.AnError)
	})).Return().Once()

	err = newEscrowSendPegoutUseCase(t, btcWallet, quoteRepository, eventBus, pegoutContract, escrowSendRskNode(t)).Run(context.Background(), retained)

	require.ErrorIs(t, err, assert.AnError)
	btcWallet.AssertExpectations(t)
	pegoutContract.AssertExpectations(t)
	quoteRepository.AssertExpectations(t)
	eventBus.AssertExpectations(t)
}

func TestSendPegoutUseCase_Run_EscrowReturnsErrorWhenPaymentIsNotSaved(t *testing.T) {
	// Without this error the watcher treats the run as done, and the paid quote stays Claimed in the database.
	retained, escrowQuote := escrowSendPegoutQuotes()
	quoteHashBytes, err := hex.DecodeString(retained.QuoteHash)
	require.NoError(t, err)
	unfundedTx := []byte{0x01, 0x02, 0x03, 0x04}
	btcResult := blockchain.BitcoinTransactionResult{Hash: "escrowbtctx", Fee: entities.NewWei(300)}
	btcWallet := new(mocks.BitcoinWalletMock)
	btcWallet.EXPECT().FindPaymentWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinWalletPayment{}, false, nil).Once()
	btcWallet.EXPECT().GetBalance().Return(entities.NewWei(100_000), nil).Once()
	btcWallet.EXPECT().CreateUnfundedTransactionWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(unfundedTx, nil).Once()
	btcWallet.EXPECT().SendWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(btcResult, nil).Once()
	pegoutContract := new(mocks.PegoutContractMock)
	pegoutContract.EXPECT().ValidatePegout(retained.QuoteHash, unfundedTx).Return(nil).Once()
	paidQuote := retained
	paidQuote.LpBtcTxHash = btcResult.Hash
	paidQuote.SendPegoutBtcFee = btcResult.Fee
	paidQuote.State = quote.PegoutStateSendPegoutSucceeded
	quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
	quoteRepository.EXPECT().UpdateRetainedQuote(test.AnyCtx, paidQuote).Return(assert.AnError).Once()
	eventBus := new(mocks.EventBusMock)

	err = newEscrowSendPegoutUseCase(t, btcWallet, quoteRepository, eventBus, pegoutContract, escrowSendRskNode(t)).Run(context.Background(), retained)

	require.ErrorIs(t, err, assert.AnError)
	btcWallet.AssertExpectations(t)
	pegoutContract.AssertExpectations(t)
	quoteRepository.AssertExpectations(t)
	eventBus.AssertNotCalled(t, "Publish", mock.Anything)
}

func TestSendPegoutUseCase_Run_EscrowConcurrentRunsPayOnce(t *testing.T) {
	// Without the state check under the wallet lock, two watcher runs pay the user twice and the LP loses the BTC.
	retained, escrowQuote := escrowSendPegoutQuotes()
	quoteHashBytes, err := hex.DecodeString(retained.QuoteHash)
	require.NoError(t, err)
	const runs = 2

	escrow := mocks.NewPegOutEscrowContractMock(t)
	escrow.EXPECT().GetPegOutQuote(retained.QuoteHash).Return(escrowQuote, nil).Times(runs)
	escrow.EXPECT().GetPegOutState(retained.QuoteHash).Return(blockchain.EscrowedPegOutStateClaimed, nil).Times(runs)
	btcRpc := new(mocks.BtcRpcMock)
	btcRpc.On("OutputScriptToAddress", escrowSendPegoutScriptBytes(t)).Return(escrowSendPegoutDestination, nil).Times(runs)
	pegoutContract := new(mocks.PegoutContractMock)
	pegoutContract.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	pegoutContract.EXPECT().ValidatePegout(retained.QuoteHash, mock.Anything).Return(nil)

	updates := new(atomic.Uint64)
	quoteRepository := new(mocks.PegoutQuoteRepositoryMock)
	quoteRepository.EXPECT().UpdateRetainedQuote(mock.Anything, mock.Anything).Run(func(context.Context, quote.RetainedPegoutQuote) { updates.Add(1) }).Return(nil)
	quoteRepository.EXPECT().GetRetainedQuote(mock.Anything, retained.QuoteHash).RunAndReturn(func(context.Context, string) (*quote.RetainedPegoutQuote, error) {
		stored := retained
		if updates.Load() > 0 {
			stored.State = quote.PegoutStateSendPegoutSucceeded
		}
		return &stored, nil
	})
	quoteRepository.EXPECT().GetPegoutCreationData(mock.Anything, retained.QuoteHash).Return(quote.PegoutCreationDataZeroValue())
	btcWallet := new(mocks.BitcoinWalletMock)
	btcWallet.EXPECT().FindPaymentWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinWalletPayment{}, false, nil)
	btcWallet.EXPECT().GetBalance().Return(entities.NewWei(100_000), nil)
	btcWallet.EXPECT().CreateUnfundedTransactionWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return([]byte{0x01}, nil)
	btcWallet.EXPECT().SendWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(blockchain.BitcoinTransactionResult{Hash: "escrowbtctx"}, nil)
	eventBus := new(mocks.EventBusMock)
	eventBus.On("Publish", mock.Anything).Return()
	rsk := new(mocks.RootstockRpcServerMock)
	rsk.On("GetBlockByNumber", mock.Anything, (*big.Int)(nil)).Return(escrowSendLatestBlock(), nil)
	useCase := pegout.NewSendPegoutUseCase(
		btcWallet,
		quoteRepository,
		blockchain.Rpc{Btc: btcRpc, Rsk: rsk},
		eventBus,
		blockchain.RskContracts{PegOut: pegoutContract, PegOutEscrow: escrow},
		&sync.Mutex{},
		rootstock.ParseDepositEventByQuoteHash,
		refundWatcherInterval,
		minimumEstimatedConfirmations,
	)

	succeeded, wrongState := runSendPegoutConcurrently(t, useCase, retained, runs)

	assert.Equal(t, 1, succeeded)
	assert.Equal(t, 1, wrongState)
	btcWallet.AssertNumberOfCalls(t, "SendWithOpReturn", 1)
}

// runSendPegoutConcurrently runs the use case the given number of times at once, and counts the runs that
// succeeded and the runs that found the quote already in another state.
func runSendPegoutConcurrently(t *testing.T, useCase *pegout.SendPegoutUseCase, retained quote.RetainedPegoutQuote, runs int) (succeeded, wrongState int) {
	results := make(chan error, runs)
	for range runs {
		go func() { results <- useCase.Run(context.Background(), retained) }()
	}
	for range runs {
		runError := <-results
		switch {
		case runError == nil:
			succeeded++
		case errors.Is(runError, usecases.WrongStateError):
			wrongState++
		default:
			t.Errorf("unexpected error: %v", runError)
		}
	}
	return succeeded, wrongState
}

const (
	escrowSendPegoutDestination = "bcrt1qescrowdest"
	escrowSendPegoutScript      = "0014751e76e8199196d454941c45d1b3a323f1433bd6"
)

func escrowSendPegoutScriptBytes(t *testing.T) []byte {
	script, err := hex.DecodeString(escrowSendPegoutScript)
	require.NoError(t, err)
	return script
}

// escrowSendPegoutQuotes returns a retained quote that the LP claimed in the escrow, and the quote the escrow
// stores for it. The quote's deadlines are far from escrowSendLatestBlock, so the refund risk is acceptable.
func escrowSendPegoutQuotes() (retained quote.RetainedPegoutQuote, escrowQuote quote.PegoutQuote) {
	retained = sendPegoutRetainedQuote
	retained.State = quote.PegoutStateClaimed
	escrowQuote = sendPegoutTestQuote
	escrowQuote.DepositScript = escrowSendPegoutScript
	escrowQuote.BtcRefundAddress = ""
	escrowQuote.LpBtcAddress = ""
	escrowQuote.TransferConfirmations = 2
	escrowQuote.ExpireDate = uint32(escrowSendLatestBlock().Timestamp.Add(24 * time.Hour).Unix())
	escrowQuote.ExpireBlock = uint32(escrowSendLatestBlock().Number) + 3_000
	return retained, escrowQuote
}

// newEscrowSendPegoutUseCase builds a use case that is not paused, reads the claimed quote from the escrow and
// finds it unchanged in the database. The test sets up the wallet, the rest of the repository, the event bus
// any other call to the peg-out contract, and the RSK node.
func newEscrowSendPegoutUseCase(
	t *testing.T,
	btcWallet *mocks.BitcoinWalletMock,
	quoteRepository *mocks.PegoutQuoteRepositoryMock,
	eventBus *mocks.EventBusMock,
	pegoutContract *mocks.PegoutContractMock,
	rsk *mocks.RootstockRpcServerMock,
) *pegout.SendPegoutUseCase {
	retained, escrowQuote := escrowSendPegoutQuotes()
	escrow := mocks.NewPegOutEscrowContractMock(t)
	escrow.EXPECT().GetPegOutQuote(retained.QuoteHash).Return(escrowQuote, nil).Once()
	escrow.EXPECT().GetPegOutState(retained.QuoteHash).Return(blockchain.EscrowedPegOutStateClaimed, nil).Once()
	btcRpc := new(mocks.BtcRpcMock)
	btcRpc.On("OutputScriptToAddress", escrowSendPegoutScriptBytes(t)).Return(escrowSendPegoutDestination, nil).Once()
	quoteRepository.EXPECT().GetRetainedQuote(mock.Anything, retained.QuoteHash).Return(&retained, nil).Once()
	mutex := new(mocks.MutexMock)
	mutex.On("Lock").Return().Once()
	mutex.On("Unlock").Return().Once()
	pegoutContract.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	return pegout.NewSendPegoutUseCase(
		btcWallet,
		quoteRepository,
		blockchain.Rpc{Btc: btcRpc, Rsk: rsk},
		eventBus,
		blockchain.RskContracts{PegOut: pegoutContract, PegOutEscrow: escrow},
		mutex,
		rootstock.ParseDepositEventByQuoteHash,
		refundWatcherInterval,
		minimumEstimatedConfirmations,
	)
}

func escrowSendLatestBlock() blockchain.BlockInfo {
	return blockchain.BlockInfo{Number: 1_000, Timestamp: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

// escrowSendRskNode returns an RSK node that serves the latest block once, for the refund risk check.
// The test fails if the use case does not read the block.
func escrowSendRskNode(t *testing.T) *mocks.RootstockRpcServerMock {
	rsk := mocks.NewRootstockRpcServerMock(t)
	rsk.On("GetBlockByNumber", mock.Anything, (*big.Int)(nil)).Return(escrowSendLatestBlock(), nil).Once()
	return rsk
}

// escrowSendRiskFixture holds the mocks for sending a claimed escrowed quote. It sets the calls
// that happen before the refund risk check; each test adds the calls that follow it.
type escrowSendRiskFixture struct {
	retained        quote.RetainedPegoutQuote
	rsk             *mocks.RootstockRpcServerMock
	quoteRepository *mocks.PegoutQuoteRepositoryMock
	eventBus        *mocks.EventBusMock
	btcWallet       *mocks.BitcoinWalletMock
	pegoutContract  *mocks.PegoutContractMock
	escrow          *mocks.PegOutEscrowContractMock
	btcRpc          *mocks.BtcRpcMock
	mutex           *mocks.MutexMock
	lockCall        *mock.Call
	// minimumEstimatedConfirmations is the wallet's fee target. Only a test that must show that the
	// use case uses the configured value changes it.
	minimumEstimatedConfirmations uint64
}

// earlierPayment is optional: leave it out when the wallet has no earlier payment for the quote.
func newEscrowSendRiskFixture(escrowQuote quote.PegoutQuote, earlierPayment ...blockchain.BitcoinWalletPayment) *escrowSendRiskFixture {
	retained, _ := escrowSendPegoutQuotes()
	f := &escrowSendRiskFixture{
		retained:        retained,
		rsk:             new(mocks.RootstockRpcServerMock),
		quoteRepository: new(mocks.PegoutQuoteRepositoryMock),
		eventBus:        new(mocks.EventBusMock),
		btcWallet:       new(mocks.BitcoinWalletMock),
		pegoutContract:  new(mocks.PegoutContractMock),
		escrow:          new(mocks.PegOutEscrowContractMock),
		btcRpc:          new(mocks.BtcRpcMock),
		mutex:           new(mocks.MutexMock),

		minimumEstimatedConfirmations: minimumEstimatedConfirmations,
	}
	f.escrow.EXPECT().GetPegOutQuote(retained.QuoteHash).Return(escrowQuote, nil).Once()
	f.escrow.EXPECT().GetPegOutState(retained.QuoteHash).Return(blockchain.EscrowedPegOutStateClaimed, nil).Once()
	f.btcRpc.On("OutputScriptToAddress", mock.Anything).Return(escrowSendPegoutDestination, nil).Once()
	f.quoteRepository.EXPECT().GetRetainedQuote(mock.Anything, retained.QuoteHash).Return(&retained, nil).Once()
	f.lockCall = f.mutex.On("Lock").Return().Once()
	f.mutex.On("Unlock").Return().Once()
	f.pegoutContract.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	payment, found := blockchain.BitcoinWalletPayment{}, false
	if len(earlierPayment) > 0 {
		payment, found = earlierPayment[0], true
	}
	f.btcWallet.EXPECT().FindPaymentWithOpReturn(escrowSendPegoutDestination, escrowQuote.Value, mock.Anything).Return(payment, found, nil).Once()
	return f
}

func (f *escrowSendRiskFixture) useCase() *pegout.SendPegoutUseCase {
	return pegout.NewSendPegoutUseCase(
		f.btcWallet,
		f.quoteRepository,
		blockchain.Rpc{Btc: f.btcRpc, Rsk: f.rsk},
		f.eventBus,
		blockchain.RskContracts{PegOut: f.pegoutContract, PegOutEscrow: f.escrow},
		f.mutex,
		rootstock.ParseDepositEventByQuoteHash,
		refundWatcherInterval,
		f.minimumEstimatedConfirmations,
	)
}

func (f *escrowSendRiskFixture) assertExpectations(t *testing.T) {
	f.rsk.AssertExpectations(t)
	f.quoteRepository.AssertExpectations(t)
	f.eventBus.AssertExpectations(t)
	f.btcWallet.AssertExpectations(t)
	f.pegoutContract.AssertExpectations(t)
	f.escrow.AssertExpectations(t)
	f.mutex.AssertExpectations(t)
}

func TestSendPegoutUseCase_Run_SendsWhenRefundIsLikelyOnTime(t *testing.T) {
	// Normal peg-outs must still be paid right after the claim. The risk check must also run while
	// the wallet is locked: a check done earlier could be stale by the time the BTC is sent.
	_, escrowQuote := escrowSendPegoutQuotes()
	f := newEscrowSendRiskFixture(escrowQuote)
	quoteHashBytes, err := hex.DecodeString(f.retained.QuoteHash)
	require.NoError(t, err)
	unfundedTx := []byte{0x0a, 0x0b}
	btcTxHash := "0xescrowbtctx"
	btcFee := entities.NewWei(100)

	blockReadCall := f.rsk.On("GetBlockByNumber", mock.Anything, (*big.Int)(nil)).Return(escrowSendLatestBlock(), nil).Once()
	f.btcWallet.On("GetBalance").Return(entities.NewWei(100_000), nil).Once()
	f.btcWallet.On("CreateUnfundedTransactionWithOpReturn", escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(unfundedTx, nil).Once()
	f.pegoutContract.On("ValidatePegout", f.retained.QuoteHash, unfundedTx).Return(nil).Once()
	sendCall := f.btcWallet.On("SendWithOpReturn", escrowSendPegoutDestination, escrowQuote.Value, quoteHashBytes).Return(
		blockchain.BitcoinTransactionResult{Hash: btcTxHash, Fee: btcFee}, nil,
	).Once()
	f.quoteRepository.EXPECT().GetPegoutCreationData(test.AnyCtx, f.retained.QuoteHash).Return(quote.PegoutCreationDataZeroValue()).Once()
	succeeded := f.retained
	succeeded.LpBtcTxHash = btcTxHash
	succeeded.SendPegoutBtcFee = btcFee
	succeeded.State = quote.PegoutStateSendPegoutSucceeded
	f.quoteRepository.On("UpdateRetainedQuote", test.AnyCtx, succeeded).Return(nil).Once()
	f.eventBus.On("Publish", mock.MatchedBy(func(event quote.PegoutBtcSentToUserEvent) bool {
		return event.RetainedQuote.State == quote.PegoutStateSendPegoutSucceeded && event.Error == nil
	})).Return().Once()
	// The risk check runs while the wallet is locked, right before the send.
	mock.InOrder(f.lockCall, blockReadCall, sendCall)

	err = f.useCase().Run(context.Background(), f.retained)

	require.NoError(t, err)
	f.assertExpectations(t)
}

func TestSendPegoutUseCase_Run_NeverSendsWhenRefundIsLikelyLate(t *testing.T) {
	// Sending here would likely lose the LP the BTC. The quote must fail for good, so the watcher
	// does not retry it, and the error must show why for the operator.
	_, escrowQuote := escrowSendPegoutQuotes()
	// 30 minutes and 60 RSK blocks left: 2 confirmations plus 2 blocks cannot be relied on in time.
	escrowQuote.ExpireDate = uint32(escrowSendLatestBlock().Timestamp.Add(30 * time.Minute).Unix())
	escrowQuote.ExpireBlock = uint32(escrowSendLatestBlock().Number) + 60
	f := newEscrowSendRiskFixture(escrowQuote)

	f.rsk.On("GetBlockByNumber", mock.Anything, (*big.Int)(nil)).Return(escrowSendLatestBlock(), nil).Once()
	failed := f.retained
	failed.State = quote.PegoutStateSendPegoutFailed
	f.quoteRepository.On("UpdateRetainedQuote", test.AnyCtx, failed).Return(nil).Once()
	f.eventBus.On("Publish", mock.MatchedBy(func(event quote.PegoutBtcSentToUserEvent) bool {
		return event.RetainedQuote.State == quote.PegoutStateSendPegoutFailed &&
			errors.Is(event.Error, usecases.PegoutTooCloseToExpiryError)
	})).Return().Once()

	err := f.useCase().Run(context.Background(), f.retained)

	require.ErrorIs(t, err, usecases.PegoutTooCloseToExpiryError)
	require.ErrorIs(t, err, usecases.NonRecoverableError)
	assert.Contains(t, err.Error(), f.retained.QuoteHash)
	assert.Regexp(t, `risk [0-9.e-]+, deadline 2026-01-01T12:30:00Z, limit 0\.001`, err.Error())
	f.assertExpectations(t)
}

func TestSendPegoutUseCase_Run_RecordsEarlierPaymentBeforeRiskCheck(t *testing.T) {
	// The wallet sent the BTC, but the database did not save the payment. The use case must find
	// the payment in the wallet and save the quote as SendPegoutSucceeded, so the refund watcher
	// refunds the LP. The quote is 30 minutes from its deadline, too close to send. So if the risk
	// check ran before the payment search, it would save the quote as SendPegoutFailed. The refund
	// watcher ignores failed quotes, and the LP would lose the BTC it sent.
	_, escrowQuote := escrowSendPegoutQuotes()
	escrowQuote.ExpireDate = uint32(escrowSendLatestBlock().Timestamp.Add(30 * time.Minute).Unix())
	escrowQuote.ExpireBlock = uint32(escrowSendLatestBlock().Number) + 60
	payment := blockchain.BitcoinWalletPayment{Hash: "earlierbtctx", Fee: entities.NewWei(300), Confirmations: 2}
	f := newEscrowSendRiskFixture(escrowQuote, payment)
	// Only the risk check reads this block. In the correct order it does not run, so the call is
	// optional. In the wrong order it runs, and the test fails on the saved state.
	f.rsk.On("GetBlockByNumber", mock.Anything, (*big.Int)(nil)).Return(escrowSendLatestBlock(), nil).Maybe()
	f.quoteRepository.EXPECT().GetPegoutCreationData(test.AnyCtx, f.retained.QuoteHash).Return(quote.PegoutCreationDataZeroValue()).Once()
	recorded := f.retained
	recorded.LpBtcTxHash = payment.Hash
	recorded.SendPegoutBtcFee = payment.Fee
	recorded.State = quote.PegoutStateSendPegoutSucceeded
	f.quoteRepository.EXPECT().UpdateRetainedQuote(test.AnyCtx, recorded).Return(nil).Once()
	f.eventBus.On("Publish", mock.MatchedBy(func(event quote.PegoutBtcSentToUserEvent) bool {
		return assert.ObjectsAreEqual(recorded, event.RetainedQuote) && event.Error == nil
	})).Return().Once()

	err := f.useCase().Run(context.Background(), f.retained)

	require.NoError(t, err)
	f.assertExpectations(t)
}

func TestSendPegoutUseCase_Run_RetriesWhenRskBlockCannotBeRead(t *testing.T) {
	// Without the latest block there is no decision. A node hiccup must not fail the peg-out for
	// good: nothing is saved or sent, and the watcher tries again on the next block.
	_, escrowQuote := escrowSendPegoutQuotes()
	f := newEscrowSendRiskFixture(escrowQuote)
	f.rsk.On("GetBlockByNumber", mock.Anything, (*big.Int)(nil)).Return(blockchain.BlockInfo{}, assert.AnError).Once()

	err := f.useCase().Run(context.Background(), f.retained)

	require.ErrorIs(t, err, assert.AnError)
	require.NotErrorIs(t, err, usecases.NonRecoverableError)
	f.assertExpectations(t)
}
