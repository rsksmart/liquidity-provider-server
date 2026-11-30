package pegin

import (
	"cmp"
	"fmt"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"
)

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

func LogPegInClaimDeductionAboveAmount(rskAddress, depositTxID string, amount, deduction *entities.Wei) string {
	return fmt.Sprintf("PegIn deposit %s for %s of %v wei does not cover the fee and gas fee of %v wei", depositTxID, rskAddress, amount, deduction)
}

func LogPegInClaimNotClaimable(rskAddress, depositTxID string, reason error) string {
	return fmt.Sprintf("PegIn deposit %s for %s can't be claimed yet: %v", depositTxID, rskAddress, reason)
}

func LogPegInClaimInsufficientBalance(rskAddress, depositTxID string, balance, required *entities.Wei) string {
	return fmt.Sprintf("Wallet balance of %v wei can't claim PegIn deposit %s for %s, which needs %v wei", balance, depositTxID, rskAddress, required)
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

func LogPegInClaimUserPaymentFailed(rskAddress, depositTxID, txHash string) string {
	return fmt.Sprintf("PegIn claim of deposit %s in transaction %s could not pay %s; the fronted amount went to the PegIn contract balance", depositTxID, txHash, rskAddress)
}

func LogPegInClaimEventUnreadable(depositTxID, txHash string, err error) string {
	return fmt.Sprintf("PegIn claim of deposit %s in transaction %s was stored as claimed, but its PegInRequested event can't be read, so the user payment outcome is unknown: %v", depositTxID, txHash, err)
}

const PegInClaimRecoveryRunbook = "docs/PegIn-Claim-Recovery.md"

func LogPegInClaimReceiptWithoutEvent(rskAddress, depositTxID, txHash string, reason error) string {
	return fmt.Sprintf("The claim transaction %s of PegIn deposit %s for %s has no readable PegInRequested event, so the claim is read from the contract: %v", txHash, depositTxID, rskAddress, reason)
}

func LogPegInClaimTransactionPending(rskAddress, depositTxID, txHash string) string {
	return fmt.Sprintf("Nobody has claimed PegIn deposit %s for %s on chain, but its claim transaction %s is still pending, so it is not sent again; if it stays pending, see %s", depositTxID, rskAddress, txHash, PegInClaimRecoveryRunbook)
}

func LogPegInClaimNoLongerOnChain(rskAddress, depositTxID, txHash string) string {
	return fmt.Sprintf("PegIn deposit %s for %s is stored as claimed, but the contract no longer shows this liquidity provider as its claimer (claim transaction %s); a reorg may have removed the claim", depositTxID, rskAddress, cmp.Or(txHash, "unknown"))
}

func LogPegInClaimFoundOnChain(rskAddress, depositTxID, pegInID string) string {
	return fmt.Sprintf("PegIn deposit %s for %s is claimed by this liquidity provider on chain, pegInId %s; stored as claimed without its claim transaction hash", depositTxID, rskAddress, pegInID)
}

func LogPegInClaimSettledUnclaimed(rskAddress, depositTxID string) string {
	return fmt.Sprintf("PegIn deposit %s for %s was settled before any liquidity provider claimed it", depositTxID, rskAddress)
}

func LogPegInClaimUnclaimedOnChain(rskAddress, depositTxID, previousTxHash string) string {
	return fmt.Sprintf("Nobody has claimed PegIn deposit %s for %s on chain, so it will be claimed again once a dry run passes (earlier claim transaction: %s)", depositTxID, rskAddress, cmp.Or(previousTxHash, "none"))
}
