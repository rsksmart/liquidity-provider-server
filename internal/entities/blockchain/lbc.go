package blockchain

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"

	"github.com/rsksmart/liquidity-provider-server/internal/entities/penalization"

	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/liquidity_provider"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/quote"
)

type RefundPegoutParams struct {
	QuoteHash          [32]byte
	BtcRawTx           []byte
	BtcBlockHeaderHash [32]byte
	MerkleBranchPath   *big.Int
	MerkleBranchHashes [][32]byte
}

func (params RefundPegoutParams) String() string {
	return fmt.Sprintf(
		"RefundPegoutParams { QuoteHash: %s, BtcRawTx: %s, "+
			"BtcBlockHeaderHash: %s, MerkleBranchPath: %v, MerkleBranchHashes: %v }",
		hex.EncodeToString(params.QuoteHash[:]),
		hex.EncodeToString(params.BtcRawTx),
		hex.EncodeToString(params.BtcBlockHeaderHash[:]),
		params.MerkleBranchPath,
		params.MerkleBranchHashes,
	)
}

var (
	PegInAlreadyProcessedError     = errors.New("pegin already processed")
	PegInBelowMinimumError         = errors.New("pegin amount below the minimum")
	DepositBelowBridgeMinimumError = errors.New("deposit below the bridge minimum")
	InsufficientConfirmationsError = errors.New("deposit without enough confirmations")
	UnableToGetConfirmationsError  = errors.New("bridge unable to get the deposit confirmations")
	IncorrectFrontingError         = errors.New("fronted value does not match the contract")
	GasFeeTooHighError             = errors.New("gas fee above the amount left after the fee")
	InvalidOpReturnError           = errors.New("deposit OP_RETURN is not a valid contract call")
	CallGasOutOfRangeError         = errors.New("deposit contract call gas out of range")
	InsufficientCallGasError       = errors.New("not enough gas left for the contract call")
	BridgeRejectedPegInError       = errors.New("bridge rejected the pegin")
	PegInRequestNotFoundError      = errors.New("pegin request event not found")
)

type RequestPegInParams struct {
	RskAddress         string
	BtcRawTx           []byte
	BtcBlockHeaderHash [32]byte
	MerkleBranchPath   *big.Int
	MerkleBranchHashes [][32]byte
}

type PegInRequestedEvent struct {
	PegInID     string
	Claimer     string
	RskAddress  string
	Amount      *entities.Wei
	NetToUser   *entities.Wei
	CallSuccess bool
	Destination string
	GasFee      *entities.Wei
}

type ResolvePegInParams struct {
	RskAddress        string
	BtcRawTx          []byte
	PartialMerkleTree []byte
	BlockHeight       *big.Int
}

type PegInResolvedEvent struct {
	TxHash        string
	PegInID       string
	Claimer       string
	Registrant    string
	Released      *entities.Wei
	ClaimerPayout *entities.Wei
	RegistrantFee *entities.Wei
	UserPayout    *entities.Wei
}

type PegInClaimRecord struct {
	Claimer       string
	Success       bool
	FrontedAmount *entities.Wei
	FeeAtClaim    *entities.Wei
	GasFeeAtClaim *entities.Wei
	RequestBlock  uint64
}

type ProviderRegistrationParams struct {
	Name       string                          `validate:"required"`
	ApiBaseUrl string                          `validate:"required"`
	Status     bool                            `validate:"required"`
	Type       liquidity_provider.ProviderType `validate:"oneof=0 1 2"`
}

func NewProviderRegistrationParams(
	name string,
	apiBaseUrl string,
	status bool,
	providerType liquidity_provider.ProviderType,
) ProviderRegistrationParams {
	return ProviderRegistrationParams{
		Name:       name,
		ApiBaseUrl: apiBaseUrl,
		Status:     status,
		Type:       providerType,
	}
}

