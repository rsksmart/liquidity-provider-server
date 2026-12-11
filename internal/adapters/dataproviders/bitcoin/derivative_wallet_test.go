package bitcoin_test

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	log "github.com/sirupsen/logrus"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/btcsuite/btcd/btcjson"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript"
	"github.com/btcsuite/btcd/wire"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/bitcoin"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/bitcoin/btcclient"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/rootstock/account"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/utils"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/datasets"
	"github.com/rsksmart/liquidity-provider-server/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	btcAddress     = "n1jGDaxCW6jemLZyd9wmDHddseZwEMV9C6"
	pubKey         = "0232858a5faa413101831afe7a880da9a8ac4de6bd5e25b4358d762ba450b03c22"
	changePosition = 2
	feeRate        = 0.0001

	testnetAddress    = "mjaGtyj74LYn7gApr17prZxDPDnfuUnRa5"
	mainnetAddress    = "141dsd6YZxdKcmTZckG4Q9qGzJbR1Jc9kv"
	paymentScriptMock = "a payment script"
)

var (
	walletNotFoundErr     = errors.New("wallet not found")
	rawExistingAddress    = []byte("{\n  \"address\": \"n1jGDaxCW6jemLZyd9wmDHddseZwEMV9C6\",\n  \"scriptPubKey\": \"76a914ddb677f36498f7a4901a74e882df68fd00cf473588ac\",\n  \"ismine\": false,\n  \"solvable\": true,\n  \"desc\": \"pkh([ddb677f3]0232858a5faa413101831afe7a880da9a8ac4de6bd5e25b4358d762ba450b03c22)#ts3jjdae\",\n  \"iswatchonly\": true,\n  \"isscript\": false,\n  \"iswitness\": false,\n  \"pubkey\": \"0232858a5faa413101831afe7a880da9a8ac4de6bd5e25b4358d762ba450b03c22\",\n  \"iscompressed\": true,\n  \"ischange\": false,\n  \"timestamp\": 1,\n  \"labels\": [\n    \"\"\n  ]\n}")
	rawNonExistingAddress = []byte("{\n  \"address\": \"mjaGtyj74LYn7gApr17prZxDPDnfuUnRa5\",\n  \"scriptPubKey\": \"76a9142c81478132b5dda64ffc484a0d225096c4b22ad588ac\",\n  \"ismine\": false,\n  \"solvable\": false,\n  \"iswatchonly\": false,\n  \"isscript\": false,\n  \"iswitness\": false,\n  \"ischange\": false,\n  \"labels\": [\n  ]\n}")
)

func TestNewDerivativeWallet(t *testing.T) {
	existingAddressInfo := new(btcjson.GetAddressInfoResult)
	nonExistingAddressInfo := new(btcjson.GetAddressInfoResult)
	e := existingAddressInfo.UnmarshalJSON(rawExistingAddress)
	require.NoError(t, e)
	e = nonExistingAddressInfo.UnmarshalJSON(rawNonExistingAddress)
	require.NoError(t, e)

	rskAccount := test.OpenDerivativeWalletForTest(t, "derivative-wallet-creation")
	t.Run("Fail if doesn't have RSK wallet id", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewConnection(&chaincfg.TestNet3Params, client), &account.RskAccount{})
		require.ErrorContains(t, err, "derivative wallet can only be created with wallet id rsk-wallet")
		assert.Nil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("Fail if RSK account doesn't have derivation enabled", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), &account.RskAccount{})
		require.ErrorContains(t, err, "derivative wallet can only be used if RSK account has derivation enabled")
		assert.Nil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("Load wallet if not loaded", func(t *testing.T) { testLoadWallet(t, rskAccount, existingAddressInfo) })
	t.Run("Creates watch-only wallet if not exists", func(t *testing.T) { testCreateWatchOnlyWallet(t, rskAccount, existingAddressInfo) })
	t.Run("Imports pubkey if not imported and starts rescan", func(t *testing.T) { testImportPubKeyAndRescan(t, rskAccount, nonExistingAddressInfo) })
	t.Run("Returns error if wallet is scanning", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{
			WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: btcjson.ScanProgress{Duration: 5, Progress: 50}},
		}, nil).Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.ErrorContains(t, err, "wallet is still scanning")
		require.ErrorIs(t, err, bitcoin.ErrWalletScanning)
		assert.Nil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("Starts normally if wallet is created and key is imported", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
		client.On("GetAddressInfo", btcAddress).Return(existingAddressInfo, nil).Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.NoError(t, err)
		assert.NotNil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("Error handling on derivative wallet creation", func(t *testing.T) { derivativeWalleCreationtErrorHandlingTests(t, rskAccount, nonExistingAddressInfo) })
}

