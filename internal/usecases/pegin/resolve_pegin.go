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

var PegInResolvedEventNotFoundError = errors.New("pegin resolved event not found")

var PegInResolvedForOtherClaimerError = errors.New("pegin resolved for another claimer")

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
	err := useCase.resolve(ctx, claim)
	if err == nil || errors.Is(err, errPegInResolveSkipped) {
		return nil
	}
	return usecases.WrapUseCaseError(usecases.ResolvePegInId, err)
}

func (useCase *ResolvePegInUseCase) resolve(ctx context.Context, claim rootstock.PegInClaim) error {
	if err := useCase.checkResolvable(claim); err != nil {
		return err
	}
	if claim.State == rootstock.PegInClaimResolving {
		if settled, err := useCase.checkStoredResolve(ctx, claim); settled || err != nil {
			return err
		}
	}
	params, err := useCase.prepareResolve(claim)
	switch {
	case err == nil:
		return useCase.submitResolve(ctx, claim, params)
	case errors.Is(err, blockchain.PegInAlreadyProcessedError), errors.Is(err, blockchain.BridgeRejectedPegInError):
		return useCase.storeResolveOutcome(ctx, claim, blockchain.TransactionReceipt{}, err)
	default:
		return err
	}
}

func (useCase *ResolvePegInUseCase) checkStoredResolve(ctx context.Context, claim rootstock.PegInClaim) (settled bool, err error) {
	if claim.ResolveTxHash == "" {
		return false, nil
	}
	receipt, err := useCase.rpc.Rsk.FindTransactionReceipt(ctx, claim.ResolveTxHash)
	if errors.Is(err, blockchain.ReceiptNotFoundError) {
		return false, useCase.checkResolvePending(ctx, claim)
	} else if err != nil {
		return false, fmt.Errorf("resolve transaction of deposit %s: %w", claim.DepositTxID, err)
	}
	event, eventErr := useCase.contracts.PegIn.PegInResolvedEvent(receipt)
	if eventErr != nil {
		log.Debug(LogPegInResolveReceiptWithoutEvent(claim.RskAddress, claim.DepositTxID, claim.ResolveTxHash, eventErr))
		return false, nil
	}
	return true, useCase.storeResolved(ctx, claim, receipt.TransactionHash, event, nil)
}

func (useCase *ResolvePegInUseCase) checkResolvePending(ctx context.Context, claim rootstock.PegInClaim) error {
	pending, err := useCase.rpc.Rsk.IsTransactionPending(ctx, claim.ResolveTxHash)
	if err != nil {
		return fmt.Errorf("resolve transaction of deposit %s: %w", claim.DepositTxID, err)
	}
	if pending {
		log.Warn(LogPegInResolveTransactionPending(claim.RskAddress, claim.DepositTxID, claim.ResolveTxHash))
		return errPegInResolveSkipped
	}
	return nil
}

func (useCase *ResolvePegInUseCase) prepareResolve(claim rootstock.PegInClaim) (blockchain.ResolvePegInParams, error) {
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
		return useCase.storeFailedResolve(ctx, claim, resolveErr)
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
	return useCase.storeResolved(ctx, claim, receipt.TransactionHash, event, eventErr)
}

func (useCase *ResolvePegInUseCase) storeResolved(
	ctx context.Context,
	claim rootstock.PegInClaim,
	txHash string,
	event blockchain.PegInResolvedEvent,
	eventErr error,
) error {
	claim.State = rootstock.PegInClaimResolved
	claim.ResolveTxHash = txHash
	claim.ClaimerPayout = event.ClaimerPayout
	claim.RegistrantFee = event.RegistrantFee
	if err := useCase.storeClaim(ctx, claim); err != nil {
		return err
	}
	useCase.logResolved(claim, event, eventErr)
	return nil
}

func (useCase *ResolvePegInUseCase) storeSettlementFromChain(ctx context.Context, claim rootstock.PegInClaim) error {
	event, err := useCase.findOwnResolvedEvent(ctx, claim)
	if err != nil {
		return fmt.Errorf("settlement of deposit %s: %w", claim.DepositTxID, err)
	}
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

func (useCase *ResolvePegInUseCase) findOwnResolvedEvent(
	ctx context.Context,
	claim rootstock.PegInClaim,
) (blockchain.PegInResolvedEvent, error) {
	claimReceipt, err := useCase.rpc.Rsk.GetTransactionReceipt(ctx, claim.TxHash)
	if err != nil {
		return blockchain.PegInResolvedEvent{}, err
	}
	resolved, err := useCase.findResolvedEvents(ctx, claim.PegInID, claimReceipt.BlockNumber)
	if err != nil {
		return blockchain.PegInResolvedEvent{}, err
	}
	return useCase.ownResolvedEvent(claim, claimReceipt, resolved)
}

func (useCase *ResolvePegInUseCase) findResolvedEvents(
	ctx context.Context,
	pegInID string,
	fromBlock uint64,
) ([]blockchain.PegInResolvedEvent, error) {
	head, err := useCase.rpc.Rsk.GetHeight(ctx)
	if err != nil {
		return nil, err
	}
	for pageStart := fromBlock; pageStart <= head; pageStart += pegInSettlementSearchPageSize {
		pageEnd := min(pageStart+pegInSettlementSearchPageSize-1, head)
		events, pageErr := useCase.contracts.PegIn.GetPegInResolvedEvents(ctx, pegInID, pageStart, pageEnd)
		if pageErr != nil {
			return nil, pageErr
		}
		if len(events) > 0 {
			return events, nil
		}
	}
	return nil, nil
}

func (useCase *ResolvePegInUseCase) ownResolvedEvent(
	claim rootstock.PegInClaim,
	claimReceipt blockchain.TransactionReceipt,
	resolved []blockchain.PegInResolvedEvent,
) (blockchain.PegInResolvedEvent, error) {
	if len(resolved) == 0 {
		return blockchain.PegInResolvedEvent{}, fmt.Errorf(
			"%w: pegInId %s since block %d", PegInResolvedEventNotFoundError, claim.PegInID, claimReceipt.BlockNumber,
		)
	}
	if !strings.EqualFold(resolved[0].Claimer, claimReceipt.From) {
		return blockchain.PegInResolvedEvent{}, fmt.Errorf(
			"%w: transaction %s pays %s, not %s who sent the claim",
			PegInResolvedForOtherClaimerError, resolved[0].TxHash, resolved[0].Claimer, claimReceipt.From,
		)
	}
	return resolved[0], nil
}

func (useCase *ResolvePegInUseCase) storeFailedResolve(
	ctx context.Context,
	claim rootstock.PegInClaim,
	failure error,
) error {
	claim.State = rootstock.PegInClaimResolveFailed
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
