package quote

import (
	"context"
	"time"

	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/liquidity_provider"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/utils"
)

const (
	AcceptedPegoutQuoteEventId  entities.EventId = "AcceptedPegoutQuote"
	ClaimedPegoutQuoteEventId   entities.EventId = "ClaimedPegoutQuote"
	PegoutBtcSentEventId        entities.EventId = "PegoutBtcSent"
	PegoutQuoteCompletedEventId entities.EventId = "PegoutQuoteCompleted"
)

type PegoutState string

const (
	PegoutStateWaitingForDeposit              PegoutState = "WaitingForDeposit"
	PegoutStateTimeForDepositElapsed          PegoutState = "TimeForDepositElapsed"
	PegoutStateSendPegoutSucceeded            PegoutState = "SendPegoutSucceeded"
	PegoutStateSendPegoutFailed               PegoutState = "SendPegoutFailed"
	PegoutStateRefundPegOutSucceeded          PegoutState = "RefundPegOutSucceeded"
	PegoutStateRefundPegOutFailed             PegoutState = "RefundPegOutFailed"
	PegoutStateWaitingForDepositConfirmations PegoutState = "WaitingForDepositConfirmations"
	PegoutStateBridgeTxSucceeded              PegoutState = "BridgeTxSucceeded"
	PegoutStateBridgeTxFailed                 PegoutState = "BridgeTxFailed"
	PegoutStateBtcReleased                    PegoutState = "BtcReleased"
	PegoutStateClaimed                        PegoutState = "Claimed"
	PegoutStateClaimPending                   PegoutState = "ClaimPending"
)

type PegoutQuoteRepository interface {
	InsertQuote(ctx context.Context, quote CreatedPegoutQuote) error
	GetPegoutCreationData(ctx context.Context, hash string) PegoutCreationData
	GetQuote(ctx context.Context, hash string) (*PegoutQuote, error)
	GetQuotesByHashesAndDate(ctx context.Context, hashes []string, startDate, endDate time.Time) ([]PegoutQuote, error)
	GetRetainedQuote(ctx context.Context, hash string) (*RetainedPegoutQuote, error)
	InsertRetainedQuote(ctx context.Context, quote RetainedPegoutQuote) error
	ListPegoutDepositsByAddress(ctx context.Context, address string) ([]PegoutDeposit, error)
	UpdateRetainedQuote(ctx context.Context, quote RetainedPegoutQuote) error
	UpdateRetainedQuotes(ctx context.Context, quotes []RetainedPegoutQuote) error
	GetRetainedQuoteByState(ctx context.Context, states ...PegoutState) ([]RetainedPegoutQuote, error)
	GetQuotesByState(ctx context.Context, states ...PegoutState) ([]PegoutQuote, error)
	// DeleteQuotes deletes both regular and retained quotes
	DeleteQuotes(ctx context.Context, quotes []string) (uint, error)
	UpsertPegoutDeposit(ctx context.Context, deposit PegoutDeposit) error
	UpsertPegoutDeposits(ctx context.Context, deposits []PegoutDeposit) error
	ListQuotesByDateRange(ctx context.Context, startDate, endDate time.Time, page, perPage int) ([]PegoutQuoteWithRetained, int, error)
	GetRetainedQuotesForAddress(ctx context.Context, address string, states ...PegoutState) ([]RetainedPegoutQuote, error)
	GetRetainedQuotesInBatch(ctx context.Context, batch rootstock.BatchPegOut) ([]RetainedPegoutQuote, error)
	GetQuotesWithRetainedByStateAndDate(ctx context.Context, states []PegoutState, startDate, endDate time.Time) ([]PegoutQuoteWithRetained, error)
}

type CreatedPegoutQuote struct {
	Hash         string
	Quote        PegoutQuote
	CreationData PegoutCreationData
}