func derivativeWalleCreationtErrorHandlingTests(t *testing.T, rskAccount *account.RskAccount, nonExistingAddressInfo *btcjson.GetAddressInfoResult) {
	t.Run("Error creating wallet", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(nil, walletNotFoundErr).Once()
		client.On("LoadWallet", bitcoin.DerivativeWalletId).Return(nil, walletNotFoundErr).Once()
		client.On("CreateReadonlyWallet", mock.Anything).Return(assert.AnError).Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.ErrorContains(t, err, "error while creating rsk-wallet wallet")
		assert.Nil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("Error getting address info", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
		client.On("GetAddressInfo", btcAddress).Return(nil, assert.AnError).Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.Error(t, err)
		assert.Nil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("Error importing pubkey", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(nil, walletNotFoundErr).Once()
		client.On("LoadWallet", bitcoin.DerivativeWalletId).Return(nil, walletNotFoundErr).Once()
		client.On("CreateReadonlyWallet", mock.Anything).Return(nil).Once()
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
		client.On("GetAddressInfo", btcAddress).Return(nonExistingAddressInfo, nil).Once()
		client.On("ImportPubKey", pubKey).Return(assert.AnError).Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.Error(t, err)
		assert.Nil(t, wallet)
		client.AssertExpectations(t)
	})
	t.Run("Error starting rescan", func(t *testing.T) {
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(nil, walletNotFoundErr).Once()
		client.On("LoadWallet", bitcoin.DerivativeWalletId).Return(nil, walletNotFoundErr).Once()
		client.On("CreateReadonlyWallet", mock.Anything).Return(nil).Once()
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
		client.On("GetAddressInfo", btcAddress).Return(nonExistingAddressInfo, nil).Once()
		client.On("ImportPubKey", pubKey).Return(nil).Once()
		client.On("ImportAddressRescan", btcAddress, "", true).Return(assert.AnError).Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.Error(t, err)
		assert.Nil(t, wallet)
		client.AssertExpectations(t)
	})
}

func testLoadWallet(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(nil, walletNotFoundErr).Once()
	client.On("LoadWallet", bitcoin.DerivativeWalletId).Return(nil, nil).Once()
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	assert.NotNil(t, wallet)
	client.AssertExpectations(t)
}

func testCreateWatchOnlyWallet(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(nil, walletNotFoundErr).Once()
	client.On("LoadWallet", bitcoin.DerivativeWalletId).Return(nil, walletNotFoundErr).Once()
	client.On("CreateReadonlyWallet", btcclient.ReadonlyWalletRequest{
		WalletName: bitcoin.DerivativeWalletId, DisablePrivateKeys: true, Blank: true, AvoidReuse: false, Descriptors: false,
	}).Return(nil).Once()
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	assert.NotNil(t, wallet)
	client.AssertExpectations(t)
}

func testImportPubKeyAndRescan(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(nil, walletNotFoundErr).Once()
	client.On("LoadWallet", bitcoin.DerivativeWalletId).Return(nil, walletNotFoundErr).Once()
	client.On("CreateReadonlyWallet", btcclient.ReadonlyWalletRequest{
		WalletName: bitcoin.DerivativeWalletId, DisablePrivateKeys: true, Blank: true, AvoidReuse: false, Descriptors: false,
	}).Return(nil).Once()
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	client.On("ImportPubKey", pubKey).Return(nil).Once()
	client.On("ImportAddressRescan", btcAddress, "", true).Return(nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.ErrorContains(t, err, "public key imported, rescan started")
	require.ErrorIs(t, err, bitcoin.ErrWalletScanning)
	assert.Nil(t, wallet)
	client.AssertExpectations(t)
}

// nolint:funlen
func TestDerivativeWallet(t *testing.T) {
	existingAddressInfo := new(btcjson.GetAddressInfoResult)
	nonExistingAddressInfo := new(btcjson.GetAddressInfoResult)
	e := existingAddressInfo.UnmarshalJSON(rawExistingAddress)
	require.NoError(t, e)
	e = nonExistingAddressInfo.UnmarshalJSON(rawNonExistingAddress)
	require.NoError(t, e)
	rskAccount := test.OpenDerivativeWalletForTest(t, "derivative-wallet")

	t.Run("Address", func(t *testing.T) { testAddress(t, rskAccount, existingAddressInfo) })
	t.Run("Unlock", func(t *testing.T) { testUnlock(t, rskAccount, existingAddressInfo) })
	t.Run("ImportAddress", func(t *testing.T) { testImportAddress(t, rskAccount, existingAddressInfo) })
	t.Run("RescanBlockchain", func(t *testing.T) { testRescanBlockchain(t, rskAccount, existingAddressInfo) })

	t.Run("GetTransactions", func(t *testing.T) {
		t.Run("Success", func(t *testing.T) { testGetTransactions(t, rskAccount, existingAddressInfo) })
	})

	t.Run("GetTransaction", func(t *testing.T) { testGetTransaction(t, rskAccount, existingAddressInfo) })
	t.Run("GetUnspentOutputs", func(t *testing.T) { testGetUnspentOutputs(t, rskAccount, existingAddressInfo) })

	t.Run("GetBalance", func(t *testing.T) {
		t.Run("Success", func(t *testing.T) { testGetBalance(t, rskAccount, existingAddressInfo) })
	})

	t.Run("EstimateTxFees", func(t *testing.T) {
		t.Run("Success", func(t *testing.T) { testEstimateFees(t, rskAccount, existingAddressInfo) })
		t.Run("Add extra value if estimation blocks is higher than the target", func(t *testing.T) { testEstimateFeesExtra(t, rskAccount, existingAddressInfo) })
		t.Run("Error handling tx fees estimation", func(t *testing.T) {
			cases := derivativeWalletEstimateTxFeesErrorSetups(rskAccount)
			for _, testCase := range cases {
				client := &mocks.ClientAdapterMock{}
				client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
				client.On("GetAddressInfo", btcAddress).Return(existingAddressInfo, nil).Once()
				t.Run(testCase.description, func(t *testing.T) {
					testCase.setup(t, client)
				})
			}
		})
	})

	t.Run("Send", func(t *testing.T) {
		t.Run("Success", func(t *testing.T) { testSend(t, rskAccount, existingAddressInfo) })
		t.Run("Error handling on btc tx sending", func(t *testing.T) {
			cases := derivativeWalletSendErrorSetups(rskAccount)
			for _, testCase := range cases {
				client := &mocks.ClientAdapterMock{}
				client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
				client.On("GetAddressInfo", btcAddress).Return(existingAddressInfo, nil).Once()
				t.Run(testCase.description, func(t *testing.T) {
					testCase.setup(t, client)
				})
			}
		})
	})

	t.Run("SendWithOpReturn", func(t *testing.T) {
		t.Run("Success", func(t *testing.T) { testSendWithOpReturn(t, rskAccount, existingAddressInfo) })
		t.Run("Success at max input count boundary", func(t *testing.T) {
			testSendWithOpReturnAtMaxInputCount(t, rskAccount, existingAddressInfo)
		})
		t.Run("Error handling on btc tx sending", func(t *testing.T) {
			cases := derivativeWalletSendWithOpReturnErrorSetups(rskAccount)
			for _, testCase := range cases {
				client := &mocks.ClientAdapterMock{}
				client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
				client.On("GetAddressInfo", btcAddress).Return(existingAddressInfo, nil).Once()
				t.Run(testCase.description, func(t *testing.T) {
					testCase.setup(t, client)
				})
			}
		})
	})

	t.Run("CreateUnfundedTransactionWithOpReturn", func(t *testing.T) {
		t.Run("Success", func(t *testing.T) { testCreateUnfundedTransactionWithOpReturn(t, rskAccount, existingAddressInfo) })
		t.Run("Error handling", func(t *testing.T) {
			cases := derivativeWalletCreateUnfundedTxErrorSetups(rskAccount)
			for _, testCase := range cases {
				client := &mocks.ClientAdapterMock{}
				client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
				client.On("GetAddressInfo", btcAddress).Return(existingAddressInfo, nil).Once()
				t.Run(testCase.description, func(t *testing.T) {
					testCase.setup(t, client)
				})
			}
		})
	})
	t.Run("Shutdown", func(t *testing.T) { testDerivativeWalletShutdown(t, rskAccount, existingAddressInfo) })
}

func testDerivativeWalletShutdown(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("Disconnect").Return().Once()
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	shutdownChannel := make(chan bool, 1)
	wallet.Shutdown(shutdownChannel)
	<-shutdownChannel
	client.AssertExpectations(t)
}

func testUnlock(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	err = wallet.Unlock()
	require.ErrorContains(t, err, "derivative wallet does not support unlocking as it is a watch-only wallet")
}

func testImportAddress(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	err = wallet.ImportAddress("n12ja1bZfZhpkxy8KHkQvj6rZM74kbhUWs")
	require.ErrorContains(t, err, "address importing is not supported in this type of wallet")
}

func testRescanBlockchain(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)

	_, err = wallet.RescanBlockchain(0)
	require.ErrorContains(t, err, "address importing is not supported in this type of wallet")
}

func testAddress(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	assert.Equal(t, btcAddress, wallet.Address())
}

func testGetBalance(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	parsedAddress, err := btcutil.DecodeAddress(btcAddress, &chaincfg.TestNet3Params)
	require.NoError(t, err)
	client.On("ListUnspentMinMaxAddresses", bitcoin.MinConfirmationsForUtxos, bitcoin.MaxConfirmationsForUtxos, mock.MatchedBy(func(addresses []btcutil.Address) bool {
		return len(addresses) == 1 && addresses[0].EncodeAddress() == parsedAddress.EncodeAddress()
	})).Return([]btcjson.ListUnspentResult{
		{Amount: 50000000, Confirmations: 1},
		{Amount: 80000000, Confirmations: 3},
		{Amount: 50000000, Confirmations: 0},
		{Amount: 30000000, Confirmations: 2},
	}, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	balance, err := wallet.GetBalance()
	require.NoError(t, err)
	expected := new(big.Int)
	expected.SetString("160000000000000000000000000", 10)
	require.Equal(t, entities.NewBigWei(expected), balance)
	client.AssertExpectations(t)
}

func testGetTransaction(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	const (
		txID      = "2ba6da53badd14349c5d6379e88c345e88193598aad714815d4b57c691a9fbdf"
		otherTxID = "8bb45c0e5b8b8a17d2fbfbc06f4a5b0b1f36e3d59c8a2b7a2a8a5e1f0c4d3b2a"
	)
	parsedTxID, parseErr := chainhash.NewHashFromStr(txID)
	require.NoError(t, parseErr)

	newWallet := func(t *testing.T, result *btcjson.GetTransactionResult) blockchain.BitcoinWallet {
		t.Helper()
		client := &mocks.ClientAdapterMock{}
		client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
		client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
		client.EXPECT().GetTransaction(parsedTxID).Return(result, nil).Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.NoError(t, err)
		return wallet
	}

	t.Run("Success", func(t *testing.T) {
		wallet := newWallet(t, &btcjson.GetTransactionResult{TxID: txID, Confirmations: 7})

		transaction, err := wallet.GetTransaction(txID)

		require.NoError(t, err)
		assert.Equal(t, blockchain.BitcoinTransactionInformation{Hash: txID, Confirmations: 7}, transaction)
	})

	t.Run("Rejects a response bound to another transaction", func(t *testing.T) {
		wallet := newWallet(t, &btcjson.GetTransactionResult{TxID: otherTxID, Confirmations: 7})

		_, err := wallet.GetTransaction(txID)

		require.ErrorContains(t, err, "wallet returned transaction")
	})
}

func testGetUnspentOutputs(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	const txID = "2ba6da53badd14349c5d6379e88c345e88193598aad714815d4b57c691a9fbdf"
	parsedAddress, parseErr := btcutil.DecodeAddress(testnetAddress, &chaincfg.TestNet3Params)
	require.NoError(t, parseErr)

	t.Run("Success", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		client.EXPECT().GetWalletInfo().Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
		client.EXPECT().GetAddressInfo(btcAddress).Return(addressInfo, nil).Once()
		client.EXPECT().ListUnspentMinMaxAddresses(1, 9999999, []btcutil.Address{parsedAddress}).
			Return([]btcjson.ListUnspentResult{{TxID: txID, Vout: 1, Address: testnetAddress, Amount: 0.0002, Confirmations: 2}}, nil).
			Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.NoError(t, err)

		outputs, err := wallet.GetUnspentOutputs([]string{testnetAddress})

		require.NoError(t, err)
		assert.Equal(t, []blockchain.BitcoinUnspentOutput{
			{TxID: txID, Vout: 1, Address: testnetAddress, Amount: entities.NewWei(200000000000000), Confirmations: 2},
		}, outputs)
	})

	t.Run("Returns an error when the wallet cannot be reloaded", func(t *testing.T) {
		wallet := newUnloadableDerivativeWallet(t, rskAccount, addressInfo)

		outputs, err := wallet.GetUnspentOutputs([]string{testnetAddress})

		require.ErrorIs(t, err, assert.AnError)
		assert.Nil(t, outputs)
	})

	t.Run("Returns no outputs without calling the node when no address is given", func(t *testing.T) {
		client := mocks.NewClientAdapterMock(t)
		client.EXPECT().GetWalletInfo().Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
		client.EXPECT().GetAddressInfo(btcAddress).Return(addressInfo, nil).Once()
		wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
		require.NoError(t, err)

		outputs, err := wallet.GetUnspentOutputs(nil)

		require.NoError(t, err)
		assert.Equal(t, []blockchain.BitcoinUnspentOutput{}, outputs)
	})
}

// nolint:funlen
func testGetTransactions(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	absolutePathListUnspent, err := filepath.Abs("../../../../test/mocks/listUnspentByAddress.json")
	require.NoError(t, err)
	listUnspentRpcResponse, err := os.ReadFile(absolutePathListUnspent)
	require.NoError(t, err)
	var listUnspentResult []btcjson.ListUnspentResult
	err = json.Unmarshal(listUnspentRpcResponse, &listUnspentResult)
	require.NoError(t, err)

	var absolutePathTx string
	var txRpcResponse []byte
	var txId *chainhash.Hash
	client := &mocks.ClientAdapterMock{}
	mockedTxs := make(map[chainhash.Hash]*btcjson.TxRawResult)
	for _, utxo := range listUnspentResult {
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
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	parsedAddress, err := btcutil.DecodeAddress(testnetAddress, &chaincfg.TestNet3Params)
	require.NoError(t, err)
	client.On("ListUnspentMinMaxAddresses", 0, 9999999, []btcutil.Address{parsedAddress}).Return(listUnspentResult, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	transactions, err := wallet.GetTransactions(testnetAddress)
	require.NoError(t, err)
	slices.SortFunc(transactions, func(i, j blockchain.BitcoinTransactionInformation) int {
		return cmp.Compare(i.Hash, j.Hash)
	})
	expectedTransactions := []blockchain.BitcoinTransactionInformation{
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
	assert.ElementsMatch(t, expectedTransactions, transactions)
	client.AssertExpectations(t)
}

func testEstimateFees(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	amount := entities.NewWei(5000000000000000)
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	client.On("EstimateSmartFee", int64(1), &btcjson.EstimateModeEconomical).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
	setupEstimateTxFeesFundMocks(t, client, amount, feeRate, 0.0006, false)
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	fee, err := wallet.EstimateTxFees(testnetAddress, amount)
	require.NoError(t, err)
	assert.Equal(t, entities.NewWei(600000000000000), fee.Value)
	assert.Equal(t, utils.NewBigFloat64(feeRate), fee.FeeRate)
	client.AssertExpectations(t)
}

func testEstimateFeesExtra(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	amount := entities.NewWei(5000000000000000)
	const extraFeeRate = 0.00011
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	client.On("EstimateSmartFee", int64(1), &btcjson.EstimateModeEconomical).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 3}, nil).Once()
	setupEstimateTxFeesFundMocks(t, client, amount, extraFeeRate, 0.0006, false)
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	fee, err := wallet.EstimateTxFees(testnetAddress, amount)
	require.NoError(t, err)
	assert.Equal(t, entities.NewWei(600000000000000), fee.Value)
	assert.Equal(t, utils.NewBigFloat64(extraFeeRate), fee.FeeRate)
	client.AssertExpectations(t)
}

func testSend(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	value := entities.NewWei(600000000000000000)
	satoshis, _ := value.ToSatoshi().Float64()
	address, err := btcutil.DecodeAddress(testnetAddress, &chaincfg.TestNet3Params)
	require.NoError(t, err)
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	client.On("CreateRawTransaction",
		([]btcjson.TransactionInput)(nil),
		mock.MatchedBy(func(outputs map[btcutil.Address]btcutil.Amount) bool {
			for k, v := range outputs {
				require.Equal(t, address, k)
				require.Equal(t, btcutil.Amount(satoshis), v)
			}
			return len(outputs) == 1
		}),
		(*int64)(nil),
	).Return(&wire.MsgTx{
		Version:  0,
		TxIn:     nil,
		TxOut:    []*wire.TxOut{{Value: int64(satoshis), PkScript: []byte(paymentScriptMock)}},
		LockTime: 0,
	}, nil).Once()
	tx := &wire.MsgTx{
		Version:  0,
		TxIn:     nil,
		TxOut:    []*wire.TxOut{{Value: int64(satoshis), PkScript: []byte(paymentScriptMock)}},
		LockTime: 0,
	}
	client.On("EstimateSmartFee", int64(1), &btcjson.EstimateModeEconomical).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 2}, nil).Once()
	client.On("FundRawTransaction", tx, btcjson.FundRawTransactionOpts{
		ChangeAddress:   btcjson.String(btcAddress),
		ChangePosition:  btcjson.Int(1),
		IncludeWatching: btcjson.Bool(true),
		LockUnspents:    btcjson.Bool(true),
		FeeRate:         btcjson.Float64(feeRate),
		Replaceable:     btcjson.Bool(true),
	}, (*bool)(nil)).Return(&btcjson.FundRawTransactionResult{Transaction: tx, Fee: 50, ChangePosition: 1}, nil).Once()
	client.On("SendRawTransaction", tx, false).Return(chainhash.NewHashFromStr(testnetTestTxHash)).Once()
	client.On("SignRawTransactionWithKey", tx, mock.MatchedBy(func(pks []string) bool {
		return len(pks) == 1 && pks[0] != ""
	})).Return(tx, true, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	result, err := wallet.Send(testnetAddress, value)
	require.NoError(t, err)
	assert.NotEmpty(t, result.Hash)
	assert.NotNil(t, result.Fee)
	expectedFee := entities.SatoshiToWei(50)
	assert.Equal(t, expectedFee, result.Fee)
	client.AssertExpectations(t)
}

// nolint:funlen
func derivativeWalletSendErrorSetups(rskAccount *account.RskAccount) []struct {
	description string
	setup       func(t *testing.T, client *mocks.ClientAdapterMock)
} {
	rawTx := &wire.MsgTx{TxOut: []*wire.TxOut{{Value: int64(50000000), PkScript: []byte(paymentScriptMock)}}}
	return []struct {
		description string
		setup       func(t *testing.T, client *mocks.ClientAdapterMock)
	}{
		{
			description: "error parsing address",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.Send(test.AnyString, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error creating raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.Send(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error estimating fees",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.Send(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error estimating fees (RPC error)",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{
					Errors: []string{assert.AnError.Error()},
				}, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.Send(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error funding raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.Send(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error signing tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: rawTx, Fee: 50, ChangePosition: 1}, nil).Once()
				client.On("SignRawTransactionWithKey", mock.Anything, mock.Anything).Return(nil, false, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.Send(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error signing tx (incomplete signatures)",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: rawTx, Fee: 50, ChangePosition: 1}, nil).Once()
				client.On("SignRawTransactionWithKey", mock.Anything, mock.Anything).Return(rawTx, false, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.Send(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error sending tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: rawTx, Fee: 50, ChangePosition: 1}, nil).Once()
				client.On("SignRawTransactionWithKey", mock.Anything, mock.Anything).Return(rawTx, true, nil).Once()
				client.On("SendRawTransaction", mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.Send(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
	}
}

func setupEstimateTxFeesFundMocks(t *testing.T, client *mocks.ClientAdapterMock, amount *entities.Wei, estimatedFeeRate float64, fundedFeeBtc float64, lockUnspent bool) {
	satoshis, _ := amount.ToSatoshi().Float64()
	rawTx := &wire.MsgTx{TxOut: []*wire.TxOut{{Value: int64(satoshis), PkScript: []byte(paymentScriptMock)}}}
	fundedFee, err := btcutil.NewAmount(fundedFeeBtc)
	require.NoError(t, err)
	client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
	client.On("FundRawTransaction", mock.Anything, btcjson.FundRawTransactionOpts{
		ChangeAddress:   btcjson.String(btcAddress),
		ChangePosition:  btcjson.Int(changePosition),
		IncludeWatching: btcjson.Bool(true),
		LockUnspents:    btcjson.Bool(lockUnspent),
		FeeRate:         btcjson.Float64(estimatedFeeRate),
		Replaceable:     btcjson.Bool(true),
	}, (*bool)(nil)).Return(&btcjson.FundRawTransactionResult{Transaction: rawTx, Fee: fundedFee, ChangePosition: 2}, nil).Once()
}

func testSendWithOpReturn(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	value := entities.NewWei(600000000000000000)
	satoshis, _ := value.ToSatoshi().Float64()
	address, err := btcutil.DecodeAddress(testnetAddress, &chaincfg.TestNet3Params)
	require.NoError(t, err)
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	client.On("CreateRawTransaction",
		([]btcjson.TransactionInput)(nil),
		mock.MatchedBy(func(outputs map[btcutil.Address]btcutil.Amount) bool {
			for k, v := range outputs {
				require.Equal(t, address, k)
				require.Equal(t, btcutil.Amount(satoshis), v)
			}
			return len(outputs) == 1
		}),
		(*int64)(nil),
	).Return(&wire.MsgTx{
		Version:  0,
		TxIn:     nil,
		TxOut:    []*wire.TxOut{{Value: int64(satoshis), PkScript: []byte(paymentScriptMock)}},
		LockTime: 0,
	}, nil).Once()
	tx := &wire.MsgTx{
		Version: 0,
		TxIn:    nil,
		TxOut: []*wire.TxOut{
			{Value: int64(satoshis), PkScript: []byte(paymentScriptMock)},
			{Value: int64(0), PkScript: []byte{0x6a, 0x05, 0xf1, 0xf2, 0xf3, 0xf4, 0x00}},
		},
		LockTime: 0,
	}
	fundedTxValue := *tx
	fundedTxValue.TxIn = []*wire.TxIn{{PreviousOutPoint: mustCreateOutpoint(test.AnyHash, 0)}}
	fundedTx := &fundedTxValue
	client.On("EstimateSmartFee", int64(1), &btcjson.EstimateModeEconomical).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 2}, nil).Once()
	client.On("FundRawTransaction", tx, btcjson.FundRawTransactionOpts{
		ChangeAddress:   btcjson.String(btcAddress),
		ChangePosition:  btcjson.Int(changePosition),
		IncludeWatching: btcjson.Bool(true),
		LockUnspents:    btcjson.Bool(true),
		FeeRate:         btcjson.Float64(feeRate),
		Replaceable:     btcjson.Bool(true),
	}, (*bool)(nil)).Return(&btcjson.FundRawTransactionResult{Transaction: fundedTx, Fee: 50, ChangePosition: 2}, nil).Once()
	client.On("LockUnspent", true, mock.Anything).Return(nil).Once()
	client.On("SendRawTransaction", fundedTx, false).Return(chainhash.NewHashFromStr(testnetTestTxHash)).Once()
	client.On("SignRawTransactionWithKey", fundedTx, mock.MatchedBy(func(pks []string) bool {
		return len(pks) == 1 && pks[0] != ""
	})).Return(fundedTx, true, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	result, err := wallet.SendWithOpReturn(testnetAddress, value, []byte{0xf1, 0xf2, 0xf3, 0xf4, 0x00})
	require.NoError(t, err)
	assert.NotEmpty(t, result.Hash)
	assert.NotNil(t, result.Fee)
	expectedFee := entities.SatoshiToWei(50)
	assert.Equal(t, expectedFee, result.Fee)
	client.AssertExpectations(t)
}

func testSendWithOpReturnAtMaxInputCount(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	client := &mocks.ClientAdapterMock{}
	value := entities.NewWei(600000000000000000)
	satoshis, _ := value.ToSatoshi().Float64()
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Twice()
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	client.On("LockUnspent", true, mock.Anything).Return(nil).Once()
	client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&wire.MsgTx{
		TxOut: []*wire.TxOut{{Value: int64(satoshis), PkScript: []byte(paymentScriptMock)}},
	}, nil).Once()
	tx := &wire.MsgTx{
		TxOut: []*wire.TxOut{
			{Value: int64(satoshis), PkScript: []byte(paymentScriptMock)},
			{Value: int64(0), PkScript: []byte{0x6a, 0x05, 0xf1, 0xf2, 0xf3, 0xf4, 0x00}},
		},
	}
	txIns := make([]*wire.TxIn, bitcoin.MaxBtcTxInputs)
	for i := range txIns {
		txIns[i] = &wire.TxIn{PreviousOutPoint: wire.OutPoint{Index: uint32(i)}}
	}
	fundedTx := &wire.MsgTx{TxOut: tx.TxOut, TxIn: txIns}
	client.On("EstimateSmartFee", int64(1), &btcjson.EstimateModeEconomical).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 2}, nil).Once()
	client.On("FundRawTransaction", tx, mock.Anything, (*bool)(nil)).Return(&btcjson.FundRawTransactionResult{Transaction: fundedTx, Fee: 50, ChangePosition: 2}, nil).Once()
	client.On("SignRawTransactionWithKey", fundedTx, mock.Anything).Return(fundedTx, true, nil).Once()
	client.On("SendRawTransaction", fundedTx, false).Return(chainhash.NewHashFromStr(testnetTestTxHash)).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	result, err := wallet.SendWithOpReturn(testnetAddress, value, []byte{0xf1, 0xf2, 0xf3, 0xf4, 0x00})
	require.NoError(t, err)
	assert.NotEmpty(t, result.Hash)
	client.AssertExpectations(t)
}

// nolint:funlen,maintidx
func derivativeWalletSendWithOpReturnErrorSetups(rskAccount *account.RskAccount) []struct {
	description string
	setup       func(t *testing.T, client *mocks.ClientAdapterMock)
} {
	rawTx := &wire.MsgTx{TxOut: []*wire.TxOut{{Value: int64(50000000), PkScript: []byte(paymentScriptMock)}}}
	fundedTxValue := *rawTx
	fundedTxValue.TxIn = []*wire.TxIn{{PreviousOutPoint: mustCreateOutpoint(test.AnyHash, 0)}}
	fundedTx := &fundedTxValue
	return []struct {
		description string
		setup       func(t *testing.T, client *mocks.ClientAdapterMock)
	}{
		{
			description: "error parsing address",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(test.AnyString, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error creating raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error estimating fees",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error estimating fees (RPC error)",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{
					Errors: []string{assert.AnError.Error()},
				}, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error funding raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error funding raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error when funded tx exceeds max input count",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				txIns := make([]*wire.TxIn, bitcoin.MaxBtcTxInputs+1)
				for i := range txIns {
					txIns[i] = &wire.TxIn{PreviousOutPoint: wire.OutPoint{Index: uint32(i)}}
				}
				overLimitTx := &wire.MsgTx{TxOut: rawTx.TxOut, TxIn: txIns}
				client.EXPECT().CreateRawTransaction(mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.EXPECT().EstimateSmartFee(mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.EXPECT().FundRawTransaction(mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: overLimitTx, Fee: 50, ChangePosition: 2}, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.ErrorIs(t, err, blockchain.TooManyInputsError)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error signing tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: fundedTx, Fee: 50, ChangePosition: 2}, nil).Once()
				client.On("LockUnspent", true, mock.Anything).Return(nil).Once()
				client.On("SignRawTransactionWithKey", mock.Anything, mock.Anything).Return(nil, false, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error sending tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: fundedTx, Fee: 50, ChangePosition: 2}, nil).Once()
				client.On("LockUnspent", true, mock.Anything).Return(nil).Once()
				client.On("SignRawTransactionWithKey", mock.Anything, mock.Anything).Return(fundedTx, true, nil).Once()
				client.On("SendRawTransaction", mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error sending tx (incomplete signatures)",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: fundedTx, Fee: 50, ChangePosition: 2}, nil).Once()
				client.On("LockUnspent", true, mock.Anything).Return(nil).Once()
				client.On("SignRawTransactionWithKey", mock.Anything, mock.Anything).Return(fundedTx, false, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.Error(t, err)
				assert.Empty(t, result.Hash)
				assert.Nil(t, result.Fee)
				client.AssertExpectations(t)
			},
		},
		{
			description: "unlocking outputs fails and logs error",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.EXPECT().CreateRawTransaction(mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.EXPECT().EstimateSmartFee(mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.EXPECT().FundRawTransaction(mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: fundedTx, Fee: 50, ChangePosition: 2}, nil).Once()
				client.EXPECT().LockUnspent(true, mock.Anything).Return(assert.AnError).Once()
				client.EXPECT().SignRawTransactionWithKey(mock.Anything, mock.Anything).Return(fundedTx, true, nil).Once()
				client.EXPECT().SendRawTransaction(mock.Anything, mock.Anything).Return(chainhash.NewHashFromStr(testnetTestTxHash)).Once()

				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)

				defer test.AssertLogContains(t, "error unlocking utxos for transaction")()
				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.NoError(t, err)
				assert.NotEmpty(t, result.Hash)
				assert.NotNil(t, result.Fee)

				client.AssertExpectations(t)
			},
		},
		{
			description: "unlocking already unlocked outputs is ignored",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				alreadyUnlockedErr := btcjson.NewRPCError(btcjson.ErrRPCInvalidParameter, "Invalid parameter, expected unspent output")
				client.EXPECT().CreateRawTransaction(mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.EXPECT().EstimateSmartFee(mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.EXPECT().FundRawTransaction(mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: fundedTx, Fee: 50, ChangePosition: 2}, nil).Once()
				client.EXPECT().LockUnspent(true, mock.Anything).Return(alreadyUnlockedErr).Once()
				client.EXPECT().SignRawTransactionWithKey(mock.Anything, mock.Anything).Return(fundedTx, true, nil).Once()
				client.EXPECT().SendRawTransaction(mock.Anything, mock.Anything).Return(chainhash.NewHashFromStr(testnetTestTxHash)).Once()

				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)

				logBuffer := new(bytes.Buffer)
				originalLogOutput := log.StandardLogger().Out
				log.SetOutput(logBuffer)
				t.Cleanup(func() {
					log.SetOutput(originalLogOutput)
				})

				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.NoError(t, err)
				assert.NotEmpty(t, result.Hash)
				assert.NotNil(t, result.Fee)
				assert.NotContains(t, logBuffer.String(), "error unlocking utxos for transaction")

				client.AssertExpectations(t)
			},
		},
		{
			description: "fundrawtransaction does not add any input",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.EXPECT().CreateRawTransaction(mock.Anything, mock.Anything, mock.Anything).Return(rawTx, nil).Once()
				client.EXPECT().EstimateSmartFee(mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				client.EXPECT().FundRawTransaction(mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: rawTx, Fee: 50, ChangePosition: 2}, nil).Once()
				client.EXPECT().SignRawTransactionWithKey(mock.Anything, mock.Anything).Return(rawTx, true, nil).Once()
				client.EXPECT().SendRawTransaction(mock.Anything, mock.Anything).Return(chainhash.NewHashFromStr(testnetTestTxHash)).Once()

				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)

				result, err := wallet.SendWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0xf1})
				require.NoError(t, err)
				assert.NotEmpty(t, result.Hash)
				assert.NotNil(t, result.Fee)

				client.AssertExpectations(t)
				client.AssertNotCalled(t, "LockUnspent")
			},
		},
	}
}

