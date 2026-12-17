package bitcoin

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/btcsuite/btcd/btcjson"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript"
	"github.com/btcsuite/btcd/wire"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/bitcoin/btcclient"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/account"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/utils"
	log "github.com/sirupsen/logrus"
)

const (
	changePositionSimple       = 1 // For transactions without OP_RETURN (2 outputs: recipient + change)
	changePositionWithOpReturn = 2 // For transactions with OP_RETURN (3 outputs: recipient + OP_RETURN + change)
	DerivativeWalletId         = "rsk-wallet"
)

var (
	ErrWalletScanning = errors.New("bitcoin wallet is currently scanning")
)

type DerivativeWallet struct {
	conn         *Connection
	rskAccount   *account.RskAccount
	sentPayments paymentIndex
}

type opReturnPayment struct {
	address        btcutil.Address
	amount         btcutil.Amount
	opReturnScript []byte
}

func NewDerivativeWallet(
	conn *Connection,
	rskAccount *account.RskAccount,
) (blockchain.BitcoinWallet, error) {
	if conn.WalletId != DerivativeWalletId {
		return nil, errors.New("derivative wallet can only be created with wallet id " + DerivativeWalletId)
	}
	if _, err := rskAccount.BtcAddress(); err != nil {
		return nil, errors.New("derivative wallet can only be used if RSK account has derivation enabled")
	}
	wallet := &DerivativeWallet{conn: conn, rskAccount: rskAccount}
	err := wallet.initWallet()
	if err != nil {
		return nil, err
	}
	return wallet, nil
}

func (wallet *DerivativeWallet) initWallet() error {
	const addressVerificationErrorTemplate = "error while verifying wallet has address: %w"
	var err error
	var info *btcjson.GetWalletInfoResult
	var btcAddress btcutil.Address
	var addressInfo *btcjson.GetAddressInfoResult

	if info, err = wallet.conn.client.GetWalletInfo(); err != nil || info.WalletName != wallet.conn.WalletId {
		if info, err = wallet.createWallet(); err != nil {
			return err
		}
	}
	_, ok := info.Scanning.Value.(btcjson.ScanProgress)
	if ok {
		return fmt.Errorf("wallet is still scanning, please wait for the scan to finish before initializing the server again: %w", ErrWalletScanning)
	}

	if btcAddress, err = wallet.rskAccount.BtcAddress(); err != nil {
		return fmt.Errorf(addressVerificationErrorTemplate, err)
	}

	if addressInfo, err = wallet.conn.client.GetAddressInfo(btcAddress.EncodeAddress()); err != nil {
		return fmt.Errorf(addressVerificationErrorTemplate, err)
	} else if !addressInfo.Solvable || !addressInfo.IsWatchOnly {
		return wallet.importPublicKey()
	}

	return nil
}

func (wallet *DerivativeWallet) createWallet() (*btcjson.GetWalletInfoResult, error) {
	if _, err := wallet.conn.client.LoadWallet(wallet.conn.WalletId); err == nil {
		return wallet.conn.client.GetWalletInfo()
	}
	log.Infof("Wallet not found to be loaded, creating wallet %s...", wallet.conn.WalletId)
	err := wallet.conn.client.CreateReadonlyWallet(btcclient.ReadonlyWalletRequest{
		WalletName:         wallet.conn.WalletId,
		DisablePrivateKeys: true,
		Blank:              true,
		AvoidReuse:         false,
		Descriptors:        false,
	})

	if err != nil {
		return nil, fmt.Errorf("error while creating %s wallet: %w", wallet.conn.WalletId, err)
	}
	return wallet.conn.client.GetWalletInfo()
}

func (wallet *DerivativeWallet) importPublicKey() error {
	const errorTemplate = "error while importing public key: %w"
	pubKey, err := wallet.rskAccount.BtcPubKey()
	if err != nil {
		return fmt.Errorf(errorTemplate, err)
	}
	err = wallet.conn.client.ImportPubKey(pubKey)
	if err != nil {
		return fmt.Errorf(errorTemplate, err)
	}
	err = wallet.conn.client.ImportAddressRescan(wallet.Address(), "", true)
	if err != nil {
		return fmt.Errorf(errorTemplate, err)
	}
	return fmt.Errorf("public key imported, rescan started, please wait for the rescan process to finish before initializing the server again: %w", ErrWalletScanning)
}

