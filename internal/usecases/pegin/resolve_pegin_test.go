package pegin_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/alerts"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases/pegin"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/mocks"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	resolveTxHash                = "0x4b2d6f8a0c1e3a5b7d9f1b3d5f7a9c1e3b5d7f9a1c3e5b7d9f1a3c5e7b9d1f3a"
	resolveRegistrant            = "0x2A6F4b9eD52cb0D9C2eA1Fb3E6d8B61B43C0dB2e"
	resolveRequiredConfirmations = uint64(100)
	resolveBlockHeight           = int64(812345)
	claimTxBlock                 = uint64(4000)
	resolveAlertRecipient        = "operator@lps.test"
	previousResolveTxHash        = "0x9e7c5a3f1d0b8e6c4a2f0d8b6e4c2a0f8d6b4e2c0a8f6d4b2e0c8a6f4d2b0e8c"
	resolveMiningWait            = 5 * time.Minute
)

var resolvePartialMerkleTree = []byte{0x0a, 0x0b, 0x0c, 0x0d}

func resolveClaimerPayout() *entities.Wei { return entities.NewUWei(5000000000000000000) }

func resolveRegistrantFee() *entities.Wei { return entities.NewWei(100000000000000) }

func claimedPegIn() rootstock.PegInClaim {
	return rootstock.PegInClaim{
		RskAddress:  claimRskAddress,
		DepositTxID: claimDepositTxID,
		BtcAddress:  claimBtcAddress,
		PegInID:     claimPegInID,
		State:       rootstock.PegInClaimClaimed,
		TxHash:      claimTxHash,
		Amount:      claimDepositAmount(),
		Fee:         claimFee(),
		GasFee:      claimGasFee(),
		Value:       claimValue(),
		CallSuccess: true,
		CreatedAt:   time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC),
		UpdatedAt:   time.Date(2026, 11, 20, 10, 5, 0, 0, time.UTC),
	}
}

func claimWithState(state rootstock.PegInClaimState) rootstock.PegInClaim {
	claim := claimedPegIn()
	claim.State = state
	return claim
}

func resolvingPegIn(sentAgo time.Duration) rootstock.PegInClaim {
	claim := claimWithState(rootstock.PegInClaimResolving)
	claim.ResolveTxHash = previousResolveTxHash
	claim.UpdatedAt = time.Now().UTC().Add(-sentAgo)
	return claim
}

func resolveParams() blockchain.ResolvePegInParams {
	return blockchain.ResolvePegInParams{
		RskAddress:        claimRskAddress,
		BtcRawTx:          claimRawTx,
		PartialMerkleTree: resolvePartialMerkleTree,
		BlockHeight:       big.NewInt(resolveBlockHeight),
	}
}

func resolveReceipt() blockchain.TransactionReceipt {
	return blockchain.TransactionReceipt{TransactionHash: resolveTxHash, BlockNumber: 456}
}

func resolvedEvent(eventPegInID string) blockchain.PegInResolvedEvent {
	return blockchain.PegInResolvedEvent{
		TxHash:        resolveTxHash,
		PegInID:       eventPegInID,
		Claimer:       claimClaimer,
		Registrant:    resolveRegistrant,
		Released:      claimDepositAmount(),
		ClaimerPayout: resolveClaimerPayout(),
		RegistrantFee: resolveRegistrantFee(),
		UserPayout:    entities.NewWei(0),
	}
}

func resolvedEvents(event blockchain.PegInResolvedEvent) []blockchain.PegInResolvedEvent {
	return []blockchain.PegInResolvedEvent{event}
}

func expectedResolvedClaim(updated rootstock.PegInClaim) rootstock.PegInClaim {
	claim := claimWithState(rootstock.PegInClaimResolved)
	claim.ResolveTxHash = resolveTxHash
	claim.ClaimerPayout = resolveClaimerPayout()
	claim.RegistrantFee = resolveRegistrantFee()
	claim.UpdatedAt = updated.UpdatedAt
	return claim
}

func expectedClaimWithState(state rootstock.PegInClaimState, updated rootstock.PegInClaim) rootstock.PegInClaim {
	claim := claimWithState(state)
	claim.UpdatedAt = updated.UpdatedAt
	return claim
}

type resolvePegInFixtures struct {
	claims      *mocks.PegInClaimRepositoryMock
	pegIn       *mocks.PeginContractMock
	bridge      *mocks.BridgeMock
	btcRpc      *mocks.BtcRpcMock
	rskRpc      *mocks.RootstockRpcServerMock
	alertSender *mocks.AlertSenderMock
	walletMutex *sync.Mutex
	useCase     *pegin.ResolvePegInUseCase
}

func newResolvePegInFixtures() *resolvePegInFixtures {
	f := &resolvePegInFixtures{
		claims:      &mocks.PegInClaimRepositoryMock{},
		pegIn:       &mocks.PeginContractMock{},
		bridge:      &mocks.BridgeMock{},
		btcRpc:      &mocks.BtcRpcMock{},
		rskRpc:      &mocks.RootstockRpcServerMock{},
		alertSender: &mocks.AlertSenderMock{},
		walletMutex: &sync.Mutex{},
	}
	f.useCase = pegin.NewResolvePegInUseCase(
		f.claims,
		blockchain.RskContracts{PegIn: f.pegIn, Bridge: f.bridge},
		blockchain.Rpc{Btc: f.btcRpc, Rsk: f.rskRpc},
		f.walletMutex,
		f.alertSender,
		resolveAlertRecipient,
		resolveMiningWait,
	)
	return f
}

