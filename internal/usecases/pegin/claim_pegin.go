package pegin

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/liquidity_provider"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases"
	log "github.com/sirupsen/logrus"
)

var DepositOutputNotFoundError = errors.New("the deposit has no output paying the watched address")

var errPegInClaimSkipped = errors.New("pegin claim skipped")

var errPegInClaimRecheckLater = fmt.Errorf("%w: recheck later", errPegInClaimSkipped)

var errPegInClaimBelowMinimum = fmt.Errorf("%w: deposit below the minimum", errPegInClaimRecheckLater)

var errPegInClaimRejected = fmt.Errorf("%w: deposit rejected by the PegIn contract", errPegInClaimRecheckLater)

var skippedDryRunErrors = []error{
	blockchain.PegInBelowMinimumError,
	blockchain.DepositBelowBridgeMinimumError,
	blockchain.InsufficientConfirmationsError,
	blockchain.UnableToGetConfirmationsError,
	blockchain.ContractPausedError,
}

const (
	contractBasisPoints        = 10_000
	claimGasPriceMarginPercent = 98
)

type pegInDeposit struct {
	rskAddress  string
	depositTxID string
}

type ClaimPegInUseCase struct {
	claims              rootstock.PegInClaimRepository
	contracts           blockchain.RskContracts
	rpc                 blockchain.Rpc
	rskWallet           blockchain.RootstockWallet
	hashFunction        entities.HashFunction
	peginLiquidityMutex sync.Locker
	rskWalletMutex      sync.Locker
	recheckInterval     time.Duration
	recheckAt           map[pegInDeposit]time.Time
	recheckMutex        sync.Mutex
	provider            liquidity_provider.LiquidityProvider
	miningWait          time.Duration
}

func NewClaimPegInUseCase(
	claims rootstock.PegInClaimRepository,
	contracts blockchain.RskContracts,
	rpc blockchain.Rpc,
	rskWallet blockchain.RootstockWallet,
	hashFunction entities.HashFunction,
	peginLiquidityMutex sync.Locker,
	rskWalletMutex sync.Locker,
	recheckInterval time.Duration,
	provider liquidity_provider.LiquidityProvider,
	miningWait time.Duration,
) *ClaimPegInUseCase {
	return &ClaimPegInUseCase{
		claims:              claims,
		contracts:           contracts,
		rpc:                 rpc,
		rskWallet:           rskWallet,
		hashFunction:        hashFunction,
		peginLiquidityMutex: peginLiquidityMutex,
		rskWalletMutex:      rskWalletMutex,
		recheckInterval:     recheckInterval,
		recheckAt:           make(map[pegInDeposit]time.Time),
		provider:            provider,
		miningWait:          miningWait,
	}
}

type pegInClaimAmounts struct {
	amount *entities.Wei
	fee    *entities.Wei
	gasFee *entities.Wei
	value  *entities.Wei
}

func (amounts pegInClaimAmounts) withGasFee(gasFee *entities.Wei) pegInClaimAmounts {
	available := new(entities.Wei).Add(amounts.value, amounts.gasFee)
	return pegInClaimAmounts{
		amount: amounts.amount,
		fee:    amounts.fee,
		gasFee: gasFee,
		value:  available.Sub(available, gasFee),
	}
}

type pegInClaimRequest struct {
	pegInClaimAmounts
	watch                   rootstock.PegInWatch
	depositTxID             string
	pegInID                 string
	params                  blockchain.RequestPegInParams
	gasPrice                *entities.Wei
	maxGasPriceAboveBaseFee uint64
	createdAt               time.Time
}

func (request pegInClaimRequest) newClaim(state rootstock.PegInClaimState) rootstock.PegInClaim {
	return rootstock.PegInClaim{
		RskAddress:  request.watch.RskAddress,
		DepositTxID: request.depositTxID,
		BtcAddress:  request.watch.BtcAddress,
		PegInID:     request.pegInID,
		State:       state,
		Amount:      request.amount,
		Fee:         request.fee,
		GasFee:      request.gasFee,
		Value:       request.value,
		CreatedAt:   request.createdAt,
		UpdatedAt:   time.Now().UTC(),
	}
}

