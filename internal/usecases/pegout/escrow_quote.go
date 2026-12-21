package pegout

import (
	"encoding/hex"

	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/quote"
)

type escrowQuote struct {
	pegoutQuote quote.PegoutQuote
	destination string
}

// Only the wallet gets the address. The quote keeps the script, because the contract hashes the script it stored.
func destinationAddress(btc blockchain.BitcoinNetwork, depositScript string) (string, error) {
	script, err := hex.DecodeString(depositScript)
	if err != nil {
		return "", err
	}
	return btc.OutputScriptToAddress(script)
}
