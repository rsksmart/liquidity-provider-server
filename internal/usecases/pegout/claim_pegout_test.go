package pegout_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"sync"
	"testing"
	"time"

	"github.com/btcsuite/btcd/btcjson"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/quote"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases/pegout"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/mocks"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	claimRequestHash = "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"
	claimQuoteHash   = "1122334455667788990011223344556677889900112233445566778899001122"
	claimLpAddress   = "0x7c4890a0f1d4bbf2c669ac2d1effa185c505359b"
	claimEncodedBtc  = "bcrt1qdest"
	claimScript      = "0014751e76e8199196d454941c45d1b3a323f1433bd6"
	claimTxHash      = "0xclaimtx"
	claimDateLimit   = uint32(1_700_000_000)

	claimTotalCost = 260_050_000
)

func claimEscrowQuote() quote.PegoutQuote {
	return quote.PegoutQuote{
		LbcAddress:            "0xabcd01",
		LpRskAddress:          blockchain.RskZeroAddress,
		BtcRefundAddress:      "",
		RskRefundAddress:      "0xabcd04",
		LpBtcAddress:          "",
		CallFee:               entities.NewWei(10_000_000_000_000_000),
		PenaltyFee:            entities.NewWei(1),
		Nonce:                 1,
		DepositScript:         claimScript,
		Value:                 entities.NewWei(1_000_000),
		AgreementTimestamp:    1,
		DepositDateLimit:      claimDateLimit,
		DepositConfirmations:  0,
		TransferConfirmations: 1,
		TransferTime:          600,
		ExpireDate:            2000000000,
		ExpireBlock:           999999,
		GasFee:                entities.NewWei(1),
	}
}

func claimCompletedQuote() quote.PegoutQuote {
	completed := claimEscrowQuote()
	completed.LpRskAddress = claimLpAddress
	return completed
}

func claimScriptBytes() []byte {
	script, err := hex.DecodeString(claimScript)
	if err != nil {
		panic(err)
	}
	return script
}

func isCompletedClaimQuote(q quote.PegoutQuote) bool {
	return q.LpRskAddress == claimLpAddress && q.DepositDateLimit == claimDateLimit
}

type claimFixtures struct {
	escrow    *mocks.PegOutEscrowContractMock
	pegout    *mocks.PegoutContractMock
	repo      *mocks.PegoutQuoteRepositoryMock
	btcWallet *mocks.BitcoinWalletMock
	btcRpc    *mocks.BtcRpcMock
	rskRpc    *mocks.RootstockRpcServerMock
	lp        *mocks.ProviderMock
	signer    *mocks.TransactionSignerMock
	eventBus  *mocks.EventBusMock
	useCase   *pegout.ClaimPegOutUseCase
	calls     []string
}

func newClaimFixtures() *claimFixtures {
	f := &claimFixtures{
		escrow:    &mocks.PegOutEscrowContractMock{},
		pegout:    &mocks.PegoutContractMock{},
		repo:      &mocks.PegoutQuoteRepositoryMock{},
		btcWallet: &mocks.BitcoinWalletMock{},
		btcRpc:    &mocks.BtcRpcMock{},
		rskRpc:    &mocks.RootstockRpcServerMock{},
		lp:        &mocks.ProviderMock{},
		signer:    &mocks.TransactionSignerMock{},
		eventBus:  &mocks.EventBusMock{},
	}
	f.useCase = pegout.NewClaimPegOutUseCase(
		blockchain.RskContracts{PegOut: f.pegout, PegOutEscrow: f.escrow},
		blockchain.Rpc{Rsk: f.rskRpc, Btc: f.btcRpc},
		f.btcWallet,
		f.lp,
		f.repo,
		f.eventBus,
		&sync.Mutex{},
		sendWatcherInterval,
		refundWatcherInterval,
		minimumEstimatedConfirmations,
	)
	f.lp.On("RskAddress").Return(claimLpAddress)
	return f
}

func (f *claimFixtures) record(name string) func(mock.Arguments) {
	return func(mock.Arguments) { f.calls = append(f.calls, name) }
}

func (f *claimFixtures) run() (pegout.ClaimOutcome, error) {
	return f.useCase.Run(context.Background(), blockchain.PegOutRequested{RequestHash: claimRequestHash, Amount: entities.NewWei(1_000_000)})
}

func (f *claimFixtures) expectPreChecks() {
	f.pegout.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	f.repo.On("GetRetainedQuote", mock.Anything, claimRequestHash).Return(nil, nil).Once()
	f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateRequested, nil).Once()
	f.escrow.EXPECT().RestrictedUntil(claimLpAddress).Return(uint64(0), nil).Once()
}

func (f *claimFixtures) expectSigned() {
	f.expectSignedQuote(claimEscrowQuote())
}

