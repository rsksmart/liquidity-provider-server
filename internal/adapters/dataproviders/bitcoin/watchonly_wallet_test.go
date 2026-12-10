package bitcoin_test

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/btcsuite/btcd/btcjson"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/bitcoin"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/bitcoin/btcclient"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/utils"
	"github.com/rsksmart/liquidity-provider-server/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var getTransactionsExpectedResult = []blockchain.BitcoinTransactionInformation{
	{
		Hash:          "2ba6da53badd14349c5d6379e88c345e88193598aad714815d4b57c691a9fbdf",
		Confirmations: 288434,
		Outputs: map[string][]*entities.Wei{
			"mqbKtarYKnoEdPheFFDGRjksvEpb2vJGNh": {entities.NewWei(6000000000000000)},
			"":                                   {entities.NewWei(0)},
			"n3HJbF1Ps5c9ZE3UvLyjGFDvyAfjzDEBkS": {entities.NewWei(2531000000000000)},
		},
		HasWitness: false,
	},
	{
		Hash:          "586c51dc94452aed9a373b0f52936c3e343c0db90f1155e985fd60e3c2e5c2b2",
		Confirmations: 286001,
		Outputs: map[string][]*entities.Wei{
			"mxcLm8hdhfJ1cutzeq6zdwcUohKVfmRhPu": {entities.NewWei(992000000000000)},
			"n3HJbF1Ps5c9ZE3UvLyjGFDvyAfjzDEBkS": {entities.NewWei(2000000000000000)},
		},
		HasWitness: false,
	},
	{
		Hash:          "da28401c76d618e8c3b1c3e15dfe1c10d4b24875f23768f30bcc26c99b9c82d4",
		Confirmations: 285997,
		Outputs: map[string][]*entities.Wei{
			"mocAPSv6trAJoZRoqcn18kvXEjcxvXc9m5": {entities.NewWei(93000000000000)},
			"n3HJbF1Ps5c9ZE3UvLyjGFDvyAfjzDEBkS": {entities.NewWei(200000000000000), entities.NewWei(1000000000000000), entities.NewWei(1000000000000000)},
		},
		HasWitness: false,
	},
	{
		Hash:          "fda421ccdff7324a382067d1746f6a387132435de6af336a0ebbf3f720eaae4d",
		Confirmations: 286001,
		Outputs: map[string][]*entities.Wei{
			"n1sSgnWcHU8AeHTVFez9RQ8HxMdAVHJXui": {entities.NewWei(1873000000000000)},
			"n3HJbF1Ps5c9ZE3UvLyjGFDvyAfjzDEBkS": {entities.NewWei(20000000000000000)},
		},
		HasWitness: false,
	},
}