// nolint:funlen
func derivativeWalletEstimateTxFeesErrorSetups(rskAccount *account.RskAccount) []struct {
	description string
	setup       func(t *testing.T, client *mocks.ClientAdapterMock)
} {
	return []struct {
		description string
		setup       func(t *testing.T, client *mocks.ClientAdapterMock)
	}{
		{
			description: "estimate for invalid address",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.EXPECT().GetWalletInfo().Unset() // overwrite this expectation because if it fails to parse the address, it will not verify the wallet is loaded
				client.EXPECT().GetWalletInfo().Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.EstimateTxFees(test.AnyString, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error when getting estimation",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&wire.MsgTx{TxOut: []*wire.TxOut{{Value: 1, PkScript: []byte(paymentScriptMock)}}}, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.EstimateTxFees(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error when getting estimation (RPC error)",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&wire.MsgTx{TxOut: []*wire.TxOut{{Value: 1, PkScript: []byte(paymentScriptMock)}}}, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{
					Errors: []string{assert.AnError.Error()},
				}, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.EstimateTxFees(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				assert.Empty(t, result)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error when funding raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&wire.MsgTx{TxOut: []*wire.TxOut{{Value: 1, PkScript: []byte(paymentScriptMock)}}}, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(0.001), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.EstimateTxFees(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				require.NotErrorIs(t, err, blockchain.BtcInsufficientFundsError)
				assert.Empty(t, result)
				client.AssertExpectations(t)
			},
		},
		{
			description: "insufficient funds when funding raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&wire.MsgTx{TxOut: []*wire.TxOut{{Value: 1, PkScript: []byte(paymentScriptMock)}}}, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(0.001), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).
					Return(nil, &btcjson.RPCError{Code: btcjson.ErrRPCWallet, Message: "Insufficient funds"}).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.EstimateTxFees(testnetAddress, entities.NewWei(1))
				require.ErrorIs(t, err, blockchain.BtcInsufficientFundsError)
				require.ErrorContains(t, err, "Insufficient funds")
				assert.Empty(t, result)
				client.AssertExpectations(t)
			},
		},
		{
			description: "insufficient funds code when funding raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&wire.MsgTx{TxOut: []*wire.TxOut{{Value: 1, PkScript: []byte(paymentScriptMock)}}}, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(0.001), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).
					Return(nil, &btcjson.RPCError{Code: btcjson.ErrRPCWalletInsufficientFunds, Message: "Not enough funds"}).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.EstimateTxFees(testnetAddress, entities.NewWei(1))
				require.ErrorIs(t, err, blockchain.BtcInsufficientFundsError)
				assert.Empty(t, result)
				client.AssertExpectations(t)
			},
		},
		{
			description: "other wallet error when funding raw tx",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&wire.MsgTx{TxOut: []*wire.TxOut{{Value: 1, PkScript: []byte(paymentScriptMock)}}}, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(0.001), Blocks: 1}, nil).Once()
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).
					Return(nil, &btcjson.RPCError{Code: btcjson.ErrRPCWallet, Message: "Fee estimation failed. Fallbackfee is disabled."}).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.EstimateTxFees(testnetAddress, entities.NewWei(1))
				require.Error(t, err)
				require.NotErrorIs(t, err, blockchain.BtcInsufficientFundsError)
				assert.Empty(t, result)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error when funded tx exceeds max input count",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				txIns := make([]*wire.TxIn, bitcoin.MaxBtcTxInputs+1)
				for i := range txIns {
					txIns[i] = &wire.TxIn{PreviousOutPoint: wire.OutPoint{Index: uint32(i)}}
				}
				overLimitTx := &wire.MsgTx{TxOut: []*wire.TxOut{{Value: 1, PkScript: []byte(paymentScriptMock)}}, TxIn: txIns}
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&wire.MsgTx{TxOut: overLimitTx.TxOut}, nil).Once()
				client.On("EstimateSmartFee", mock.Anything, mock.Anything).Return(&btcjson.EstimateSmartFeeResult{FeeRate: btcjson.Float64(feeRate), Blocks: 1}, nil).Once()
				fundedFee, err := btcutil.NewAmount(0.0006)
				require.NoError(t, err)
				client.On("FundRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(&btcjson.FundRawTransactionResult{Transaction: overLimitTx, Fee: fundedFee, ChangePosition: 2}, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.EstimateTxFees(testnetAddress, entities.NewWei(1))
				require.ErrorIs(t, err, blockchain.TooManyInputsError)
				assert.Empty(t, result)
				client.AssertExpectations(t)
			},
		},
	}
}