func (f *resolvePegInFixtures) run() error {
	return f.useCase.Run(context.Background(), claimedPegIn())
}

func (f *resolvePegInFixtures) assertExpectations(t *testing.T) {
	f.claims.AssertExpectations(t)
	f.pegIn.AssertExpectations(t)
	f.bridge.AssertExpectations(t)
	f.btcRpc.AssertExpectations(t)
	f.rskRpc.AssertExpectations(t)
	f.alertSender.AssertExpectations(t)
}

func (f *resolvePegInFixtures) expectDepositConfirmations(confirmations uint64) {
	f.btcRpc.On("GetTransactionInfo", claimDepositTxID).Return(blockchain.BitcoinTransactionInformation{
		Hash:          claimDepositTxID,
		Confirmations: confirmations,
		Outputs:       map[string][]*entities.Wei{claimBtcAddress: {claimDepositAmount()}},
	}, nil).Once()
}

func (f *resolvePegInFixtures) expectRequiredConfirmations() {
	f.bridge.On("GetRequiredTxConfirmations").Return(resolveRequiredConfirmations).Once()
}

func (f *resolvePegInFixtures) expectRawTransaction() {
	f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(claimRawTx, nil).Once()
}

func (f *resolvePegInFixtures) expectPartialMerkleTree() {
	f.btcRpc.On("GetPartialMerkleTree", claimDepositTxID).Return(resolvePartialMerkleTree, nil).Once()
}

func (f *resolvePegInFixtures) expectBlock() {
	f.btcRpc.On("GetTransactionBlockInfo", claimDepositTxID).
		Return(blockchain.BitcoinBlockInformation{Hash: claimBlockHash, Height: big.NewInt(resolveBlockHeight)}, nil).Once()
}

func (f *resolvePegInFixtures) expectResolveInputs() {
	f.expectDepositConfirmations(resolveRequiredConfirmations)
	f.expectRequiredConfirmations()
	f.expectRawTransaction()
	f.expectPartialMerkleTree()
	f.expectBlock()
}

func (f *resolvePegInFixtures) expectDryRun(err error) {
	f.pegIn.EXPECT().SimulateResolvePegIn(resolveParams()).Return(err).Once()
}

func (f *resolvePegInFixtures) expectPreparedResolve() {
	f.expectResolveInputs()
	f.expectDryRun(nil)
}

func (f *resolvePegInFixtures) expectSend(receipt blockchain.TransactionReceipt, err error) {
	f.pegIn.EXPECT().ResolvePegIn(resolveParams()).Return(receipt, err).Once()
}

func (f *resolvePegInFixtures) expectEvent(event blockchain.PegInResolvedEvent, err error) {
	f.pegIn.EXPECT().PegInResolvedEvent(resolveReceipt()).Return(event, err).Once()
}

func storedResolveReceipt() blockchain.TransactionReceipt {
	return blockchain.TransactionReceipt{TransactionHash: previousResolveTxHash, BlockNumber: 455}
}

func (f *resolvePegInFixtures) expectStoredResolveReceipt(receipt blockchain.TransactionReceipt, err error) {
	f.rskRpc.EXPECT().FindTransactionReceipt(mock.Anything, previousResolveTxHash).Return(receipt, err).Once()
}

func (f *resolvePegInFixtures) expectStoredResolvePending(pending bool, err error) {
	f.rskRpc.EXPECT().IsTransactionPending(mock.Anything, previousResolveTxHash).Return(pending, err).Once()
}

func (f *resolvePegInFixtures) expectStoredResolveGone() {
	f.expectStoredResolveReceipt(blockchain.TransactionReceipt{}, blockchain.ReceiptNotFoundError)
	f.expectStoredResolvePending(false, nil)
}

func (f *resolvePegInFixtures) expectClaimReceipt() {
	f.rskRpc.EXPECT().GetTransactionReceipt(mock.Anything, claimTxHash).Return(blockchain.TransactionReceipt{
		TransactionHash: claimTxHash,
		BlockNumber:     claimTxBlock,
		From:            strings.ToLower(claimClaimer),
	}, nil).Once()
}

func (f *resolvePegInFixtures) expectRskHeight(height uint64) {
	f.rskRpc.EXPECT().GetHeight(mock.Anything).Return(height, nil).Once()
}

func (f *resolvePegInFixtures) expectResolvedEvents(fromBlock, toBlock uint64, events []blockchain.PegInResolvedEvent) {
	f.pegIn.EXPECT().GetPegInResolvedEvents(mock.Anything, claimPegInID, fromBlock, toBlock).Return(events, nil).Once()
}

func (f *resolvePegInFixtures) expectSettlementSearch(events []blockchain.PegInResolvedEvent) {
	f.expectClaimReceipt()
	f.expectRskHeight(claimTxBlock + 10)
	f.expectResolvedEvents(claimTxBlock, claimTxBlock+10, events)
}