func (wallet *DerivativeWallet) EstimateTxFees(toAddress string, value *entities.Wei) (blockchain.BtcFeeEstimation, error) {
	const quoteHashLength = 32

	if _, err := btcutil.DecodeAddress(toAddress, wallet.conn.NetworkParams); err != nil {
		return blockchain.BtcFeeEstimation{}, err
	}
	if err := EnsureLoadedBtcWallet(wallet.conn); err != nil {
		return blockchain.BtcFeeEstimation{}, err
	}

	rawTx, err := wallet.buildRawTransactionWithOpReturn(toAddress, value, make([]byte, quoteHashLength))
	if err != nil {
		return blockchain.BtcFeeEstimation{}, err
	}

	opts, err := wallet.buildFundRawTransactionOpts(changePositionWithOpReturn, false)
	if err != nil {
		return blockchain.BtcFeeEstimation{}, err
	}

	fundedTx, err := wallet.conn.client.FundRawTransaction(rawTx, opts, nil)
	if isInsufficientFundsError(err) {
		return blockchain.BtcFeeEstimation{}, fmt.Errorf("%w: %w", blockchain.BtcInsufficientFundsError, err)
	} else if err != nil {
		return blockchain.BtcFeeEstimation{}, err
	}
	if err = validateBtcTxInputCount(len(fundedTx.Transaction.TxIn)); err != nil {
		return blockchain.BtcFeeEstimation{}, err
	}

	return blockchain.BtcFeeEstimation{
		Value:   entities.SatoshiToWei(uint64(fundedTx.Fee)),
		FeeRate: utils.NewBigFloat64(*opts.FeeRate),
	}, nil
}

func (wallet *DerivativeWallet) GetBalance() (*entities.Wei, error) {
	var amount btcutil.Amount
	balance := new(entities.Wei)

	btcAddress, err := wallet.rskAccount.BtcAddress()
	if err != nil {
		return nil, err
	}
	if err = EnsureLoadedBtcWallet(wallet.conn); err != nil {
		return nil, err
	}

	utxos, err := wallet.conn.client.ListUnspentMinMaxAddresses(
		MinConfirmationsForUtxos,
		MaxConfirmationsForUtxos,
		[]btcutil.Address{btcAddress},
	)
	if err != nil {
		return nil, err
	}

	for _, utxo := range utxos {
		if amount, err = btcutil.NewAmount(utxo.Amount); err != nil {
			return nil, err
		}
		if utxo.Confirmations > 0 {
			balance.Add(balance, entities.SatoshiToWei(uint64(amount.ToUnit(btcutil.AmountSatoshi))))
		}
	}
	return balance, nil
}

func (wallet *DerivativeWallet) Send(address string, value *entities.Wei) (blockchain.BitcoinTransactionResult, error) {
	if err := EnsureLoadedBtcWallet(wallet.conn); err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	rawTx, err := wallet.buildRawTransaction(address, value)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	opts, err := wallet.buildFundRawTransactionOpts(changePositionSimple, true)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}
	fundedTx, err := wallet.conn.client.FundRawTransaction(rawTx, opts, nil)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	signedTx, err := wallet.signFundedTransaction(fundedTx)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	log.Infof("Sending %v BTC to %s\n", value.ToRbtc(), address)
	txHash, err := wallet.conn.client.SendRawTransaction(signedTx, false)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	// Convert fee from satoshis to wei
	feeSatoshis := uint64(fundedTx.Fee)
	feeWei := entities.SatoshiToWei(feeSatoshis)

	return blockchain.BitcoinTransactionResult{
		Hash: txHash.String(),
		Fee:  feeWei,
	}, nil
}