func (useCase *ClaimPegInUseCase) Run(ctx context.Context, watch rootstock.PegInWatch, depositTxID string) error {
	if useCase.waitsForRecheck(watch.RskAddress, depositTxID) {
		return nil
	}
	request, err := useCase.prepareClaim(ctx, watch, depositTxID)
	if errors.Is(err, errPegInClaimRecheckLater) {
		useCase.scheduleRecheck(watch.RskAddress, depositTxID)
	} else if errors.Is(err, blockchain.PegInAlreadyProcessedError) {
		err = useCase.addOnChainClaim(ctx, request)
	} else if err == nil {
		err = useCase.submitClaim(ctx, request)
	}
	if err == nil || errors.Is(err, errPegInClaimSkipped) {
		return nil
	}
	return usecases.WrapUseCaseError(usecases.ClaimPegInId, err)
}

func (useCase *ClaimPegInUseCase) waitsForRecheck(rskAddress, depositTxID string) bool {
	useCase.recheckMutex.Lock()
	defer useCase.recheckMutex.Unlock()
	retryAt := useCase.recheckAt[pegInDeposit{rskAddress: rskAddress, depositTxID: depositTxID}]
	if time.Now().Before(retryAt) {
		log.Debug(LogPegInClaimWaitingRecheck(rskAddress, depositTxID, useCase.recheckInterval))
		return true
	}
	return false
}

func (useCase *ClaimPegInUseCase) scheduleRecheck(rskAddress, depositTxID string) {
	useCase.recheckMutex.Lock()
	defer useCase.recheckMutex.Unlock()
	now := time.Now()
	maps.DeleteFunc(useCase.recheckAt, func(_ pegInDeposit, retryAt time.Time) bool {
		return !now.Before(retryAt)
	})
	deposit := pegInDeposit{rskAddress: rskAddress, depositTxID: depositTxID}
	useCase.recheckAt[deposit] = now.Add(useCase.recheckInterval)
}

func (useCase *ClaimPegInUseCase) prepareClaim(
	ctx context.Context,
	watch rootstock.PegInWatch,
	depositTxID string,
) (pegInClaimRequest, error) {
	send, createdAt, err := useCase.shouldSendClaim(ctx, watch.RskAddress, depositTxID)
	if err != nil {
		return pegInClaimRequest{}, err
	}
	if !send {
		return pegInClaimRequest{}, errPegInClaimSkipped
	}
	request := pegInClaimRequest{watch: watch, depositTxID: depositTxID, createdAt: createdAt}
	amount, err := useCase.confirmedDepositAmount(watch, depositTxID)
	if err != nil {
		return pegInClaimRequest{}, err
	}
	if err = useCase.checkNotHardPaused(watch.RskAddress, depositTxID); err != nil {
		return pegInClaimRequest{}, err
	}
	rawTx, err := useCase.depositTransaction(depositTxID)
	if err != nil {
		return pegInClaimRequest{}, err
	}
	configuration, err := useCase.contracts.FlyoverConfigurations.GetPegInConfiguration()
	if err != nil {
		return pegInClaimRequest{}, err
	}
	request.maxGasPriceAboveBaseFee = configuration.MaxGasPriceAboveBaseFee
	deposit := pegInDeposit{rskAddress: watch.RskAddress, depositTxID: depositTxID}
	if request.pegInClaimAmounts, err = useCase.claimAmounts(deposit, amount, configuration); err != nil {
		return pegInClaimRequest{}, err
	}
	if request.params, err = useCase.requestParams(watch.RskAddress, depositTxID, rawTx); err != nil {
		return pegInClaimRequest{}, err
	}
	if request.pegInID, err = useCase.pegInID(watch.RskAddress, depositTxID); err != nil {
		return pegInClaimRequest{}, err
	}
	return useCase.pricedRequest(ctx, request)
}

func (useCase *ClaimPegInUseCase) pricedRequest(ctx context.Context, request pegInClaimRequest) (pegInClaimRequest, error) {
	gasPrice, err := useCase.claimGasPrice(ctx, request.maxGasPriceAboveBaseFee)
	if err != nil {
		return pegInClaimRequest{}, err
	}
	request.gasPrice = gasPrice
	amounts, err := useCase.requiredFronting(request)
	if err != nil {
		return request, err
	}
	request.pegInClaimAmounts = amounts
	return request, nil
}

