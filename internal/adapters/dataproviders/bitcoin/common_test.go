package bitcoin_test

import (
	"encoding/hex"
	"github.com/btcsuite/btcd/btcjson"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/bitcoin"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/datasets"
	"github.com/rsksmart/liquidity-provider-server/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestDecodeAddressBase58(t *testing.T) {
	var decodedAddresses []datasets.DecodedAddress
	decodedAddresses = append(decodedAddresses, datasets.Base58Addresses...)
	cases := decodedAddresses
	for _, c := range cases {
		withVersion, err := bitcoin.DecodeAddressBase58(c.Address, true)
		require.NoError(t, err)
		withoutVersion, err := bitcoin.DecodeAddressBase58(c.Address, false)
		require.NoError(t, err)
		assert.Equal(t, c.Expected, withVersion)
		assert.Equal(t, c.Expected[1:], withoutVersion)
	}
}

func TestDecodeAddressBase58_ErrorHandling(t *testing.T) {
	var errorCases []string = []string{
		"5Hwgr3u458GLafKBgxtssHSPqJnYoGrSzgQsPwLFhLNYskDPyyA",
		"not in bas58",
		"A",
		"0x79568c2989232dCa1840087D73d403602364c0D4",
	}
	var result []byte
	var err error
	for _, c := range errorCases {
		result, err = bitcoin.DecodeAddressBase58(c, true)
		require.Error(t, err)
		assert.Nil(t, result)
		result, err = bitcoin.DecodeAddressBase58(c, false)
		require.Error(t, err)
		assert.Nil(t, result)
	}
}

// base58CheckPayload builds what IPegInAddressRegistry.getPegInAddress returns for a given
// version-and-hash body: the body followed by its four-byte double-SHA256 checksum.
func base58CheckPayload(body []byte) []byte {
	payload := make([]byte, 0, len(body)+4)
	payload = append(payload, body...)
	return append(payload, chainhash.DoubleHashB(body)[:4]...)
}

func TestEncodeAddressBase58(t *testing.T) {
	for _, c := range datasets.Base58Addresses {
		address, err := bitcoin.EncodeAddressBase58(base58CheckPayload(c.Expected))
		require.NoError(t, err)
		assert.Equal(t, c.Address, address)
	}
}

func TestEncodeAddressBase58_ErrorHandling(t *testing.T) {
	wellFormed := base58CheckPayload(datasets.Base58Addresses[0].Expected)
	corruptedChecksum := base58CheckPayload(datasets.Base58Addresses[0].Expected)
	corruptedChecksum[len(corruptedChecksum)-1] ^= 0xFF
	corruptedBody := base58CheckPayload(datasets.Base58Addresses[0].Expected)
	corruptedBody[0] ^= 0xFF
	errorCases := map[string][]byte{
		"nil payload":               nil,
		"payload missing checksum":  wellFormed[:len(wellFormed)-4],
		"payload with extra byte":   append(base58CheckPayload(datasets.Base58Addresses[0].Expected), 0x00),
		"payload with bad checksum": corruptedChecksum,
		"payload with edited body":  corruptedBody,
	}
	for name, payload := range errorCases {
		t.Run(name, func(t *testing.T) {
			address, err := bitcoin.EncodeAddressBase58(payload)
			require.Error(t, err)
			assert.Empty(t, address)
		})
	}
}

func TestDecodeAddress(t *testing.T) {
	var decodedAddresses []datasets.DecodedAddress
	decodedAddresses = append(decodedAddresses, datasets.Base58Addresses...)
	decodedAddresses = append(decodedAddresses, datasets.Bech32Addresses...)
	decodedAddresses = append(decodedAddresses, datasets.Bech32mAddresses...)
	cases := decodedAddresses
	for _, c := range cases {
		decoded, err := bitcoin.DecodeAddress(c.Address)
		require.NoError(t, err)
		assert.Equal(t, c.Expected, decoded)
	}
}