func (wallet *DerivativeWallet) SendWithOpReturn(address string, value *entities.Wei, opReturnContent []byte) (blockchain.BitcoinTransactionResult, error) {
	if err := EnsureLoadedBtcWallet(wallet.conn); err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	rawTx, err := wallet.buildRawTransactionWithOpReturn(address, value, opReturnContent)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	opts, err := wallet.buildFundRawTransactionOpts(changePositionWithOpReturn, true)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}
	fundedTx, err := wallet.conn.client.FundRawTransaction(rawTx, opts, nil)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}
	if err = validateBtcTxInputCount(len(fundedTx.Transaction.TxIn)); err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}
	defer wallet.unlockUtxos(fundedTx.Transaction)
	signedTx, err := wallet.signFundedTransaction(fundedTx)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	log.Infof("Sending %v BTC to %s\n", value.ToRbtc(), address)
	txHash, err := wallet.conn.client.SendRawTransaction(signedTx, false)
	if err != nil {
		return blockchain.BitcoinTransactionResult{}, err
	}

	// Convert fee from satoshis to wei
	feeSatoshis := uint64(fundedTx.Fee)
	feeWei := entities.SatoshiToWei(feeSatoshis)

	return blockchain.BitcoinTransactionResult{
		Hash: txHash.String(),
		Fee:  feeWei,
	}, nil
}

