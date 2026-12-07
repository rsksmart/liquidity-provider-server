package pegin_test

import (
	"errors"
	"testing"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases/pegin"
	"github.com/rsksmart/liquidity-provider-server/test"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	claimBridgeConfirmations = uint64(100)
	claimSecondDepositTxID   = "1b0f3e5d7c9a2b4c6d8e0f1a3b5c7d9e2f4a6b8c0d1e3f5a7b9c1d3e5f7a9b2c"
	claimSecondPegInID       = "6d0d04a4f4f3d0ae4a6b5ae8b3a8d2fd04b3fd7d1d1c4b1e52f0bd8b8f2b1f20"
	claimSecondTxHash        = "0x2b4c6d8e0f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1d3e5f7a9b1c3d5e7f9a1b3c"
)

var claimFirstAttempt = time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)

func recheckDue() time.Time {
	return time.Now().UTC().Add(-claimMiningWait - time.Minute)
}

func storedClaim(state rootstock.PegInClaimState, txHash string, updatedAt time.Time) rootstock.PegInClaim {
	claim := expectedClaim(state, rootstock.PegInClaim{CreatedAt: claimFirstAttempt, UpdatedAt: updatedAt})
	claim.TxHash = txHash
	return claim
}

func (f *claimPegInFixtures) expectStoredClaim(claim rootstock.PegInClaim) {
	f.claims.EXPECT().Get(mock.Anything, claim.RskAddress, claim.DepositTxID).Return(&claim, nil).Once()
}

func (f *claimPegInFixtures) expectReceipt(txHash string, receipt blockchain.TransactionReceipt, err error) {
	f.rskRpc.EXPECT().FindTransactionReceipt(mock.Anything, txHash).Return(receipt, err).Once()
}

func (f *claimPegInFixtures) expectPendingCheck(pending bool, err error) {
	f.rskRpc.EXPECT().IsTransactionPending(mock.Anything, claimTxHash).Return(pending, err).Once()
}

func (f *claimPegInFixtures) expectDepositDepth(confirmations uint64) {
	f.btcRpc.On("GetTransactionInfo", claimDepositTxID).
		Return(blockchain.BitcoinTransactionInformation{Hash: claimDepositTxID, Confirmations: confirmations}, nil).Once()
	f.bridge.On("GetRequiredTxConfirmations").Return(claimBridgeConfirmations).Once()
}

func assertUpdatedClaim(t *testing.T, expected rootstock.PegInClaim, updated rootstock.PegInClaim) {
	t.Helper()
	assert.WithinDuration(t, time.Now(), updated.UpdatedAt, time.Minute)
	expected.UpdatedAt = updated.UpdatedAt
	assert.Equal(t, expected, updated)
}

func TestClaimPegInUseCase_Run_StoresASubmittingClaimWhoseReceiptHasTheEventAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimed(claimRskAddress, claimDepositTxID, claimTxHash, claimPegInID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	claimed := storedClaim(rootstock.PegInClaimClaimed, claimTxHash, time.Time{})
	claimed.CallSuccess = true
	assertUpdatedClaim(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_AsksTheContractWhenTheReceiptIsMissing(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, blockchain.TransactionReceipt{}, blockchain.ReceiptNotFoundError)
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimRaceLost(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimRaceLost, claimTxHash, time.Time{}), *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_AsksTheContractWhenTheReceiptHasNoClaimEvent(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, claimReceipt(), nil)
	f.expectEvent(blockchain.PegInRequestedEvent{}, assert.AnError)
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimReceiptWithoutEvent(claimRskAddress, claimDepositTxID, claimTxHash, assert.AnError))

	require.NoError(t, f.run())
	assert.True(t, logged())
	claimed := storedClaim(rootstock.PegInClaimClaimed, "", time.Time{})
	claimed.CallSuccess = true
	assertUpdatedClaim(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_AsksTheContractForASubmittingClaimWithoutAHash(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	record := claimRecord(claimClaimer, claimRequestBlock)
	record.Success = false
	f.expectClaimRecord(record, nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)

	require.NoError(t, f.run())
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimClaimed, "", time.Time{}), *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresAPegInSettledWithoutAClaimAsRaceLost(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	f.expectClaimRecord(claimRecord(claimClaimer, 0), nil)
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimSettledUnclaimed(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimRaceLost, "", time.Time{}), *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ClaimsAStuckDepositAgainWhenNobodyClaimedIt(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	f.expectClaimRecord(unclaimedRecord(), nil)
	retryable := f.expectUpdate(nil)
	f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations)
	f.expectConfirmationTier(claimDepositAmount())
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
	f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(claimRawTx, nil).Once()
	f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
	f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimFee(), nil).Once()
	f.expectSpvProof()
	f.expectDryRun(claimValue(), nil)
	f.expectFunding(claimValue(), claimRequiredBalance())
	added := f.expectAdd(nil)
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimUnclaimedOnChain(claimRskAddress, claimDepositTxID, ""))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimRetryableFailure, "", time.Time{}), *retryable)
	assert.Equal(t, rootstock.PegInClaimSubmitting, added.State)
	assert.Equal(t, claimFirstAttempt, added.CreatedAt)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_DoesNotSendAStuckClaimAgainWhenTheDryRunFails(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, blockchain.TransactionReceipt{}, blockchain.ReceiptNotFoundError)
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(false, nil)
	f.expectUpdate(nil)
	f.expectPreparedClaimSteps()
	f.expectDryRun(claimValue(), blockchain.ContractPausedError)

	require.NoError(t, f.run())
	f.assertExpectations(t)
}