// nolint:funlen
func testCreateUnfundedTransactionWithOpReturn(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) {
	for _, testCase := range datasets.UnfundedTxTestCases {
		t.Run(testCase.Description, func(t *testing.T) {
			client := &mocks.ClientAdapterMock{}

			// Convert satoshis to Wei
			value := entities.SatoshiToWei(uint64(testCase.ValueSatoshis))
			satoshis, _ := value.ToSatoshi().Float64()

			// Decode the payment-only transaction (what CreateRawTransaction returns)
			paymentOnlyTxBytes, err := hex.DecodeString(testCase.RawTxPaymentOnly)
			require.NoError(t, err)
			var paymentOnlyTx wire.MsgTx
			err = paymentOnlyTx.DeserializeNoWitness(bytes.NewReader(paymentOnlyTxBytes))
			require.NoError(t, err)

			// Decode the expected complete transaction (with OP_RETURN)
			expectedTxBytes, err := hex.DecodeString(testCase.ExpectedCompleteTx)
			require.NoError(t, err)
			var expectedTx wire.MsgTx
			err = expectedTx.DeserializeNoWitness(bytes.NewReader(expectedTxBytes))
			require.NoError(t, err)

			// Setup mocks
			decodedAddress, err := btcutil.DecodeAddress(testCase.Address, &chaincfg.TestNet3Params)
			require.NoError(t, err)

			client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
			client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
			client.On("CreateRawTransaction",
				([]btcjson.TransactionInput)(nil),
				mock.MatchedBy(func(outputs map[btcutil.Address]btcutil.Amount) bool {
					// Verify the payment output parameters
					if len(outputs) != 1 {
						return false
					}
					for k, v := range outputs {
						return k.String() == decodedAddress.String() && v == btcutil.Amount(satoshis)
					}
					return false
				}),
				(*int64)(nil),
			).Return(&paymentOnlyTx, nil).Once()

			// Create wallet and call the method
			wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
			require.NoError(t, err)

			result, err := wallet.CreateUnfundedTransactionWithOpReturn(testCase.Address, value, testCase.OpReturnContent)
			require.NoError(t, err)
			require.NotEmpty(t, result)

			// Decode the actual result
			var actualTx wire.MsgTx
			err = actualTx.DeserializeNoWitness(bytes.NewReader(result))
			require.NoError(t, err)

			// Verify transaction structure matches the expected Bitcoin transaction
			assert.Equal(t, expectedTx.Version, actualTx.Version, "Transaction version should match")
			assert.Equal(t, expectedTx.LockTime, actualTx.LockTime, "Lock time should match")
			assert.Empty(t, actualTx.TxIn, "Unfunded transaction should have no inputs")
			assert.Len(t, actualTx.TxOut, 2, "Transaction should have 2 outputs: payment + OP_RETURN")

			// Verify payment output
			assert.Equal(t, expectedTx.TxOut[0].Value, actualTx.TxOut[0].Value, "Payment output value should match")
			assert.Equal(t, expectedTx.TxOut[0].PkScript, actualTx.TxOut[0].PkScript, "Payment output script should match")

			// Verify OP_RETURN output
			assert.Equal(t, int64(0), actualTx.TxOut[1].Value, "OP_RETURN output value should be 0")
			assert.Equal(t, expectedTx.TxOut[1].PkScript, actualTx.TxOut[1].PkScript, "OP_RETURN script should match")

			// Verify the OP_RETURN contains the expected data
			assert.True(t, bytes.Contains(actualTx.TxOut[1].PkScript, testCase.OpReturnContent), "OP_RETURN should contain the expected data")

			// Verify the complete serialized transaction matches
			assert.Equal(t, hex.EncodeToString(expectedTxBytes), hex.EncodeToString(result), "Complete serialized transaction should match")

			client.AssertExpectations(t)
		})
	}
}