func (useCase *ClaimPegInUseCase) shouldSendClaim(
	ctx context.Context,
	rskAddress, depositTxID string,
) (send bool, createdAt time.Time, err error) {
	stored, err := useCase.claims.Get(ctx, rskAddress, depositTxID)
	if err != nil {
		return false, time.Time{}, err
	}
	if stored == nil {
		return true, time.Now().UTC(), nil
	}
	switch stored.State {
	case rootstock.PegInClaimRetryableFailure:
		return true, stored.CreatedAt, nil
	case rootstock.PegInClaimSubmitting, rootstock.PegInClaimClaimed:
		send, err = useCase.recheckStoredClaim(ctx, *stored)
		return send, stored.CreatedAt, err
	default:
		log.Debug(LogPegInClaimAlreadyStored(rskAddress, depositTxID, stored.State))
		return false, time.Time{}, nil
	}
}

func (useCase *ClaimPegInUseCase) confirmedDepositAmount(watch rootstock.PegInWatch, depositTxID string) (*entities.Wei, error) {
	tx, err := useCase.rpc.Btc.GetTransactionInfo(depositTxID)
	if err != nil {
		return nil, err
	}
	outputs := tx.UTXOsToAddress(watch.BtcAddress)
	if len(outputs) == 0 {
		return nil, fmt.Errorf("%w: %s", DepositOutputNotFoundError, depositTxID)
	}
	amount := outputs[0]
	required, err := useCase.contracts.FlyoverConfigurations.GetRequiredPegInBtcConfirmations(amount)
	if err != nil {
		return nil, err
	}
	if tx.Confirmations < required {
		log.Debug(LogPegInClaimWaitingForConfirmations(watch.RskAddress, depositTxID, tx.Confirmations, required))
		return nil, errPegInClaimSkipped
	}
	return amount, nil
}

func (useCase *ClaimPegInUseCase) checkNotHardPaused(rskAddress, depositTxID string) error {
	level, err := useCase.contracts.PauseRegistry.PauseLevel()
	if err != nil {
		return err
	}
	if level == blockchain.PauseLevelHard {
		log.Debug(LogPegInClaimHardPaused(rskAddress, depositTxID))
		return errPegInClaimSkipped
	}
	return nil
}

func (useCase *ClaimPegInUseCase) depositTransaction(depositTxID string) ([]byte, error) {
	rawTx, err := useCase.rpc.Btc.GetRawTransaction(depositTxID)
	if err != nil {
		return nil, err
	}
	if len(rawTx) > MaxPeginDepositTxSize {
		return nil, fmt.Errorf("%w: deposit %s has %d bytes", DataCapExceededError, depositTxID, len(rawTx))
	}
	return rawTx, nil
}

func (useCase *ClaimPegInUseCase) claimAmounts(
	deposit pegInDeposit,
	amount *entities.Wei,
	configuration blockchain.PegInConfiguration,
) (pegInClaimAmounts, error) {
	if amount.Cmp(configuration.MinAmount) < 0 {
		log.Debug(LogPegInClaimBelowMinimum(deposit.rskAddress, deposit.depositTxID, amount, configuration.MinAmount))
		return pegInClaimAmounts{}, errPegInClaimBelowMinimum
	}
	cappedAmount := amount
	if amount.Cmp(configuration.MaxAmount) > 0 {
		cappedAmount = configuration.MaxAmount
	}
	fee, err := useCase.contracts.FlyoverConfigurations.CalculatePegInFee(cappedAmount)
	if err != nil {
		return pegInClaimAmounts{}, err
	}
	if cappedAmount.Cmp(fee) < 0 {
		log.Debug(LogPegInClaimFeeAboveAmount(deposit.rskAddress, deposit.depositTxID, cappedAmount, fee))
		return pegInClaimAmounts{}, errPegInClaimSkipped
	}
	return pegInClaimAmounts{
		amount: amount,
		fee:    fee,
		gasFee: entities.NewWei(0),
		value:  new(entities.Wei).Sub(cappedAmount, fee),
	}, nil
}

func (useCase *ClaimPegInUseCase) claimGasPrice(ctx context.Context, maxAboveBaseFee uint64) (*entities.Wei, error) {
	suggested, err := useCase.rpc.Rsk.GasPrice(ctx)
	if err != nil {
		return nil, err
	}
	minimum, err := useCase.rpc.Rsk.MinimumGasPrice(ctx)
	if err != nil {
		return nil, err
	}
	return useCase.cappedGasPrice(suggested, minimum, maxAboveBaseFee), nil
}

