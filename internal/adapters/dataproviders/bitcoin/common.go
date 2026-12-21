package bitcoin

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/btcsuite/btcd/btcjson"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/btcutil/base58"
	"github.com/btcsuite/btcd/btcutil/bech32"
	"github.com/btcsuite/btcd/btcutil/bloom"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript"
	"github.com/btcsuite/btcd/wire"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/bitcoin/btcclient"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	log "github.com/sirupsen/logrus"
	"math/big"
	"slices"
)

const (
	BtcToSatoshi             = 100000000
	MaxConfirmationsForUtxos = 9999999
	MinConfirmationsForUtxos = 1
	// MaxBtcTxInputs is the maximum number of inputs that can be used in a transaction.
	// This is a safety measure to prevent the creation of transactions that are too large
	// to be processed by the smart contracts.
	MaxBtcTxInputs = 50
)

func DecodeAddress(address string) ([]byte, error) {
	if blockchain.IsBtcP2PKHAddress(address) || blockchain.IsBtcP2SHAddress(address) {
		return DecodeAddressBase58(address, true)
	} else if blockchain.IsBtcP2WPKHAddress(address) || blockchain.IsBtcP2WSHAddress(address) || blockchain.IsBtcP2TRAddress(address) {
		return decodeAddressBech32(address)
	}
	return nil, blockchain.BtcAddressNotSupportedError
}

// supportedOutputScriptClasses are the script types whose address pays back to the same script.
// ExtractPkScriptAddrs also gives addresses for other types, for example the P2PKH address for a
// bare public key, and paying that address would not pay the script.
var supportedOutputScriptClasses = []txscript.ScriptClass{
	txscript.PubKeyHashTy,
	txscript.ScriptHashTy,
	txscript.WitnessV0PubKeyHashTy,
	txscript.WitnessV0ScriptHashTy,
	txscript.WitnessV1TaprootTy,
}

func OutputScriptToAddress(script []byte, params *chaincfg.Params) (string, error) {
	class, addresses, _, err := txscript.ExtractPkScriptAddrs(script, params)
	if err != nil {
		return "", err
	}
	if !slices.Contains(supportedOutputScriptClasses, class) || len(addresses) != 1 {
		return "", blockchain.BtcAddressNotSupportedError
	}
	return addresses[0].EncodeAddress(), nil
}

func EncodeAddress(addressBytes []byte, params *chaincfg.Params) (string, error) {
	if len(addressBytes) == 0 {
		return "", blockchain.BtcAddressNotSupportedError
	}
	if isBase58AddressBytes(addressBytes, params) {
		return base58.CheckEncode(addressBytes[1:], addressBytes[0]), nil
	}
	return encodeAddressBech32(addressBytes, params)
}

func isBase58AddressBytes(addressBytes []byte, params *chaincfg.Params) bool {
	if len(addressBytes) != 21 {
		return false
	}
	version := addressBytes[0]
	return version == params.PubKeyHashAddrID || version == params.ScriptHashAddrID
}

func encodeAddressBech32(addressBytes []byte, params *chaincfg.Params) (string, error) {
	witnessVersion := addressBytes[0]
	program := addressBytes[1:]
	var address btcutil.Address
	var err error
	switch {
	case witnessVersion == 0 && len(program) == 20:
		address, err = btcutil.NewAddressWitnessPubKeyHash(program, params)
	case witnessVersion == 0 && len(program) == 32:
		address, err = btcutil.NewAddressWitnessScriptHash(program, params)
	case witnessVersion == 1 && len(program) == 32:
		address, err = btcutil.NewAddressTaproot(program, params)
	default:
		return "", blockchain.BtcAddressNotSupportedError
	}
	if err != nil {
		return "", err
	}
	return address.EncodeAddress(), nil
}

// decodeAddressBech32 this function decodes both bech32 and bech32m
func decodeAddressBech32(address string) ([]byte, error) {
	const (
		wordSize = 5
		byteSize = 8
	)
	_, data, err := bech32.Decode(address)
	if err != nil {
		return nil, err
	} else if len(data) < 1 {
		return nil, errors.New("invalid bech32 address data")
	}
	converted, err := bech32.ConvertBits(data[1:], wordSize, byteSize, false)
	if err != nil {
		return nil, err
	}
	return slices.Insert(converted, 0, data[0]), nil
}