type PegoutCreationData struct {
	FeeRate       *utils.BigFloat `json:"feeRate" bson:"fee_rate" validate:"required"`
	FeePercentage *utils.BigFloat `json:"feePercentage" bson:"fee_percentage" validate:"required"`
	GasPrice      *entities.Wei   `json:"gasPrice" bson:"gas_price" validate:"required"`
	FixedFee      *entities.Wei   `json:"fixedFee" bson:"fixed_fee" validate:"required"`
}

func PegoutCreationDataZeroValue() PegoutCreationData {
	return PegoutCreationData{
		FeeRate:       utils.NewBigFloat64(0),
		FeePercentage: utils.NewBigFloat64(0),
		GasPrice:      entities.NewWei(0),
		FixedFee:      entities.NewWei(0),
	}
}

type PegoutQuote struct {
	LbcAddress            string        `json:"lbcAddress" bson:"lbc_address" validate:"required"`
	LpRskAddress          string        `json:"lpRskAddress" bson:"lp_rsk_address" validate:"required"`
	BtcRefundAddress      string        `json:"btcRefundAddress" bson:"btc_refund_address" validate:"omitempty"`
	RskRefundAddress      string        `json:"rskRefundAddress" bson:"rsk_refund_address" validate:"required"`
	LpBtcAddress          string        `json:"lpBtcAddress" bson:"lp_btc_address" validate:"omitempty"`
	CallFee               *entities.Wei `json:"callFee" bson:"call_fee" validate:"required"`
	PenaltyFee            *entities.Wei `json:"penaltyFee" bson:"penalty_fee" validate:"required"`
	Nonce                 int64         `json:"nonce" bson:"nonce" validate:"required"`
	DepositAddress        string        `json:"depositAddress" bson:"deposit_address" validate:"required"`
	Value                 *entities.Wei `json:"value" bson:"value" validate:"required"`
	AgreementTimestamp    uint32        `json:"agreementTimestamp" bson:"agreement_timestamp" validate:"required"`
	DepositDateLimit      uint32        `json:"depositDateLimit" bson:"deposit_date_limit" validate:"required"`
	DepositConfirmations  uint16        `json:"depositConfirmations" bson:"deposit_confirmations" validate:"omitempty"`
	TransferConfirmations uint16        `json:"transferConfirmations" bson:"transfer_confirmations" validate:"required"`
	TransferTime          uint32        `json:"transferTime" bson:"transfer_time" validate:"required"`
	ExpireDate            uint32        `json:"expireDate" bson:"expire_date" validate:"required"`
	ExpireBlock           uint32        `json:"expireBlocks" bson:"expire_blocks" validate:"required"`
	GasFee                *entities.Wei `json:"gasFee" bson:"gas_fee" validate:"required"`
	ChainId               uint64        `json:"chainId" bson:"chain_id" validate:"required"`
}

func (quote *PegoutQuote) ExpireTime() time.Time {
	return time.Unix(int64(quote.ExpireDate), 0)
}

func (quote *PegoutQuote) IsExpired() bool {
	return time.Now().After(quote.ExpireTime())
}

// RefundConfirmations returns the Bitcoin confirmations the LP's payment needs before the LPS tries
// the refund. The contract accepts the refund when the payment has TransferConfirmations, which the
// configuration can set to 0. But the refund also needs a Merkle proof that the payment is in a
// block, and that proof exists only from the 1st confirmation. So the result is at least 1.
func (quote *PegoutQuote) RefundConfirmations() uint64 {
	return max(uint64(quote.TransferConfirmations), 1)
}

func GetCreationBlock(pegoutConfig liquidity_provider.PegoutConfiguration, pegoutQuote PegoutQuote) uint64 {
	return utils.SafeSub(uint64(pegoutQuote.ExpireBlock), pegoutConfig.ExpireBlocks)
}