func (useCase *ClaimPegInUseCase) cappedGasPrice(suggested, minimum *entities.Wei, maxAboveBaseFee uint64) *entities.Wei {
	price := suggested
	if ceiling := useCase.gasPriceCeiling(minimum, maxAboveBaseFee); price.Cmp(ceiling) > 0 {
		price = ceiling
	}
	if price.Cmp(minimum) < 0 {
		price = minimum
	}
	if price.Cmp(suggested) < 0 {
		log.Debug(LogPegInClaimGasPriceCapped(suggested, price))
	}
	return price
}

func (useCase *ClaimPegInUseCase) gasPriceCeiling(minimum *entities.Wei, maxAboveBaseFee uint64) *entities.Wei {
	ceiling := new(big.Int).Mul(minimum.AsBigInt(), new(big.Int).SetUint64(contractBasisPoints+maxAboveBaseFee))
	ceiling.Quo(ceiling, big.NewInt(contractBasisPoints))
	ceiling.Mul(ceiling, big.NewInt(claimGasPriceMarginPercent))
	return entities.NewBigWei(ceiling.Quo(ceiling, big.NewInt(100)))
}

func (useCase *ClaimPegInUseCase) requestParams(
	rskAddress, depositTxID string,
	rawTx []byte,
) (blockchain.RequestPegInParams, error) {
	block, err := useCase.rpc.Btc.GetTransactionBlockInfo(depositTxID)
	if err != nil {
		return blockchain.RequestPegInParams{}, err
	}
	merkleBranch, err := useCase.rpc.Btc.BuildMerkleBranch(depositTxID)
	if err != nil {
		return blockchain.RequestPegInParams{}, err
	}
	return blockchain.RequestPegInParams{
		RskAddress:         rskAddress,
		BtcRawTx:           rawTx,
		BtcBlockHeaderHash: block.Hash,
		MerkleBranchPath:   merkleBranch.Path,
		MerkleBranchHashes: merkleBranch.Hashes,
	}, nil
}

func (useCase *ClaimPegInUseCase) pegInID(rskAddress, depositTxID string) (string, error) {
	rskAddressBytes, err := blockchain.DecodeStringTrimPrefix(rskAddress)
	if err != nil {
		return "", err
	}
	depositTxIDBytes, err := hex.DecodeString(depositTxID)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(useCase.hashFunction(rskAddressBytes, depositTxIDBytes)), nil
}

func (useCase *ClaimPegInUseCase) requiredFronting(request pegInClaimRequest) (pegInClaimAmounts, error) {
	value, err := useCase.contracts.PegIn.RequiredPegInFronting(
		blockchain.NewTransactionConfig(request.value, 0, request.gasPrice),
		request.params,
	)
	if errors.Is(err, blockchain.GasFeeTooHighError) {
		log.Warn(LogPegInClaimGasFeeTooHigh(request.watch.RskAddress, request.depositTxID, request.gasPrice))
		return pegInClaimAmounts{}, errPegInClaimSkipped
	}
	if errors.Is(err, blockchain.InvalidOpReturnError) || errors.Is(err, blockchain.CallGasOutOfRangeError) {
		log.Info(LogPegInClaimRejectedDeposit(request.watch.RskAddress, request.depositTxID, err))
		return pegInClaimAmounts{}, errPegInClaimRejected
	}
	for _, skipped := range skippedDryRunErrors {
		if errors.Is(err, skipped) {
			log.Debug(LogPegInClaimNotClaimable(request.watch.RskAddress, request.depositTxID, err))
			return pegInClaimAmounts{}, errPegInClaimSkipped
		}
	}
	if err != nil {
		return pegInClaimAmounts{}, err
	}
	if value.Cmp(entities.NewWei(0)) == 0 {
		log.Debug(LogPegInClaimNothingToFront(request.watch.RskAddress, request.depositTxID))
		return pegInClaimAmounts{}, errPegInClaimSkipped
	}
	available := new(entities.Wei).Add(request.value, request.gasFee)
	return request.withGasFee(available.Sub(available, value)), nil
}