func TestNewWatchOnlyWallet(t *testing.T) {
	t.Run("wallet already created and loaded", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
		wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
		require.NoError(t, err)
		require.NotNil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("load created wallet", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(nil, assert.AnError).Once()
		client.On("LoadWallet", bitcoin.PeginWalletId).Return(nil, nil).Once()
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
		wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
		require.NoError(t, err)
		require.NotNil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("create new wallet", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(nil, assert.AnError).Once()
		client.On("LoadWallet", bitcoin.PeginWalletId).Return(nil, assert.AnError).Once()
		params := btcclient.ReadonlyWalletRequest{WalletName: bitcoin.PeginWalletId, DisablePrivateKeys: true, Blank: true, AvoidReuse: true, Descriptors: false}
		client.On("CreateReadonlyWallet", params).Return(nil).Once()
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
		wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
		require.NoError(t, err)
		require.NotNil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("wallet is not watch only", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: true}, nil).Once()
		wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
		require.ErrorContains(t, err, "wallet is not watch-only")
		require.Nil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("handle RPC errors", func(t *testing.T) {
		t.Run("on wallet create", func(t *testing.T) {
			client := &mocks.ClientAdapterMock{}
			client.On("GetWalletInfo").Return(nil, assert.AnError).Once()
			client.On("LoadWallet", bitcoin.PeginWalletId).Return(nil, assert.AnError).Once()
			client.On("CreateReadonlyWallet", mock.Anything).Return(errors.New("creation error")).Once()
			wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
			require.ErrorContains(t, err, "error creating watch-only wallet: creation error")
			require.Nil(t, wallet)
			client.AssertExpectations(t)
		})
		t.Run("on get wallet info", func(t *testing.T) {
			client := &mocks.ClientAdapterMock{}
			client.On("GetWalletInfo").Return(nil, assert.AnError).Once()
			client.On("LoadWallet", bitcoin.PeginWalletId).Return(nil, nil).Once()
			client.On("GetWalletInfo", mock.Anything).Return(nil, errors.New("info error")).Once()
			wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
			require.ErrorContains(t, err, "error creating watch-only wallet: info error")
			require.Nil(t, wallet)
			client.AssertExpectations(t)
		})
	})
}

func TestWatchOnlyWallet_GetBalance(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	result, err := wallet.GetBalance()
	require.ErrorContains(t, err, "cannot get balance of a watch-only wallet")
	require.Nil(t, result)
}

func TestWatchOnlyWallet_Shutdown(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("Disconnect").Return().Once()
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	shutdownChannel := make(chan bool, 1)
	wallet.Shutdown(shutdownChannel)
	<-shutdownChannel
	client.AssertExpectations(t)
}

func TestWatchOnlyWallet_Address(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	result := wallet.Address()
	require.Empty(t, result)
}

func TestWatchOnlyWallet_EstimateTxFees(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	result, err := wallet.EstimateTxFees("address", nil)
	require.ErrorContains(t, err, "cannot estimate from a watch-only wallet")
	require.Empty(t, result)
}

// TestWatchOnlyWallet_GetTransactions This test are reused from the bitcoind wallet tests suite since they share behavior
// nolint:funlen
func TestWatchOnlyWallet_GetTransactions(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		absolutePathListUnspent, err := filepath.Abs("../../../../test/mocks/listUnspentByAddress.json")
		require.NoError(t, err)
		listUnspentRpcResponse, err := os.ReadFile(absolutePathListUnspent)
		require.NoError(t, err)
		var result []btcjson.ListUnspentResult
		err = json.Unmarshal(listUnspentRpcResponse, &result)
		require.NoError(t, err)

		var absolutePathTx string
		var txRpcResponse []byte
		var txId *chainhash.Hash
		client := &mocks.ClientAdapterMock{}
		mockedTxs := make(map[chainhash.Hash]*btcjson.TxRawResult)
		for _, utxo := range result {
			txResult := new(btcjson.TxRawResult)
			absolutePathTx, err = filepath.Abs("../../../../test/mocks/rawTxVerbose-" + utxo.TxID + ".json")
			require.NoError(t, err)
			txRpcResponse, err = os.ReadFile(absolutePathTx)
			require.NoError(t, err)
			err = json.Unmarshal(txRpcResponse, txResult)
			require.NoError(t, err)
			txId, err = chainhash.NewHashFromStr(utxo.TxID)
			require.NoError(t, err)
			mockedTxs[*txId] = txResult
		}
		client.EXPECT().GetRawTransactionVerbose(mock.Anything).RunAndReturn(func(hash *chainhash.Hash) (*btcjson.TxRawResult, error) {
			return mockedTxs[*hash], nil
		})

		parsedAddress, err := btcutil.DecodeAddress(testnetAddress, &chaincfg.TestNet3Params)
		require.NoError(t, err)
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Twice()
		client.On("ListUnspentMinMaxAddresses", 0, 9999999, []btcutil.Address{parsedAddress}).Return(result, nil).Once()
		wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
		require.NoError(t, err)
		transactions, err := wallet.GetTransactions(testnetAddress)
		require.NoError(t, err)
		slices.SortFunc(transactions, func(i, j blockchain.BitcoinTransactionInformation) int {
			return cmp.Compare(i.Hash, j.Hash)
		})
		assert.Equal(t, getTransactionsExpectedResult, transactions)
		client.AssertExpectations(t)
	})
	t.Run("Error on RPC call", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Times(5)
		wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
		require.NoError(t, err)
		transactions, err := wallet.GetTransactions("invalidAddress")
		require.Error(t, err)
		assert.Nil(t, transactions)

		client.On("ListUnspentMinMaxAddresses", mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
		transactions, err = wallet.GetTransactions(testnetAddress)
		require.Error(t, err)
		assert.Nil(t, transactions)

		client.On("ListUnspentMinMaxAddresses", mock.Anything, mock.Anything, mock.Anything).Return([]btcjson.ListUnspentResult{
			{TxID: hex.EncodeToString(utils.MustGetRandomBytes(32))},
		}, nil).Once()
		client.On("GetRawTransactionVerbose", mock.Anything).Return(nil, assert.AnError).Once()
		transactions, err = wallet.GetTransactions(testnetAddress)
		require.Error(t, err)
		assert.Nil(t, transactions)

		client.On("ListUnspentMinMaxAddresses", mock.Anything, mock.Anything, mock.Anything).Return([]btcjson.ListUnspentResult{
			{TxID: hex.EncodeToString(utils.MustGetRandomBytes(32))},
		}, nil).Once()
		client.On("GetRawTransactionVerbose", mock.Anything).Return(&btcjson.TxRawResult{
			Vout: []btcjson.Vout{{Value: math.NaN()}},
		}, nil).Once()
		transactions, err = wallet.GetTransactions(testnetAddress)
		require.Error(t, err)
		assert.Nil(t, transactions)
	})
}