func (quote *PegoutQuote) Total() *entities.Wei {
	if quote.Value == nil {
		quote.Value = entities.NewWei(0)
	}
	if quote.CallFee == nil {
		quote.CallFee = entities.NewWei(0)
	}
	if quote.GasFee == nil {
		quote.GasFee = entities.NewWei(0)
	}
	total := new(entities.Wei)
	total.Add(total, quote.Value)
	total.Add(total, quote.CallFee)
	total.Add(total, quote.GasFee)
	return total
}

type BridgeRebalanceAllocation struct {
	TxHash   string        `bson:"tx_hash" json:"txHash"`
	GasUsed  uint64        `bson:"gas_used" json:"gasUsed"`
	GasPrice *entities.Wei `bson:"gas_price" json:"gasPrice"`
}

type RetainedPegoutQuote struct {
	QuoteHash          string        `json:"quoteHash" bson:"quote_hash" validate:"required"`
	DepositAddress     string        `json:"depositAddress" bson:"deposit_address" validate:"required"`
	Signature          string        `json:"signature" bson:"signature" validate:"required"`
	RequiredLiquidity  *entities.Wei `json:"requiredLiquidity" bson:"required_liquidity" validate:"required"`
	State              PegoutState   `json:"state" bson:"state" validate:"required"`
	UserRskTxHash      string        `json:"userRskTxHash" bson:"user_rsk_tx_hash"`
	LpBtcTxHash        string        `json:"lpBtcTxHash" bson:"lp_btc_tx_hash"`
	RefundPegoutTxHash string        `json:"refundPegoutTxHash" bson:"refund_pegout_tx_hash"`
	// Deprecated: superseded by BridgeRebalances; kept for backwards compatibility with existing records.
	BridgeRefundTxHash string `json:"BridgeRefundTxHash" bson:"bridge_refund_tx_hash"`
	// Deprecated: superseded by BridgeRebalances; kept for backwards compatibility with existing records.
	BridgeRefundGasUsed uint64 `json:"bridgeRefundGasUsed" bson:"bridge_refund_gas_used"`
	// Deprecated: superseded by BridgeRebalances; kept for backwards compatibility with existing records.
	BridgeRefundGasPrice *entities.Wei `json:"bridgeRefundGasPrice" bson:"bridge_refund_gas_price"`
	// RemainingToRefund tracks how much of the quote's total value (Value + CallFee + GasFee) still needs
	// to be covered by bridge refund transactions. It is initialized to quote.Total() when the quote is
	// accepted and decremented as each bridge refund transaction covers a portion of the amount. When it
	// reaches zero the quote transitions to PegoutStateBridgeTxSucceeded. A nil value is treated as
	// quote.Total() for backwards compatibility with records created before this field was introduced.
	RemainingToRefund    *entities.Wei               `json:"remainingToRefund" bson:"remaining_to_refund"`
	BridgeRebalances     []BridgeRebalanceAllocation `json:"bridgeRebalances" bson:"bridge_rebalances"`
	RefundPegoutGasUsed  uint64                      `json:"refundPegoutGasUsed" bson:"refund_pegout_gas_used"`
	RefundPegoutGasPrice *entities.Wei               `json:"refundPegoutGasPrice" bson:"refund_pegout_gas_price"`
	SendPegoutBtcFee     *entities.Wei               `json:"sendPegoutBtcFee" bson:"send_pegout_btc_fee"`
	BtcReleaseTxHash     string                      `json:"btcReleaseTxHash" bson:"btc_release_tx_hash"`
	OwnerAccountAddress  string                      `json:"ownerAccountAddress" bson:"owner_account_address"`
}

// FillZeroValues ensures that gas-related Wei fields have zero values instead of nil
// for older database records that don't have these fields populated.
func (quote *RetainedPegoutQuote) FillZeroValues() {
	if quote.BridgeRefundGasPrice == nil {
		quote.BridgeRefundGasPrice = entities.NewWei(0)
	}
	if quote.RefundPegoutGasPrice == nil {
		quote.RefundPegoutGasPrice = entities.NewWei(0)
	}
	if quote.SendPegoutBtcFee == nil {
		quote.SendPegoutBtcFee = entities.NewWei(0)
	}
}

