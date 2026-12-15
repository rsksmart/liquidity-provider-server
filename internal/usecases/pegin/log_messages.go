package pegin

import (
	"cmp"
	"fmt"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"
)

func LogPegInClaimWaitingRecheck(rskAddress, depositTxID string, retryInterval time.Duration) string {
	return fmt.Sprintf("Skipping PegIn deposit %s for %s: it couldn't be claimed at a check less than %v ago", depositTxID, rskAddress, retryInterval)
}

func LogPegInClaimAlreadyStored(rskAddress, depositTxID string, state rootstock.PegInClaimState) string {
	return fmt.Sprintf("PegIn claim of deposit %s for %s is already %s", depositTxID, rskAddress, state)
}

func LogPegInClaimWaitingForConfirmations(rskAddress, depositTxID string, confirmations, required uint64) string {
	return fmt.Sprintf("PegIn deposit %s for %s has %d of %d confirmations", depositTxID, rskAddress, confirmations, required)
}

func LogPegInClaimHardPaused(rskAddress, depositTxID string) string {
	return fmt.Sprintf("Skipping the claim of PegIn deposit %s for %s: the PegIn contract is hard paused", depositTxID, rskAddress)
}

func LogPegInClaimBelowMinimum(rskAddress, depositTxID string, amount, minimum *entities.Wei) string {
	return fmt.Sprintf("PegIn deposit %s for %s of %v wei is below the minimum of %v wei", depositTxID, rskAddress, amount, minimum)
}

func LogPegInClaimFeeAboveAmount(rskAddress, depositTxID string, amount, fee *entities.Wei) string {
	return fmt.Sprintf("PegIn deposit %s for %s of %v wei does not cover the fee of %v wei", depositTxID, rskAddress, amount, fee)
}

func LogPegInClaimGasPriceCapped(suggested, capped *entities.Wei) string {
	return fmt.Sprintf("PegIn claim gas price of %v wei lowered to %v wei to stay under the PegIn contract gas price cap", suggested, capped)
}

func LogPegInClaimGasFeeTooHigh(rskAddress, depositTxID string, gasPrice *entities.Wei) string {
	return fmt.Sprintf("PegIn deposit %s for %s can't be claimed: at a gas price of %v wei its gas fee is above the amount left after the fee; check the PegIn configuration", depositTxID, rskAddress, gasPrice)
}

func LogPegInClaimRejectedDeposit(rskAddress, depositTxID string, reason error) string {
	return fmt.Sprintf("PegIn deposit %s for %s can't be claimed, the PegIn contract rejects it: %v", depositTxID, rskAddress, reason)
}

func LogPegInClaimNothingToFront(rskAddress, depositTxID string) string {
	return fmt.Sprintf("Skipping the claim of PegIn deposit %s for %s: the PegIn contract leaves nothing to front after the fee and the gas fee", depositTxID, rskAddress)
}

func LogPegInClaimNotClaimable(rskAddress, depositTxID string, reason error) string {
	return fmt.Sprintf("PegIn deposit %s for %s can't be claimed yet: %v", depositTxID, rskAddress, reason)
}

func LogPegInClaimInsufficientBalance(rskAddress, depositTxID string, balance, required *entities.Wei) string {
	return fmt.Sprintf("Wallet balance of %v wei can't claim PegIn deposit %s for %s, which needs %v wei", balance, depositTxID, rskAddress, required)
}

func LogPegInClaimInsufficientFunds(rskAddress, depositTxID string, walletBalance, contractBalance, required *entities.Wei) string {
	return fmt.Sprintf("Wallet balance of %v wei and PegIn contract balance of %v wei can't claim PegIn deposit %s for %s, which needs %v wei", walletBalance, contractBalance, depositTxID, rskAddress, required)
}