func newWatchOnlyWalletForTest(t *testing.T, client *mocks.ClientAdapterMock, params *chaincfg.Params) blockchain.BitcoinWallet {
	t.Helper()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	return wallet
}

func stubWatchOnlyWalletInfo(client *mocks.ClientAdapterMock) {
	client.EXPECT().GetWalletInfo().
		Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).
		Twice()
}

func stubWatchOnlyWalletReloadFailure(client *mocks.ClientAdapterMock) {
	client.EXPECT().GetWalletInfo().
		Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).
		Once()
	client.EXPECT().GetWalletInfo().
		Return(nil, assert.AnError).
		Once()
	client.EXPECT().LoadWallet(bitcoin.PeginWalletId).
		Return(nil, assert.AnError).
		Once()
}

func TestWatchOnlyWallet_GetTransaction(t *testing.T) {
	const txID = "2ba6da53badd14349c5d6379e88c345e88193598aad714815d4b57c691a9fbdf"
	parsedTxID, err := chainhash.NewHashFromStr(txID)
	require.NoError(t, err)

	t.Run("returns hash and confirmations", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().GetTransaction(parsedTxID).
			Return(&btcjson.GetTransactionResult{TxID: txID, Confirmations: 6}, nil).
			Once()
		transaction, txErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).GetTransaction(txID)
		require.NoError(t, txErr)
		assert.Equal(t, blockchain.BitcoinTransactionInformation{Hash: txID, Confirmations: 6}, transaction)
	})

	t.Run("maps a conflicted confirmation count to zero", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().GetTransaction(parsedTxID).
			Return(&btcjson.GetTransactionResult{TxID: txID, Confirmations: -1}, nil).
			Once()
		transaction, txErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).GetTransaction(txID)
		require.NoError(t, txErr)
		assert.Equal(t, uint64(0), transaction.Confirmations)
	})

	t.Run("returns the node error when the wallet does not know the transaction", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().GetTransaction(parsedTxID).
			Return(nil, assert.AnError).
			Once()
		transaction, txErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).GetTransaction(txID)
		require.Error(t, txErr)
		assert.Equal(t, blockchain.BitcoinTransactionInformation{}, transaction)
	})

	t.Run("rejects a malformed transaction hash before calling the node", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		transaction, txErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).GetTransaction("not-a-txid")
		require.Error(t, txErr)
		assert.Equal(t, blockchain.BitcoinTransactionInformation{}, transaction)
		client.AssertNotCalled(t, "GetTransaction", mock.Anything)
	})

	t.Run("returns an error when the wallet cannot be reloaded", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletReloadFailure(client)
		transaction, txErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).GetTransaction(txID)
		require.Error(t, txErr)
		assert.Equal(t, blockchain.BitcoinTransactionInformation{}, transaction)
		client.AssertNotCalled(t, "GetTransaction", mock.Anything)
	})
}

