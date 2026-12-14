package pegin_test

import (
	"errors"
	"testing"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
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
	claimRequestTxHash       = "0x3e5f7a9b1c3d5e7f9a1b3c5d7e9f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1d3e5f"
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

func (f *claimPegInFixtures) expectRequestTxHash(txHash string, err error) {
	f.pegIn.EXPECT().GetPegInRequestTxHash(mock.Anything, claimPegInID, claimClaimer, claimRequestBlock).Return(txHash, err).Once()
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

func unclaimedOnChain() rootstock.PegInClaim {
	claim := storedClaim(rootstock.PegInClaimRetryableFailure, "", time.Time{})
	claim.GasFee = entities.NewWei(0)
	claim.Value = claimProbeValue()
	return claim
}

func TestClaimPegInUseCase_Run_StoresOnChainGasFeeOfRecoveredClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	record := claimRecord(claimOtherProvider, claimRequestBlock)
	record.GasFeeAtClaim = entities.NewWei(120000000000000)
	f.expectClaimRecord(record, nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)

	require.NoError(t, f.run())
	raceLost := storedClaim(rootstock.PegInClaimRaceLost, claimTxHash, time.Time{})
	raceLost.GasFee = entities.NewWei(120000000000000)
	raceLost.Value = entities.NewUWei(4948880000000000000)
	assertUpdatedClaim(t, raceLost, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresOwnSubmittingClaimAsClaimedWithRequestTxHash(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectRequestTxHash(claimRequestTxHash, nil)
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimFoundOnChain(claimRskAddress, claimDepositTxID, claimRequestTxHash, claimPegInID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	claimed := storedClaim(rootstock.PegInClaimClaimed, claimRequestTxHash, time.Time{})
	claimed.CallSuccess = true
	assertUpdatedClaim(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresSubmittingClaimAnotherProviderHoldsAsRaceLost(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimRaceLost(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimRaceLost, claimTxHash, time.Time{}), *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresOwnSubmittingClaimWithoutHashAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	record := claimRecord(claimClaimer, claimRequestBlock)
	record.Success = false
	f.expectClaimRecord(record, nil)
	f.expectProviderAddress()
	f.expectRequestTxHash(claimRequestTxHash, nil)
	updated := f.expectUpdate(nil)

	require.NoError(t, f.run())
	assertUpdatedClaim(t, storedClaim(rootstock.PegInClaimClaimed, claimRequestTxHash, time.Time{}), *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresPegInSettledWithoutClaimAsRaceLost(t *testing.T) {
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

func TestClaimPegInUseCase_Run_ClaimsStuckDepositAgainWhenNobodyClaimedIt(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	f.expectClaimRecord(unclaimedRecord(), nil)
	retryable := f.expectUpdate(nil)
	f.expectPreparedClaimSteps()
	f.expectFronting(claimValue(), nil)
	f.expectFunding(claimValue(), claimRequiredBalance())
	f.expectRepricing(claimValue(), claimRequiredBalance())
	added := f.expectAdd(nil)
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimUnclaimedOnChain(claimRskAddress, claimDepositTxID, ""))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assertUpdatedClaim(t, unclaimedOnChain(), *retryable)
	assert.Equal(t, rootstock.PegInClaimSubmitting, added.State)
	assert.Equal(t, claimFirstAttempt, added.CreatedAt)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_DoesNotSendStuckClaimAgainWhileContractIsPaused(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(false, nil)
	retryable := f.expectUpdate(nil)
	f.expectPreparedClaimSteps()
	f.expectFronting(claimValue(), blockchain.ContractPausedError)

	require.NoError(t, f.run())
	assertUpdatedClaim(t, unclaimedOnChain(), *retryable)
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
	f.expectGasPrice()
}

func TestClaimPegInUseCase_Run_LeavesStuckClaimWhileItsTransactionIsPending(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(true, nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimTransactionPending(claimRskAddress, claimDepositTxID, claimTxHash))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsPendingReadErrorOfStuckClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(false, assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, pegin.PegInClaimRecheckError)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsRequestTxHashReadErrorOfStuckClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, claimTxHash, recheckDue()))
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectRequestTxHash("", assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, pegin.PegInClaimRecheckError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsContractReadErrorOfStuckClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimSubmitting, "", recheckDue()))
	f.expectClaimRecord(blockchain.PegInClaimRecord{}, assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, pegin.PegInClaimRecheckError)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsUpdateErrorOfContractRecheck(t *testing.T) {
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

func TestClaimPegInUseCase_Run_LeavesClaimedClaimThatIsStillThisProviders(t *testing.T) {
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

func TestClaimPegInUseCase_Run_LeavesClaimedClaimNearBridgeDepthToResolveWatcher(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue()))
	f.expectDepositDepth(claimBridgeConfirmations - 1)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimAlreadyStored(claimRskAddress, claimDepositTxID, rootstock.PegInClaimClaimed))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresClaimedClaimAnotherProviderNowHoldsAsRaceLost(t *testing.T) {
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

func TestClaimPegInUseCase_Run_ClaimsAgainDepositReorgLeftUnclaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	stored := storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue())
	stored.CallSuccess = true
	f.expectStoredClaim(stored)
	f.expectDepositDepth(claimBridgeConfirmations - 2)
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(false, nil)
	retryable := f.expectUpdate(nil)
	f.expectPreparedClaimSteps()
	f.expectFronting(claimValue(), nil)
	f.expectFunding(claimValue(), claimRequiredBalance())
	f.expectRepricing(claimValue(), claimRequiredBalance())
	added := f.expectAdd(nil)
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	claimed := f.expectUpdate(nil)

	require.NoError(t, f.run())
	assertUpdatedClaim(t, unclaimedOnChain(), *retryable)
	assert.Equal(t, rootstock.PegInClaimSubmitting, added.State)
	assert.Equal(t, rootstock.PegInClaimClaimed, claimed.State)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_LeavesReorgedClaimWhileItsTransactionIsPending(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue()))
	f.expectDepositDepth(claimBridgeConfirmations - 2)
	f.expectClaimRecord(unclaimedRecord(), nil)
	f.expectPendingCheck(true, nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimTransactionPending(claimRskAddress, claimDepositTxID, claimTxHash))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsDepositReadErrorOfClaimedRecheck(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectStoredClaim(storedClaim(rootstock.PegInClaimClaimed, claimTxHash, recheckDue()))
	f.btcRpc.On("GetTransactionInfo", claimDepositTxID).Return(blockchain.BitcoinTransactionInformation{}, assert.AnError).Once()

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, pegin.PegInClaimRecheckError)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresItsOwnClaimFoundInDryRunAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectRequestTxHash(claimRequestTxHash, nil)
	added := f.expectAdd(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimFoundOnChain(claimRskAddress, claimDepositTxID, claimRequestTxHash, claimPegInID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *added)
	claimed.CallSuccess = true
	claimed.TxHash = claimRequestTxHash
	assert.Equal(t, claimed, *added)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsRequestTxHashReadErrorAfterDryRun(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectRequestTxHash("", assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresRetryableFailureWhenContractShowsNoClaimAfterDryRun(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(unclaimedRecord(), nil)
	added := f.expectAdd(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimUnclaimedOnChain(claimRskAddress, claimDepositTxID, ""))

	require.NoError(t, f.run())
	assert.True(t, logged())
	retryable := expectedClaim(rootstock.PegInClaimRetryableFailure, *added)
	retryable.GasFee = entities.NewWei(0)
	retryable.Value = claimProbeValue()
	assert.Equal(t, retryable, *added)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsContractReadErrorAfterDryRun(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(blockchain.PegInClaimRecord{}, assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresItsOwnEarlierClaimAfterMinedRevertAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	reverted := blockchain.TransactionReceipt{TransactionHash: claimTxHash}
	f.expectSend(reverted, errors.Join(blockchain.TxFailedError, blockchain.PegInAlreadyProcessedError))
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectRequestTxHash(claimRequestTxHash, nil)
	updated := f.expectUpdate(nil)

	require.NoError(t, f.run())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
	claimed.CallSuccess = true
	claimed.TxHash = claimRequestTxHash
	assert.Equal(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_KeepsMinedRevertSubmittingWhenContractReadFails(t *testing.T) {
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

func TestClaimPegInUseCase_Run_ReturnsBothErrorsWhenMinedRevertCannotBeStored(t *testing.T) {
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

func TestClaimPegInUseCase_Run_StoresItsOwnClaimFoundInGasEstimateAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), nil)
	f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(claimValue(), 0, claimGasPrice()), claimParams()).
		Return(uint64(0), blockchain.PegInAlreadyProcessedError).Once()
	f.expectClaimRecord(claimRecord(claimClaimer, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectRequestTxHash(claimRequestTxHash, nil)
	added := f.expectAdd(nil)

	require.NoError(t, f.run())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *added)
	claimed.CallSuccess = true
	claimed.TxHash = claimRequestTxHash
	assert.Equal(t, claimed, *added)
	f.assertExpectations(t)
}