func (wallet *DerivativeWallet) CreateUnfundedTransactionWithOpReturn(address string, value *entities.Wei, opReturnContent []byte) ([]byte, error) {
	rawTx, err := wallet.buildRawTransactionWithOpReturn(address, value, opReturnContent)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	err = rawTx.Serialize(&buf)
	if err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func (wallet *DerivativeWallet) ImportAddress(address string) error {
	return errors.New("address importing is not supported in this type of wallet")
}

func (wallet *DerivativeWallet) RescanBlockchain(fromHeight int64) (blockchain.BitcoinRescanResult, error) {
	return blockchain.BitcoinRescanResult{}, errors.New("address importing is not supported in this type of wallet")
}

func (wallet *DerivativeWallet) GetTransactions(address string) ([]blockchain.BitcoinTransactionInformation, error) {
	if err := EnsureLoadedBtcWallet(wallet.conn); err != nil {
		return nil, err
	}
	return getTransactionsToAddress(address, wallet.conn.NetworkParams, wallet.conn.client)
}

func (wallet *DerivativeWallet) GetTransaction(hash string) (blockchain.BitcoinTransactionInformation, error) {
	if err := EnsureLoadedBtcWallet(wallet.conn); err != nil {
		return blockchain.BitcoinTransactionInformation{}, err
	}
	return getWalletTransaction(hash, wallet.conn.client)
}

func (wallet *DerivativeWallet) GetUnspentOutputs(addresses []string) ([]blockchain.BitcoinUnspentOutput, error) {
	if len(addresses) == 0 {
		return []blockchain.BitcoinUnspentOutput{}, nil
	}
	if err := EnsureLoadedBtcWallet(wallet.conn); err != nil {
		return nil, err
	}
	return getUnspentOutputs(addresses, wallet.conn.NetworkParams, wallet.conn.client)
}

func (wallet *DerivativeWallet) FindPaymentWithOpReturn(address string, value *entities.Wei, opReturnContent []byte) (payment blockchain.BitcoinWalletPayment, found bool, err error) {
	if err = EnsureLoadedBtcWallet(wallet.conn); err != nil {
		return blockchain.BitcoinWalletPayment{}, false, err
	}
	expected, err := wallet.newOpReturnPayment(address, value, opReturnContent)
	if err != nil {
		return blockchain.BitcoinWalletPayment{}, false, err
	}
	key := paymentKey{address: expected.address.EncodeAddress(), satoshis: expected.amount}

	wallet.sentPayments.mutex.Lock()
	defer wallet.sentPayments.mutex.Unlock()
	if err = wallet.sentPayments.refresh(wallet.conn.client); err != nil {
		return blockchain.BitcoinWalletPayment{}, false, fmt.Errorf("error reading wallet payments: %w", err)
	}
	for txid := range wallet.sentPayments.txids[key] {
		if payment, found, err = wallet.matchPayment(txid, expected.opReturnScript); err != nil || found {
			return payment, found, err
		}
	}
	return blockchain.BitcoinWalletPayment{}, false, nil
}

func (wallet *DerivativeWallet) matchPayment(txid string, opReturnScript []byte) (payment blockchain.BitcoinWalletPayment, found bool, err error) {
	hash, err := chainhash.NewHashFromStr(txid)
	if err != nil {
		return blockchain.BitcoinWalletPayment{}, false, err
	}
	walletTx, err := wallet.conn.client.GetTransaction(hash)
	if err != nil {
		return blockchain.BitcoinWalletPayment{}, false, err
	}
	rawTx, err := hex.DecodeString(walletTx.Hex)
	if err != nil {
		return blockchain.BitcoinWalletPayment{}, false, err
	}
	var tx wire.MsgTx
	if err = tx.Deserialize(bytes.NewReader(rawTx)); err != nil {
		return blockchain.BitcoinWalletPayment{}, false, err
	}
	hasQuoteHash := slices.ContainsFunc(tx.TxOut, func(output *wire.TxOut) bool {
		return bytes.Equal(output.PkScript, opReturnScript)
	})
	if !hasQuoteHash {
		return blockchain.BitcoinWalletPayment{}, false, nil
	}
	fee, err := sentAmount(walletTx.Fee)
	if err != nil {
		return blockchain.BitcoinWalletPayment{}, false, err
	}
	return blockchain.BitcoinWalletPayment{
		Hash:          txid,
		Fee:           entities.SatoshiToWei(uint64(fee)),
		Confirmations: walletTx.Confirmations,
	}, true, nil
}

func (wallet *DerivativeWallet) Address() string {
	address, err := wallet.rskAccount.BtcAddress()
	if err != nil {
		log.Errorf("error while getting address from rsk account %v", err)
		return ""
	}
	return address.EncodeAddress()
}

func (wallet *DerivativeWallet) Unlock() error {
	return errors.New("derivative wallet does not support unlocking as it is a watch-only wallet")
}

// MinimumEstimatedConfirmations is the slowest confirmation target, in Bitcoin blocks, for which
// the wallet uses the node's fee estimate without raising it. A payment sent with such a fee can
// take one block more than the target of one block to get its first confirmation.
const MinimumEstimatedConfirmations = 2

func (wallet *DerivativeWallet) estimateFeeRate() (*float64, error) {
	const (
		confirmationTargetForEstimation = 1
		extraFeeMultiplier              = 0.1
		estimationMaxDecimals           = 8
	)
	estimationResult, err := wallet.conn.client.EstimateSmartFee(confirmationTargetForEstimation, &btcjson.EstimateModeEconomical)
	if err != nil {
		return nil, err
	} else if len(estimationResult.Errors) != 0 {
		return nil, errors.New(estimationResult.Errors[0])
	}
	// add 10% to the fee rate if result still over the target for the estimation
	if estimationResult.Blocks > confirmationTargetForEstimation && estimationResult.Blocks != MinimumEstimatedConfirmations {
		return btcjson.Float64(utils.RoundToNDecimals(*estimationResult.FeeRate+*estimationResult.FeeRate*extraFeeMultiplier, estimationMaxDecimals)), nil
	}
	return btcjson.Float64(utils.RoundToNDecimals(*estimationResult.FeeRate, estimationMaxDecimals)), nil
}

func (wallet *DerivativeWallet) buildFundRawTransactionOpts(changePos int, lockUnspent bool) (btcjson.FundRawTransactionOpts, error) {
	feeRate, err := wallet.estimateFeeRate()
	if err != nil {
		return btcjson.FundRawTransactionOpts{}, err
	}
	changeAddress, err := wallet.rskAccount.BtcAddress()
	if err != nil {
		return btcjson.FundRawTransactionOpts{}, err
	}
	return btcjson.FundRawTransactionOpts{
		ChangeAddress:   btcjson.String(changeAddress.EncodeAddress()),
		ChangePosition:  btcjson.Int(changePos),
		IncludeWatching: btcjson.Bool(true),
		LockUnspents:    btcjson.Bool(lockUnspent),
		FeeRate:         feeRate,
		Replaceable:     btcjson.Bool(true),
	}, nil
}

func (wallet *DerivativeWallet) Shutdown(closeChannel chan<- bool) {
	wallet.conn.Shutdown(closeChannel)
}

func (wallet *DerivativeWallet) signFundedTransaction(fundedTx *btcjson.FundRawTransactionResult) (*wire.MsgTx, error) {
	var signedTx *wire.MsgTx
	var complete bool
	var err error
	signingErr := wallet.rskAccount.UsePrivateKeyWif(func(wif *btcutil.WIF) error {
		signedTx, complete, err = wallet.conn.client.SignRawTransactionWithKey(fundedTx.Transaction, []string{wif.String()})
		if err != nil {
			return err
		} else if !complete {
			return errors.New("trying to send a transaction without a complete set of signatures")
		}
		return nil
	})
	if signingErr != nil {
		return nil, signingErr
	}
	return signedTx, nil
}

func (wallet *DerivativeWallet) buildRawTransaction(address string, value *entities.Wei) (*wire.MsgTx, error) {
	decodedAddress, err := btcutil.DecodeAddress(address, wallet.conn.NetworkParams)
	if err != nil {
		return nil, err
	}

	satoshis, _ := value.ToSatoshi().Float64()
	output := map[btcutil.Address]btcutil.Amount{decodedAddress: btcutil.Amount(satoshis)}
	rawTx, err := wallet.conn.client.CreateRawTransaction(nil, output, nil)
	if err != nil {
		return nil, err
	}

	return rawTx, nil
}

func (wallet *DerivativeWallet) buildRawTransactionWithOpReturn(address string, value *entities.Wei, opReturnContent []byte) (*wire.MsgTx, error) {
	payment, err := wallet.newOpReturnPayment(address, value, opReturnContent)
	if err != nil {
		return nil, err
	}

	output := map[btcutil.Address]btcutil.Amount{payment.address: payment.amount}
	rawTx, err := wallet.conn.client.CreateRawTransaction(nil, output, nil)
	if err != nil {
		return nil, err
	}
	rawTx.AddTxOut(wire.NewTxOut(0, payment.opReturnScript))

	return rawTx, nil
}

// The send and FindPaymentWithOpReturn both call newOpReturnPayment, so the lookup searches for the
// same address and amount that the send pays.
func (wallet *DerivativeWallet) newOpReturnPayment(address string, value *entities.Wei, opReturnContent []byte) (opReturnPayment, error) {
	decodedAddress, err := btcutil.DecodeAddress(address, wallet.conn.NetworkParams)
	if err != nil {
		return opReturnPayment{}, err
	}
	opReturnScript, err := txscript.NullDataScript(opReturnContent)
	if err != nil {
		return opReturnPayment{}, err
	}
	satoshis, _ := value.ToSatoshi().Float64()
	return opReturnPayment{address: decodedAddress, amount: btcutil.Amount(satoshis), opReturnScript: opReturnScript}, nil
}

func (wallet *DerivativeWallet) unlockUtxos(tx *wire.MsgTx) {
	if tx == nil {
		return
	}
	outpoints := make([]*wire.OutPoint, 0, len(tx.TxIn))
	for _, input := range tx.TxIn {
		if input != nil {
			outpoints = append(outpoints, &input.PreviousOutPoint)
		}
	}
	if len(outpoints) == 0 {
		return
	}
	err := wallet.conn.client.LockUnspent(true, outpoints)
	if err == nil || btcclient.IsLockUnspentAlreadyUnlocked(err) {
		return
	}
	log.Errorf(
		"error unlocking utxos for transaction %s: %v",
		tx.TxHash(),
		btcclient.WrapRPCError(btcclient.MethodLockUnspent, err),
	)
}

func isInsufficientFundsError(err error) bool {
	var rpcErr *btcjson.RPCError
	if !errors.As(err, &rpcErr) {
		return false
	}
	return rpcErr.Code == btcjson.ErrRPCWalletInsufficientFunds ||
		(rpcErr.Code == btcjson.ErrRPCWallet && strings.Contains(strings.ToLower(rpcErr.Message), "insufficient funds"))
}