func (f *claimFixtures) expectSignedQuote(q quote.PegoutQuote) {
	f.expectSignedQuoteWithBalance(q, entities.NewWei(10_000_000))
}

func (f *claimFixtures) expectSignedQuoteWithBalance(q quote.PegoutQuote, balance *entities.Wei) {
	f.expectPreChecks()
	f.escrow.EXPECT().GetPegOutQuote(claimRequestHash).Return(q, nil).Once()
	f.btcRpc.On("OutputScriptToAddress", claimScriptBytes()).Return(claimEncodedBtc, nil).Once()
	f.btcWallet.On("GetBalance").Return(balance, nil).Once()
	f.repo.On("GetRetainedQuoteByState", mock.Anything,
		quote.PegoutStateClaimPending, quote.PegoutStateClaimed, quote.PegoutStateWaitingForDepositConfirmations,
	).Return([]quote.RetainedPegoutQuote{}, nil).Once()
	eip712Hash := [32]byte{9, 8, 7}
	f.pegout.EXPECT().HashPegoutQuoteEIP712(mock.MatchedBy(func(signed quote.PegoutQuote) bool {
		return isCompletedClaimQuote(signed) && signed.DepositScript == claimScript &&
			signed.BtcRefundAddress == "" && signed.LpBtcAddress == ""
	})).Return(eip712Hash, nil).Once()
	f.lp.On("GetSigner").Return(f.signer).Once()
	f.signer.On("SignBytes", eip712Hash[:]).Return(make([]byte, 65), nil).Once()
}

func (f *claimFixtures) expectProfitable() {
	f.expectSigned()
	f.expectCosts(entities.NewWei(1), entities.NewWei(1))
}

func (f *claimFixtures) expectCosts(btcFee, gasPrice *entities.Wei) {
	f.escrow.EXPECT().EstimateClaimPegOut(claimRequestHash, mock.Anything).Return(entities.NewWei(100_000), nil).Once()
	f.btcWallet.On("EstimateTxFees", claimEncodedBtc, entities.NewWei(1_000_000)).
		Return(blockchain.BtcFeeEstimation{Value: btcFee}, nil).Once()
	f.rskRpc.EXPECT().GasPrice(mock.Anything).Return(gasPrice, nil).Once()
}

func (f *claimFixtures) expectQuoteHash() {
	f.pegout.EXPECT().HashPegoutQuote(mock.MatchedBy(isCompletedClaimQuote)).Return(claimQuoteHash, nil).Once()
}

func (f *claimFixtures) expectPendingRecorded() {
	f.expectProfitable()
	f.expectRecorded()
}

func (f *claimFixtures) expectClaimed() {
	f.expectRecorded()
	f.expectClaim(blockchain.TransactionReceipt{TransactionHash: claimTxHash}, nil)
	f.expectPromote(claimTxHash)
}

// expectNotClaimedYet sets the calls that run before the refund risk check in performClaim: the
// quote hash, and the database lookup that finds no claim recorded under it yet.
func (f *claimFixtures) expectNotClaimedYet() {
	f.expectQuoteHash()
	f.repo.On("GetRetainedQuote", mock.Anything, claimQuoteHash).Return(nil, nil).Once()
}

func (f *claimFixtures) expectRecorded() {
	f.expectNotClaimedYet()
	f.expectRefundRiskBlock(claimRiskBlock)
	f.pegout.EXPECT().GetAddress().Return("0xpegout").Once()
	f.repo.On("InsertQuote", mock.Anything, mock.MatchedBy(func(c quote.CreatedPegoutQuote) bool {
		return c.Hash == claimQuoteHash && isCompletedClaimQuote(c.Quote)
	})).Return(nil).Once().Run(f.record("InsertQuote"))
	f.repo.On("InsertRetainedQuote", mock.Anything, mock.MatchedBy(func(r quote.RetainedPegoutQuote) bool {
		return r.QuoteHash == claimQuoteHash && r.State == quote.PegoutStateClaimPending
	})).Return(nil).Once().Run(f.record("InsertRetainedQuote"))
}

func (f *claimFixtures) expectClaim(receipt blockchain.TransactionReceipt, err error) {
	f.escrow.EXPECT().ClaimPegOut(mock.Anything, claimRequestHash, mock.Anything).
		Run(func(blockchain.TransactionConfig, string, []byte) { f.calls = append(f.calls, "ClaimPegOut") }).
		Return(receipt, err).Once()
}