func TestToSwappedBytes32(t *testing.T) {
	var bytes32 = [32]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x0E, 0x0F, 0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1A, 0x1B, 0x1C, 0x1D, 0x1E, 0x1F, 0x20}
	var hash = chainhash.Hash([32]byte{0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2A, 0x2B, 0x2C, 0x2D, 0x2E, 0x2F, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3A, 0x3B, 0x3C, 0x3D, 0x3E, 0x3F, 0x40})
	var hashPointer, err = chainhash.NewHash([]byte{0x41, 0x42, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48, 0x49, 0x4A, 0x4B, 0x4C, 0x4D, 0x4E, 0x4F, 0x50, 0x51, 0x52, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59, 0x5A, 0x5B, 0x5C, 0x5D, 0x5E, 0x5F, 0x60})

	require.NoError(t, err)
	swappedBytes := bitcoin.ToSwappedBytes32(bytes32)
	swappedHash := bitcoin.ToSwappedBytes32(hash)
	swappedHashPointer := bitcoin.ToSwappedBytes32(hashPointer)

	assert.Equal(t, [32]byte{0x20, 0x1F, 0x1E, 0x1D, 0x1C, 0x1B, 0x1A, 0x19, 0x18, 0x17, 0x16, 0x15, 0x14, 0x13, 0x12, 0x11, 0x10, 0x0F, 0x0E, 0x0D, 0x0C, 0x0B, 0x0A, 0x09, 0x08, 0x07, 0x06, 0x05, 0x04, 0x03, 0x02, 0x01}, swappedBytes)
	assert.Equal(t, [32]byte{0x40, 0x3F, 0x3E, 0x3D, 0x3C, 0x3B, 0x3A, 0x39, 0x38, 0x37, 0x36, 0x35, 0x34, 0x33, 0x32, 0x31, 0x30, 0x2F, 0x2E, 0x2D, 0x2C, 0x2B, 0x2A, 0x29, 0x28, 0x27, 0x26, 0x25, 0x24, 0x23, 0x22, 0x21}, swappedHash)
	assert.Equal(t, [32]byte{0x60, 0x5F, 0x5E, 0x5D, 0x5C, 0x5B, 0x5A, 0x59, 0x58, 0x57, 0x56, 0x55, 0x54, 0x53, 0x52, 0x51, 0x50, 0x4F, 0x4E, 0x4D, 0x4C, 0x4B, 0x4A, 0x49, 0x48, 0x47, 0x46, 0x45, 0x44, 0x43, 0x42, 0x41}, swappedHashPointer)
}

func TestEnsureLoadedBtcWallet(t *testing.T) {
	t.Run("Should return error if connection is not a wallet connection", func(t *testing.T) {
		conn := bitcoin.NewConnection(&chaincfg.TestNet3Params, new(mocks.ClientAdapterMock))
		err := bitcoin.EnsureLoadedBtcWallet(conn)
		require.ErrorContains(t, err, "connection is not a wallet connection")
	})
	t.Run("Shouldn't return error if wallet is loaded and responding", func(t *testing.T) {
		clientMock := new(mocks.ClientAdapterMock)
		clientMock.EXPECT().GetWalletInfo().Return(&btcjson.GetWalletInfoResult{WalletName: test.AnyString}, nil)
		conn := bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, clientMock, test.AnyString)
		err := bitcoin.EnsureLoadedBtcWallet(conn)
		require.NoError(t, err)
		clientMock.AssertExpectations(t)
	})
	t.Run("Should load wallet if wallet is not loaded", func(t *testing.T) {
		clientMock := new(mocks.ClientAdapterMock)
		clientMock.EXPECT().GetWalletInfo().Return(nil, assert.AnError)
		clientMock.EXPECT().LoadWallet(test.AnyString).Return(&btcjson.LoadWalletResult{Name: test.AnyString}, nil)
		conn := bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, clientMock, test.AnyString)
		err := bitcoin.EnsureLoadedBtcWallet(conn)
		require.NoError(t, err)
		clientMock.AssertExpectations(t)
	})
	t.Run("Should return error loading wallet if it fails", func(t *testing.T) {
		clientMock := new(mocks.ClientAdapterMock)
		clientMock.EXPECT().GetWalletInfo().Return(nil, assert.AnError)
		clientMock.EXPECT().LoadWallet(test.AnyString).Return(nil, assert.AnError)
		conn := bitcoin.NewWalletConnection(&chaincfg.TestNet3Params, clientMock, test.AnyString)
		err := bitcoin.EnsureLoadedBtcWallet(conn)
		require.Error(t, err)
		clientMock.AssertExpectations(t)
	})
}

