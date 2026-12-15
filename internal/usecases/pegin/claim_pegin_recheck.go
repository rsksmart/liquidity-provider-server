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

func (useCase *ClaimPegInUseCase) recheckStoredClaim(ctx context.Context, stored rootstock.PegInClaim) (sendAgain bool, err error) {
	if time.Since(stored.UpdatedAt) < useCase.miningWait {
		log.Debug(LogPegInClaimAlreadyStored(stored.RskAddress, stored.DepositTxID, stored.State))
		return false, nil
	}
	if stored.State == rootstock.PegInClaimClaimed {
		return useCase.recheckClaimedClaim(ctx, stored)
	}
	return useCase.recheckOnChainClaim(ctx, stored)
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
	amounts := pegInClaimAmounts{gasFee: claim.GasFee, value: claim.Value}.withGasFee(record.GasFeeAtClaim)
	claim.GasFee, claim.Value = amounts.gasFee, amounts.value
	if claim.TxHash, err = useCase.onChainClaimTxHash(ctx, claim, record); err != nil {
		return false, fmt.Errorf("%w: %w", PegInClaimRecheckError, err)
	}
	claim.UpdatedAt = time.Now().UTC()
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

func (useCase *ClaimPegInUseCase) onChainClaimTxHash(
	ctx context.Context,
	claim rootstock.PegInClaim,
	record blockchain.PegInClaimRecord,
) (string, error) {
	switch claim.State {
	case rootstock.PegInClaimClaimed:
		return useCase.contracts.PegIn.GetPegInRequestTxHash(ctx, claim.PegInID, record.Claimer, record.RequestBlock)
	case rootstock.PegInClaimRaceLost:
		return claim.TxHash, nil
	default:
		return "", nil
	}
}

func (useCase *ClaimPegInUseCase) logOnChainClaim(claim rootstock.PegInClaim, record blockchain.PegInClaimRecord, previousTxHash string) {
	switch {
	case claim.State == rootstock.PegInClaimClaimed:
		log.Info(LogPegInClaimFoundOnChain(claim.RskAddress, claim.DepositTxID, claim.TxHash, claim.PegInID))
	case record.RequestBlock != 0:
		log.Info(LogPegInClaimRaceLost(claim.RskAddress, claim.DepositTxID))
	case record.Claimer != "":
		log.Info(LogPegInClaimSettledUnclaimed(claim.RskAddress, claim.DepositTxID))
	default:
		log.Warn(LogPegInClaimUnclaimedOnChain(claim.RskAddress, claim.DepositTxID, previousTxHash))
	}
}
