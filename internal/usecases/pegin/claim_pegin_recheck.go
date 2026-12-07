package pegin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"
	log "github.com/sirupsen/logrus"
)

var PegInClaimRecheckError = errors.New("the stored PegIn claim could not be checked on chain, see " + PegInClaimRecoveryRunbook)

const pegInClaimRecheckConfirmationGap = 2

func (useCase *ClaimPegInUseCase) recheckStoredClaim(ctx context.Context, stored rootstock.PegInClaim) (createdAt time.Time, err error) {
	if time.Since(stored.UpdatedAt) < useCase.miningWait {
		log.Debug(LogPegInClaimAlreadyStored(stored.RskAddress, stored.DepositTxID, stored.State))
		return time.Time{}, errPegInClaimSkipped
	}
	var sendAgain bool
	if stored.State == rootstock.PegInClaimClaimed {
		sendAgain, err = useCase.recheckClaimedClaim(ctx, stored)
	} else {
		sendAgain, err = useCase.recheckSubmittingClaim(ctx, stored)
	}
	if err != nil {
		return time.Time{}, err
	}
	if !sendAgain {
		return time.Time{}, errPegInClaimSkipped
	}
	return stored.CreatedAt, nil
}

func (useCase *ClaimPegInUseCase) recheckSubmittingClaim(ctx context.Context, stored rootstock.PegInClaim) (sendAgain bool, err error) {
	if stored.TxHash != "" {
		claimed, receiptErr := useCase.claimedByReceipt(ctx, stored)
		if claimed || receiptErr != nil {
			return false, receiptErr
		}
	}
	return useCase.recheckOnChainClaim(ctx, stored)
}

func (useCase *ClaimPegInUseCase) claimedByReceipt(ctx context.Context, stored rootstock.PegInClaim) (claimed bool, err error) {
	receipt, err := useCase.rpc.Rsk.FindTransactionReceipt(ctx, stored.TxHash)
	if errors.Is(err, blockchain.ReceiptNotFoundError) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("%w: %w", PegInClaimRecheckError, err)
	}
	event, eventErr := useCase.contracts.PegIn.PegInRequestedEvent(receipt)
	if eventErr != nil {
		log.Debug(LogPegInClaimReceiptWithoutEvent(stored.RskAddress, stored.DepositTxID, stored.TxHash, eventErr))
		return false, nil
	}
	stored.State = rootstock.PegInClaimClaimed
	stored.CallSuccess = event.CallSuccess
	stored.UpdatedAt = time.Now().UTC()
	if err = useCase.claims.Update(ctx, stored); err != nil {
		return false, err
	}
	useCase.logClaimed(stored, event, nil)
	return true, nil
}

func (useCase *ClaimPegInUseCase) recheckClaimedClaim(ctx context.Context, stored rootstock.PegInClaim) (sendAgain bool, err error) {
	deposit, err := useCase.rpc.Btc.GetTransactionInfo(stored.DepositTxID)
	if err != nil {
		return false, fmt.Errorf("%w: %w", PegInClaimRecheckError, err)
	}
	if deposit.Confirmations+pegInClaimRecheckConfirmationGap > useCase.contracts.Bridge.GetRequiredTxConfirmations() {
		log.Debug(LogPegInClaimAlreadyStored(stored.RskAddress, stored.DepositTxID, stored.State))
		return false, nil
	}
	return useCase.recheckOnChainClaim(ctx, stored)
}

func (useCase *ClaimPegInUseCase) recheckOnChainClaim(ctx context.Context, stored rootstock.PegInClaim) (sendAgain bool, err error) {
	record, err := useCase.contracts.PegIn.GetPegInClaim(stored.PegInID)
	if err != nil {
		return false, fmt.Errorf("%w: %w", PegInClaimRecheckError, err)
	}
	if record.Claimer == "" && stored.TxHash != "" {
		pending, pendingErr := useCase.claimTransactionPending(ctx, stored)
		if pending || pendingErr != nil {
			return false, pendingErr
		}
	}
	return useCase.storeOnChainClaim(ctx, stored, record)
}

func (useCase *ClaimPegInUseCase) claimTransactionPending(ctx context.Context, stored rootstock.PegInClaim) (pending bool, err error) {
	pending, err = useCase.rpc.Rsk.IsTransactionPending(ctx, stored.TxHash)
	if err != nil {
		return false, fmt.Errorf("%w: %w", PegInClaimRecheckError, err)
	}
	if pending {
		log.Warn(LogPegInClaimTransactionPending(stored.RskAddress, stored.DepositTxID, stored.TxHash))
	}
	return pending, nil
}

func (useCase *ClaimPegInUseCase) storeOnChainClaim(
	ctx context.Context,
	claim rootstock.PegInClaim,
	record blockchain.PegInClaimRecord,
) (sendAgain bool, err error) {
	state := useCase.onChainClaimState(record)
	if claim.State == rootstock.PegInClaimClaimed {
		if state == rootstock.PegInClaimClaimed {
			return false, useCase.refreshCallSuccess(ctx, claim, record)
		}
		log.Warn(LogPegInClaimNoLongerOnChain(claim.RskAddress, claim.DepositTxID, claim.TxHash))
	}
	previousTxHash := claim.TxHash
	claim.State = state
	claim.CallSuccess = state == rootstock.PegInClaimClaimed && record.Success
	claim.UpdatedAt = time.Now().UTC()
	if state != rootstock.PegInClaimRaceLost {
		claim.TxHash = ""
	}
	if err = useCase.claims.Update(ctx, claim); err != nil {
		return false, err
	}
	useCase.logOnChainClaim(claim, record, previousTxHash)
	return state == rootstock.PegInClaimRetryableFailure, nil
}

func (useCase *ClaimPegInUseCase) refreshCallSuccess(
	ctx context.Context,
	claim rootstock.PegInClaim,
	record blockchain.PegInClaimRecord,
) error {
	if claim.CallSuccess == record.Success {
		log.Debug(LogPegInClaimAlreadyStored(claim.RskAddress, claim.DepositTxID, claim.State))
		return nil
	}
	claim.CallSuccess = record.Success
	claim.UpdatedAt = time.Now().UTC()
	if err := useCase.claims.Update(ctx, claim); err != nil {
		return err
	}
	log.Info(LogPegInClaimCallSuccessRefreshed(claim.RskAddress, claim.DepositTxID, claim.CallSuccess))
	return nil
}

func (useCase *ClaimPegInUseCase) onChainClaimState(record blockchain.PegInClaimRecord) rootstock.PegInClaimState {
	switch {
	case record.RequestBlock != 0 && strings.EqualFold(record.Claimer, useCase.provider.RskAddress()):
		return rootstock.PegInClaimClaimed
	case record.Claimer != "":
		return rootstock.PegInClaimRaceLost
	default:
		return rootstock.PegInClaimRetryableFailure
	}
}

func (useCase *ClaimPegInUseCase) logOnChainClaim(claim rootstock.PegInClaim, record blockchain.PegInClaimRecord, previousTxHash string) {
	switch {
	case claim.State == rootstock.PegInClaimClaimed:
		log.Info(LogPegInClaimFoundOnChain(claim.RskAddress, claim.DepositTxID, claim.PegInID))
	case record.RequestBlock != 0:
		log.Info(LogPegInClaimRaceLost(claim.RskAddress, claim.DepositTxID))
	case record.Claimer != "":
		log.Info(LogPegInClaimSettledUnclaimed(claim.RskAddress, claim.DepositTxID))
	default:
		log.Warn(LogPegInClaimUnclaimedOnChain(claim.RskAddress, claim.DepositTxID, previousTxHash))
	}
}