func (useCase *ClaimPegInUseCase) addOnChainClaim(ctx context.Context, request pegInClaimRequest) error {
	record, err := useCase.contracts.PegIn.GetPegInClaim(request.pegInID)
	if err != nil {
		return err
	}
	request.pegInClaimAmounts = request.withGasFee(record.GasFeeAtClaim)
	claim := request.newClaim(useCase.onChainClaimState(record))
	claim.CallSuccess = claim.State == rootstock.PegInClaimClaimed && record.Success
	if claim.TxHash, err = useCase.onChainClaimTxHash(ctx, claim, record); err != nil {
		return err
	}
	err = useCase.claims.Add(ctx, claim)
	if errors.Is(err, rootstock.PegInClaimExistsError) {
		return nil
	} else if err != nil {
		return err
	}
	useCase.logOnChainClaim(claim, record, "")
	return nil
}

func (useCase *ClaimPegInUseCase) submitClaim(ctx context.Context, request pegInClaimRequest) error {
	useCase.peginLiquidityMutex.Lock()
	defer useCase.peginLiquidityMutex.Unlock()

	gas, err := useCase.estimateClaimGas(request)
	if errors.Is(err, blockchain.PegInAlreadyProcessedError) {
		return useCase.addOnChainClaim(ctx, request)
	} else if err != nil {
		return err
	}

	useCase.rskWalletMutex.Lock()
	request, gas, err = useCase.repricedAfterFunding(ctx, request, gas)
	if err != nil {
		useCase.rskWalletMutex.Unlock()
		if errors.Is(err, blockchain.PegInAlreadyProcessedError) {
			return useCase.addOnChainClaim(ctx, request)
		}
		return err
	}
	claim, err := useCase.addFundedClaim(ctx, request, gas)
	if err != nil {
		useCase.rskWalletMutex.Unlock()
		return err
	}
	receipt, sendErr := useCase.contracts.PegIn.RequestPegIn(
		blockchain.NewTransactionConfig(request.value, gas.limit, gas.price),
		request.params,
	)
	useCase.rskWalletMutex.Unlock()
	return useCase.updateSentClaim(context.WithoutCancel(ctx), claim, receipt, sendErr)
}

func (useCase *ClaimPegInUseCase) repricedAfterFunding(
	ctx context.Context,
	request pegInClaimRequest,
	gas pegInClaimGas,
) (repriced pegInClaimRequest, repricedGas pegInClaimGas, err error) {
	if err = useCase.ensureWalletCoversClaim(ctx, request, gas); err != nil {
		return request, gas, err
	}
	if repriced, err = useCase.pricedRequest(ctx, request); err != nil {
		return repriced, gas, err
	}
	repricedGas, err = useCase.estimateClaimGas(repriced)
	return repriced, repricedGas, err
}

func (useCase *ClaimPegInUseCase) addFundedClaim(
	ctx context.Context,
	request pegInClaimRequest,
	gas pegInClaimGas,
) (rootstock.PegInClaim, error) {
	if err := useCase.ensureWalletCoversClaim(ctx, request, gas); err != nil {
		return rootstock.PegInClaim{}, err
	}
	claim := request.newClaim(rootstock.PegInClaimSubmitting)
	err := useCase.claims.Add(ctx, claim)
	if errors.Is(err, rootstock.PegInClaimExistsError) {
		log.Debug(LogPegInClaimStoredMeanwhile(claim.RskAddress, claim.DepositTxID))
		return rootstock.PegInClaim{}, errPegInClaimSkipped
	}
	return claim, err
}

type pegInClaimGas struct {
	limit uint64
	price *entities.Wei
}

func (gas pegInClaimGas) cost() *entities.Wei {
	return new(entities.Wei).Mul(gas.price, entities.NewUWei(gas.limit))
}

func (useCase *ClaimPegInUseCase) estimateClaimGas(request pegInClaimRequest) (pegInClaimGas, error) {
	limit, err := useCase.contracts.PegIn.EstimateRequestPegInGas(
		blockchain.NewTransactionConfig(request.value, 0, request.gasPrice),
		request.params,
	)
	if err != nil {
		return pegInClaimGas{}, err
	}
	return pegInClaimGas{limit: limit, price: request.gasPrice}, nil
}