func (f *claimFixtures) expectPromote(txHash string) {
	f.repo.On("UpdateRetainedQuote", mock.Anything, mock.MatchedBy(func(r quote.RetainedPegoutQuote) bool {
		return r.QuoteHash == claimQuoteHash && r.State == quote.PegoutStateClaimed && r.UserRskTxHash == txHash
	})).Return(nil).Once().Run(f.record("UpdateRetainedQuote"))
	f.eventBus.On("Publish", mock.MatchedBy(func(e quote.ClaimedPegoutQuoteEvent) bool {
		return e.RetainedQuote.QuoteHash == claimQuoteHash && e.RetainedQuote.State == quote.PegoutStateClaimed && isCompletedClaimQuote(e.Quote)
	})).Return().Once()
}

func (f *claimFixtures) expectDelete() {
	f.repo.On("DeleteQuotes", mock.Anything, []string{claimQuoteHash}).Return(uint(1), nil).Once()
}

// claimRiskBlock is far from the deadlines of claimEscrowQuote, so the refund risk is acceptable.
var claimRiskBlock = blockchain.BlockInfo{Number: 1_000, Timestamp: time.Unix(int64(claimDateLimit), 0)}

func (f *claimFixtures) expectRefundRiskBlock(block blockchain.BlockInfo) {
	f.rskRpc.EXPECT().GetBlockByNumber(mock.Anything, (*big.Int)(nil)).Return(block, nil).Once()
}

func (f *claimFixtures) expectBlockTime(timestamp int64, err error) {
	f.rskRpc.EXPECT().GetBlockByNumber(mock.Anything, (*big.Int)(nil)).
		Run(func(context.Context, *big.Int) { f.calls = append(f.calls, "GetBlockByNumber") }).
		Return(blockchain.BlockInfo{Timestamp: time.Unix(timestamp, 0)}, err).Once()
}

func TestClaimPegOutUseCase_NoEscrow(t *testing.T) {
	useCase := pegout.NewClaimPegOutUseCase(blockchain.RskContracts{}, blockchain.Rpc{}, nil, nil, nil, nil, &sync.Mutex{}, sendWatcherInterval, refundWatcherInterval, minimumEstimatedConfirmations)
	result, err := useCase.Run(context.Background(), blockchain.PegOutRequested{RequestHash: claimRequestHash})
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	require.NoError(t, useCase.ReconcilePendingClaims(context.Background()))
}

func TestClaimPegOutUseCase_ClaimsUnderCompletedQuoteHash(t *testing.T) {
	f := newClaimFixtures()
	f.expectPendingRecorded()
	f.expectClaim(blockchain.TransactionReceipt{TransactionHash: claimTxHash}, nil)
	f.expectPromote(claimTxHash)

	checkLog := test.LogContains(t, pegout.LogClaimPegoutSuccess(claimRequestHash, claimQuoteHash, claimTxHash))
	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClaimed, result)
	assert.True(t, checkLog())
	assert.Equal(t, []string{"InsertQuote", "InsertRetainedQuote", "ClaimPegOut", "UpdateRetainedQuote"}, f.calls)
	f.escrow.AssertNotCalled(t, "GetPegOutState", claimQuoteHash)
	f.repo.AssertNotCalled(t, "DeleteQuotes", mock.Anything, mock.Anything)
	f.repo.AssertExpectations(t)
	f.pegout.AssertExpectations(t)
	f.eventBus.AssertExpectations(t)
}