func (f *claimPegInFixtures) expectPreparedClaimSteps() {
	f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations)
	f.expectConfirmationTier(claimDepositAmount())
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
	f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(claimRawTx, nil).Once()
	f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
	f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimFee(), nil).Once()
	f.expectSpvProof()
}

func TestClaimPegInUseCase_Run_LeavesAStuckClaimWhileItsTransactionIsPending(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, blockchain.TransactionReceipt{}, blockchain.ReceiptNotFoundError)
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(true, nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimTransactionPending(claimRskAddress, claimDepositTxID, claimTxHash))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsThePendingReadErrorOfAStuckClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, blockchain.TransactionReceipt{}, blockchain.ReceiptNotFoundError)
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(false, assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, pegin.PegInClaimRecheckError)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsTheReceiptReadErrorOfAStuckClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, blockchain.TransactionReceipt{}, assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, pegin.PegInClaimRecheckError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsTheContractReadErrorOfAStuckClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	f.expectClaimRecord(blockchain.PegInClaimRecord{}, assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, pegin.PegInClaimRecheckError)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsTheUpdateErrorOfAContractRecheck(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectUpdate(assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsTheUpdateErrorOfAReceiptRecheck(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_HandlesTheNextStuckClaimAfterOneWithoutAReceipt(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectReceipt(claimTxHash, blockchain.TransactionReceipt{}, blockchain.ReceiptNotFoundError)
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	first := f.expectUpdate(nil)
	second := storedClaim(rootstock.PegInClaimSubmitting, claimSecondTxHash, recheckDue())
	second.DepositTxID = claimSecondDepositTxID
	second.PegInID = claimSecondPegInID
	f.expectStoredClaim(second)
	secondReceipt := blockchain.TransactionReceipt{TransactionHash: claimSecondTxHash, BlockNumber: 124}
	f.expectReceipt(claimSecondTxHash, secondReceipt, nil)
	f.pegIn.EXPECT().PegInRequestedEvent(secondReceipt).Return(claimEvent(true, claimSecondPegInID), nil).Once()
	secondUpdate := f.expectUpdate(nil)

	require.NoError(t, f.run())
	require.NoError(t, f.runFor(claimRskAddress, claimSecondDepositTxID))
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimRaceLost, claimTxHash, time.Time{}), *first)
	claimed := second
	claimed.State = rootstock.PegInClaimClaimed
	claimed.CallSuccess = true
	assertUpdatedClaim(t, claimed, *secondUpdate)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_LeavesAClaimedClaimThatIsStillThisProviders(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	stored := storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue())
	stored.CallSuccess = true
	f.expectStoredClaim(stored)
	f.expectDepositDepth(claimBridgeConfirmations - 2)
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	logged := test.AssertLogContains(t, pegin.LogPegInClaimAlreadyStored(claimRskAddress, claimDepositTxID, rootstock.PegInClaimClaimed))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_RefreshesCallSuccessLostToUnreadableClaimEvent(t *testing.T) {
	f := newClaimPegInFixtures()
	stored := storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue())
	f.expectStoredClaim(stored)
	f.expectDepositDepth(claimBridgeConfirmations - 2)
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimCallSuccessRefreshed(claimRskAddress, claimDepositTxID, true))

	require.NoError(t, f.run())
	refreshed := stored
	refreshed.CallSuccess = true
	assertUpdatedClaim(t, refreshed, *updated)
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsUpdateErrorOfCallSuccessRefresh(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue()))
	f.expectDepositDepth(claimBridgeConfirmations - 2)
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectUpdate(assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_LeavesAClaimedClaimNearTheBridgeDepthToTheResolveWatcher(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue()))
	f.expectDepositDepth(claimBridgeConfirmations - 1)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimAlreadyStored(claimRskAddress, claimDepositTxID, rootstock.PegInClaimClaimed))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresAClaimedClaimAnotherProviderNowHoldsAsRaceLost(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue()))
	f.expectDepositDepth(claimBridgeConfirmations - 2)
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimNoLongerOnChain(claimRskAddress, claimDepositTxID, claimTxHash))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimRaceLost, claimTxHash, time.Time{}), *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ClaimsAgainADepositAReorgLeftUnclaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	stored := storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue())
	stored.CallSuccess = true
	f.expectStoredClaim(stored)
	f.expectDepositDepth(claimBridgeConfirmations - 2)
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(false, nil)
	retryable := f.expectUpdate(nil)
	f.expectPreparedClaimSteps()
	f.expectDryRun(claimValue(), nil)
	f.expectFunding(claimValue(), claimRequiredBalance())
	added := f.expectAdd(nil)
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	claimed := f.expectUpdate(nil)

	require.NoError(t, f.run())
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimRetryableFailure, "", time.Time{}), *retryable)
	assert.Equal(t, rootstock.PegInClaimSubmitting, added.State)
	assert.Equal(t, rootstock.PegInClaimClaimed, claimed.State)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_LeavesAReorgedClaimWhileItsTransactionIsPendingAgain(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue()))
	f.expectDepositDepth(claimBridgeConfirmations - 2)
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(true, nil)

	require.NoError(t, f.run())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsTheDepositReadErrorOfAClaimedRecheck(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue()))
	f.btcRpc.On("GetTransactionInfo", claimDepositTxID).Return(blockchain.BitcoinTransactionInformation{}, assert.AnError).Once()

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, pegin.PegInClaimRecheckError)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresItsOwnClaimFoundInTheDryRunAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectDryRun(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	added := f.expectAdd(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimFoundOnChain(claimRskAddress, claimDepositTxID, claimPegInID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *added)
	claimed.CallSuccess = true
	assert.Equal(t, claimed, *added)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresARetryableFailureWhenTheContractShowsNoClaimAfterTheDryRun(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectDryRun(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(unclaimedRecord(), nil)
	added := f.expectAdd(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimUnclaimedOnChain(claimRskAddress, claimDepositTxID, ""))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assert.Equal(t, expectedClaim(rootstock.PegInClaimRetryableFailure, *added), *added)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsTheContractReadErrorAfterTheDryRun(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectDryRun(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(blockchain.PegInClaimRecord{}, assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresItsOwnEarlierClaimAfterAMinedRevertAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	reverted := blockchain.TransactionReceipt{TransactionHash: claimTxHash}
	f.expectSend(reverted, errors.Join(blockchain.TxFailedError, blockchain.PegInAlreadyProcessedError))
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)

	require.NoError(t, f.run())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
	claimed.CallSuccess = true
	assert.Equal(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_KeepsAMinedRevertSubmittingWhenTheContractReadFails(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	reverted := blockchain.TransactionReceipt{TransactionHash: claimTxHash}
	sendErr := errors.Join(blockchain.TxFailedError, blockchain.PegInAlreadyProcessedError)
	f.expectSend(reverted, sendErr)
	f.expectClaimRecord(blockchain.PegInClaimRecord{}, assert.AnError)
	updated := f.expectUpdate(nil)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, blockchain.PegInAlreadyProcessedError)
	submitting := expectedClaim(rootstock.PegInClaimSubmitting, *updated)
	submitting.TxHash = claimTxHash
	assert.Equal(t, submitting, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsBothErrorsWhenAMinedRevertCannotBeStored(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	reverted := blockchain.TransactionReceipt{TransactionHash: claimTxHash}
	f.expectSend(reverted, errors.Join(blockchain.TxFailedError, blockchain.PegInAlreadyProcessedError))
	readErr := errors.New("claim read error")
	f.expectClaimRecord(blockchain.PegInClaimRecord{}, readErr)
	f.expectUpdate(assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, readErr)
	require.ErrorIs(t, err, assert.AnError)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresItsOwnClaimFoundInTheGasEstimateAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectDryRun(claimValue(), nil)
	f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(claimValue(), 0, nil), claimParams()).
		Return(uint64(0), blockchain.PegInAlreadyProcessedError).Once()
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	added := f.expectAdd(nil)

	require.NoError(t, f.run())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *added)
	claimed.CallSuccess = true
	assert.Equal(t, claimed, *added)
	f.assertExpectations(t)
}
