package pegin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities/alerts"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases"
	log "github.com/sirupsen/logrus"
)

var PegInClaimNotResolvableError = errors.New("pegin claim can't be resolved in its state")

var PegInRefundedByBridgeError = errors.New("bridge refunded the pegin deposit")

var errPegInResolveSkipped = errors.New("pegin resolve skipped")

const (
	pegInSettlementSearchPageSize       uint64 = 1000
	PegInResolveFailedAlertBodyTemplate        = "Resolving PegIn deposit %s for %s failed, so the %s rBTC fronted in claim transaction %s is lost: %v"
)

type ResolvePegInUseCase struct {
	claims         rootstock.PegInClaimRepository
	contracts      blockchain.RskContracts
	rpc            blockchain.Rpc
	rskWalletMutex sync.Locker
	alertSender    alerts.AlertSender
	alertRecipient string
	miningWait     time.Duration
}

func NewResolvePegInUseCase(
	claims rootstock.PegInClaimRepository,
	contracts blockchain.RskContracts,
	rpc blockchain.Rpc,
	rskWalletMutex sync.Locker,
	alertSender alerts.AlertSender,
	alertRecipient string,
	miningWait time.Duration,
) *ResolvePegInUseCase {
	return &ResolvePegInUseCase{
		claims:         claims,
		contracts:      contracts,
		rpc:            rpc,
		rskWalletMutex: rskWalletMutex,
		alertSender:    alertSender,
		alertRecipient: alertRecipient,
		miningWait:     miningWait,
	}
}

func (useCase *ResolvePegInUseCase) Run(ctx context.Context, claim rootstock.PegInClaim) error {
	params, err := useCase.prepareResolve(claim)
	if err == nil {
		err = useCase.submitResolve(ctx, claim, params)
	} else if errors.Is(err, blockchain.PegInAlreadyProcessedError) || errors.Is(err, blockchain.BridgeRejectedPegInError) {
		err = useCase.storeResolveOutcome(ctx, claim, blockchain.TransactionReceipt{}, err)
	}
	if err == nil || errors.Is(err, errPegInResolveSkipped) {
		return nil
	}
	return usecases.WrapUseCaseError(usecases.ResolvePegInId, err)
}

func (useCase *ResolvePegInUseCase) prepareResolve(claim rootstock.PegInClaim) (blockchain.ResolvePegInParams, error) {
	if err := useCase.checkResolvable(claim); err != nil {
		return blockchain.ResolvePegInParams{}, err
	}
	if err := useCase.checkBridgeDepth(claim); err != nil {
		return blockchain.ResolvePegInParams{}, err
	}
	params, err := useCase.resolveParams(claim)
	if err != nil {
		return blockchain.ResolvePegInParams{}, err
	}
	return params, useCase.dryRun(claim, params)
}

func (useCase *ResolvePegInUseCase) checkResolvable(claim rootstock.PegInClaim) error {
	switch claim.State {
	case rootstock.PegInClaimClaimed:
		return nil
	case rootstock.PegInClaimResolving:
		return useCase.checkMiningWait(claim)
	default:
		return fmt.Errorf(
			"%w: deposit %s for %s is %s",
			PegInClaimNotResolvableError, claim.DepositTxID, claim.RskAddress, claim.State,
		)
	}
}

func (useCase *ResolvePegInUseCase) checkMiningWait(claim rootstock.PegInClaim) error {
	if time.Since(claim.UpdatedAt) < useCase.miningWait {
		log.Debug(LogPegInResolvePending(claim.RskAddress, claim.DepositTxID, claim.ResolveTxHash))
		return errPegInResolveSkipped
	}
	return nil
}

func (useCase *ResolvePegInUseCase) checkBridgeDepth(claim rootstock.PegInClaim) error {
	tx, err := useCase.rpc.Btc.GetTransactionInfo(claim.DepositTxID)
	if err != nil {
		return err
	}
	required := useCase.contracts.Bridge.GetRequiredTxConfirmations()
	if tx.Confirmations < required {
		log.Debug(LogPegInResolveWaitingForConfirmations(claim.RskAddress, claim.DepositTxID, tx.Confirmations, required))
		return errPegInResolveSkipped
	}
	return nil
}

func (useCase *ResolvePegInUseCase) resolveParams(claim rootstock.PegInClaim) (blockchain.ResolvePegInParams, error) {
	rawTx, err := useCase.rpc.Btc.GetRawTransaction(claim.DepositTxID)
	if err != nil {
		return blockchain.ResolvePegInParams{}, err
	}
	partialMerkleTree, err := useCase.rpc.Btc.GetPartialMerkleTree(claim.DepositTxID)
	if err != nil {
		return blockchain.ResolvePegInParams{}, err
	}
	block, err := useCase.rpc.Btc.GetTransactionBlockInfo(claim.DepositTxID)
	if err != nil {
		return blockchain.ResolvePegInParams{}, err
	}
	return blockchain.ResolvePegInParams{
		RskAddress:        claim.RskAddress,
		BtcRawTx:          rawTx,
		PartialMerkleTree: partialMerkleTree,
		BlockHeight:       block.Height,
	}, nil
}