func derivativeWalletCreateUnfundedTxErrorSetups(rskAccount *account.RskAccount) []struct {
	description string
	setup       func(t *testing.T, client *mocks.ClientAdapterMock)
} {
	return []struct {
		description string
		setup       func(t *testing.T, client *mocks.ClientAdapterMock)
	}{
		{
			description: "invalid address",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				// Decoding the address happens before any other calls
				// Unset GetWalletInfo since it won't be called twice
				client.EXPECT().GetWalletInfo().Unset()
				client.EXPECT().GetWalletInfo().Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.CreateUnfundedTransactionWithOpReturn("invalid-address", entities.NewWei(1), []byte{0x01})
				require.ErrorContains(t, err, "decoded address is of unknown format")
				require.Nil(t, result)
				client.AssertExpectations(t)
			},
		},
		{
			description: "error on CreateRawTransaction",
			setup: func(t *testing.T, client *mocks.ClientAdapterMock) {
				// Unset previous expectation since we need different behavior
				client.EXPECT().GetWalletInfo().Unset()
				client.EXPECT().GetWalletInfo().Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
				client.On("CreateRawTransaction", mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
				wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
				require.NoError(t, err)
				result, err := wallet.CreateUnfundedTransactionWithOpReturn(testnetAddress, entities.NewWei(1), []byte{0x01})
				require.Error(t, err)
				require.Nil(t, result)
				client.AssertExpectations(t)
			},
		},
	}
}