func LogPegInClaimWithdrawingContractBalance(rskAddress, depositTxID string, contractBalance *entities.Wei) string {
	return fmt.Sprintf("Withdrawing the PegIn contract balance of %v wei to the wallet to claim PegIn deposit %s for %s", contractBalance, depositTxID, rskAddress)
}

func LogPegInClaimRaceLost(rskAddress, depositTxID string) string {
	return fmt.Sprintf("PegIn deposit %s for %s was claimed by another liquidity provider", depositTxID, rskAddress)
}

func LogPegInClaimStoredMeanwhile(rskAddress, depositTxID string) string {
	return fmt.Sprintf("PegIn claim of deposit %s for %s was stored by another claim attempt", depositTxID, rskAddress)
}

func LogPegInClaimed(rskAddress, depositTxID, txHash, pegInID string) string {
	return fmt.Sprintf("Claimed PegIn deposit %s for %s in transaction %s, pegInId %s", depositTxID, rskAddress, txHash, pegInID)
}

func LogPegInClaimIdMismatch(depositTxID, storedPegInID, eventPegInID string) string {
	return fmt.Sprintf("PegIn claim of deposit %s stored pegInId %s but the PegInRequested event has %s", depositTxID, storedPegInID, eventPegInID)
}

func LogPegInClaimCalledContract(depositTxID, txHash, destination string) string {
	return fmt.Sprintf("PegIn claim of deposit %s in transaction %s called contract %s", depositTxID, txHash, destination)
}

func LogPegInClaimUserPaymentFailed(rskAddress, depositTxID, txHash string) string {
	return fmt.Sprintf("PegIn claim of deposit %s in transaction %s could not pay %s; the fronted amount went to the PegIn contract balance", depositTxID, txHash, rskAddress)
}

func LogPegInClaimEventUnreadable(depositTxID, txHash string, err error) string {
	return fmt.Sprintf("PegIn claim of deposit %s in transaction %s was stored as claimed, but its PegInRequested event can't be read, so the user payment outcome is unknown: %v", depositTxID, txHash, err)
}

func LogPegInResolvePending(rskAddress, depositTxID, txHash string) string {
	return withLastResolveTx(fmt.Sprintf("PegIn deposit %s for %s has a pending resolve; checking again after the mining wait", depositTxID, rskAddress), txHash)
}

func LogPegInResolveWaitingForConfirmations(rskAddress, depositTxID string, confirmations, required uint64) string {
	return fmt.Sprintf("PegIn deposit %s for %s has %d of the %d confirmations the bridge needs to resolve it", depositTxID, rskAddress, confirmations, required)
}

func LogPegInResolveNotResolvable(rskAddress, depositTxID string, reason error) string {
	return fmt.Sprintf("PegIn deposit %s for %s can't be resolved yet: %v", depositTxID, rskAddress, reason)
}

func LogPegInResolveTransactionPending(rskAddress, depositTxID, txHash string) string {
	return fmt.Sprintf("PegIn deposit %s for %s has its resolve transaction %s still pending after the mining wait, so it is not sent again", depositTxID, rskAddress, txHash)
}

func LogPegInResolveReceiptWithoutEvent(rskAddress, depositTxID, txHash string, err error) string {
	return fmt.Sprintf("PegIn deposit %s for %s has a mined resolve transaction %s without a PegInResolved event, so the chain is checked again: %v", depositTxID, rskAddress, txHash, err)
}

func LogPegInResolveResent(rskAddress, depositTxID, previousTxHash string) string {
	return withLastResolveTx(fmt.Sprintf("PegIn deposit %s for %s is still unresolved after the mining wait; sending the resolve again", depositTxID, rskAddress), previousTxHash)
}

func withLastResolveTx(message, txHash string) string {
	if txHash == "" {
		return message
	}
	return fmt.Sprintf("%s; last resolve transaction: %s", message, txHash)
}

func LogPegInAlreadyResolved(rskAddress, depositTxID string) string {
	return fmt.Sprintf("PegIn deposit %s for %s was already resolved on chain", depositTxID, rskAddress)
}