func (useCase *ResolvePegInUseCase) dryRun(claim rootstock.PegInClaim, params blockchain.ResolvePegInParams) error {
	err := useCase.contracts.PegIn.SimulateResolvePegIn(params)
	if errors.Is(err, blockchain.WaitingForBridgeError) || errors.Is(err, blockchain.ContractPausedError) {
		log.Debug(LogPegInResolveNotResolvable(claim.RskAddress, claim.DepositTxID, err))
		return errPegInResolveSkipped
	}
	return err
}

func (useCase *ResolvePegInUseCase) submitResolve(
	ctx context.Context,
	claim rootstock.PegInClaim,
	params blockchain.ResolvePegInParams,
) error {
	resending := claim.State == rootstock.PegInClaimResolving
	claim.State = rootstock.PegInClaimResolving
	claim.UpdatedAt = time.Now().UTC()
	if err := useCase.claims.Update(ctx, claim); err != nil {
		return err
	}
	if resending {
		log.Info(LogPegInResolveResent(claim.RskAddress, claim.DepositTxID, claim.ResolveTxHash))
	}
	useCase.rskWalletMutex.Lock()
	receipt, sendErr := useCase.contracts.PegIn.ResolvePegIn(params)
	useCase.rskWalletMutex.Unlock()
	return useCase.storeResolveOutcome(context.WithoutCancel(ctx), claim, receipt, sendErr)
}

func (useCase *ResolvePegInUseCase) storeResolveOutcome(
	ctx context.Context,
	claim rootstock.PegInClaim,
	receipt blockchain.TransactionReceipt,
	resolveErr error,
) error {
	switch {
	case resolveErr == nil:
		return useCase.storeSentResolve(ctx, claim, receipt)
	case errors.Is(resolveErr, blockchain.PegInAlreadyProcessedError):
		return useCase.storeSettlementFromChain(ctx, claim)
	case errors.Is(resolveErr, blockchain.BridgeRejectedPegInError):
		return useCase.storeFailedResolve(ctx, claim, claim.ResolveTxHash, resolveErr)
	default:
		return useCase.storePendingResolve(ctx, claim, receipt, resolveErr)
	}
}

func (useCase *ResolvePegInUseCase) storePendingResolve(
	ctx context.Context,
	claim rootstock.PegInClaim,
	receipt blockchain.TransactionReceipt,
	resolveErr error,
) error {
	claim.ResolveTxHash = cmp.Or(receipt.TransactionHash, claim.ResolveTxHash)
	if err := useCase.storeClaim(ctx, claim); err != nil {
		return errors.Join(resolveErr, err)
	}
	return resolveErr
}

func (useCase *ResolvePegInUseCase) storeSentResolve(
	ctx context.Context,
	claim rootstock.PegInClaim,
	receipt blockchain.TransactionReceipt,
) error {
	event, eventErr := useCase.contracts.PegIn.PegInResolvedEvent(receipt)
	if eventErr != nil {
		if refund, refundErr := useCase.contracts.PegIn.BridgeCapExceededEvent(receipt); refundErr == nil {
			return useCase.storeFailedResolve(ctx, claim, receipt.TransactionHash, useCase.refundError(refund))
		}
	}
	claim.State = rootstock.PegInClaimResolved
	claim.ResolveTxHash = receipt.TransactionHash
	claim.ClaimerPayout = event.ClaimerPayout
	claim.RegistrantFee = event.RegistrantFee
	if err := useCase.storeClaim(ctx, claim); err != nil {
		return err
	}
	useCase.logResolved(claim, event, eventErr)
	return nil
}

func (useCase *ResolvePegInUseCase) storeSettlementFromChain(ctx context.Context, claim rootstock.PegInClaim) error {
	claimReceipt, err := useCase.rpc.Rsk.GetTransactionReceipt(ctx, claim.TxHash)
	if err != nil {
		return fmt.Errorf("settlement of deposit %s: %w", claim.DepositTxID, err)
	}
	events, err := useCase.findSettlementEvents(ctx, claim.PegInID, claimReceipt.BlockNumber)
	if err != nil {
		return fmt.Errorf("settlement of deposit %s: %w", claim.DepositTxID, err)
	}
	if len(events.CapExceeded) > 0 {
		refund := events.CapExceeded[0]
		return useCase.storeFailedResolve(ctx, claim, refund.TxHash, useCase.refundError(refund))
	}
	event := useCase.ownResolvedEvent(claim, claimReceipt, events.Resolved)
	claim.State = rootstock.PegInClaimResolved
	claim.ResolveTxHash = event.TxHash
	claim.ClaimerPayout = event.ClaimerPayout
	claim.RegistrantFee = event.RegistrantFee
	if err = useCase.storeClaim(ctx, claim); err != nil {
		return err
	}
	log.Info(LogPegInAlreadyResolved(claim.RskAddress, claim.DepositTxID))
	return nil
}