func TestClaimPegOutUseCase_SkipsWhenCapacityIsInsufficient(t *testing.T) {
	f := newClaimFixtures()
	f.expectPreChecks()
	f.escrow.EXPECT().GetPegOutQuote(claimRequestHash).Return(claimEscrowQuote(), nil).Once()
	f.btcRpc.On("OutputScriptToAddress", claimScriptBytes()).Return(claimEncodedBtc, nil).Once()
	f.btcWallet.On("GetBalance").Return(entities.NewWei(999_999), nil).Once()
	f.repo.On("GetRetainedQuoteByState", mock.Anything,
		quote.PegoutStateClaimPending, quote.PegoutStateClaimed, quote.PegoutStateWaitingForDepositConfirmations,
	).Return([]quote.RetainedPegoutQuote{}, nil).Once()

	log.SetLevel(log.DebugLevel)
	t.Cleanup(func() { log.SetLevel(log.InfoLevel) })
	checkLog := test.LogContains(t, pegout.LogClaimPegoutCapacitySkip(claimRequestHash))
	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	assert.True(t, checkLog())
	f.escrow.AssertNotCalled(t, "EstimateClaimPegOut", mock.Anything, mock.Anything)
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_NeverClaimsScriptWithoutAddress(t *testing.T) {
	// If this breaks, the LP claims a peg-out it cannot pay, owes the BTC, and loses the penalty.
	f := newClaimFixtures()
	f.expectPreChecks()
	f.escrow.EXPECT().GetPegOutQuote(claimRequestHash).Return(claimEscrowQuote(), nil).Once()
	f.btcRpc.On("OutputScriptToAddress", claimScriptBytes()).Return("", blockchain.BtcAddressNotSupportedError).Once()

	outcome, err := f.run()
	require.ErrorIs(t, err, blockchain.BtcAddressNotSupportedError)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, outcome)
	f.btcWallet.AssertNotCalled(t, "GetBalance")
	f.pegout.AssertNotCalled(t, "HashPegoutQuoteEIP712", mock.Anything)
	f.escrow.AssertNotCalled(t, "EstimateClaimPegOut", mock.Anything, mock.Anything)
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
	f.repo.AssertNotCalled(t, "InsertRetainedQuote", mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_SkipsWhenUnprofitable(t *testing.T) {
	f := newClaimFixtures()
	q := claimEscrowQuote()
	q.CallFee = new(entities.Wei).Sub(entities.NewWei(claimTotalCost), q.GasFee)
	f.expectSignedQuote(q)
	f.expectCosts(entities.NewWei(50_000), entities.NewWei(100))

	log.SetLevel(log.DebugLevel)
	t.Cleanup(func() { log.SetLevel(log.InfoLevel) })
	checkLog := test.LogContains(t, pegout.LogClaimPegoutProfitabilitySkip(claimRequestHash))
	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	assert.True(t, checkLog())
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_ClaimsWhenCapacityEqualsValue(t *testing.T) {
	f := newClaimFixtures()
	f.expectSignedQuoteWithBalance(claimEscrowQuote(), entities.NewWei(1_000_000))
	f.expectCosts(entities.NewWei(1), entities.NewWei(1))
	f.expectClaimed()

	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClaimed, result)
	f.repo.AssertExpectations(t)
	f.escrow.AssertExpectations(t)
}

func TestClaimPegOutUseCase_ClaimsWhenRevenueExceedsCostByOneWei(t *testing.T) {
	f := newClaimFixtures()
	q := claimEscrowQuote()
	q.CallFee = new(entities.Wei).Sub(entities.NewWei(claimTotalCost+1), q.GasFee)
	f.expectSignedQuote(q)
	f.expectCosts(entities.NewWei(50_000), entities.NewWei(100))
	f.expectClaimed()

	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClaimed, result)
	f.repo.AssertExpectations(t)
	f.escrow.AssertExpectations(t)
}

func TestClaimPegOutUseCase_ClaimsWhenGasFeeCoversShortfall(t *testing.T) {
	f := newClaimFixtures()
	q := claimEscrowQuote()
	q.GasFee = entities.NewWei(100_000_000)
	q.CallFee = entities.NewWei(claimTotalCost - 50_000_000)
	f.expectSignedQuote(q)
	f.expectCosts(entities.NewWei(50_000), entities.NewWei(100))
	f.expectClaimed()

	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClaimed, result)
	f.escrow.AssertExpectations(t)
}