func (f *resolvePegInFixtures) expectFailureAlert(failure error, alertErr error) {
	body := fmt.Sprintf(pegin.PegInResolveFailedAlertBodyTemplate, claimDepositTxID, claimRskAddress, claimValue().ToRbtc().Text('f', -1), claimTxHash, failure)
	f.alertSender.On("SendAlert", mock.Anything, alerts.AlertSubjectPegInResolveFailed, body, []string{resolveAlertRecipient}).
		Return(alertErr).Once()
}

func (f *resolvePegInFixtures) expectUpdate(err error) *rootstock.PegInClaim {
	updated := &rootstock.PegInClaim{}
	f.claims.EXPECT().Update(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, claim rootstock.PegInClaim) error {
			*updated = claim
			return err
		}).Once()
	return updated
}

func assertClaimUpdatedNow(t *testing.T, updated rootstock.PegInClaim) {
	assert.WithinDuration(t, time.Now().UTC(), updated.UpdatedAt, time.Minute)
}

func TestResolvePegInUseCase_Run_ResolvesClaimAtBridgeDepth(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectPreparedResolve()
	resolving := f.expectUpdate(nil)
	f.expectSend(resolveReceipt(), nil)
	f.expectEvent(resolvedEvent(claimPegInID), nil)
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInResolved(claimRskAddress, claimDepositTxID, resolveTxHash, claimPegInID))

	require.NoError(t, f.run())
	assert.Equal(t, expectedClaimWithState(rootstock.PegInClaimResolving, *resolving), *resolving)
	assertClaimUpdatedNow(t, *resolving)
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	assertClaimUpdatedNow(t, *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_DoesNotSendWhenResolvingStateCannotBeStored(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectPreparedResolve()
	f.expectUpdate(assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ResolvePegInId))
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_RejectsClaimNeitherClaimedNorResolving(t *testing.T) {
	for _, state := range []rootstock.PegInClaimState{
		rootstock.PegInClaimSubmitting,
		rootstock.PegInClaimRaceLost,
		rootstock.PegInClaimRetryableFailure,
		rootstock.PegInClaimResolved,
		rootstock.PegInClaimResolveFailed,
	} {
		t.Run(string(state), func(t *testing.T) {
			f := newResolvePegInFixtures()

			err := f.useCase.Run(context.Background(), claimWithState(state))
			require.ErrorIs(t, err, pegin.PegInClaimNotResolvableError)
			require.ErrorContains(t, err, string(usecases.ResolvePegInId))
			require.ErrorContains(t, err, string(state))
			f.assertExpectations(t)
		})
	}
}

func TestResolvePegInUseCase_Run_WaitsForBridgeDepth(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newResolvePegInFixtures()
	f.expectDepositConfirmations(resolveRequiredConfirmations - 1)
	f.expectRequiredConfirmations()
	logged := test.AssertLogContains(t, pegin.LogPegInResolveWaitingForConfirmations(
		claimRskAddress, claimDepositTxID, resolveRequiredConfirmations-1, resolveRequiredConfirmations,
	))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_SkipsWhenDryRunReportsNotResolvableYet(t *testing.T) {
	for _, dryRunErr := range []error{blockchain.WaitingForBridgeError, blockchain.ContractPausedError} {
		t.Run(dryRunErr.Error(), func(t *testing.T) {
			log.SetLevel(log.DebugLevel)
			f := newResolvePegInFixtures()
			f.expectResolveInputs()
			f.expectDryRun(dryRunErr)
			logged := test.AssertLogContains(t, pegin.LogPegInResolveNotResolvable(claimRskAddress, claimDepositTxID, dryRunErr))

			require.NoError(t, f.run())
			assert.True(t, logged())
			f.assertExpectations(t)
		})
	}
}

func TestResolvePegInUseCase_Run_StoresSettlementWhenDryRunReportsAlreadyProcessed(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.PegInAlreadyProcessedError)
	f.expectSettlementSearch(resolvedEvents(resolvedEvent(claimPegInID)))
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInAlreadyResolved(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	assertClaimUpdatedNow(t, *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_StoresSettlementOfClaimRecoveredFromContract(t *testing.T) {
	recheck := newClaimPegInFixtures()
	recheck.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	recheck.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	recheck.expectProviderAddress()
	recheck.expectRequestTxHash(claimRequestTxHash, nil)
	recovered := recheck.expectUpdate(nil)
	require.NoError(t, recheck.run())

	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.PegInAlreadyProcessedError)
	f.rskRpc.EXPECT().GetTransactionReceipt(mock.Anything, claimRequestTxHash).Return(blockchain.TransactionReceipt{
		TransactionHash: claimRequestTxHash,
		BlockNumber:     claimRequestBlock,
		From:            strings.ToLower(claimClaimer),
	}, nil).Once()
	f.expectRskHeight(claimRequestBlock + 10)
	f.expectResolvedEvents(claimRequestBlock, claimRequestBlock+10, resolvedEvents(resolvedEvent(claimPegInID)))
	resolved := f.expectUpdate(nil)

	require.NoError(t, f.useCase.Run(context.Background(), *recovered))
	assert.Equal(t, rootstock.PegInClaimResolved, resolved.State)
	assert.Equal(t, claimRequestTxHash, resolved.TxHash)
	assert.Equal(t, resolveTxHash, resolved.ResolveTxHash)
	assert.Equal(t, resolveClaimerPayout(), resolved.ClaimerPayout)
	recheck.assertExpectations(t)
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_SearchesSettlementPageByPage(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.PegInAlreadyProcessedError)
	f.expectClaimReceipt()
	f.expectRskHeight(claimTxBlock + 2500)
	f.expectResolvedEvents(claimTxBlock, claimTxBlock+999, []blockchain.PegInResolvedEvent{})
	f.expectResolvedEvents(claimTxBlock+1000, claimTxBlock+1999, []blockchain.PegInResolvedEvent{})
	f.expectResolvedEvents(claimTxBlock+2000, claimTxBlock+2500, resolvedEvents(resolvedEvent(claimPegInID)))
	updated := f.expectUpdate(nil)

	require.NoError(t, f.run())
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_KeepsClaimWhenNoResolvedEventIsFound(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.PegInAlreadyProcessedError)
	f.expectClaimReceipt()
	f.expectRskHeight(claimTxBlock + 1000)
	f.expectResolvedEvents(claimTxBlock, claimTxBlock+999, []blockchain.PegInResolvedEvent{})
	f.expectResolvedEvents(claimTxBlock+1000, claimTxBlock+1000, []blockchain.PegInResolvedEvent{})

	err := f.run()
	require.ErrorIs(t, err, pegin.PegInResolvedEventNotFoundError)
	require.ErrorContains(t, err, string(usecases.ResolvePegInId))
	require.ErrorContains(t, err, fmt.Sprintf("pegInId %s since block %d", claimPegInID, claimTxBlock))
	require.NotErrorIs(t, err, usecases.NonRecoverableError)
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_KeepsClaimWhenResolvedEventHasOtherClaimer(t *testing.T) {
	const otherClaimer = "0x5555555555555555555555555555555555555555"
	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.PegInAlreadyProcessedError)
	event := resolvedEvent(claimPegInID)
	event.Claimer = otherClaimer
	f.expectSettlementSearch(resolvedEvents(event))

	err := f.run()
	require.ErrorIs(t, err, pegin.PegInResolvedForOtherClaimerError)
	require.ErrorContains(t, err, string(usecases.ResolvePegInId))
	require.ErrorContains(t, err, fmt.Sprintf("transaction %s pays %s, not %s", resolveTxHash, otherClaimer, strings.ToLower(claimClaimer)))
	require.NotErrorIs(t, err, usecases.NonRecoverableError)
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_KeepsClaimWhenSettlementSearchFails(t *testing.T) {
	cases := []struct {
		name   string
		expect func(f *resolvePegInFixtures)
	}{
		{
			name: "claim receipt read",
			expect: func(f *resolvePegInFixtures) {
				f.rskRpc.EXPECT().GetTransactionReceipt(mock.Anything, claimTxHash).Return(blockchain.TransactionReceipt{}, assert.AnError).Once()
			},
		},
		{
			name: "height read",
			expect: func(f *resolvePegInFixtures) {
				f.expectClaimReceipt()
				f.rskRpc.EXPECT().GetHeight(mock.Anything).Return(uint64(0), assert.AnError).Once()
			},
		},
		{
			name: "event read",
			expect: func(f *resolvePegInFixtures) {
				f.expectClaimReceipt()
				f.expectRskHeight(claimTxBlock + 1500)
				f.expectResolvedEvents(claimTxBlock, claimTxBlock+999, []blockchain.PegInResolvedEvent{})
				f.pegIn.EXPECT().GetPegInResolvedEvents(mock.Anything, claimPegInID, claimTxBlock+1000, claimTxBlock+1500).
					Return(nil, assert.AnError).Once()
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			f := newResolvePegInFixtures()
			f.expectResolveInputs()
			f.expectDryRun(blockchain.PegInAlreadyProcessedError)
			testCase.expect(f)

			err := f.run()
			require.ErrorIs(t, err, assert.AnError)
			require.ErrorContains(t, err, string(usecases.ResolvePegInId))
			require.ErrorContains(t, err, "settlement of deposit "+claimDepositTxID)
			require.NotErrorIs(t, err, usecases.NonRecoverableError)
			f.assertExpectations(t)
		})
	}
}

func TestResolvePegInUseCase_Run_MarksClaimFailedWhenDryRunReportsBridgeRejection(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.BridgeRejectedPegInError)
	updated := f.expectUpdate(nil)
	f.expectFailureAlert(blockchain.BridgeRejectedPegInError, nil)

	err := f.run()
	require.ErrorIs(t, err, blockchain.BridgeRejectedPegInError)
	require.ErrorIs(t, err, usecases.NonRecoverableError)
	require.ErrorContains(t, err, string(usecases.ResolvePegInId))
	assert.Equal(t, expectedClaimWithState(rootstock.PegInClaimResolveFailed, *updated), *updated)
	assertClaimUpdatedNow(t, *updated)
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_KeepsFailureWhenAlertCannotBeSent(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.BridgeRejectedPegInError)
	updated := f.expectUpdate(nil)
	f.expectFailureAlert(blockchain.BridgeRejectedPegInError, assert.AnError)
	logged := test.AssertLogContains(t, pegin.LogPegInResolveFailedAlertNotSent(claimDepositTxID, assert.AnError))

	err := f.run()
	require.ErrorIs(t, err, blockchain.BridgeRejectedPegInError)
	require.ErrorIs(t, err, usecases.NonRecoverableError)
	assert.Equal(t, expectedClaimWithState(rootstock.PegInClaimResolveFailed, *updated), *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_ReturnsUnexpectedDryRunError(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.expectDryRun(assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ResolvePegInId))
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_StoresSettlementWhenSendReportsAlreadyProcessed(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectPreparedResolve()
	f.expectUpdate(nil)
	f.expectSend(resolveReceipt(), errors.Join(blockchain.TxFailedError, blockchain.PegInAlreadyProcessedError))
	f.expectSettlementSearch(resolvedEvents(resolvedEvent(claimPegInID)))
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInAlreadyResolved(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_MarksClaimFailedWhenSendReportsBridgeRejection(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectPreparedResolve()
	f.expectUpdate(nil)
	sendErr := errors.Join(blockchain.TxFailedError, blockchain.BridgeRejectedPegInError)
	f.expectSend(resolveReceipt(), sendErr)
	updated := f.expectUpdate(nil)
	f.expectFailureAlert(sendErr, nil)

	err := f.run()
	require.ErrorIs(t, err, blockchain.TxFailedError)
	require.ErrorIs(t, err, blockchain.BridgeRejectedPegInError)
	require.ErrorIs(t, err, usecases.NonRecoverableError)
	assert.Equal(t, expectedClaimWithState(rootstock.PegInClaimResolveFailed, *updated), *updated)
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_KeepsClaimResolvingWhenSendDoesNotSettleIt(t *testing.T) {
	cases := []struct {
		name       string
		claim      rootstock.PegInClaim
		before     func(*resolvePegInFixtures)
		receipt    blockchain.TransactionReceipt
		sendErr    error
		storedHash string
	}{
		{name: "claimed, not broadcast", claim: claimedPegIn(), receipt: blockchain.TransactionReceipt{}, sendErr: assert.AnError, storedHash: ""},
		{name: "claimed, unknown outcome", claim: claimedPegIn(), receipt: blockchain.TransactionReceipt{TransactionHash: resolveTxHash}, sendErr: assert.AnError, storedHash: resolveTxHash},
		{name: "claimed, send reports bridge not ready", claim: claimedPegIn(), receipt: resolveReceipt(), sendErr: errors.Join(blockchain.TxFailedError, blockchain.WaitingForBridgeError), storedHash: resolveTxHash},
		{name: "claimed, send reports contract paused", claim: claimedPegIn(), receipt: resolveReceipt(), sendErr: errors.Join(blockchain.TxFailedError, blockchain.ContractPausedError), storedHash: resolveTxHash},
		{name: "resolving, not broadcast", claim: resolvingPegIn(resolveMiningWait + time.Minute), before: (*resolvePegInFixtures).expectStoredResolveGone, receipt: blockchain.TransactionReceipt{}, sendErr: assert.AnError, storedHash: previousResolveTxHash},
		{name: "resolving, unknown outcome", claim: resolvingPegIn(resolveMiningWait + time.Minute), before: (*resolvePegInFixtures).expectStoredResolveGone, receipt: blockchain.TransactionReceipt{TransactionHash: resolveTxHash}, sendErr: assert.AnError, storedHash: resolveTxHash},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			f := newResolvePegInFixtures()
			if testCase.before != nil {
				testCase.before(f)
			}
			f.expectPreparedResolve()
			f.expectUpdate(nil)
			f.expectSend(testCase.receipt, testCase.sendErr)
			updated := f.expectUpdate(nil)

			err := f.useCase.Run(context.Background(), testCase.claim)
			require.ErrorIs(t, err, testCase.sendErr)
			require.ErrorContains(t, err, string(usecases.ResolvePegInId))
			require.NotErrorIs(t, err, usecases.NonRecoverableError)
			expected := expectedClaimWithState(rootstock.PegInClaimResolving, *updated)
			expected.ResolveTxHash = testCase.storedHash
			assert.Equal(t, expected, *updated)
			assertClaimUpdatedNow(t, *updated)
			f.assertExpectations(t)
		})
	}
}

func logMessages(entries []test.LogEntry) []string {
	messages := make([]string, 0, len(entries))
	for _, entry := range entries {
		messages = append(messages, entry.Message())
	}
	return messages
}

func assertNoLastResolveTransaction(t *testing.T, messages []string) {
	t.Helper()
	for _, message := range messages {
		assert.NotContains(t, message, "last resolve transaction")
	}
}

func TestResolvePegInUseCase_Run_SkipsResolvingClaimInsideMiningWait(t *testing.T) {
	t.Run("with a stored hash", func(t *testing.T) {
		log.SetLevel(log.DebugLevel)
		f := newResolvePegInFixtures()
		entries := test.CaptureStructuredLogs(t)

		require.NoError(t, f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait-time.Minute)))
		assert.Contains(t, logMessages(entries()), pegin.LogPegInResolvePending(claimRskAddress, claimDepositTxID, previousResolveTxHash))
		f.assertExpectations(t)
	})
	t.Run("without a stored hash", func(t *testing.T) {
		log.SetLevel(log.DebugLevel)
		f := newResolvePegInFixtures()
		claim := resolvingPegIn(resolveMiningWait - time.Minute)
		claim.ResolveTxHash = ""
		entries := test.CaptureStructuredLogs(t)

		require.NoError(t, f.useCase.Run(context.Background(), claim))
		messages := logMessages(entries())
		assert.Contains(t, messages, pegin.LogPegInResolvePending(claimRskAddress, claimDepositTxID, ""))
		assertNoLastResolveTransaction(t, messages)
		f.assertExpectations(t)
	})
}

func TestResolvePegInUseCase_Run_StoresSettlementWhenResolvingClaimWasSettledMeanwhile(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectStoredResolveGone()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.PegInAlreadyProcessedError)
	f.expectSettlementSearch(resolvedEvents(resolvedEvent(claimPegInID)))
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInAlreadyResolved(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait+time.Minute)))
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	assertClaimUpdatedNow(t, *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_SkipsResolvingClaimWhenDryRunReportsNotResolvableYet(t *testing.T) {
	for _, dryRunErr := range []error{blockchain.WaitingForBridgeError, blockchain.ContractPausedError} {
		t.Run(dryRunErr.Error(), func(t *testing.T) {
			log.SetLevel(log.DebugLevel)
			f := newResolvePegInFixtures()
			f.expectStoredResolveGone()
			f.expectResolveInputs()
			f.expectDryRun(dryRunErr)
			logged := test.AssertLogContains(t, pegin.LogPegInResolveNotResolvable(claimRskAddress, claimDepositTxID, dryRunErr))

			require.NoError(t, f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait+time.Minute)))
			assert.True(t, logged())
			f.assertExpectations(t)
		})
	}
}

func TestResolvePegInUseCase_Run_MarksResolvingClaimFailedWhenDryRunRejectsIt(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectStoredResolveGone()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.BridgeRejectedPegInError)
	updated := f.expectUpdate(nil)
	f.expectFailureAlert(blockchain.BridgeRejectedPegInError, nil)

	err := f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait+time.Minute))
	require.ErrorIs(t, err, blockchain.BridgeRejectedPegInError)
	require.ErrorIs(t, err, usecases.NonRecoverableError)
	failed := expectedClaimWithState(rootstock.PegInClaimResolveFailed, *updated)
	failed.ResolveTxHash = previousResolveTxHash
	assert.Equal(t, failed, *updated)
	assertClaimUpdatedNow(t, *updated)
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_ResendsResolveNotMinedInWait(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectStoredResolveGone()
	f.expectPreparedResolve()
	resolving := f.expectUpdate(nil)
	f.expectSend(resolveReceipt(), nil)
	f.expectEvent(resolvedEvent(claimPegInID), nil)
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInResolveResent(claimRskAddress, claimDepositTxID, previousResolveTxHash))

	require.NoError(t, f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait+time.Minute)))
	expectedResolving := expectedClaimWithState(rootstock.PegInClaimResolving, *resolving)
	expectedResolving.ResolveTxHash = previousResolveTxHash
	assert.Equal(t, expectedResolving, *resolving)
	assertClaimUpdatedNow(t, *resolving)
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_StoresResolvingClaimSettledByItsMinedResolve(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectStoredResolveReceipt(storedResolveReceipt(), nil)
	f.pegIn.EXPECT().PegInResolvedEvent(storedResolveReceipt()).Return(resolvedEvent(claimPegInID), nil).Once()
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInResolved(claimRskAddress, claimDepositTxID, previousResolveTxHash, claimPegInID))

	require.NoError(t, f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait+time.Minute)))
	resolved := expectedResolvedClaim(*updated)
	resolved.ResolveTxHash = previousResolveTxHash
	assert.Equal(t, resolved, *updated)
	assertClaimUpdatedNow(t, *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_SkipsResolvingClaimWhileItsResolveIsPending(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectStoredResolveReceipt(blockchain.TransactionReceipt{}, blockchain.ReceiptNotFoundError)
	f.expectStoredResolvePending(true, nil)
	logged := test.AssertLogContains(t, pegin.LogPegInResolveTransactionPending(claimRskAddress, claimDepositTxID, previousResolveTxHash))

	require.NoError(t, f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait+time.Minute)))
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_ChecksChainWhenStoredResolveHasNoEvent(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newResolvePegInFixtures()
	f.expectStoredResolveReceipt(storedResolveReceipt(), nil)
	f.pegIn.EXPECT().PegInResolvedEvent(storedResolveReceipt()).Return(blockchain.PegInResolvedEvent{}, assert.AnError).Once()
	f.expectResolveInputs()
	f.expectDryRun(blockchain.PegInAlreadyProcessedError)
	f.expectSettlementSearch(resolvedEvents(resolvedEvent(claimPegInID)))
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInResolveReceiptWithoutEvent(claimRskAddress, claimDepositTxID, previousResolveTxHash, assert.AnError))

	require.NoError(t, f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait+time.Minute)))
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	assertClaimUpdatedNow(t, *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_KeepsResolvingClaimWhenStoredResolveCannotBeRead(t *testing.T) {
	cases := []struct {
		name   string
		expect func(f *resolvePegInFixtures)
	}{
		{
			name: "receipt read",
			expect: func(f *resolvePegInFixtures) {
				f.expectStoredResolveReceipt(blockchain.TransactionReceipt{}, assert.AnError)
			},
		},
		{
			name: "pending read",
			expect: func(f *resolvePegInFixtures) {
				f.expectStoredResolveReceipt(blockchain.TransactionReceipt{}, blockchain.ReceiptNotFoundError)
				f.expectStoredResolvePending(false, assert.AnError)
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			f := newResolvePegInFixtures()
			testCase.expect(f)

			err := f.useCase.Run(context.Background(), resolvingPegIn(resolveMiningWait+time.Minute))
			require.ErrorIs(t, err, assert.AnError)
			require.ErrorContains(t, err, string(usecases.ResolvePegInId))
			require.ErrorContains(t, err, "resolve transaction of deposit "+claimDepositTxID)
			f.assertExpectations(t)
		})
	}
}

func TestResolvePegInUseCase_Run_ResendsResolvingClaimWithoutStoredHash(t *testing.T) {
	f := newResolvePegInFixtures()
	claim := resolvingPegIn(resolveMiningWait + time.Minute)
	claim.ResolveTxHash = ""
	f.expectPreparedResolve()
	f.expectUpdate(nil)
	f.expectSend(resolveReceipt(), nil)
	f.expectEvent(resolvedEvent(claimPegInID), nil)
	updated := f.expectUpdate(nil)
	entries := test.CaptureStructuredLogs(t)

	require.NoError(t, f.useCase.Run(context.Background(), claim))
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	assertClaimUpdatedNow(t, *updated)
	messages := logMessages(entries())
	assert.Contains(t, messages, pegin.LogPegInResolveResent(claimRskAddress, claimDepositTxID, ""))
	assertNoLastResolveTransaction(t, messages)
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_StoresResolvedClaimWithUnreadableEvent(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectPreparedResolve()
	f.expectUpdate(nil)
	f.expectSend(resolveReceipt(), nil)
	f.expectEvent(blockchain.PegInResolvedEvent{}, assert.AnError)
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInResolveEventUnreadable(claimDepositTxID, resolveTxHash, assert.AnError))

	require.NoError(t, f.run())
	resolved := expectedClaimWithState(rootstock.PegInClaimResolved, *updated)
	resolved.ResolveTxHash = resolveTxHash
	assert.Equal(t, resolved, *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_KeepsLocalPegInIdWhenEventDiffers(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectPreparedResolve()
	f.expectUpdate(nil)
	const eventPegInID = "00000000000000000000000000000000000000000000000000000000000000bb"
	f.expectSend(resolveReceipt(), nil)
	f.expectEvent(resolvedEvent(eventPegInID), nil)
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInResolveIdMismatch(claimDepositTxID, claimPegInID, eventPegInID))

	require.NoError(t, f.run())
	assert.Equal(t, expectedResolvedClaim(*updated), *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestResolvePegInUseCase_Run_HoldsWalletMutexOnlyForSend(t *testing.T) {
	f := newResolvePegInFixtures()
	f.expectResolveInputs()
	f.pegIn.EXPECT().SimulateResolvePegIn(resolveParams()).RunAndReturn(func(blockchain.ResolvePegInParams) error {
		assertMutexFree(t, f.walletMutex, "the dry run runs without the wallet mutex")
		return nil
	}).Once()
	f.pegIn.EXPECT().ResolvePegIn(resolveParams()).
		RunAndReturn(func(blockchain.ResolvePegInParams) (blockchain.TransactionReceipt, error) {
			assertMutexHeld(t, f.walletMutex, "the send runs under the wallet mutex")
			return resolveReceipt(), nil
		}).Once()
	f.expectEvent(resolvedEvent(claimPegInID), nil)
	f.claims.EXPECT().Update(mock.Anything, mock.Anything).RunAndReturn(func(context.Context, rootstock.PegInClaim) error {
		assertMutexFree(t, f.walletMutex, "the claim updates run without the wallet mutex")
		return nil
	}).Twice()

	require.NoError(t, f.run())
	f.assertExpectations(t)
}

func assertMutexFree(t *testing.T, mutex *sync.Mutex, message string) {
	acquired := mutex.TryLock()
	if acquired {
		mutex.Unlock()
	}
	assert.True(t, acquired, message)
}

func TestResolvePegInUseCase_Run_StoresResultAfterCallerContextEnds(t *testing.T) {
	f := newResolvePegInFixtures()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.expectPreparedResolve()
	f.expectUpdate(nil)
	f.pegIn.EXPECT().ResolvePegIn(resolveParams()).
		RunAndReturn(func(blockchain.ResolvePegInParams) (blockchain.TransactionReceipt, error) {
			cancel()
			return resolveReceipt(), nil
		}).Once()
	f.expectEvent(resolvedEvent(claimPegInID), nil)
	f.claims.EXPECT().Update(mock.Anything, mock.Anything).
		RunAndReturn(func(updateCtx context.Context, claim rootstock.PegInClaim) error {
			require.NoError(t, updateCtx.Err())
			assert.Equal(t, rootstock.PegInClaimResolved, claim.State)
			return nil
		}).Once()

	require.NoError(t, f.useCase.Run(ctx, claimedPegIn()))
	f.assertExpectations(t)
}

type resolveUpdateErrorCase struct {
	name   string
	claim  rootstock.PegInClaim
	expect func(f *resolvePegInFixtures)
}

func resolveUpdateErrorCases() []resolveUpdateErrorCase {
	return []resolveUpdateErrorCase{
		{
			name:  "after the stored resolve is found mined",
			claim: resolvingPegIn(resolveMiningWait + time.Minute),
			expect: func(f *resolvePegInFixtures) {
				f.expectStoredResolveReceipt(storedResolveReceipt(), nil)
				f.pegIn.EXPECT().PegInResolvedEvent(storedResolveReceipt()).Return(resolvedEvent(claimPegInID), nil).Once()
			},
		},
		{
			name:  "after a resolve",
			claim: claimedPegIn(),
			expect: func(f *resolvePegInFixtures) {
				f.expectPreparedResolve()
				f.expectUpdate(nil)
				f.expectSend(resolveReceipt(), nil)
				f.expectEvent(resolvedEvent(claimPegInID), nil)
			},
		},
		{
			name:  "after a send with an unknown outcome",
			claim: claimedPegIn(),
			expect: func(f *resolvePegInFixtures) {
				f.expectPreparedResolve()
				f.expectUpdate(nil)
				f.expectSend(resolveReceipt(), blockchain.TxFailedError)
			},
		},
		{
			name:  "after a dry run that finds the peg-in resolved",
			claim: claimedPegIn(),
			expect: func(f *resolvePegInFixtures) {
				f.expectResolveInputs()
				f.expectDryRun(blockchain.PegInAlreadyProcessedError)
				f.expectSettlementSearch(resolvedEvents(resolvedEvent(claimPegInID)))
			},
		},
		{
			name:  "after a dry run that finds the peg-in rejected",
			claim: claimedPegIn(),
			expect: func(f *resolvePegInFixtures) {
				f.expectResolveInputs()
				f.expectDryRun(blockchain.BridgeRejectedPegInError)
			},
		},
	}
}

func TestResolvePegInUseCase_Run_ReturnsUpdateError(t *testing.T) {
	for _, testCase := range resolveUpdateErrorCases() {
		t.Run(testCase.name, func(t *testing.T) {
			f := newResolvePegInFixtures()
			testCase.expect(f)
			f.expectUpdate(assert.AnError)

			err := f.useCase.Run(context.Background(), testCase.claim)
			require.ErrorIs(t, err, assert.AnError)
			require.ErrorContains(t, err, string(usecases.ResolvePegInId))
			require.NotErrorIs(t, err, usecases.NonRecoverableError)
			f.assertExpectations(t)
		})
	}
}

func TestResolvePegInUseCase_Run_ReturnsErrorOfEachStep(t *testing.T) {
	steps := []struct {
		name    string
		succeed func(f *resolvePegInFixtures)
		fail    func(f *resolvePegInFixtures)
	}{
		{
			name: "deposit read",
			succeed: func(f *resolvePegInFixtures) {
				f.expectDepositConfirmations(resolveRequiredConfirmations)
				f.expectRequiredConfirmations()
			},
			fail: func(f *resolvePegInFixtures) {
				f.btcRpc.On("GetTransactionInfo", claimDepositTxID).Return(blockchain.BitcoinTransactionInformation{}, assert.AnError).Once()
			},
		},
		{
			name:    "raw transaction read",
			succeed: (*resolvePegInFixtures).expectRawTransaction,
			fail: func(f *resolvePegInFixtures) {
				f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(nil, assert.AnError).Once()
			},
		},
		{
			name:    "partial merkle tree read",
			succeed: (*resolvePegInFixtures).expectPartialMerkleTree,
			fail: func(f *resolvePegInFixtures) {
				f.btcRpc.On("GetPartialMerkleTree", claimDepositTxID).Return([]byte(nil), assert.AnError).Once()
			},
		},
		{
			name:    "block read",
			succeed: (*resolvePegInFixtures).expectBlock,
			fail: func(f *resolvePegInFixtures) {
				f.btcRpc.On("GetTransactionBlockInfo", claimDepositTxID).Return(blockchain.BitcoinBlockInformation{}, assert.AnError).Once()
			},
		},
	}
	for i, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			f := newResolvePegInFixtures()
			for _, previous := range steps[:i] {
				previous.succeed(f)
			}
			step.fail(f)

			err := f.run()
			require.ErrorIs(t, err, assert.AnError)
			require.ErrorContains(t, err, string(usecases.ResolvePegInId))
			f.assertExpectations(t)
		})
	}
}