type WatchedPegoutQuote struct {
	PegoutQuote   PegoutQuote
	RetainedQuote RetainedPegoutQuote
	CreationData  PegoutCreationData
}

func NewWatchedPegoutQuote(pegoutQuote PegoutQuote, retainedQuote RetainedPegoutQuote, creationData PegoutCreationData) WatchedPegoutQuote {
	return WatchedPegoutQuote{PegoutQuote: pegoutQuote, RetainedQuote: retainedQuote, CreationData: creationData}
}

func (wq WatchedPegoutQuote) Remaining() *entities.Wei {
	if wq.RetainedQuote.RemainingToRefund != nil {
		return wq.RetainedQuote.RemainingToRefund.Copy()
	}
	return wq.PegoutQuote.Total()
}

type AcceptedPegoutQuoteEvent struct {
	entities.Event
	Quote         PegoutQuote
	RetainedQuote RetainedPegoutQuote
	CreationData  PegoutCreationData
}

type ClaimedPegoutQuoteEvent struct {
	entities.Event
	Quote         PegoutQuote
	RetainedQuote RetainedPegoutQuote
}

type PegoutDeposit struct {
	TxHash      string        `json:"txHash" bson:"tx_hash"`
	QuoteHash   string        `json:"quoteHash" bson:"quote_hash"`
	Amount      *entities.Wei `json:"amount" bson:"amount"`
	Timestamp   time.Time     `json:"timestamp" bson:"timestamp"`
	BlockNumber uint64        `json:"blockNumber" bson:"block_number"`
	From        string        `json:"from" bson:"from"`
}

func (deposit *PegoutDeposit) IsValidForQuote(quote PegoutQuote) bool {
	enoughAmount := deposit.Amount.Cmp(quote.Total()) >= 0
	nonExpiredInTime := deposit.Timestamp.Before(quote.ExpireTime())
	nonExpiredInBlocks := deposit.BlockNumber <= uint64(quote.ExpireBlock)
	return enoughAmount && nonExpiredInTime && nonExpiredInBlocks
}

type PegoutQuoteCompletedEvent struct {
	entities.Event
	RetainedQuote RetainedPegoutQuote
	Error         error
}

type PegoutBtcSentToUserEvent struct {
	entities.Event
	PegoutQuote   PegoutQuote
	RetainedQuote RetainedPegoutQuote
	CreationData  PegoutCreationData
	Error         error
}

type PegoutQuoteWithRetained struct {
	Quote         PegoutQuote
	RetainedQuote RetainedPegoutQuote
}

// SetDeprecatedRefundFields backfills the legacy BridgeRefundTx* fields from the first entry
// in BridgeRebalances for backwards compatibility. It is a no-op when BridgeRebalances is empty
// or the field is already set.
func (r *RetainedPegoutQuote) SetDeprecatedRefundFields() {
	if len(r.BridgeRebalances) == 0 || r.BridgeRefundTxHash != "" {
		return
	}
	first := r.BridgeRebalances[0]
	r.BridgeRefundTxHash = first.TxHash
	r.BridgeRefundGasUsed = first.GasUsed
	r.BridgeRefundGasPrice = first.GasPrice
}

// AppendRebalanceAllocation records a bridge rebalance transaction against this retained quote.
// A zero txHash is ignored (no-op).
func (r *RetainedPegoutQuote) AppendRebalanceAllocation(txHash string, gasUsed uint64, gasPrice *entities.Wei) {
	if txHash == "" {
		return
	}
	r.BridgeRebalances = append(r.BridgeRebalances, BridgeRebalanceAllocation{
		TxHash:   txHash,
		GasUsed:  gasUsed,
		GasPrice: gasPrice,
	})
}