// nolint:funlen
func TestWatchOnlyWallet_GetUnspentOutputs(t *testing.T) {
	const (
		firstTxID  = "2ba6da53badd14349c5d6379e88c345e88193598aad714815d4b57c691a9fbdf"
		secondTxID = "fda421ccdff7324a382067d1746f6a387132435de6af336a0ebbf3f720eaae4d"
	)
	firstAddress, err := btcutil.DecodeAddress(testnetAddress, &chaincfg.TestNet3Params)
	require.NoError(t, err)
	secondAddress, err := btcutil.DecodeAddress(btcAddress, &chaincfg.TestNet3Params)
	require.NoError(t, err)

	t.Run("lists the confirmed outputs of every address in one node call", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().ListUnspentMinMaxAddresses(1, 9999999, []btcutil.Address{firstAddress, secondAddress}).
			Return([]btcjson.ListUnspentResult{
				{TxID: firstTxID, Vout: 2, Address: testnetAddress, Amount: 0.002531, Confirmations: 2439},
				{TxID: secondTxID, Vout: 0, Address: btcAddress, Amount: 0.02, Confirmations: 1},
			}, nil).
			Once()
		outputs, outputsErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).
			GetUnspentOutputs([]string{testnetAddress, btcAddress})
		require.NoError(t, outputsErr)
		assert.Equal(t, []blockchain.BitcoinUnspentOutput{
			{TxID: firstTxID, Vout: 2, Address: testnetAddress, Amount: entities.NewWei(2531000000000000), Confirmations: 2439},
			{TxID: secondTxID, Vout: 0, Address: btcAddress, Amount: entities.NewWei(20000000000000000), Confirmations: 1},
		}, outputs)
	})

	t.Run("returns no outputs without calling the node when no address is given", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		client.EXPECT().GetWalletInfo().Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
		outputs, outputsErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).GetUnspentOutputs(nil)
		require.NoError(t, outputsErr)
		assert.Equal(t, []blockchain.BitcoinUnspentOutput{}, outputs)
	})

	t.Run("rejects an address it cannot decode before listing the outputs", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		outputs, outputsErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).
			GetUnspentOutputs([]string{"invalidAddress"})
		require.ErrorContains(t, outputsErr, "decode address invalidAddress")
		assert.Nil(t, outputs)
	})

	t.Run("returns the node error", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().ListUnspentMinMaxAddresses(1, 9999999, []btcutil.Address{firstAddress}).
			Return(nil, assert.AnError).
			Once()
		outputs, outputsErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).
			GetUnspentOutputs([]string{testnetAddress})
		require.ErrorIs(t, outputsErr, assert.AnError)
		assert.Nil(t, outputs)
	})

	t.Run("rejects an output amount it cannot read", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().ListUnspentMinMaxAddresses(1, 9999999, []btcutil.Address{firstAddress}).
			Return([]btcjson.ListUnspentResult{{TxID: firstTxID, Vout: 2, Address: testnetAddress, Amount: math.NaN()}}, nil).
			Once()
		outputs, outputsErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).
			GetUnspentOutputs([]string{testnetAddress})
		require.ErrorContains(t, outputsErr, "read amount of output "+firstTxID+":2")
		assert.Nil(t, outputs)
	})

	t.Run("returns an error when the wallet cannot be reloaded", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletReloadFailure(client)
		outputs, outputsErr := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).
			GetUnspentOutputs([]string{testnetAddress})
		require.ErrorIs(t, outputsErr, assert.AnError)
		assert.Nil(t, outputs)
	})
}

// TestWatchOnlyWallet_ImportAddress This test are reused from the bitcoind wallet tests suite since they share behavior
func TestWatchOnlyWallet_ImportAddress(t *testing.T) {
	t.Run("valid address", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetAddressInfo", testnetAddress).Return(&btcjson.GetAddressInfoResult{}, nil).Once()
		client.On("ImportAddressRescan", testnetAddress, "", false).Return(nil).Once()
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Twice()
		err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).ImportAddress(testnetAddress)
		require.NoError(t, err)
		client.AssertExpectations(t)

		client = &mocks.ClientAdapterMock{}
		client.On("GetAddressInfo", mainnetAddress).Return(&btcjson.GetAddressInfoResult{}, nil).Once()
		client.On("ImportAddressRescan", mainnetAddress, "", false).Return(nil).Once()
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Twice()
		err = newWatchOnlyWalletForTest(t, client, &chaincfg.MainNetParams).ImportAddress(mainnetAddress)
		require.NoError(t, err)
		client.AssertExpectations(t)
	})
	t.Run("invalid address", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Twice()
		err := newWatchOnlyWalletForTest(t, client, &chaincfg.MainNetParams).ImportAddress(testnetAddress)
		require.Error(t, err)

		err = newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).ImportAddress(mainnetAddress)
		require.Error(t, err)
	})
	t.Run("returns the node error after a valid address is decoded", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Twice()
		client.On("GetAddressInfo", testnetAddress).Return(&btcjson.GetAddressInfoResult{}, nil).Once()
		client.On("ImportAddressRescan", testnetAddress, "", false).Return(assert.AnError).Once()
		err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).ImportAddress(testnetAddress)
		require.Error(t, err)
		client.AssertExpectations(t)
	})
	t.Run("returns an error when the wallet cannot be reloaded", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletReloadFailure(client)
		err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).ImportAddress(testnetAddress)
		require.Error(t, err)
		client.AssertNotCalled(t, "ImportAddressRescan", mock.Anything, mock.Anything, mock.Anything)
	})
}