type PauseStatus struct {
	IsPaused bool
	Reason   string
	Since    uint64
}

type RegistrationState uint8

const (
	RegistrationStateNone      RegistrationState = 0
	RegistrationStatePending   RegistrationState = 1
	RegistrationStateApproved  RegistrationState = 2
	RegistrationStateRejected  RegistrationState = 3
	RegistrationStateWithdrawn RegistrationState = 4
)

func (s RegistrationState) AllowsRegistration() bool {
	switch s {
	case RegistrationStateNone, RegistrationStateRejected, RegistrationStateWithdrawn:
		return true
	default:
		return false
	}
}

type Pausable interface {
	GetAddress() string
	PausedStatus() (PauseStatus, error)
}

type PeginContract interface {
	Pausable
	GetAddress() string
	GetBalance(address string) (*entities.Wei, error)
	Withdraw(amount *entities.Wei) error
	RequiredPegInFronting(txConfig TransactionConfig, params RequestPegInParams) (*entities.Wei, error)
	EstimateRequestPegInGas(txConfig TransactionConfig, params RequestPegInParams) (uint64, error)
	RequestPegIn(txConfig TransactionConfig, params RequestPegInParams) (TransactionReceipt, error)
	PegInRequestedEvent(receipt TransactionReceipt) (PegInRequestedEvent, error)
	SimulateResolvePegIn(params ResolvePegInParams) error
	ResolvePegIn(params ResolvePegInParams) (TransactionReceipt, error)
	PegInResolvedEvent(receipt TransactionReceipt) (PegInResolvedEvent, error)
	GetPegInResolvedEvents(ctx context.Context, pegInID string, fromBlock, toBlock uint64) ([]PegInResolvedEvent, error)
	GetPegInClaim(pegInID string) (PegInClaimRecord, error)
	GetPegInRequestTxHash(ctx context.Context, pegInID, claimer string, block uint64) (string, error)
}

type PegoutContract interface {
	Pausable
	GetAddress() string
	HashPegoutQuote(pegoutQuote quote.PegoutQuote) (string, error)
	HashPegoutQuoteEIP712(pegoutQuote quote.PegoutQuote) ([32]byte, error)
	RefundUserPegOut(quoteHash string) (string, error)
	IsPegOutQuoteCompleted(quoteHash string) (bool, error)
	GetDepositEvents(ctx context.Context, fromBlock uint64, toBlock *uint64) ([]quote.PegoutDeposit, error)
	RefundPegout(txConfig TransactionConfig, params RefundPegoutParams) (TransactionReceipt, error)
	ValidatePegout(quoteHash string, btcTx []byte) error
}

type DiscoveryContract interface {
	Pausable
	GetAddress() string
	SetProviderStatus(id uint64, newStatus bool) error
	UpdateProvider(name, url string) (string, error)
	RegisterProvider(txConfig TransactionConfig, params ProviderRegistrationParams) (int64, error)
	GetProviders() ([]liquidity_provider.RegisteredLiquidityProvider, error)
	GetProvider(address string) (liquidity_provider.RegisteredLiquidityProvider, error)
	IsOperational(providerType liquidity_provider.ProviderType, address string) (bool, error)
	GetRegistrationState(address string) (RegistrationState, error)
	WatchRegistrationApproval(ctx context.Context, address string) (RegistrationState, error)
}

type CollateralManagementContract interface {
	Pausable
	GetAddress() string
	GetPenalizedEvents(ctx context.Context, fromBlock uint64, toBlock *uint64) ([]penalization.PenalizedEvent, error)
	ProviderResign() error
	WithdrawCollateral() error
	AddCollateral(amount *entities.Wei) error
	AddPegoutCollateral(amount *entities.Wei) error
	GetCollateral(address string) (*entities.Wei, error)
	GetPegoutCollateral(address string) (*entities.Wei, error)
	GetMinimumCollateral() (*entities.Wei, error)
}