func TestClaimPegOutUseCase_SkipsWhenRestrictedUntilFuture(t *testing.T) {
	f := newClaimFixtures()
	f.pegout.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	f.repo.On("GetRetainedQuote", mock.Anything, claimRequestHash).Return(nil, nil).Once()
	f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateRequested, nil).Once()
	restrictedUntil := uint64(1_700_000_100)
	f.escrow.EXPECT().RestrictedUntil(claimLpAddress).Return(restrictedUntil, nil).Once()
	f.rskRpc.EXPECT().GetBlockByNumber(mock.Anything, (*big.Int)(nil)).
		Return(blockchain.BlockInfo{Timestamp: time.Unix(1_700_000_000, 0)}, nil).Once()

	log.SetLevel(log.DebugLevel)
	t.Cleanup(func() { log.SetLevel(log.InfoLevel) })
	checkLog := test.LogContains(t, pegout.LogClaimPegoutRestrictedSkip(claimRequestHash, restrictedUntil))
	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	assert.True(t, checkLog())
	f.escrow.AssertNotCalled(t, "GetPegOutQuote", mock.Anything)
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_ProceedsWhenChainTimeEqualsRestrictedUntil(t *testing.T) {
	f := newClaimFixtures()
	f.pegout.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	f.repo.On("GetRetainedQuote", mock.Anything, claimRequestHash).Return(nil, nil).Once()
	f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateRequested, nil).Once()
	restrictedUntil := uint64(1_700_000_000)
	f.escrow.EXPECT().RestrictedUntil(claimLpAddress).Return(restrictedUntil, nil).Once()
	f.rskRpc.EXPECT().GetBlockByNumber(mock.Anything, (*big.Int)(nil)).
		Return(blockchain.BlockInfo{Timestamp: time.Unix(int64(restrictedUntil), 0)}, nil).Once()
	f.escrow.EXPECT().GetPegOutQuote(claimRequestHash).Return(quote.PegoutQuote{}, assert.AnError).Once()

	result, err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	f.escrow.AssertExpectations(t)
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_QuoteHashErrorStopsBeforeClaim(t *testing.T) {
	f := newClaimFixtures()
	f.expectProfitable()
	f.pegout.EXPECT().HashPegoutQuote(mock.MatchedBy(isCompletedClaimQuote)).Return("", assert.AnError).Once()

	result, err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
	f.repo.AssertNotCalled(t, "InsertQuote", mock.Anything, mock.Anything)
	f.repo.AssertNotCalled(t, "InsertRetainedQuote", mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_SkipsWhenClaimAlreadyRecorded(t *testing.T) {
	f := newClaimFixtures()
	f.expectProfitable()
	f.expectQuoteHash()
	f.repo.On("GetRetainedQuote", mock.Anything, claimQuoteHash).
		Return(&quote.RetainedPegoutQuote{QuoteHash: claimQuoteHash, State: quote.PegoutStateClaimPending}, nil).Once()

	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
	f.repo.AssertNotCalled(t, "InsertQuote", mock.Anything, mock.Anything)
	f.repo.AssertNotCalled(t, "InsertRetainedQuote", mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_NoClaimWhenPendingRecordFails(t *testing.T) {
	f := newClaimFixtures()
	f.expectProfitable()
	f.expectNotClaimedYet()
	f.expectRefundRiskBlock(claimRiskBlock)
	f.pegout.EXPECT().GetAddress().Return("0xpegout").Once()
	f.repo.On("InsertQuote", mock.Anything, mock.Anything).Return(nil).Once()
	f.repo.On("InsertRetainedQuote", mock.Anything, mock.Anything).Return(assert.AnError).Once()
	f.expectDelete()

	result, err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
	f.repo.AssertExpectations(t)
}

func TestClaimPegOutUseCase_KeepsPendingClaimWhenPromotionFails(t *testing.T) {
	f := newClaimFixtures()
	f.expectPendingRecorded()
	f.expectClaim(blockchain.TransactionReceipt{TransactionHash: claimTxHash}, nil)
	f.repo.On("UpdateRetainedQuote", mock.Anything, mock.Anything).Return(assert.AnError).Once()

	result, err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	f.repo.AssertNotCalled(t, "DeleteQuotes", mock.Anything, mock.Anything)
	f.eventBus.AssertNotCalled(t, "Publish", mock.Anything)
}

func TestClaimPegOutUseCase_KeepsPendingClaimOnMiningTimeout(t *testing.T) {
	f := newClaimFixtures()
	f.expectPendingRecorded()
	f.expectClaim(blockchain.TransactionReceipt{}, fmt.Errorf("claim peg out error: %w", context.DeadlineExceeded))

	result, err := f.run()
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	f.repo.AssertNotCalled(t, "DeleteQuotes", mock.Anything, mock.Anything)
	f.repo.AssertNotCalled(t, "UpdateRetainedQuote", mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_DeletesPendingClaimWhenClaimFailsWithRequestOpen(t *testing.T) {
	f := newClaimFixtures()
	f.expectPendingRecorded()
	f.expectClaim(blockchain.TransactionReceipt{TransactionHash: claimTxHash}, assert.AnError)
	f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateRequested, nil).Once()
	f.expectDelete()

	result, err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	f.escrow.AssertNotCalled(t, "GetPegOutState", claimQuoteHash)
	f.repo.AssertExpectations(t)
}

func TestClaimPegOutUseCase_DeletesPendingClaimOnLostRace(t *testing.T) {
	f := newClaimFixtures()
	f.expectPendingRecorded()
	f.expectClaim(blockchain.TransactionReceipt{}, assert.AnError)
	f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateNone, nil).Once()
	f.escrow.EXPECT().GetPegOutState(claimQuoteHash).Return(blockchain.EscrowedPegOutStateNone, nil).Once()
	f.expectDelete()

	checkLog := test.LogContains(t, pegout.LogClaimPegoutLostRace(claimRequestHash))
	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClosed, result)
	assert.True(t, checkLog())
	f.repo.AssertExpectations(t)
}

func TestClaimPegOutUseCase_PromotesWhenClaimMinedDespiteError(t *testing.T) {
	f := newClaimFixtures()
	f.expectPendingRecorded()
	f.expectClaim(blockchain.TransactionReceipt{}, assert.AnError)
	f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateNone, nil).Once()
	f.escrow.EXPECT().GetPegOutState(claimQuoteHash).Return(blockchain.EscrowedPegOutStateClaimed, nil).Once()
	f.expectPromote("")

	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClaimed, result)
	f.repo.AssertNotCalled(t, "DeleteQuotes", mock.Anything, mock.Anything)
	f.eventBus.AssertExpectations(t)
}

func TestClaimPegOutUseCase_ClosedWhenRequestNoLongerOpen(t *testing.T) {
	f := newClaimFixtures()
	f.pegout.EXPECT().PausedStatus().Return(blockchain.PauseStatus{IsPaused: false}, nil)
	f.repo.On("GetRetainedQuote", mock.Anything, claimRequestHash).Return(nil, nil).Once()
	f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateNone, nil).Once()

	checkLog := test.LogContains(t, pegout.LogClaimPegoutLostRace(claimRequestHash))
	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClosed, result)
	assert.True(t, checkLog())
	f.escrow.AssertNotCalled(t, "GetPegOutQuote", mock.Anything)
}