func mustCreateOutpoint(hash string, index uint32) wire.OutPoint {
	parsedHash, err := chainhash.NewHashFromStr(hash)
	if err != nil {
		panic(err)
	}
	return *wire.NewOutPoint(parsedHash, index)
}

const (
	paidBlockHash = "000000000000000000017a1c47a9a7f3fd2d4b8e0a9c1c7ad7b0a2c7a0a8b1c2"
	nextBlockHash = "00000000000000000002b9a7f2e1a3d6c5b4f8e7d6c5b4a3f2e1d0c9b8a7f6e5"
)

var paidQuoteHash = bytes.Repeat([]byte{0xab}, 32)

// nolint:funlen
func TestDerivativeWallet_FindPaymentWithOpReturn(t *testing.T) {
	addressInfo := new(btcjson.GetAddressInfoResult)
	require.NoError(t, addressInfo.UnmarshalJSON(rawExistingAddress))
	rskAccount := test.OpenDerivativeWalletForTest(t, "derivative-wallet")
	paymentValue := entities.NewWei(5_000_000_000_000_000)
	paymentTx := newPaymentTx(t, testnetAddress, 500_000, paidQuoteHash)
	paymentTxId := paymentTx.TxHash().String()

	t.Run("finds a payment read in an earlier call", func(t *testing.T) {
		client, wallet := newFindPaymentWallet(t, rskAccount, addressInfo)
		client.EXPECT().ListSinceBlock((*chainhash.Hash)(nil)).Return(oneSendSinceBlock(paymentTxId), nil).Once()
		client.EXPECT().ListSinceBlock(mustHash(t, paidBlockHash)).Return(&btcjson.ListSinceBlockResult{LastBlock: nextBlockHash}, nil).Once()
		client.EXPECT().GetTransaction(mustHash(t, paymentTxId)).Return(&btcjson.GetTransactionResult{
			Hex: serializeTx(t, paymentTx), Fee: -0.0001, Confirmations: 2,
		}, nil).Once()

		_, found, err := wallet.FindPaymentWithOpReturn(btcAddress, paymentValue, paidQuoteHash)
		require.NoError(t, err)
		require.False(t, found)
		payment, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, blockchain.BitcoinWalletPayment{Hash: paymentTxId, Fee: entities.NewWei(100_000_000_000_000), Confirmations: 2}, payment)
		client.AssertExpectations(t)
	})

	t.Run("finds a payment sent after an earlier call read the history", func(t *testing.T) {
		client, wallet := newFindPaymentWallet(t, rskAccount, addressInfo)
		client.EXPECT().ListSinceBlock((*chainhash.Hash)(nil)).Return(&btcjson.ListSinceBlockResult{LastBlock: paidBlockHash}, nil).Once()
		newPayments := oneSendSinceBlock(paymentTxId)
		newPayments.LastBlock = nextBlockHash
		client.EXPECT().ListSinceBlock(mustHash(t, paidBlockHash)).Return(newPayments, nil).Once()
		client.EXPECT().GetTransaction(mustHash(t, paymentTxId)).Return(&btcjson.GetTransactionResult{Hex: serializeTx(t, paymentTx)}, nil).Once()

		_, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)
		require.NoError(t, err)
		require.False(t, found)
		payment, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, paymentTxId, payment.Hash)
		client.AssertExpectations(t)
	})

	t.Run("matches only a payment with the quote hash in OP_RETURN", func(t *testing.T) {
		client, wallet := newFindPaymentWallet(t, rskAccount, addressInfo)
		otherTx := newPaymentTx(t, testnetAddress, 500_000, bytes.Repeat([]byte{0xcd}, 32))
		client.EXPECT().ListSinceBlock((*chainhash.Hash)(nil)).Return(&btcjson.ListSinceBlockResult{
			Transactions: []btcjson.ListTransactionsResult{
				{Category: "send", Address: testnetAddress, Amount: -0.005, TxID: otherTx.TxHash().String()},
				{Category: "receive", Address: testnetAddress, Amount: 0.005, TxID: paymentTxId},
				{Category: "send", Amount: -0.005, TxID: paymentTxId},
			},
			LastBlock: paidBlockHash,
		}, nil).Once()
		client.EXPECT().GetTransaction(mustHash(t, otherTx.TxHash().String())).Return(&btcjson.GetTransactionResult{Hex: serializeTx(t, otherTx)}, nil).Once()

		_, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)
		require.NoError(t, err)
		require.False(t, found)
		client.AssertExpectations(t)
	})

	t.Run("looks up the rounded-up satoshi amount the payment sends", func(t *testing.T) {
		client, wallet := newFindPaymentWallet(t, rskAccount, addressInfo)
		client.EXPECT().ListSinceBlock((*chainhash.Hash)(nil)).Return(oneSendSinceBlock(paymentTxId), nil).Once()
		client.EXPECT().GetTransaction(mustHash(t, paymentTxId)).Return(&btcjson.GetTransactionResult{Hex: serializeTx(t, paymentTx), Confirmations: -1}, nil).Once()

		halfSatoshiBelow := entities.NewWei(4_999_999_995_000_000)
		payment, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, halfSatoshiBelow, paidQuoteHash)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, int64(-1), payment.Confirmations)
		client.AssertExpectations(t)
	})

	t.Run("reads from the same block again after listsinceblock fails", func(t *testing.T) {
		client, wallet := newFindPaymentWallet(t, rskAccount, addressInfo)
		client.EXPECT().ListSinceBlock((*chainhash.Hash)(nil)).Return(nil, assert.AnError).Once()
		client.EXPECT().ListSinceBlock((*chainhash.Hash)(nil)).Return(&btcjson.ListSinceBlockResult{LastBlock: paidBlockHash}, nil).Once()

		_, _, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)
		require.ErrorIs(t, err, assert.AnError)
		_, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)
		require.NoError(t, err)
		require.False(t, found)
		client.AssertExpectations(t)
	})

	t.Run("returns the error when gettransaction fails", func(t *testing.T) {
		client, wallet := newFindPaymentWallet(t, rskAccount, addressInfo)
		client.EXPECT().ListSinceBlock((*chainhash.Hash)(nil)).Return(oneSendSinceBlock(paymentTxId), nil).Once()
		client.EXPECT().GetTransaction(mustHash(t, paymentTxId)).Return(nil, assert.AnError).Once()

		_, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)
		require.ErrorIs(t, err, assert.AnError)
		require.False(t, found)
		client.AssertExpectations(t)
	})

	t.Run("returns the error when bitcoind returns malformed data", func(t *testing.T) {
		const invalidAmountMessage = "invalid bitcoin amount"
		notANumberAmount := oneSendSinceBlock(paymentTxId)
		notANumberAmount.Transactions[0].Amount = math.NaN()
		cases := []struct {
			name            string
			sinceBlock      *btcjson.ListSinceBlockResult
			transaction     *btcjson.GetTransactionResult
			expectedError   error
			expectedMessage string
		}{
			{
				name:          "Last Block value that is not a hash",
				sinceBlock:    &btcjson.ListSinceBlockResult{LastBlock: "last-block"},
				expectedError: hex.InvalidByteError('l'),
			},
			{
				name:            "Amount value that is not a number",
				sinceBlock:      notANumberAmount,
				expectedMessage: invalidAmountMessage,
			},
			{
				name:          "transaction id that is not a hash",
				sinceBlock:    oneSendSinceBlock("txid"),
				expectedError: hex.InvalidByteError('t'),
			},
			{
				name:          "transaction Hex value that is not hex",
				sinceBlock:    oneSendSinceBlock(paymentTxId),
				transaction:   &btcjson.GetTransactionResult{Hex: "zz"},
				expectedError: hex.InvalidByteError('z'),
			},
			{
				name:          "transaction Hex value that is not a transaction",
				sinceBlock:    oneSendSinceBlock(paymentTxId),
				transaction:   &btcjson.GetTransactionResult{Hex: "00"},
				expectedError: io.ErrUnexpectedEOF,
			},
			{
				name:            "Fee value that is not a number",
				sinceBlock:      oneSendSinceBlock(paymentTxId),
				transaction:     &btcjson.GetTransactionResult{Hex: serializeTx(t, paymentTx), Fee: math.NaN()},
				expectedMessage: invalidAmountMessage,
			},
		}
		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				client, wallet := newFindPaymentWallet(t, rskAccount, addressInfo)
				client.EXPECT().ListSinceBlock((*chainhash.Hash)(nil)).Return(testCase.sinceBlock, nil).Once()
				if testCase.transaction != nil {
					client.EXPECT().GetTransaction(mustHash(t, paymentTxId)).Return(testCase.transaction, nil).Once()
				}

				_, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)

				if testCase.expectedError != nil {
					require.ErrorIs(t, err, testCase.expectedError)
				} else {
					require.ErrorContains(t, err, testCase.expectedMessage)
				}
				require.False(t, found)
				client.AssertExpectations(t)
			})
		}
	})

	t.Run("returns the error when the wallet cannot be reloaded", func(t *testing.T) {
		wallet := newUnloadableDerivativeWallet(t, rskAccount, addressInfo)

		_, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, paidQuoteHash)

		require.ErrorIs(t, err, assert.AnError)
		require.False(t, found)
	})

	t.Run("returns the error when the OP_RETURN content does not fit in a null-data script", func(t *testing.T) {
		_, wallet := newFindPaymentWallet(t, rskAccount, addressInfo)

		_, found, err := wallet.FindPaymentWithOpReturn(testnetAddress, paymentValue, make([]byte, txscript.MaxDataCarrierSize+1))

		require.Error(t, err)
		require.False(t, found)
	})
}