func DecodeAddressBase58(address string, keepVersion bool) ([]byte, error) {
	var buff bytes.Buffer
	addressBytes, version, err := base58.CheckDecode(address)
	if err != nil {
		return nil, err
	} else if len(addressBytes) != 20 {
		return nil, fmt.Errorf("decoded address exceeds 20 bytes (%s)", address)
	}
	if keepVersion {
		buff.WriteByte(version)
	}
	buff.Write(addressBytes)
	return buff.Bytes(), nil
}

func EncodeAddressBase58(payload []byte) (string, error) {
	const (
		versionSize  = 1
		hashSize     = 20
		checksumSize = 4
		payloadSize  = versionSize + hashSize + checksumSize
	)
	if len(payload) != payloadSize {
		return "", fmt.Errorf("base58check payload must be %d bytes, got %d", payloadSize, len(payload))
	}
	body, checksum := payload[:payloadSize-checksumSize], payload[payloadSize-checksumSize:]
	expectedChecksum := chainhash.DoubleHashB(body)[:checksumSize]
	if !bytes.Equal(expectedChecksum, checksum) {
		return "", errors.New("base58check payload carries an invalid checksum")
	}
	return base58.Encode(payload), nil
}

func ToSwappedBytes32[T [32]byte | *chainhash.Hash | chainhash.Hash](hash T) [32]byte {
	var result [32]byte
	for i := 0; i < chainhash.HashSize/2; i++ {
		result[i], result[chainhash.HashSize-1-i] = hash[chainhash.HashSize-1-i], hash[i]
	}
	return result
}

func buildMerkleBranch(merkleTree []*chainhash.Hash, txCount uint32, txIndex uint32) blockchain.MerkleBranch {
	hashes := make([][32]byte, 0)
	path := 0
	pathIndex := 0
	var levelOffset uint32 = 0
	currentNodeOffset := txIndex

	for levelSize := txCount; levelSize > 1; levelSize = (levelSize + 1) / 2 {
		var targetOffset uint32
		if currentNodeOffset%2 == 0 {
			// Target is left hand side, use right hand side
			targetOffset = min(currentNodeOffset+1, levelSize-1)
		} else {
			// Target is right hand side, use left hand side
			targetOffset = currentNodeOffset - 1
			path = path + (1 << pathIndex)
		}
		hashes = append(hashes, ToSwappedBytes32(merkleTree[levelOffset+targetOffset]))

		levelOffset += levelSize
		currentNodeOffset = currentNodeOffset / 2
		pathIndex++
	}

	return blockchain.MerkleBranch{
		Hashes: hashes,
		Path:   big.NewInt(int64(path)),
	}
}

func SerializePartialMerkleTree(txHash *chainhash.Hash, block *btcutil.Block) ([]byte, error) {
	var err error
	filter := bloom.NewFilter(1, 0, 0, wire.BloomUpdateAll)
	filter.AddHash(txHash)

	msg, indices := bloom.NewMerkleBlock(block, filter)
	if len(indices) > 1 {
		return nil, fmt.Errorf("block matches more than one transaction (%v)", len(indices))
	}

	var buf bytes.Buffer
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, uint32(len(block.Transactions())))
	buf.Write(b)

	err = wire.WriteVarInt(&buf, wire.ProtocolVersion, uint64(len(msg.Hashes)))
	if err != nil {
		return nil, err
	}

	for _, h := range msg.Hashes {
		buf.Write(h[:])
	}
	err = wire.WriteVarInt(&buf, wire.ProtocolVersion, uint64(len(msg.Flags)))
	if err != nil {
		return nil, err
	}

	buf.Write(msg.Flags)
	return buf.Bytes(), nil
}

func getTransactionsToAddress(address string, params *chaincfg.Params, client btcclient.RpcClient) ([]blockchain.BitcoinTransactionInformation, error) {
	var ok bool
	var err error
	var tx blockchain.BitcoinTransactionInformation
	var rawTxInfo *btcjson.TxRawResult
	var outputs map[string][]*entities.Wei

	result := make([]blockchain.BitcoinTransactionInformation, 0)
	parsedAddress, err := btcutil.DecodeAddress(address, params)
	if err != nil {
		return nil, err
	}
	utxos, err := client.ListUnspentMinMaxAddresses(0, MaxConfirmationsForUtxos, []btcutil.Address{parsedAddress})
	if err != nil {
		return nil, err
	}

	txs := make(map[string]blockchain.BitcoinTransactionInformation)
	for _, utxo := range utxos {
		_, ok = txs[utxo.TxID]
		if !ok {
			txId, parseErr := chainhash.NewHashFromStr(utxo.TxID)
			if parseErr != nil {
				return nil, parseErr
			}
			if rawTxInfo, err = client.GetRawTransactionVerbose(txId); err != nil {
				return nil, err
			}
			if outputs, err = parseTransactionOutputs(rawTxInfo.Vout); err != nil {
				return nil, err
			}
			tx = blockchain.BitcoinTransactionInformation{
				Hash:          rawTxInfo.Txid,
				Confirmations: rawTxInfo.Confirmations,
				Outputs:       outputs,
				HasWitness:    rawTxInfo.Hash != rawTxInfo.Txid,
			}
			txs[utxo.TxID] = tx
		}
	}

	for key, value := range txs {
		result = append(result, value)
		delete(txs, key)
	}
	return result, nil
}

