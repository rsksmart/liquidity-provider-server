package bitcoin

import (
	"sync"

	"github.com/btcsuite/btcd/btcjson"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/rsksmart/liquidity-provider-server/internal/adapters/dataproviders/bitcoin/btcclient"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
)

const walletSendCategory = "send"

type paymentKey struct {
	address  string
	satoshis btcutil.Amount
}

// paymentIndex keeps the txids of the payments the wallet sent, by destination and amount. The first
// refresh reads the whole wallet history and later ones read only what is new, so a lookup does not
// get slower as the wallet gets older. It only grows: a sent transaction never changes, and a payment
// that conflicts with a mined transaction still counts as sent.
type paymentIndex struct {
	mutex         sync.Mutex
	lastBlockHash *chainhash.Hash
	txids         map[paymentKey]map[string]struct{}
}

// refresh moves lastBlockHash only after it read the whole response, so a failed call is read again
// from the same block. Unconfirmed payments come back on every call until mined; the set keeps one copy.
func (index *paymentIndex) refresh(client btcclient.RpcWallet) error {
	result, err := client.ListSinceBlock(index.lastBlockHash)
	if err != nil {
		return err
	}
	lastBlockHash, err := chainhash.NewHashFromStr(result.LastBlock)
	if err != nil {
		return err
	}
	if index.txids == nil {
		index.txids = make(map[paymentKey]map[string]struct{})
	}
	for _, entry := range result.Transactions {
		if entry.Category == walletSendCategory && entry.Address != "" {
			if err = index.add(entry); err != nil {
				return err
			}
		}
	}
	index.lastBlockHash = lastBlockHash
	return nil
}

func (index *paymentIndex) add(entry btcjson.ListTransactionsResult) error {
	amount, err := sentAmount(entry.Amount)
	if err != nil {
		return err
	}
	key := paymentKey{address: entry.Address, satoshis: amount}
	if index.txids[key] == nil {
		index.txids[key] = make(map[string]struct{})
	}
	index.txids[key][entry.TxID] = struct{}{}
	return nil
}

// sentAmount reads an amount that left the wallet. bitcoind reports it in BTC with a minus sign:
// a fee of -0.0001 means the wallet paid 0.0001 BTC.
func sentAmount(btc float64) (btcutil.Amount, error) {
	return btcutil.NewAmount(-btc)
}

// paymentAmount is the amount a payment of value sends, so the index finds the payment by the same number.
func paymentAmount(value *entities.Wei) btcutil.Amount {
	satoshis, _ := value.ToSatoshi().Float64()
	return btcutil.Amount(satoshis)
}