func newFindPaymentWallet(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) (*mocks.ClientAdapterMock, blockchain.BitcoinWallet) {
	client := &mocks.ClientAdapterMock{}
	client.On("GetWalletInfo").Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil)
	client.On("GetAddressInfo", btcAddress).Return(addressInfo, nil).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	return client, wallet
}

// newUnloadableDerivativeWallet starts a wallet normally, then makes bitcoind report it as not loaded
// and fail to load it again on the next call.
func newUnloadableDerivativeWallet(t *testing.T, rskAccount *account.RskAccount, addressInfo *btcjson.GetAddressInfoResult) blockchain.BitcoinWallet {
	client := mocks.NewClientAdapterMock(t)
	client.EXPECT().GetWalletInfo().Return(&btcjson.GetWalletInfoResult{WalletName: bitcoin.DerivativeWalletId, Scanning: btcjson.ScanningOrFalse{Value: false}}, nil).Once()
	client.EXPECT().GetAddressInfo(btcAddress).Return(addressInfo, nil).Once()
	client.EXPECT().GetWalletInfo().Return(nil, assert.AnError).Once()
	client.EXPECT().LoadWallet(bitcoin.DerivativeWalletId).Return(nil, assert.AnError).Once()
	wallet, err := bitcoin.NewDerivativeWallet(bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, client, bitcoin.DerivativeWalletId), rskAccount)
	require.NoError(t, err)
	return wallet
}