func getUnspentOutputs(addresses []string, params *chaincfg.Params, client btcclient.RpcClient) ([]blockchain.BitcoinUnspentOutput, error) {
	parsedAddresses := make([]btcutil.Address, 0, len(addresses))
	for _, address := range addresses {
		parsedAddress, err := btcutil.DecodeAddress(address, params)
		if err != nil {
			return nil, fmt.Errorf("decode address %s: %w", address, err)
		}
		parsedAddresses = append(parsedAddresses, parsedAddress)
	}
	utxos, err := client.ListUnspentMinMaxAddresses(MinConfirmationsForUtxos, MaxConfirmationsForUtxos, parsedAddresses)
	if err != nil {
		return nil, err
	}
	outputs := make([]blockchain.BitcoinUnspentOutput, 0, len(utxos))
	for _, utxo := range utxos {
		amount, amountErr := btcutil.NewAmount(utxo.Amount)
		if amountErr != nil {
			return nil, fmt.Errorf("read amount of output %s:%d: %w", utxo.TxID, utxo.Vout, amountErr)
		}
		outputs = append(outputs, blockchain.BitcoinUnspentOutput{
			TxID:          utxo.TxID,
			Vout:          utxo.Vout,
			Address:       utxo.Address,
			Amount:        entities.SatoshiToWei(uint64(amount.ToUnit(btcutil.AmountSatoshi))),
			Confirmations: uint64(utxo.Confirmations),
		})
	}
	return outputs, nil
}

func getWalletTransaction(hash string, client btcclient.RpcClient) (blockchain.BitcoinTransactionInformation, error) {
	parsedHash, err := chainhash.NewHashFromStr(hash)
	if err != nil {
		return blockchain.BitcoinTransactionInformation{}, err
	}
	transaction, err := client.GetTransaction(parsedHash)
	if err != nil {
		return blockchain.BitcoinTransactionInformation{}, err
	}
	if transaction.TxID != hash {
		return blockchain.BitcoinTransactionInformation{}, fmt.Errorf(
			"wallet returned transaction %s for requested hash %s",
			transaction.TxID,
			hash,
		)
	}
	confirmations := uint64(0)
	if transaction.Confirmations > 0 {
		confirmations = uint64(transaction.Confirmations)
	}
	return blockchain.BitcoinTransactionInformation{
		Hash:          transaction.TxID,
		Confirmations: confirmations,
	}, nil
}

func parseTransactionOutputs(outputs []btcjson.Vout) (map[string][]*entities.Wei, error) {
	var err error
	var amount btcutil.Amount
	result := make(map[string][]*entities.Wei)
	for _, output := range outputs {
		if _, ok := result[output.ScriptPubKey.Address]; !ok {
			result[output.ScriptPubKey.Address] = make([]*entities.Wei, 0)
		}
		if amount, err = btcutil.NewAmount(output.Value); err != nil {
			return nil, err
		}
		result[output.ScriptPubKey.Address] = append(result[output.ScriptPubKey.Address], entities.SatoshiToWei(uint64(amount.ToUnit(btcutil.AmountSatoshi))))
	}
	return result, nil
}

func EnsureLoadedBtcWallet(connection *Connection) error {
	if connection.WalletId == "" {
		return errors.New("the connection is not a wallet connection")
	}
	_, err := connection.client.GetWalletInfo()
	if err == nil {
		return nil
	}
	log.Warnf("Expected wallet %s to be loaded and its not. Loading it...", connection.WalletId)
	if _, err = connection.client.LoadWallet(connection.WalletId); err != nil {
		return fmt.Errorf("error loading wallet %s: %w", connection.WalletId, err)
	}
	return nil
}

func validateBtcTxInputCount(inputCount int) error {
	if inputCount > MaxBtcTxInputs {
		return fmt.Errorf("%w (%d)", blockchain.TooManyInputsError, inputCount)
	}
	return nil
}