func TestClaimPegOutUseCase_ClosedWhenEstimateFindsLostRace(t *testing.T) {
	f := newClaimFixtures()
	f.expectSigned()
	f.escrow.EXPECT().EstimateClaimPegOut(claimRequestHash, mock.Anything).Return(nil, assert.AnError).Once()
	f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateClaimed, nil).Once()

	result, err := f.run()
	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClosed, result)
	f.rskRpc.AssertNotCalled(t, "GetBlockByNumber", mock.Anything, mock.Anything)
	f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
}

func TestClaimPegOutUseCase_ClaimWindow(t *testing.T) {
	setup := func(blockTime int64, blockErr error) *claimFixtures {
		f := newClaimFixtures()
		f.expectSigned()
		f.escrow.EXPECT().EstimateClaimPegOut(claimRequestHash, mock.Anything).Return(nil, assert.AnError).Once()
		f.escrow.EXPECT().GetPegOutState(claimRequestHash).Return(blockchain.EscrowedPegOutStateRequested, nil).Once()
		f.expectBlockTime(blockTime, blockErr)
		return f
	}
	t.Run("closed once a block is past depositDateLimit", func(t *testing.T) {
		f := setup(int64(claimDateLimit)+1, nil)
		checkLog := test.LogContains(t, pegout.LogClaimPegoutWindowClosed(claimRequestHash))
		result, err := f.run()
		require.NoError(t, err)
		assert.Equal(t, pegout.ClaimOutcomeClosed, result)
		assert.True(t, checkLog())
	})
	t.Run("still open at depositDateLimit", func(t *testing.T) {
		f := setup(int64(claimDateLimit), nil)
		result, err := f.run()
		require.ErrorIs(t, err, assert.AnError)
		assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	})
	t.Run("error reading the block", func(t *testing.T) {
		f := setup(0, assert.AnError)
		result, err := f.run()
		require.Error(t, err)
		assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	})
}

func TestClaimPegOutUseCase_FeeEstimation(t *testing.T) {
	setup := func(feeErr error) *claimFixtures {
		f := newClaimFixtures()
		f.expectSigned()
		f.escrow.EXPECT().EstimateClaimPegOut(claimRequestHash, mock.Anything).Return(entities.NewWei(100_000), nil).Once()
		f.btcWallet.On("EstimateTxFees", claimEncodedBtc, entities.NewWei(1_000_000)).Return(blockchain.BtcFeeEstimation{}, feeErr).Once()
		return f
	}
	t.Run("insufficient funds skips the claim", func(t *testing.T) {
		rpcErr := &btcjson.RPCError{Code: btcjson.ErrRPCWallet, Message: "Insufficient funds"}
		f := setup(fmt.Errorf("%w: %w", blockchain.BtcInsufficientFundsError, rpcErr))
		result, err := f.run()
		require.NoError(t, err)
		assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
		f.escrow.AssertNotCalled(t, "ClaimPegOut", mock.Anything, mock.Anything, mock.Anything)
	})
	t.Run("other errors are returned", func(t *testing.T) {
		f := setup(assert.AnError)
		result, err := f.run()
		require.ErrorIs(t, err, assert.AnError)
		assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
	})
}

func (f *claimFixtures) expectPendingClaim(blockTime int64) {
	completed := claimCompletedQuote()
	f.repo.On("GetRetainedQuoteByState", mock.Anything, quote.PegoutStateClaimPending).Return([]quote.RetainedPegoutQuote{
		{QuoteHash: claimQuoteHash, State: quote.PegoutStateClaimPending, RequiredLiquidity: entities.NewWei(1)},
	}, nil).Once()
	f.expectBlockTime(blockTime, nil)
	f.repo.On("GetQuote", mock.Anything, claimQuoteHash).Return(&completed, nil).Once()
}

func (f *claimFixtures) expectPendingState(state blockchain.EscrowedPegOutState) {
	f.escrow.EXPECT().GetPegOutState(claimQuoteHash).
		Run(func(string) { f.calls = append(f.calls, "GetPegOutState") }).
		Return(state, nil).Once()
}