func oneSendSinceBlock(txid string) *btcjson.ListSinceBlockResult {
	return &btcjson.ListSinceBlockResult{
		Transactions: []btcjson.ListTransactionsResult{{Category: "send", Address: testnetAddress, Amount: -0.005, TxID: txid}},
		LastBlock:    paidBlockHash,
	}
}

func newPaymentTx(t *testing.T, address string, satoshis int64, quoteHash []byte) *wire.MsgTx {
	decoded, err := btcutil.DecodeAddress(address, &chaincfg.TestNet3Params)
	require.NoError(t, err)
	paymentScript, err := txscript.PayToAddrScript(decoded)
	require.NoError(t, err)
	opReturnScript, err := txscript.NullDataScript(quoteHash)
	require.NoError(t, err)
	tx := wire.NewMsgTx(wire.TxVersion)
	tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&chainhash.Hash{0x01}, 0), nil, nil))
	tx.AddTxOut(wire.NewTxOut(satoshis, paymentScript))
	tx.AddTxOut(wire.NewTxOut(0, opReturnScript))
	return tx
}

func serializeTx(t *testing.T, tx *wire.MsgTx) string {
	var buf bytes.Buffer
	require.NoError(t, tx.Serialize(&buf))
	return hex.EncodeToString(buf.Bytes())
}

func mustHash(t *testing.T, hash string) *chainhash.Hash {
	parsed, err := chainhash.NewHashFromStr(hash)
	require.NoError(t, err)
	return parsed
}