func (useCase *ResolvePegInUseCase) findSettlementEvents(
	ctx context.Context,
	pegInID string,
	fromBlock uint64,
) (blockchain.PegInSettlementEvents, error) {
	head, err := useCase.rpc.Rsk.GetHeight(ctx)
	if err != nil {
		return blockchain.PegInSettlementEvents{}, err
	}
	for pageStart := fromBlock; pageStart <= head; pageStart += pegInSettlementSearchPageSize {
		pageEnd := min(pageStart+pegInSettlementSearchPageSize-1, head)
		events, pageErr := useCase.contracts.PegIn.GetPegInSettlementEvents(ctx, pegInID, pageStart, pageEnd)
		if pageErr != nil {
			return blockchain.PegInSettlementEvents{}, pageErr
		}
		if len(events.Resolved) > 0 || len(events.CapExceeded) > 0 {
			return events, nil
		}
	}
	return blockchain.PegInSettlementEvents{}, nil
}

func (useCase *ResolvePegInUseCase) ownResolvedEvent(
	claim rootstock.PegInClaim,
	claimReceipt blockchain.TransactionReceipt,
	resolved []blockchain.PegInResolvedEvent,
) blockchain.PegInResolvedEvent {
	switch {
	case len(resolved) == 0:
		log.Error(LogPegInSettlementEventNotFound(claim.DepositTxID, claim.PegInID, claimReceipt.BlockNumber))
		return blockchain.PegInResolvedEvent{}
	case !strings.EqualFold(resolved[0].Claimer, claimReceipt.From):
		log.Error(LogPegInSettlementClaimerMismatch(claim.DepositTxID, resolved[0].TxHash, resolved[0].Claimer, claimReceipt.From))
		return blockchain.PegInResolvedEvent{}
	}
	return resolved[0]
}

func (useCase *ResolvePegInUseCase) refundError(refund blockchain.BridgeCapExceededEvent) error {
	return fmt.Errorf("%w in transaction %s with code %d", PegInRefundedByBridgeError, refund.TxHash, refund.ErrorCode)
}

func (useCase *ResolvePegInUseCase) storeFailedResolve(
	ctx context.Context,
	claim rootstock.PegInClaim,
	txHash string,
	failure error,
) error {
	claim.State = rootstock.PegInClaimResolveFailed
	claim.ResolveTxHash = txHash
	if err := useCase.storeClaim(ctx, claim); err != nil {
		return errors.Join(failure, err)
	}
	useCase.alertResolveFailed(ctx, claim, failure)
	return errors.Join(failure, usecases.NonRecoverableError)
}

func (useCase *ResolvePegInUseCase) storeClaim(ctx context.Context, claim rootstock.PegInClaim) error {
	claim.UpdatedAt = time.Now().UTC()
	return useCase.claims.Update(ctx, claim)
}

func (useCase *ResolvePegInUseCase) alertResolveFailed(ctx context.Context, claim rootstock.PegInClaim, failure error) {
	body := fmt.Sprintf(PegInResolveFailedAlertBodyTemplate, claim.DepositTxID, claim.RskAddress, claim.Value.ToRbtc().Text('f', -1), claim.TxHash, failure)
	if err := useCase.alertSender.SendAlert(ctx, alerts.AlertSubjectPegInResolveFailed, body, []string{useCase.alertRecipient}); err != nil {
		log.Error(LogPegInResolveFailedAlertNotSent(claim.DepositTxID, err))
	}
}

func (useCase *ResolvePegInUseCase) logResolved(claim rootstock.PegInClaim, event blockchain.PegInResolvedEvent, eventErr error) {
	log.Info(LogPegInResolved(claim.RskAddress, claim.DepositTxID, claim.ResolveTxHash, claim.PegInID))
	if eventErr != nil {
		log.Error(LogPegInResolveEventUnreadable(claim.DepositTxID, claim.ResolveTxHash, eventErr))
		return
	}
	if event.PegInID != claim.PegInID {
		log.Error(LogPegInResolveIdMismatch(claim.DepositTxID, claim.PegInID, event.PegInID))
	}
}