func TestClaimPegOutUseCase_ReconcilePendingClaims(t *testing.T) {
	t.Run("promotes a mined claim", func(t *testing.T) {
		f := newClaimFixtures()
		f.expectPendingClaim(int64(claimDateLimit) - 10)
		f.expectPendingState(blockchain.EscrowedPegOutStateClaimed)
		f.expectPromote("")

		require.NoError(t, f.useCase.ReconcilePendingClaims(context.Background()))
		assert.Equal(t, []string{"GetBlockByNumber", "GetPegOutState", "UpdateRetainedQuote"}, f.calls)
		f.repo.AssertNotCalled(t, "DeleteQuotes", mock.Anything, mock.Anything)
		f.eventBus.AssertExpectations(t)
	})
	t.Run("keeps an unmined claim while the window is open", func(t *testing.T) {
		f := newClaimFixtures()
		f.expectPendingClaim(int64(claimDateLimit))
		f.expectPendingState(blockchain.EscrowedPegOutStateNone)

		require.NoError(t, f.useCase.ReconcilePendingClaims(context.Background()))
		f.repo.AssertNotCalled(t, "DeleteQuotes", mock.Anything, mock.Anything)
		f.repo.AssertNotCalled(t, "UpdateRetainedQuote", mock.Anything, mock.Anything)
	})
	t.Run("deletes an unmined claim once the window has closed", func(t *testing.T) {
		f := newClaimFixtures()
		f.expectPendingClaim(int64(claimDateLimit) + 1)
		f.expectPendingState(blockchain.EscrowedPegOutStateNone)
		f.expectDelete()

		require.NoError(t, f.useCase.ReconcilePendingClaims(context.Background()))
		f.repo.AssertExpectations(t)
	})
	t.Run("deletes a claim the escrow already settled", func(t *testing.T) {
		f := newClaimFixtures()
		f.expectPendingClaim(int64(claimDateLimit) - 10)
		f.expectPendingState(blockchain.EscrowedPegOutStateRefunded)
		f.expectDelete()

		require.NoError(t, f.useCase.ReconcilePendingClaims(context.Background()))
		f.repo.AssertExpectations(t)
	})
	t.Run("returns an error when the quote is missing", func(t *testing.T) {
		f := newClaimFixtures()
		f.repo.On("GetRetainedQuoteByState", mock.Anything, quote.PegoutStateClaimPending).Return([]quote.RetainedPegoutQuote{
			{QuoteHash: claimQuoteHash, State: quote.PegoutStateClaimPending},
		}, nil).Once()
		f.expectBlockTime(int64(claimDateLimit), nil)
		f.repo.On("GetQuote", mock.Anything, claimQuoteHash).Return(nil, nil).Once()

		require.Error(t, f.useCase.ReconcilePendingClaims(context.Background()))
		f.repo.AssertNotCalled(t, "DeleteQuotes", mock.Anything, mock.Anything)
	})
	t.Run("does nothing without pending claims", func(t *testing.T) {
		f := newClaimFixtures()
		f.repo.On("GetRetainedQuoteByState", mock.Anything, quote.PegoutStateClaimPending).Return([]quote.RetainedPegoutQuote{}, nil).Once()

		require.NoError(t, f.useCase.ReconcilePendingClaims(context.Background()))
		f.rskRpc.AssertNotCalled(t, "GetBlockByNumber", mock.Anything, mock.Anything)
	})
}

func TestClaimPegOutUseCase_ClaimsWhenRefundIsLikelyOnTime(t *testing.T) {
	// Normal peg-outs must still be claimed: the refund risk check only acts close to a deadline.
	// claimEscrowQuote expires years after claimRiskBlock.
	f := newClaimFixtures()
	f.expectPendingRecorded()
	f.expectClaim(blockchain.TransactionReceipt{TransactionHash: claimTxHash}, nil)
	f.expectPromote(claimTxHash)

	result, err := f.run()

	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeClaimed, result)
	f.rskRpc.AssertExpectations(t)
	f.escrow.AssertExpectations(t)
}