func TestWatchOnlyWallet_ImportAddress_ReadsAddressInfoFirst(t *testing.T) {
	t.Run("skips the import when the wallet already watches the address", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().GetAddressInfo(testnetAddress).Return(&btcjson.GetAddressInfoResult{IsWatchOnly: true}, nil).Once()
		err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).ImportAddress(testnetAddress)
		require.NoError(t, err)
	})
	t.Run("returns the address info error without importing", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().GetAddressInfo(testnetAddress).Return(nil, assert.AnError).Once()
		err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).ImportAddress(testnetAddress)
		require.ErrorIs(t, err, assert.AnError)
	})
}

func TestWatchOnlyWallet_RescanBlockchain(t *testing.T) {
	t.Run("calls the node with the given start height", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().RescanBlockchain(int64(50)).
			Return(btcclient.RescanBlockchainResult{StartHeight: 50, StopHeight: 150}, nil).
			Once()
		result, err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).RescanBlockchain(50)
		require.NoError(t, err)
		assert.Equal(t, blockchain.BitcoinRescanResult{StartHeight: 50, StopHeight: 150}, result)
	})

	t.Run("clamps a negative start height to zero", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().RescanBlockchain(int64(0)).
			Return(btcclient.RescanBlockchainResult{StartHeight: 0, StopHeight: 10}, nil).
			Once()
		result, err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).RescanBlockchain(-5)
		require.NoError(t, err)
		assert.Equal(t, blockchain.BitcoinRescanResult{StartHeight: 0, StopHeight: 10}, result)
	})

	t.Run("returns the node error", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletInfo(client)
		client.EXPECT().RescanBlockchain(int64(50)).
			Return(btcclient.RescanBlockchainResult{}, assert.AnError).
			Once()
		result, err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).RescanBlockchain(50)
		require.Error(t, err)
		assert.Equal(t, blockchain.BitcoinRescanResult{}, result)
	})

	t.Run("returns an error when the wallet cannot be reloaded", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		stubWatchOnlyWalletReloadFailure(client)
		result, err := newWatchOnlyWalletForTest(t, client, &chaincfg.TestNet3Params).RescanBlockchain(50)
		require.Error(t, err)
		assert.Equal(t, blockchain.BitcoinRescanResult{}, result)
		client.AssertNotCalled(t, "RescanBlockchain", mock.Anything)
	})
}

func TestWatchOnlyWallet_Unlock(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	err = wallet.Unlock()
	require.ErrorContains(t, err, "watch-only wallet does not support unlocking as it only has monitoring purposes")
}

func TestWatchOnlyWallet_Send(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	result, err := wallet.Send("address", nil)
	require.ErrorContains(t, err, "cannot send from a watch-only wallet")
	require.Empty(t, result.Hash)
	require.Nil(t, result.Fee)
}

func TestWatchOnlyWallet_SendWithOpReturn(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	result, err := wallet.SendWithOpReturn("address", nil, nil)
	require.ErrorContains(t, err, "cannot send from a watch-only wallet")
	require.Empty(t, result.Hash)
	require.Nil(t, result.Fee)
}

func TestWatchOnlyWallet_CreateUnfundedTransactionWithOpReturn(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	result, err := wallet.CreateUnfundedTransactionWithOpReturn("address", nil, nil)
	require.ErrorContains(t, err, "cannot create transactions from a watch-only wallet")
	require.Nil(t, result)
}

func TestWatchOnlyWallet_FindPaymentWithOpReturn(t *testing.T) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{PrivateKeysEnabled: false}, nil).Once()
	wallet, err := bitcoin.NewWatchOnlyWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.PeginWalletId))
	require.NoError(t, err)
	payment, found, err := wallet.FindPaymentWithOpReturn("address", nil, nil)
	require.ErrorContains(t, err, "cannot search payments of a watch-only wallet")
	require.False(t, found)
	require.Empty(t, payment)
}