func TestOutputScriptToAddress_AddressPaysStoredScript(t *testing.T) {
	// If this breaks, the LPS pays an address whose output script is not the one the user stored,
	// the contract rejects the payment, and the LP loses the penalty.
	const pubKeyHash = "751e76e8199196d454941c45d1b3a323f1433bd6"
	cases := []struct {
		name    string
		script  string
		params  *chaincfg.Params
		address string
	}{
		{"P2PKH mainnet, same hash as P2WPKH, gives 1... address", "76a914" + pubKeyHash + "88ac", &chaincfg.MainNetParams, "1BgGZ9tcN4rm9KBzDn7KprQz87SZ26SAMH"},
		{"P2PKH testnet", "76a914" + pubKeyHash + "88ac", &chaincfg.TestNet3Params, "mrCDrCybB6J1vRfbwM5hemdJz73FwDBC8r"},
		{"P2SH mainnet", "a914f815b036d9bbbce5e9f2a00abd1bf3dc91e9551087", &chaincfg.MainNetParams, "3QJmV3qfvL9SuYo34YihAf3sRCW3qSinyC"},
		{"P2SH testnet", "a914c579342c2c4c9220205e2cdc285617040c924a0a87", &chaincfg.TestNet3Params, "2NBFNJTktNa7GZusGbDbGKRZTxdK9VVez3n"},
		{"P2WPKH mainnet, same hash as P2PKH, gives bc1q address", "0014" + pubKeyHash, &chaincfg.MainNetParams, "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"},
		{"P2WPKH testnet", "0014" + pubKeyHash, &chaincfg.TestNet3Params, "tb1qw508d6qejxtdg4y5r3zarvary0c5xw7kxpjzsx"},
		{"P2WSH mainnet", "00201863143c14c5166804bd19203356da136c985678cd4d27a1b8c6329604903262", &chaincfg.MainNetParams, "bc1qrp33g0q5c5txsp9arysrx4k6zdkfs4nce4xj0gdcccefvpysxf3qccfmv3"},
		{"P2WSH testnet", "00201863143c14c5166804bd19203356da136c985678cd4d27a1b8c6329604903262", &chaincfg.TestNet3Params, "tb1qrp33g0q5c5txsp9arysrx4k6zdkfs4nce4xj0gdcccefvpysxf3q0sl5k7"},
		{"P2TR mainnet", "512079be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798", &chaincfg.MainNetParams, "bc1p0xlxvlhemja6c4dqv22uapctqupfhlxm9h8z3k2e72q4k9hcz7vqzk5jj0"},
		{"P2TR testnet", "5120000000c4a5cad46221b2a187905e5266362b99d5e91c6ce24d165dab93e86433", &chaincfg.TestNet3Params, "tb1pqqqqp399et2xygdj5xreqhjjvcmzhxw4aywxecjdzew6hylgvsesf3hn0c"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			script, err := hex.DecodeString(c.script)
			require.NoError(t, err)
			address, err := bitcoin.OutputScriptToAddress(script, c.params)
			require.NoError(t, err)
			assert.Equal(t, c.address, address)
			decoded, err := btcutil.DecodeAddress(address, c.params)
			require.NoError(t, err)
			paidScript, err := txscript.PayToAddrScript(decoded)
			require.NoError(t, err)
			assert.Equal(t, script, paidScript)
		})
	}
}

func TestOutputScriptToAddress_RejectsScriptOutside5Types(t *testing.T) {
	// If this breaks, the LPS claims a peg-out and then pays an address that does not pay the stored
	// script, or pays nothing it can prove.
	cases := []struct {
		name   string
		script string
	}{
		{"empty", ""},
		{"old 21-byte form", "00751e76e8199196d454941c45d1b3a323f1433bd6"},
		{"OP_RETURN", "6a0b68656c6c6f20776f726c64"},
		{"bare public key", "2102" + "79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798" + "ac"},
		{"bare 1-of-1 multisig", "512102" + "79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798" + "51ae"},
		{"witness v0 with 19-byte program", "0013751e76e8199196d454941c45d1b3a323f1433b"},
		{"witness v2", "5210751e76e8199196d454941c45d1b3a323"},
		{"P2WPKH with extra byte", "0014751e76e8199196d454941c45d1b3a323f1433bd600"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			script, err := hex.DecodeString(c.script)
			require.NoError(t, err)
			address, err := bitcoin.OutputScriptToAddress(script, &chaincfg.MainNetParams)
			require.ErrorIs(t, err, blockchain.BtcAddressNotSupportedError)
			assert.Empty(t, address)
		})
	}
}