func (useCase *ClaimPegInUseCase) ensureWalletCoversClaim(ctx context.Context, request pegInClaimRequest, gas pegInClaimGas) error {
	balance, err := useCase.rskWallet.GetBalance(ctx)
	if err != nil {
		return err
	}
	required := new(entities.Wei).Add(request.value, gas.cost())
	if balance.Cmp(required) >= 0 {
		return nil
	}
	if err = useCase.withdrawContractBalance(request, balance, required); err != nil {
		return err
	}
	if balance, err = useCase.rskWallet.GetBalance(ctx); err != nil {
		return err
	}
	if balance.Cmp(required) < 0 {
		log.Warn(LogPegInClaimInsufficientBalance(request.watch.RskAddress, request.depositTxID, balance, required))
		return errPegInClaimSkipped
	}
	return nil
}

func (useCase *ClaimPegInUseCase) withdrawContractBalance(request pegInClaimRequest, walletBalance, required *entities.Wei) error {
	contractBalance, err := useCase.contracts.PegIn.GetBalance(useCase.provider.RskAddress())
	if err != nil {
		return err
	}
	if new(entities.Wei).Add(walletBalance, contractBalance).Cmp(required) < 0 {
		log.Warn(LogPegInClaimInsufficientFunds(request.watch.RskAddress, request.depositTxID, walletBalance, contractBalance, required))
		return errPegInClaimSkipped
	}
	log.Info(LogPegInClaimWithdrawingContractBalance(request.watch.RskAddress, request.depositTxID, contractBalance))
	return useCase.contracts.PegIn.Withdraw(contractBalance)
}

func (useCase *ClaimPegInUseCase) updateSentClaim(
	ctx context.Context,
	claim rootstock.PegInClaim,
	receipt blockchain.TransactionReceipt,
	sendErr error,
) error {
	claim.TxHash = receipt.TransactionHash
	claim.UpdatedAt = time.Now().UTC()
	if errors.Is(sendErr, blockchain.PegInAlreadyProcessedError) {
		return useCase.updateProcessedClaim(ctx, claim, sendErr)
	}
	var event blockchain.PegInRequestedEvent
	var eventErr error
	switch {
	case sendErr == nil:
		claim.State = rootstock.PegInClaimClaimed
		event, eventErr = useCase.contracts.PegIn.PegInRequestedEvent(receipt)
		claim.CallSuccess = event.CallSuccess
		if eventErr == nil {
			claim.GasFee = event.GasFee
		}
	case claim.TxHash == "" || errors.Is(sendErr, blockchain.TxFailedError):
		claim.State = rootstock.PegInClaimRetryableFailure
		claim.TxHash = ""
	}
	if err := useCase.claims.Update(ctx, claim); err != nil {
		return errors.Join(sendErr, err)
	}
	if claim.State == rootstock.PegInClaimClaimed {
		useCase.logClaimed(claim, event, eventErr)
		return nil
	}
	return sendErr
}

func (useCase *ClaimPegInUseCase) updateProcessedClaim(ctx context.Context, claim rootstock.PegInClaim, sendErr error) error {
	record, err := useCase.contracts.PegIn.GetPegInClaim(claim.PegInID)
	if err == nil {
		_, err = useCase.storeOnChainClaim(ctx, claim, record)
		return err
	}
	updateErr := useCase.claims.Update(ctx, claim)
	return errors.Join(sendErr, err, updateErr)
}

func (useCase *ClaimPegInUseCase) logClaimed(claim rootstock.PegInClaim, event blockchain.PegInRequestedEvent, eventErr error) {
	log.Info(LogPegInClaimed(claim.RskAddress, claim.DepositTxID, claim.TxHash, claim.PegInID))
	if eventErr != nil {
		log.Error(LogPegInClaimEventUnreadable(claim.DepositTxID, claim.TxHash, eventErr))
		return
	}
	if event.PegInID != claim.PegInID {
		log.Error(LogPegInClaimIdMismatch(claim.DepositTxID, claim.PegInID, event.PegInID))
	}
	if !strings.EqualFold(event.Destination, claim.RskAddress) {
		log.Info(LogPegInClaimCalledContract(claim.DepositTxID, claim.TxHash, event.Destination))
	}
	if !event.CallSuccess {
		log.Warn(LogPegInClaimUserPaymentFailed(event.Destination, claim.DepositTxID, claim.TxHash))
	}
}