func LogPegInResolved(rskAddress, depositTxID, txHash, pegInID string) string {
	return fmt.Sprintf("Resolved PegIn deposit %s for %s in transaction %s, pegInId %s", depositTxID, rskAddress, txHash, pegInID)
}

func LogPegInResolveEventUnreadable(depositTxID, txHash string, err error) string {
	return fmt.Sprintf("PegIn deposit %s resolved in transaction %s was stored as resolved, but its PegInResolved event can't be read, so the payouts are unknown: %v", depositTxID, txHash, err)
}

func LogPegInResolveIdMismatch(depositTxID, storedPegInID, eventPegInID string) string {
	return fmt.Sprintf("PegIn claim of deposit %s stored pegInId %s but the PegInResolved event has %s", depositTxID, storedPegInID, eventPegInID)
}

func LogPegInResolveFailedAlertNotSent(depositTxID string, err error) string {
	return fmt.Sprintf("PegIn deposit %s failed to resolve, but its alert can't be sent: %v", depositTxID, err)
}

func LogPegInResolveRecheckError(rskAddress, depositTxID string, err error) string {
	return fmt.Sprintf("PegIn deposit %s for %s is recorded as resolved but couldn't be checked against the chain: %v", depositTxID, rskAddress, err)
}

func LogPegInResolveRecheckSkipped(rskAddress, depositTxID string, reason error) string {
	return fmt.Sprintf("PegIn deposit %s for %s is recorded as resolved and can't be checked against the chain now: %v", depositTxID, rskAddress, reason)
}

func LogPegInResolveReopened(rskAddress, depositTxID, txHash string) string {
	return fmt.Sprintf("PegIn deposit %s for %s was recorded as resolved but is unresolved on chain, likely after a reorg; it is resolving again; last resolve transaction: %s", depositTxID, rskAddress, txHash)
}

const PegInClaimRecoveryRunbook = "docs/PegIn-Claim-Recovery.md"

func LogPegInClaimTransactionPending(rskAddress, depositTxID, txHash string) string {
	return fmt.Sprintf("Nobody has claimed PegIn deposit %s for %s on chain, but its claim transaction %s is still pending, so it is not sent again; if it stays pending, see %s", depositTxID, rskAddress, txHash, PegInClaimRecoveryRunbook)
}

func LogPegInClaimNoLongerOnChain(rskAddress, depositTxID, txHash string) string {
	return fmt.Sprintf("PegIn deposit %s for %s is stored as claimed, but the contract no longer shows this liquidity provider as its claimer (claim transaction %s); a reorg may have removed the claim", depositTxID, rskAddress, cmp.Or(txHash, "unknown"))
}

func LogPegInClaimCallSuccessRefreshed(rskAddress, depositTxID string, callSuccess bool) string {
	return fmt.Sprintf("PegIn claim of deposit %s for %s now stores the user payment result read from the contract: success %t", depositTxID, rskAddress, callSuccess)
}

func LogPegInClaimFoundOnChain(rskAddress, depositTxID, txHash, pegInID string) string {
	return fmt.Sprintf("PegIn deposit %s for %s is claimed by this liquidity provider on chain in transaction %s, pegInId %s; stored as claimed", depositTxID, rskAddress, txHash, pegInID)
}

func LogPegInClaimSettledUnclaimed(rskAddress, depositTxID string) string {
	return fmt.Sprintf("PegIn deposit %s for %s was settled before any liquidity provider claimed it", depositTxID, rskAddress)
}

func LogPegInClaimUnclaimedOnChain(rskAddress, depositTxID, previousTxHash string) string {
	return fmt.Sprintf("Nobody has claimed PegIn deposit %s for %s on chain, so it will be claimed again once a dry run passes (earlier claim transaction: %s)", depositTxID, rskAddress, cmp.Or(previousTxHash, "none"))
}