func TestClaimPegOutUseCase_NeverClaimsWhenRefundIsLikelyLate(t *testing.T) {
	// Claiming a peg-out the LP could likely not be refunded for in time loses the penalty, if the
	// LPS then refuses to send, or the BTC, if it sends. Declining leaves it open for another LP, and
	// the log tells the operator why. The risk only grows with time, so the outcome tells the claim
	// watcher to remove the request from its list.
	f := newClaimFixtures()
	nearExpiry := claimEscrowQuote()
	// 116 minutes is the least time an immediate send needs for 1 confirmation. The claim must also
	// leave time for the claim to be mined and for the send watcher tick, so it declines. The block
	// deadline has passed, so only the time deadline counts.
	nearExpiry.ExpireDate = uint32(claimRiskBlock.Timestamp.Add(116 * time.Minute).Unix())
	nearExpiry.ExpireBlock = uint32(claimRiskBlock.Number)
	f.expectSignedQuote(nearExpiry)
	f.expectCosts(entities.NewWei(1), entities.NewWei(1))
	// No InsertQuote or InsertRetainedQuote is expected: a declined claim must leave no pending record.
	f.expectNotClaimedYet()
	f.expectRefundRiskBlock(claimRiskBlock)

	checkLog := test.LogContains(t, "refund likely too late, declining "+claimRequestHash)
	result, err := f.run()

	require.NoError(t, err)
	assert.Equal(t, pegout.ClaimOutcomeDeclined, result)
	assert.True(t, checkLog())
	// The claim record lookup runs only after the lock is taken. If the risk check ran before the
	// lock, this lookup would not run, and the time spent waiting for the lock would not count.
	f.repo.AssertExpectations(t)
}

func TestClaimPegOutUseCase_RefundRiskCountsClaimToSendDelay(t *testing.T) {
	// The LPS sends the BTC only after two events. First, the claim transaction is mined, which takes
	// about one RSK block (30 seconds). Then the send watcher reads the quote on its next tick
	// (1 minute). So the claim check adds 90 seconds to the time before the send. If the claim check
	// does not add this time, the LPS can claim a peg-out that the send check then rejects. Then the
	// LP loses the penalty.
	//
	// If the LPS sends the BTC immediately, the refund of claimEscrowQuote needs 115 minutes 48 seconds
	// before the deadline. The refund waits for 3 Bitcoin blocks: 1 confirmation, 1 block because the
	// wallet's fee target is 2 blocks, and 1 block for the refund watcher. 3 Bitcoin blocks take more
	// than 6,737 seconds only 1 time in 1,000. Then the refund waits for one refund watcher tick
	// (3 minutes) and one RSK block (30 seconds). The total is 6,947.3 seconds. The test rounds it up
	// to 115 minutes 48 seconds.
	immediateSendNeeds := 115*time.Minute + 48*time.Second
	// The claim check adds one RSK block (30 seconds) and one send watcher tick (1 minute).
	claimToSendDelay := 90 * time.Second
	// claimToSendDelay has two parts: one RSK block (30 seconds) and one send watcher tick
	// (60 seconds). The distance must be less than 30 seconds. Then the test fails if the claim check
	// leaves out the RSK block or the send watcher tick. The distance must also be more than the
	// rounding of immediateSendNeeds (0.7 seconds). Then correct code does not fail.
	distanceFromDelay := 10 * time.Second
	testCases := []struct {
		name     string
		extra    time.Duration
		expected pegout.ClaimOutcome
	}{
		{name: "less time than the claim to send delay", extra: claimToSendDelay - distanceFromDelay, expected: pegout.ClaimOutcomeDeclined},
		{name: "more time than the claim to send delay", extra: claimToSendDelay + distanceFromDelay, expected: pegout.ClaimOutcomeClaimed},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			f := newClaimFixtures()
			nearExpiry := claimEscrowQuote()
			nearExpiry.ExpireDate = uint32(claimRiskBlock.Timestamp.Add(immediateSendNeeds + testCase.extra).Unix())
			// The block deadline has passed, so only the time deadline counts.
			nearExpiry.ExpireBlock = uint32(claimRiskBlock.Number)
			if testCase.expected == pegout.ClaimOutcomeClaimed {
				f.expectSignedQuote(nearExpiry)
				f.expectCosts(entities.NewWei(1), entities.NewWei(1))
				f.expectClaimed()
			} else {
				f.expectSignedQuote(nearExpiry)
				f.expectCosts(entities.NewWei(1), entities.NewWei(1))
				f.expectNotClaimedYet()
				f.expectRefundRiskBlock(claimRiskBlock)
			}

			result, err := f.run()

			require.NoError(t, err)
			assert.Equal(t, testCase.expected, result)
			f.escrow.AssertExpectations(t)
		})
	}
}

func TestClaimPegOutUseCase_RetriesWhenRskBlockCannotBeRead(t *testing.T) {
	// Without the latest block there is no decision. Nothing is claimed or saved, and the error
	// lets the claim watcher try again later.
	f := newClaimFixtures()
	f.expectProfitable()
	f.expectNotClaimedYet()
	f.rskRpc.EXPECT().GetBlockByNumber(mock.Anything, (*big.Int)(nil)).Return(blockchain.BlockInfo{}, assert.AnError).Once()

	result, err := f.run()

	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, pegout.ClaimOutcomeSkipped, result)
}
