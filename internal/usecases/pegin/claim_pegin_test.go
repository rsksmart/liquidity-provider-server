package pegin_test

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rsksmart/liquidity-provider-server/internal/entities"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/blockchain"
	"github.com/rsksmart/liquidity-provider-server/internal/entities/rootstock"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases"
	"github.com/rsksmart/liquidity-provider-server/internal/usecases/pegin"
	"github.com/rsksmart/liquidity-provider-server/test"
	"github.com/rsksmart/liquidity-provider-server/test/mocks"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	claimRskAddress            = "0x79568c2989232dCa1840087D73d403602364c0D4"
	claimBtcAddress            = "2N4bCrVMPu6ixHvxRS7qXcpRkdFh6WW4wEz"
	claimDepositTxID           = "9c2d9d5ab8b7e3fe1c2f2e70ad0d77f0e3c5a3e8f1b7a4e6d2c0f9e8b7a6c5d4"
	claimPegInID               = "3f32e6864ca536da70ae7ada3a0cb9c2a11b97c8a0ef9458d0f2eee6756ff8f0"
	claimTxHash                = "0x7a3c5e8f9b1d2a4c6e8f0a2b4c6d8e0f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1d"
	claimClaimer               = "0x9D93929A9099be4355fC2389FbF253982F9dF47c"
	claimProviderAddress       = "0x9d93929a9099be4355fc2389fbf253982f9df47c"
	claimOtherProvider         = "0x4f2F3A7C2bE3b0e9F8a1D6c3B5e7A9d1C3e5F7a9"
	claimRequestBlock          = uint64(4321)
	claimMiningWait            = 5 * time.Minute
	claimGasLimit              = uint64(300000)
	claimRequiredConfirmations = uint64(6)
)

var (
	claimRawTx        = []byte{0x02, 0x00, 0x00, 0x00, 0x01, 0x7f}
	claimBlockHash    = [32]byte{0x11, 0x22}
	claimMerkleBranch = blockchain.MerkleBranch{Hashes: [][32]byte{{0x33}, {0x44}}, Path: big.NewInt(5)}
)

func mustWei(t *testing.T, value string) *entities.Wei {
	t.Helper()
	parsed, ok := new(big.Int).SetString(value, 10)
	require.True(t, ok)
	return entities.NewBigWei(parsed)
}

func claimDepositAmount() *entities.Wei { return entities.NewUWei(5000000000000000000) }

func claimFee() *entities.Wei { return entities.NewWei(51000000000000000) }

func claimGasFee() *entities.Wei { return entities.NewWei(100000000000000) }

func claimValue() *entities.Wei { return entities.NewUWei(4948900000000000000) }

func claimGasPrice() *entities.Wei { return entities.NewWei(60000000) }

func claimMinimumGasPrice() *entities.Wei { return entities.NewWei(55000000) }

func claimProbeValue() *entities.Wei { return entities.NewUWei(4949000000000000000) }

func claimRequiredBalance() *entities.Wei { return entities.NewUWei(4948918000000000000) }

func claimConfiguration() blockchain.PegInConfiguration {
	return blockchain.PegInConfiguration{
		FixedFee:      entities.NewWei(1000000000000000),
		PercentageFee: 100,
		MinAmount:     entities.NewWei(5000000000000000),
		MaxAmount:     entities.NewBigWei(new(big.Int).Mul(big.NewInt(100), big.NewInt(1000000000000000000))),
		RegistrantFee: entities.NewWei(100000000000000),
		ConfirmationTiers: []blockchain.ConfirmationTier{
			{MaxAmount: entities.NewUWei(10000000000000000000), Confirmations: claimRequiredConfirmations},
		},
		MaxCallGas:              500000,
		MaxGasPriceAboveBaseFee: 2000,
	}
}

func claimParams() blockchain.RequestPegInParams {
	return blockchain.RequestPegInParams{
		RskAddress:         claimRskAddress,
		BtcRawTx:           claimRawTx,
		BtcBlockHeaderHash: claimBlockHash,
		MerkleBranchPath:   claimMerkleBranch.Path,
		MerkleBranchHashes: claimMerkleBranch.Hashes,
	}
}

func claimReceipt() blockchain.TransactionReceipt {
	return blockchain.TransactionReceipt{TransactionHash: claimTxHash, BlockNumber: 123}
}

func claimEvent(callSuccess bool, eventPegInID string) blockchain.PegInRequestedEvent {
	return blockchain.PegInRequestedEvent{
		PegInID:     eventPegInID,
		Claimer:     claimClaimer,
		RskAddress:  claimRskAddress,
		Amount:      claimDepositAmount(),
		NetToUser:   claimValue(),
		CallSuccess: callSuccess,
		Destination: claimRskAddress,
		GasFee:      claimGasFee(),
	}
}

func expectedClaim(state rootstock.PegInClaimState, stored rootstock.PegInClaim) rootstock.PegInClaim {
	return rootstock.PegInClaim{
		RskAddress:  claimRskAddress,
		DepositTxID: claimDepositTxID,
		BtcAddress:  claimBtcAddress,
		PegInID:     claimPegInID,
		State:       state,
		Amount:      claimDepositAmount(),
		Fee:         claimFee(),
		GasFee:      claimGasFee(),
		Value:       claimValue(),
		CreatedAt:   stored.CreatedAt,
		UpdatedAt:   stored.UpdatedAt,
	}
}

type claimPegInFixtures struct {
	claims         *mocks.PegInClaimRepositoryMock
	pegIn          *mocks.PeginContractMock
	configurations *mocks.FlyoverConfigurationsContractMock
	pauseRegistry  *mocks.PauseRegistryContractMock
	btcRpc         *mocks.BtcRpcMock
	rskRpc         *mocks.RootstockRpcServerMock
	wallet         *mocks.RskSignerWalletMock
	provider       *mocks.ProviderMock
	bridge         *mocks.BridgeMock
	liquidityMutex *sync.Mutex
	walletMutex    *sync.Mutex
	useCase        *pegin.ClaimPegInUseCase
}

func newClaimPegInFixtures() *claimPegInFixtures {
	return newClaimPegInFixturesWithRetryInterval(time.Hour)
}

func newClaimPegInFixturesWithRetryInterval(recheckInterval time.Duration) *claimPegInFixtures {
	f := &claimPegInFixtures{
		claims:         &mocks.PegInClaimRepositoryMock{},
		pegIn:          &mocks.PeginContractMock{},
		configurations: &mocks.FlyoverConfigurationsContractMock{},
		pauseRegistry:  &mocks.PauseRegistryContractMock{},
		btcRpc:         &mocks.BtcRpcMock{},
		rskRpc:         &mocks.RootstockRpcServerMock{},
		wallet:         &mocks.RskSignerWalletMock{},
		provider:       &mocks.ProviderMock{},
		bridge:         &mocks.BridgeMock{},
		liquidityMutex: &sync.Mutex{},
		walletMutex:    &sync.Mutex{},
	}
	f.useCase = pegin.NewClaimPegInUseCase(
		f.claims,
		blockchain.RskContracts{PegIn: f.pegIn, FlyoverConfigurations: f.configurations, PauseRegistry: f.pauseRegistry, Bridge: f.bridge},
		blockchain.Rpc{Btc: f.btcRpc, Rsk: f.rskRpc},
		f.wallet,
		crypto.Keccak256,
		f.liquidityMutex,
		f.walletMutex,
		recheckInterval,
		f.provider,
		claimMiningWait,
	)
	return f
}

func (f *claimPegInFixtures) run() error {
	return f.runFor(claimRskAddress, claimDepositTxID)
}

func (f *claimPegInFixtures) runFor(rskAddress, depositTxID string) error {
	return f.runWithContext(context.Background(), rskAddress, depositTxID)
}

func (f *claimPegInFixtures) runWithContext(ctx context.Context, rskAddress, depositTxID string) error {
	watch := rootstock.PegInWatch{RskAddress: rskAddress, BtcAddress: claimBtcAddress, State: rootstock.PegInWatchImported}
	return f.useCase.Run(ctx, watch, depositTxID)
}

func (f *claimPegInFixtures) assertExpectations(t *testing.T) {
	f.claims.AssertExpectations(t)
	f.pegIn.AssertExpectations(t)
	f.configurations.AssertExpectations(t)
	f.pauseRegistry.AssertExpectations(t)
	f.btcRpc.AssertExpectations(t)
	f.rskRpc.AssertExpectations(t)
	f.wallet.AssertExpectations(t)
	f.provider.AssertExpectations(t)
	f.bridge.AssertExpectations(t)
}

func (f *claimPegInFixtures) expectNoStoredClaim() {
	f.claims.EXPECT().Get(mock.Anything, claimRskAddress, claimDepositTxID).Return(nil, nil).Once()
}

func (f *claimPegInFixtures) expectDepositInfo(amount *entities.Wei, confirmations uint64) {
	f.btcRpc.On("GetTransactionInfo", claimDepositTxID).Return(blockchain.BitcoinTransactionInformation{
		Hash:          claimDepositTxID,
		Confirmations: confirmations,
		Outputs: map[string][]*entities.Wei{
			claimBtcAddress:                       {amount, entities.NewWei(7)},
			"2NEbgUn5XcHwUnVVQUZ2hzVYvLzfqPcBdAG": {entities.NewWei(9)},
		},
	}, nil).Once()
}

func (f *claimPegInFixtures) expectConfirmationTier(amount *entities.Wei) {
	f.configurations.EXPECT().GetRequiredPegInBtcConfirmations(amount).Return(claimRequiredConfirmations, nil).Once()
}

func (f *claimPegInFixtures) expectConfirmedDeposit(amount *entities.Wei) {
	f.expectNoStoredClaim()
	f.expectDepositInfo(amount, claimRequiredConfirmations)
	f.expectConfirmationTier(amount)
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
	f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(claimRawTx, nil).Once()
}

func (f *claimPegInFixtures) expectSpvProof() {
	f.btcRpc.On("GetTransactionBlockInfo", claimDepositTxID).
		Return(blockchain.BitcoinBlockInformation{Hash: claimBlockHash, Height: big.NewInt(800)}, nil).Once()
	f.btcRpc.On("BuildMerkleBranch", claimDepositTxID).Return(claimMerkleBranch, nil).Once()
}

func (f *claimPegInFixtures) expectGasPrice() {
	f.rskRpc.EXPECT().GasPrice(mock.Anything).Return(claimGasPrice(), nil).Once()
	f.rskRpc.EXPECT().MinimumGasPrice(mock.Anything).Return(claimMinimumGasPrice(), nil).Once()
}

func (f *claimPegInFixtures) expectPreparedClaim() {
	f.expectConfirmedDeposit(claimDepositAmount())
	f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
	f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimFee(), nil).Once()
	f.expectSpvProof()
	f.expectGasPrice()
}

func (f *claimPegInFixtures) expectFrontingFor(probe, fronting *entities.Wei, err error) {
	f.pegIn.EXPECT().RequiredPegInFronting(blockchain.NewTransactionConfig(probe, 0, claimGasPrice()), claimParams()).
		Return(fronting, err).Once()
}

func (f *claimPegInFixtures) expectFronting(fronting *entities.Wei, err error) {
	f.expectFrontingFor(claimProbeValue(), fronting, err)
}

func (f *claimPegInFixtures) expectFunding(value, balance *entities.Wei) {
	f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(value, 0, claimGasPrice()), claimParams()).
		Return(claimGasLimit, nil).Once()
	f.wallet.EXPECT().GetBalance(mock.Anything).Return(balance, nil).Once()
}

func (f *claimPegInFixtures) expectRepricing(value, balance *entities.Wei) {
	f.expectGasPrice()
	f.expectFrontingFor(value, value, nil)
	f.expectFunding(value, balance)
}

func (f *claimPegInFixtures) expectAdd(err error) *rootstock.PegInClaim {
	added := &rootstock.PegInClaim{}
	f.claims.EXPECT().Add(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, claim rootstock.PegInClaim) error {
			*added = claim
			return err
		}).Once()
	return added
}

func (f *claimPegInFixtures) expectUpdate(err error) *rootstock.PegInClaim {
	updated := &rootstock.PegInClaim{}
	f.claims.EXPECT().Update(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, claim rootstock.PegInClaim) error {
			*updated = claim
			return err
		}).Once()
	return updated
}

func (f *claimPegInFixtures) expectSend(receipt blockchain.TransactionReceipt, err error) {
	f.pegIn.EXPECT().RequestPegIn(blockchain.NewTransactionConfig(claimValue(), claimGasLimit, claimGasPrice()), claimParams()).
		Return(receipt, err).Once()
}

func (f *claimPegInFixtures) expectEvent(event blockchain.PegInRequestedEvent, err error) {
	f.pegIn.EXPECT().PegInRequestedEvent(claimReceipt()).Return(event, err).Once()
}

func claimRecord(claimer string, requestBlock uint64) blockchain.PegInClaimRecord {
	return blockchain.PegInClaimRecord{
		Claimer:       claimer,
		Success:       true,
		FrontedAmount: claimValue(),
		FeeAtClaim:    claimFee(),
		GasFeeAtClaim: claimGasFee(),
		RequestBlock:  requestBlock,
	}
}

func unclaimedRecord() blockchain.PegInClaimRecord {
	return blockchain.PegInClaimRecord{
		FrontedAmount: entities.NewWei(0),
		FeeAtClaim:    entities.NewWei(0),
		GasFeeAtClaim: entities.NewWei(0),
	}
}

func (f *claimPegInFixtures) expectClaimRecord(record blockchain.PegInClaimRecord, err error) {
	f.pegIn.EXPECT().GetPegInClaim(claimPegInID).Return(record, err).Once()
}

func (f *claimPegInFixtures) expectProviderAddress() {
	f.provider.On("RskAddress").Return(claimProviderAddress).Once()
}

func (f *claimPegInFixtures) expectSubmittedClaim() (added *rootstock.PegInClaim) {
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), nil)
	f.expectFunding(claimValue(), claimRequiredBalance())
	f.expectRepricing(claimValue(), claimRequiredBalance())
	return f.expectAdd(nil)
}

func (f *claimPegInFixtures) expectShortWallet(walletBalance, contractBalance *entities.Wei) {
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), nil)
	f.expectFunding(claimValue(), walletBalance)
	f.provider.On("RskAddress").Return(claimProviderAddress).Once()
	f.pegIn.EXPECT().GetBalance(claimProviderAddress).Return(contractBalance, nil).Once()
}

func TestClaimPegInUseCase_Run_ClaimsAConfirmedDeposit(t *testing.T) {
	f := newClaimPegInFixtures()
	added := f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	updated := f.expectUpdate(nil)
	defer test.AssertLogContains(t, pegin.LogPegInClaimed(claimRskAddress, claimDepositTxID, claimTxHash, claimPegInID))()

	require.NoError(t, f.run())

	assert.Equal(t, expectedClaim(rootstock.PegInClaimSubmitting, *added), *added)
	assert.WithinDuration(t, time.Now(), added.CreatedAt, time.Minute)
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
	claimed.TxHash = claimTxHash
	claimed.CallSuccess = true
	assert.Equal(t, claimed, *updated)
	assert.Equal(t, added.CreatedAt, updated.CreatedAt)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresClaimEventGasFee(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	event := claimEvent(true, claimPegInID)
	event.GasFee = entities.NewWei(100000000000001)
	f.expectEvent(event, nil)
	updated := f.expectUpdate(nil)

	require.NoError(t, f.run())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
	claimed.TxHash = claimTxHash
	claimed.CallSuccess = true
	claimed.GasFee = entities.NewWei(100000000000001)
	assert.Equal(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_KeepsSimulatedGasFeeWhenClaimEventIsUnreadable(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(blockchain.PegInRequestedEvent{}, assert.AnError)
	updated := f.expectUpdate(nil)

	require.NoError(t, f.run())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
	claimed.TxHash = claimTxHash
	assert.Equal(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_WarnsAndSkipsWhenGasFeeIsAboveAmount(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(nil, blockchain.GasFeeTooHighError)
	logged := test.AssertLogContains(t, "level=warning msg=\""+pegin.LogPegInClaimGasFeeTooHigh(claimRskAddress, claimDepositTxID, claimGasPrice()))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.pegIn.AssertNotCalled(t, "EstimateRequestPegInGas", mock.Anything, mock.Anything)
	f.claims.AssertNotCalled(t, "Add", mock.Anything, mock.Anything)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsWhenContractLeavesNothingToFront(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(entities.NewWei(0), nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimNothingToFront(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.pegIn.AssertNotCalled(t, "EstimateRequestPegInGas", mock.Anything, mock.Anything)
	f.claims.AssertNotCalled(t, "Add", mock.Anything, mock.Anything)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_KeepsClaimGasPriceUnderContractCap(t *testing.T) {
	cases := []struct {
		name            string
		suggested       *entities.Wei
		minimum         *entities.Wei
		maxAboveBaseFee uint64
		expected        *entities.Wei
		capped          bool
	}{
		{name: "suggested price under the cap", suggested: entities.NewWei(64680000), minimum: entities.NewWei(55000000), maxAboveBaseFee: 2000, expected: entities.NewWei(64680000)},
		{name: "suggested price above the cap", suggested: entities.NewWei(64680001), minimum: entities.NewWei(55000000), maxAboveBaseFee: 2000, expected: entities.NewWei(64680000), capped: true},
		{name: "cap without room above the block minimum", suggested: entities.NewWei(60500000), minimum: entities.NewWei(55000000), maxAboveBaseFee: 100, expected: entities.NewWei(55000000), capped: true},
		{name: "suggested price below the block minimum", suggested: entities.NewWei(54999999), minimum: entities.NewWei(55000000), maxAboveBaseFee: 2000, expected: entities.NewWei(55000000)},
		{name: "zero block minimum", suggested: entities.NewWei(60000000), minimum: entities.NewWei(0), maxAboveBaseFee: 2000, expected: entities.NewWei(0), capped: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			log.SetLevel(log.DebugLevel)
			f := newClaimPegInFixtures()
			configuration := claimConfiguration()
			configuration.MaxGasPriceAboveBaseFee = testCase.maxAboveBaseFee
			f.expectConfirmedDeposit(claimDepositAmount())
			f.configurations.EXPECT().GetPegInConfiguration().Return(configuration, nil).Once()
			f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimFee(), nil).Once()
			f.expectSpvProof()
			f.rskRpc.EXPECT().GasPrice(mock.Anything).Return(testCase.suggested, nil).Once()
			f.rskRpc.EXPECT().MinimumGasPrice(mock.Anything).Return(testCase.minimum, nil).Once()
			f.pegIn.EXPECT().RequiredPegInFronting(mock.MatchedBy(func(txConfig blockchain.TransactionConfig) bool {
				return txConfig.Value.Cmp(claimProbeValue()) == 0 && txConfig.GasPrice.Cmp(testCase.expected) == 0 && txConfig.GasLimit == nil
			}), claimParams()).Return(nil, assert.AnError).Once()
			logged := test.LogContains(t, pegin.LogPegInClaimGasPriceCapped(testCase.suggested, testCase.expected))

			require.ErrorIs(t, f.run(), assert.AnError)
			assert.Equal(t, testCase.capped, logged())
			f.assertExpectations(t)
		})
	}
}

func TestClaimPegInUseCase_Run_SendsOnlyUpToTheMaximumAndStoresTheFullDeposit(t *testing.T) {
	f := newClaimPegInFixtures()
	maxAmount := mustWei(t, "100000000000000000000")
	amount := mustWei(t, "100000000010000000000")
	fee := entities.NewUWei(1001000000000000000)
	probe := mustWei(t, "98999000000000000000")
	value := mustWei(t, "98998900000000000000")
	configuration := claimConfiguration()
	configuration.MaxAmount = maxAmount
	f.expectConfirmedDeposit(amount)
	f.configurations.EXPECT().GetPegInConfiguration().Return(configuration, nil).Once()
	f.configurations.EXPECT().CalculatePegInFee(maxAmount).Return(fee, nil).Once()
	f.expectSpvProof()
	f.expectGasPrice()
	f.expectFrontingFor(probe, value, nil)
	f.expectFunding(value, mustWei(t, "99000000000000000000"))
	f.expectRepricing(value, mustWei(t, "99000000000000000000"))
	added := f.expectAdd(nil)
	f.pegIn.EXPECT().RequestPegIn(blockchain.NewTransactionConfig(value, claimGasLimit, claimGasPrice()), claimParams()).
		Return(claimReceipt(), nil).Once()
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(nil)

	require.NoError(t, f.run())
	assert.Equal(t, rootstock.PegInClaim{
		RskAddress:  claimRskAddress,
		DepositTxID: claimDepositTxID,
		BtcAddress:  claimBtcAddress,
		PegInID:     claimPegInID,
		State:       rootstock.PegInClaimSubmitting,
		Amount:      amount,
		Fee:         fee,
		GasFee:      claimGasFee(),
		Value:       value,
		CreatedAt:   added.CreatedAt,
		UpdatedAt:   added.UpdatedAt,
	}, *added)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsADepositWithAStoredClaim(t *testing.T) {
	for _, state := range []rootstock.PegInClaimState{
		rootstock.PegInClaimSubmitting,
		rootstock.PegInClaimClaimed,
		rootstock.PegInClaimRaceLost,
	} {
		t.Run(string(state), func(t *testing.T) {
			log.SetLevel(log.DebugLevel)
			f := newClaimPegInFixtures()
			stored := rootstock.PegInClaim{RskAddress: claimRskAddress, DepositTxID: claimDepositTxID, State: state, UpdatedAt: time.Now().UTC()}
			f.claims.EXPECT().Get(mock.Anything, claimRskAddress, claimDepositTxID).Return(&stored, nil).Once()
			logged := test.AssertLogContains(t, pegin.LogPegInClaimAlreadyStored(claimRskAddress, claimDepositTxID, state))

			require.NoError(t, f.run())
			assert.True(t, logged())
			f.btcRpc.AssertNotCalled(t, "GetTransactionInfo", claimDepositTxID)
			f.claims.AssertExpectations(t)
		})
	}
}

func TestClaimPegInUseCase_Run_RetriesARetryableFailureKeepingItsCreationTime(t *testing.T) {
	f := newClaimPegInFixtures()
	firstAttempt := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	stored := rootstock.PegInClaim{
		RskAddress:  claimRskAddress,
		DepositTxID: claimDepositTxID,
		State:       rootstock.PegInClaimRetryableFailure,
		CreatedAt:   firstAttempt,
	}
	f.claims.EXPECT().Get(mock.Anything, claimRskAddress, claimDepositTxID).Return(&stored, nil).Once()
	f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations)
	f.expectConfirmationTier(claimDepositAmount())
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
	f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(claimRawTx, nil).Once()
	f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
	f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimFee(), nil).Once()
	f.expectSpvProof()
	f.expectGasPrice()
	f.expectFronting(claimValue(), nil)
	f.expectFunding(claimValue(), claimRequiredBalance())
	f.expectRepricing(claimValue(), claimRequiredBalance())
	added := f.expectAdd(nil)
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(nil)

	require.NoError(t, f.run())
	assert.Equal(t, firstAttempt, added.CreatedAt)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_WaitsForTheConfirmationTier(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectNoStoredClaim()
	f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations-1)
	f.expectConfirmationTier(claimDepositAmount())
	defer test.AssertLogContains(t, pegin.LogPegInClaimWaitingForConfirmations(
		claimRskAddress, claimDepositTxID, claimRequiredConfirmations-1, claimRequiredConfirmations,
	))()

	require.NoError(t, f.run())
	f.pauseRegistry.AssertNotCalled(t, "PauseLevel")
	f.btcRpc.AssertNotCalled(t, "GetRawTransaction", claimDepositTxID)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_FailsForADepositWithoutAnOutputToTheWatchedAddress(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectNoStoredClaim()
	f.btcRpc.On("GetTransactionInfo", claimDepositTxID).Return(blockchain.BitcoinTransactionInformation{
		Hash:          claimDepositTxID,
		Confirmations: claimRequiredConfirmations,
		Outputs:       map[string][]*entities.Wei{"2NEbgUn5XcHwUnVVQUZ2hzVYvLzfqPcBdAG": {entities.NewWei(9)}},
	}, nil).Once()

	err := f.run()
	require.ErrorIs(t, err, pegin.DepositOutputNotFoundError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.configurations.AssertNotCalled(t, "GetRequiredPegInBtcConfirmations", mock.Anything)
}

func TestClaimPegInUseCase_Run_SkipsUnderAHardPause(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectNoStoredClaim()
	f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations)
	f.expectConfirmationTier(claimDepositAmount())
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelHard, nil).Once()
	defer test.AssertLogContains(t, pegin.LogPegInClaimHardPaused(claimRskAddress, claimDepositTxID))()

	require.NoError(t, f.run())
	f.btcRpc.AssertNotCalled(t, "GetRawTransaction", claimDepositTxID)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_LetsTheDryRunDecideUnderASoftPause(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectNoStoredClaim()
	f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations)
	f.expectConfirmationTier(claimDepositAmount())
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelSoft, nil).Once()
	f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(claimRawTx, nil).Once()
	f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
	f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimFee(), nil).Once()
	f.expectSpvProof()
	f.expectGasPrice()
	f.expectFronting(claimValue(), blockchain.ContractPausedError)

	require.NoError(t, f.run())
	f.claims.AssertNotCalled(t, "Add", mock.Anything, mock.Anything)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_RejectsAnOversizedDeposit(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectNoStoredClaim()
	f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations)
	f.expectConfirmationTier(claimDepositAmount())
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
	f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(make([]byte, pegin.MaxPeginDepositTxSize+1), nil).Once()

	err := f.run()
	require.ErrorIs(t, err, pegin.DataCapExceededError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.configurations.AssertNotCalled(t, "GetPegInConfiguration")
	f.pegIn.AssertNotCalled(t, "RequiredPegInFronting", mock.Anything, mock.Anything)
	f.claims.AssertNotCalled(t, "Add", mock.Anything, mock.Anything)
}

func TestClaimPegInUseCase_Run_AcceptsADepositAtTheSizeLimit(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectNoStoredClaim()
	f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations)
	f.expectConfirmationTier(claimDepositAmount())
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
	f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(make([]byte, pegin.MaxPeginDepositTxSize), nil).Once()
	configuration := claimConfiguration()
	configuration.MinAmount = new(entities.Wei).Add(claimDepositAmount(), entities.NewWei(1))
	f.configurations.EXPECT().GetPegInConfiguration().Return(configuration, nil).Once()

	require.NoError(t, f.run())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsADepositBelowTheMinimum(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectConfirmedDeposit(claimDepositAmount())
	configuration := claimConfiguration()
	configuration.MinAmount = new(entities.Wei).Add(claimDepositAmount(), entities.NewWei(1))
	f.configurations.EXPECT().GetPegInConfiguration().Return(configuration, nil).Once()
	defer test.AssertLogContains(t, pegin.LogPegInClaimBelowMinimum(
		claimRskAddress, claimDepositTxID, claimDepositAmount(), configuration.MinAmount,
	))()

	require.NoError(t, f.run())
	f.configurations.AssertNotCalled(t, "CalculatePegInFee", mock.Anything)
	f.assertExpectations(t)
}

const claimOtherDepositTxID = "5b4a3c2d1e0f9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b"

func (f *claimPegInFixtures) expectBelowMinimumCheck() {
	f.expectConfirmedDeposit(claimDepositAmount())
	configuration := claimConfiguration()
	configuration.MinAmount = new(entities.Wei).Add(claimDepositAmount(), entities.NewWei(1))
	f.configurations.EXPECT().GetPegInConfiguration().Return(configuration, nil).Once()
}

func (f *claimPegInFixtures) expectClaimedAfterSubmission() (updated *rootstock.PegInClaim) {
	f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	return f.expectUpdate(nil)
}

func assertClaimed(t *testing.T, updated rootstock.PegInClaim) {
	claimed := expectedClaim(rootstock.PegInClaimClaimed, updated)
	claimed.TxHash = claimTxHash
	claimed.CallSuccess = true
	assert.Equal(t, claimed, updated)
}

func TestClaimPegInUseCase_Run_SkipsDepositBelowMinimumWithoutReadsUntilRetryInterval(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixturesWithRetryInterval(time.Hour)
	f.expectBelowMinimumCheck()
	require.NoError(t, f.run())

	waiting := test.AssertLogContains(t, pegin.LogPegInClaimWaitingRecheck(claimRskAddress, claimDepositTxID, time.Hour))
	require.NoError(t, f.run())
	assert.True(t, waiting())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ChecksDepositBelowMinimumAgainAfterRetryInterval(t *testing.T) {
	f := newClaimPegInFixturesWithRetryInterval(0)
	f.expectBelowMinimumCheck()
	f.expectBelowMinimumCheck()

	require.NoError(t, f.run())
	require.NoError(t, f.run())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ChecksDepositSkippedForOtherReasonAgainOnNextRun(t *testing.T) {
	f := newClaimPegInFixturesWithRetryInterval(time.Hour)
	for range 2 {
		f.expectNoStoredClaim()
		f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations-1)
		f.expectConfirmationTier(claimDepositAmount())
	}

	require.NoError(t, f.run())
	require.NoError(t, f.run())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ClaimsDepositOnceMinimumDropsBelowItsAmount(t *testing.T) {
	f := newClaimPegInFixturesWithRetryInterval(0)
	f.expectBelowMinimumCheck()
	require.NoError(t, f.run())

	updated := f.expectClaimedAfterSubmission()
	require.NoError(t, f.run())
	assertClaimed(t, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_KeepsCheckingOtherDepositsWhileOneWaitsBelowMinimum(t *testing.T) {
	f := newClaimPegInFixturesWithRetryInterval(time.Hour)
	belowMinimum := new(entities.Wei).Sub(claimConfiguration().MinAmount, entities.NewWei(1))
	f.claims.EXPECT().Get(mock.Anything, claimRskAddress, claimOtherDepositTxID).Return(nil, nil).Once()
	f.btcRpc.On("GetTransactionInfo", claimOtherDepositTxID).Return(blockchain.BitcoinTransactionInformation{
		Hash:          claimOtherDepositTxID,
		Confirmations: claimRequiredConfirmations,
		Outputs:       map[string][]*entities.Wei{claimBtcAddress: {belowMinimum}},
	}, nil).Once()
	f.expectConfirmationTier(belowMinimum)
	f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
	f.btcRpc.On("GetRawTransaction", claimOtherDepositTxID).Return(claimRawTx, nil).Once()
	f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
	require.NoError(t, f.runFor(claimRskAddress, claimOtherDepositTxID))

	updated := f.expectClaimedAfterSubmission()
	require.NoError(t, f.run())
	require.NoError(t, f.runFor(claimRskAddress, claimOtherDepositTxID))
	assertClaimed(t, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsWhenTheFeesExceedTheAmount(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectConfirmedDeposit(claimDepositAmount())
	f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
	fee := new(entities.Wei).Add(claimDepositAmount(), entities.NewWei(1))
	f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(fee, nil).Once()
	logged := test.AssertLogContains(t, pegin.LogPegInClaimFeeAboveAmount(claimRskAddress, claimDepositTxID, claimDepositAmount(), fee))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.btcRpc.AssertNotCalled(t, "GetTransactionBlockInfo", claimDepositTxID)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SimulatesDepositFeeConsumesExactly(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectConfirmedDeposit(claimDepositAmount())
	f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
	f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimDepositAmount(), nil).Once()
	f.expectSpvProof()
	f.expectGasPrice()
	f.pegIn.EXPECT().RequiredPegInFronting(mock.MatchedBy(func(txConfig blockchain.TransactionConfig) bool {
		return txConfig.Value.Cmp(entities.NewWei(0)) == 0 && txConfig.GasPrice.Cmp(claimGasPrice()) == 0 && txConfig.GasLimit == nil
	}), claimParams()).Return(nil, assert.AnError).Once()

	require.ErrorIs(t, f.run(), assert.AnError)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_RecordsARaceLostInTheDryRun(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	added := f.expectAdd(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimRaceLost(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assert.Equal(t, expectedClaim(rootstock.PegInClaimRaceLost, *added), *added)
	f.pegIn.AssertNotCalled(t, "EstimateRequestPegInGas", mock.Anything, mock.Anything)
	f.pegIn.AssertNotCalled(t, "RequestPegIn", mock.Anything, mock.Anything)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_IgnoresARaceLostClaimStoredMeanwhile(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectAdd(rootstock.PegInClaimExistsError)

	require.NoError(t, f.run())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsTheRaceLostStoreError(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	f.expectAdd(assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsWhileTheDryRunSaysNotYet(t *testing.T) {
	for _, dryRunErr := range []error{
		blockchain.PegInBelowMinimumError,
		blockchain.DepositBelowBridgeMinimumError,
		blockchain.InsufficientConfirmationsError,
		blockchain.UnableToGetConfirmationsError,
		blockchain.ContractPausedError,
	} {
		t.Run(dryRunErr.Error(), func(t *testing.T) {
			log.SetLevel(log.DebugLevel)
			f := newClaimPegInFixtures()
			f.expectPreparedClaim()
			f.expectFronting(claimValue(), dryRunErr)
			defer test.AssertLogContains(t, pegin.LogPegInClaimNotClaimable(claimRskAddress, claimDepositTxID, dryRunErr))()

			require.NoError(t, f.run())
			f.claims.AssertNotCalled(t, "Add", mock.Anything, mock.Anything)
			f.assertExpectations(t)
		})
	}
}

func TestClaimPegInUseCase_Run_ReturnsAnUnexpectedDryRunError(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), blockchain.IncorrectFrontingError)

	err := f.run()
	require.ErrorIs(t, err, blockchain.IncorrectFrontingError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.claims.AssertNotCalled(t, "Add", mock.Anything, mock.Anything)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsWhenWalletAndContractBalanceCantCoverClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	walletBalance := entities.NewWei(1000)
	contractBalance := new(entities.Wei).Sub(claimRequiredBalance(), entities.NewWei(1001))
	f.expectShortWallet(walletBalance, contractBalance)
	defer test.AssertLogContains(t, pegin.LogPegInClaimInsufficientFunds(
		claimRskAddress, claimDepositTxID, walletBalance, contractBalance, claimRequiredBalance(),
	))()

	require.NoError(t, f.run())
	f.claims.AssertNotCalled(t, "Add", mock.Anything, mock.Anything)
	f.pegIn.AssertNotCalled(t, "RequestPegIn", mock.Anything, mock.Anything)
	assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after a skipped claim")
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_WithdrawsWholeContractBalanceWhenWalletCantCoverClaim(t *testing.T) {
	f := newClaimPegInFixtures()
	walletBalance := entities.NewWei(1000)
	contractBalance := claimRequiredBalance()
	f.expectShortWallet(walletBalance, contractBalance)
	f.pegIn.EXPECT().Withdraw(contractBalance).Return(nil).Once()
	f.wallet.EXPECT().GetBalance(mock.Anything).Return(new(entities.Wei).Add(walletBalance, contractBalance), nil).Once()
	f.expectRepricing(claimValue(), claimRequiredBalance())
	added := f.expectAdd(nil)
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	updated := f.expectUpdate(nil)
	defer test.AssertLogContains(t, pegin.LogPegInClaimWithdrawingContractBalance(claimRskAddress, claimDepositTxID, contractBalance))()

	require.NoError(t, f.run())

	assert.Equal(t, expectedClaim(rootstock.PegInClaimSubmitting, *added), *added)
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
	claimed.TxHash = claimTxHash
	claimed.CallSuccess = true
	assert.Equal(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_WithdrawsUnderLiquidityAndWalletMutexes(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectShortWallet(entities.NewWei(0), claimRequiredBalance())
	f.pegIn.EXPECT().Withdraw(claimRequiredBalance()).RunAndReturn(func(*entities.Wei) error {
		assertMutexHeld(t, f.liquidityMutex, "the withdraw runs under the liquidity mutex")
		assertMutexHeld(t, f.walletMutex, "the withdraw runs under the wallet mutex")
		return nil
	}).Once()
	f.wallet.EXPECT().GetBalance(mock.Anything).Return(claimRequiredBalance(), nil).Once()
	f.expectRepricing(claimValue(), claimRequiredBalance())
	f.expectAdd(nil)
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(nil)

	require.NoError(t, f.run())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsWhenWalletIsStillShortAfterWithdraw(t *testing.T) {
	f := newClaimPegInFixtures()
	walletBalance := entities.NewWei(1000)
	contractBalance := new(entities.Wei).Sub(claimRequiredBalance(), walletBalance)
	f.expectShortWallet(walletBalance, contractBalance)
	f.pegIn.EXPECT().Withdraw(contractBalance).Return(nil).Once()
	balanceAfterWithdraw := new(entities.Wei).Sub(claimRequiredBalance(), entities.NewWei(1))
	f.wallet.EXPECT().GetBalance(mock.Anything).Return(balanceAfterWithdraw, nil).Once()
	defer test.AssertLogContains(t, pegin.LogPegInClaimInsufficientBalance(
		claimRskAddress, claimDepositTxID, balanceAfterWithdraw, claimRequiredBalance(),
	))()

	require.NoError(t, f.run())
	assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after a skipped claim")
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsContractBalanceReadError(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), nil)
	f.expectFunding(claimValue(), entities.NewWei(1000))
	f.provider.On("RskAddress").Return(claimProviderAddress).Once()
	f.pegIn.EXPECT().GetBalance(claimProviderAddress).Return(nil, assert.AnError).Once()

	err := f.run()

	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after a failed contract balance read")
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsWithdrawError(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectShortWallet(entities.NewWei(1000), claimRequiredBalance())
	f.pegIn.EXPECT().Withdraw(claimRequiredBalance()).Return(assert.AnError).Once()

	err := f.run()

	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after a failed withdraw")
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsWalletBalanceReadErrorAfterWithdraw(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectShortWallet(entities.NewWei(1000), claimRequiredBalance())
	f.pegIn.EXPECT().Withdraw(claimRequiredBalance()).Return(nil).Once()
	f.wallet.EXPECT().GetBalance(mock.Anything).Return(nil, assert.AnError).Once()

	err := f.run()

	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after a failed balance read")
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsAClaimStoredConcurrently(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), nil)
	f.expectFunding(claimValue(), claimRequiredBalance())
	f.expectRepricing(claimValue(), claimRequiredBalance())
	f.expectAdd(rootstock.PegInClaimExistsError)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimStoredMeanwhile(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.pegIn.AssertNotCalled(t, "RequestPegIn", mock.Anything, mock.Anything)
	assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after a claim stored meanwhile")
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_RecordsARaceLostInTheGasEstimate(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), nil)
	f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(claimValue(), 0, claimGasPrice()), claimParams()).
		Return(uint64(0), blockchain.PegInAlreadyProcessedError).Once()
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	added := f.expectAdd(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimRaceLost(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assert.Equal(t, expectedClaim(rootstock.PegInClaimRaceLost, *added), *added)
	f.wallet.AssertNotCalled(t, "GetBalance", mock.Anything)
	f.pegIn.AssertNotCalled(t, "RequestPegIn", mock.Anything, mock.Anything)
	f.assertExpectations(t)
}

func assertMutexHeld(t *testing.T, mutex *sync.Mutex, message string) {
	acquired := mutex.TryLock()
	if acquired {
		mutex.Unlock()
	}
	assert.False(t, acquired, message)
}

func TestClaimPegInUseCase_Run_HoldsTheLiquidityAndWalletMutexesFromTheBalanceCheckToTheSend(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), nil)
	f.pegIn.EXPECT().EstimateRequestPegInGas(mock.Anything, mock.Anything).Return(claimGasLimit, nil).Twice()
	f.wallet.EXPECT().GetBalance(mock.Anything).RunAndReturn(func(context.Context) (*entities.Wei, error) {
		assertMutexHeld(t, f.liquidityMutex, "the balance check runs under the liquidity mutex")
		assertMutexHeld(t, f.walletMutex, "the balance check runs under the wallet mutex")
		return claimRequiredBalance(), nil
	}).Twice()
	f.expectGasPrice()
	f.expectFrontingFor(claimValue(), claimValue(), nil)
	f.expectAdd(nil)
	f.pegIn.EXPECT().RequestPegIn(mock.Anything, mock.Anything).
		RunAndReturn(func(blockchain.TransactionConfig, blockchain.RequestPegInParams) (blockchain.TransactionReceipt, error) {
			assertMutexHeld(t, f.liquidityMutex, "the send runs under the liquidity mutex")
			assertMutexHeld(t, f.walletMutex, "the send runs under the wallet mutex")
			return claimReceipt(), nil
		}).Once()
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.claims.EXPECT().Update(mock.Anything, mock.Anything).RunAndReturn(func(context.Context, rootstock.PegInClaim) error {
		released := f.walletMutex.TryLock()
		if released {
			f.walletMutex.Unlock()
		}
		assert.True(t, released, "the wallet mutex is released before the claim update")
		return nil
	}).Once()

	require.NoError(t, f.run())
	assert.True(t, f.liquidityMutex.TryLock(), "the liquidity mutex is released after the claim")
	assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after the claim")
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_RepricesClaimUnderWalletMutexAfterFunding(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectShortWallet(entities.NewWei(1000), claimRequiredBalance())
	withdrawn := false
	f.pegIn.EXPECT().Withdraw(claimRequiredBalance()).RunAndReturn(func(*entities.Wei) error {
		withdrawn = true
		return nil
	}).Once()
	f.wallet.EXPECT().GetBalance(mock.Anything).Return(claimRequiredBalance(), nil).Once()
	repricedGasPrice := entities.NewWei(56000000)
	repricedValue := entities.NewUWei(4948906000000000000)
	f.rskRpc.EXPECT().GasPrice(mock.Anything).RunAndReturn(func(context.Context) (*entities.Wei, error) {
		assert.True(t, withdrawn, "the claim is repriced after the funding withdraw")
		assertMutexHeld(t, f.walletMutex, "the claim is repriced under the wallet mutex")
		return repricedGasPrice, nil
	}).Once()
	f.rskRpc.EXPECT().MinimumGasPrice(mock.Anything).Return(entities.NewWei(50000000), nil).Once()
	f.pegIn.EXPECT().RequiredPegInFronting(blockchain.NewTransactionConfig(claimValue(), 0, repricedGasPrice), claimParams()).
		Return(repricedValue, nil).Once()
	f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(repricedValue, 0, repricedGasPrice), claimParams()).
		Return(claimGasLimit, nil).Once()
	f.wallet.EXPECT().GetBalance(mock.Anything).Return(mustWei(t, "4948922800000000000"), nil).Once()
	added := f.expectAdd(nil)
	f.pegIn.EXPECT().RequestPegIn(blockchain.NewTransactionConfig(repricedValue, claimGasLimit, repricedGasPrice), claimParams()).
		Return(claimReceipt(), nil).Once()
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(nil)

	require.NoError(t, f.run())
	repriced := expectedClaim(rootstock.PegInClaimSubmitting, *added)
	repriced.GasFee = entities.NewWei(94000000000000)
	repriced.Value = repricedValue
	assert.Equal(t, repriced, *added)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_RecordsRaceLostFoundWhenRepricing(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectPreparedClaim()
	f.expectFronting(claimValue(), nil)
	f.expectFunding(claimValue(), claimRequiredBalance())
	f.expectGasPrice()
	f.expectFrontingFor(claimValue(), nil, blockchain.PegInAlreadyProcessedError)
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	added := f.expectAdd(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimRaceLost(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	assert.Equal(t, expectedClaim(rootstock.PegInClaimRaceLost, *added), *added)
	f.pegIn.AssertNotCalled(t, "RequestPegIn", mock.Anything, mock.Anything)
	assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after a race lost while repricing")
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_RecordsARaceLostAtMining(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	reverted := blockchain.TransactionReceipt{TransactionHash: claimTxHash}
	f.expectSend(reverted, errors.Join(blockchain.TxFailedError, blockchain.PegInAlreadyProcessedError))
	f.expectClaimRecord(claimRecord(claimOtherProvider, claimRequestBlock), nil)
	f.expectProviderAddress()
	updated := f.expectUpdate(nil)
	logged := test.AssertLogContains(t, pegin.LogPegInClaimRaceLost(claimRskAddress, claimDepositTxID))

	require.NoError(t, f.run())
	assert.True(t, logged())
	raceLost := expectedClaim(rootstock.PegInClaimRaceLost, *updated)
	raceLost.TxHash = claimTxHash
	assert.Equal(t, raceLost, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_MarksAClaimThatWasNotBroadcastAsRetryable(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	f.expectSend(blockchain.TransactionReceipt{}, assert.AnError)
	updated := f.expectUpdate(nil)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	assert.Equal(t, expectedClaim(rootstock.PegInClaimRetryableFailure, *updated), *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_MarksAMinedRevertAsRetryable(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	reverted := blockchain.TransactionReceipt{TransactionHash: claimTxHash}
	f.expectSend(reverted, errors.Join(blockchain.TxFailedError, blockchain.IncorrectFrontingError))
	updated := f.expectUpdate(nil)

	err := f.run()
	require.ErrorIs(t, err, blockchain.TxFailedError)
	assert.Equal(t, expectedClaim(rootstock.PegInClaimRetryableFailure, *updated), *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_KeepsAClaimWithAnUnknownOutcomeSubmitting(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	broadcast := blockchain.TransactionReceipt{TransactionHash: claimTxHash}
	f.expectSend(broadcast, assert.AnError)
	updated := f.expectUpdate(nil)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	submitting := expectedClaim(rootstock.PegInClaimSubmitting, *updated)
	submitting.TxHash = claimTxHash
	assert.Equal(t, submitting, *updated)
	f.pegIn.AssertNotCalled(t, "PegInRequestedEvent", mock.Anything)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresTheSentClaimAfterTheCallerContextEnds(t *testing.T) {
	f := newClaimPegInFixtures()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.expectSubmittedClaim()
	f.pegIn.EXPECT().RequestPegIn(blockchain.NewTransactionConfig(claimValue(), claimGasLimit, claimGasPrice()), claimParams()).
		RunAndReturn(func(blockchain.TransactionConfig, blockchain.RequestPegInParams) (blockchain.TransactionReceipt, error) {
			cancel()
			return claimReceipt(), nil
		}).Once()
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.claims.EXPECT().Update(mock.Anything, mock.Anything).
		RunAndReturn(func(updateCtx context.Context, claim rootstock.PegInClaim) error {
			require.NoError(t, updateCtx.Err())
			assert.Equal(t, rootstock.PegInClaimClaimed, claim.State)
			return nil
		}).Once()

	require.NoError(t, f.runWithContext(ctx, claimRskAddress, claimDepositTxID))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_ReturnsTheUpdateErrorAfterTheSend(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(assert.AnError)

	err := f.run()
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorContains(t, err, string(usecases.ClaimPegInId))
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_KeepsTheLocalPegInIdWhenTheEventDiffers(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	const eventPegInID = "00000000000000000000000000000000000000000000000000000000000000aa"
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, eventPegInID), nil)
	updated := f.expectUpdate(nil)
	defer test.AssertLogContains(t, pegin.LogPegInClaimIdMismatch(claimDepositTxID, claimPegInID, eventPegInID))()

	require.NoError(t, f.run())
	assert.Equal(t, claimPegInID, updated.PegInID)
	assert.Equal(t, rootstock.PegInClaimClaimed, updated.State)
	f.assertExpectations(t)
}

const claimDestinationContract = "0x5B38Da6a701c568545dCfcB03FcB875f56beddC4"

func TestClaimPegInUseCase_Run_RecordsTheContractCallOfADeposit(t *testing.T) {
	cases := []struct {
		name        string
		callSuccess bool
	}{
		{name: "successful call", callSuccess: true},
		{name: "failed call", callSuccess: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			f := newClaimPegInFixtures()
			f.expectSubmittedClaim()
			f.expectSend(claimReceipt(), nil)
			event := claimEvent(testCase.callSuccess, claimPegInID)
			event.Destination = claimDestinationContract
			f.expectEvent(event, nil)
			updated := f.expectUpdate(nil)
			logs := test.LogContains(t, pegin.LogPegInClaimCalledContract(claimDepositTxID, claimTxHash, claimDestinationContract))

			require.NoError(t, f.run())
			assert.True(t, logs())
			claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
			claimed.TxHash = claimTxHash
			claimed.CallSuccess = testCase.callSuccess
			assert.Equal(t, claimed, *updated)
			f.assertExpectations(t)
		})
	}
}

func TestClaimPegInUseCase_Run_NamesTheContractAFailedCallPaid(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	event := claimEvent(false, claimPegInID)
	event.Destination = claimDestinationContract
	f.expectEvent(event, nil)
	f.expectUpdate(nil)
	logged := test.AssertLogContains(t, "level=warning msg=\""+pegin.LogPegInClaimUserPaymentFailed(claimDestinationContract, claimDepositTxID, claimTxHash))

	require.NoError(t, f.run())
	assert.True(t, logged())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_DoesNotLogAContractCallForAPaymentToTheUser(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(true, claimPegInID), nil)
	f.expectUpdate(nil)
	logs := test.LogContains(t, "called contract")

	require.NoError(t, f.run())
	assert.False(t, logs())
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_SkipsDepositsWhoseCallDataTheContractRejectsUntilTheRetryInterval(t *testing.T) {
	cases := []error{
		fmt.Errorf("%w: WrongMagic", blockchain.InvalidOpReturnError),
		fmt.Errorf("%w: 600000 requested, 500000 allowed", blockchain.CallGasOutOfRangeError),
	}
	for _, rejection := range cases {
		t.Run(rejection.Error(), func(t *testing.T) {
			log.SetLevel(log.DebugLevel)
			f := newClaimPegInFixturesWithRetryInterval(time.Hour)
			f.expectPreparedClaim()
			f.expectFronting(nil, rejection)
			rejected := test.AssertLogContains(t, "level=info msg=\""+pegin.LogPegInClaimRejectedDeposit(claimRskAddress, claimDepositTxID, rejection))

			require.NoError(t, f.run())
			assert.True(t, rejected())
			waiting := test.AssertLogContains(t, pegin.LogPegInClaimWaitingRecheck(claimRskAddress, claimDepositTxID, time.Hour))
			require.NoError(t, f.run())
			assert.True(t, waiting())
			f.pegIn.AssertNumberOfCalls(t, "RequiredPegInFronting", 1)
			f.claims.AssertNotCalled(t, "Add", mock.Anything, mock.Anything)
			f.assertExpectations(t)
		})
	}
}

func TestClaimPegInUseCase_Run_RecordsAFailedUserPayment(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(claimEvent(false, claimPegInID), nil)
	updated := f.expectUpdate(nil)
	defer test.AssertLogContains(t, pegin.LogPegInClaimUserPaymentFailed(claimRskAddress, claimDepositTxID, claimTxHash))()

	require.NoError(t, f.run())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
	claimed.TxHash = claimTxHash
	assert.Equal(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_StoresAClaimWithAnUnreadableEventAsClaimed(t *testing.T) {
	f := newClaimPegInFixtures()
	f.expectSubmittedClaim()
	f.expectSend(claimReceipt(), nil)
	f.expectEvent(blockchain.PegInRequestedEvent{}, assert.AnError)
	updated := f.expectUpdate(nil)
	defer test.AssertLogContains(t, pegin.LogPegInClaimEventUnreadable(claimDepositTxID, claimTxHash, assert.AnError))()

	require.NoError(t, f.run())
	claimed := expectedClaim(rootstock.PegInClaimClaimed, *updated)
	claimed.TxHash = claimTxHash
	assert.Equal(t, claimed, *updated)
	f.assertExpectations(t)
}

func TestClaimPegInUseCase_Run_FailsWhenThePegInIdInputsAreNotHex(t *testing.T) {
	cases := []struct {
		name        string
		rskAddress  string
		depositTxID string
	}{
		{name: "rsk address", rskAddress: "0xnothex", depositTxID: claimDepositTxID},
		{name: "deposit txid", rskAddress: claimRskAddress, depositTxID: "nothex"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			f := newClaimPegInFixtures()
			f.claims.EXPECT().Get(mock.Anything, testCase.rskAddress, testCase.depositTxID).Return(nil, nil).Once()
			f.btcRpc.On("GetTransactionInfo", testCase.depositTxID).Return(blockchain.BitcoinTransactionInformation{
				Hash:          testCase.depositTxID,
				Confirmations: claimRequiredConfirmations,
				Outputs:       map[string][]*entities.Wei{claimBtcAddress: {claimDepositAmount()}},
			}, nil).Once()
			f.expectConfirmationTier(claimDepositAmount())
			f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
			f.btcRpc.On("GetRawTransaction", testCase.depositTxID).Return(claimRawTx, nil).Once()
			f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
			f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimFee(), nil).Once()
			f.btcRpc.On("GetTransactionBlockInfo", testCase.depositTxID).
				Return(blockchain.BitcoinBlockInformation{Hash: claimBlockHash}, nil).Once()
			f.btcRpc.On("BuildMerkleBranch", testCase.depositTxID).Return(claimMerkleBranch, nil).Once()

			err := f.runFor(testCase.rskAddress, testCase.depositTxID)
			require.ErrorContains(t, err, string(usecases.ClaimPegInId))
			var invalidByte hex.InvalidByteError
			require.ErrorAs(t, err, &invalidByte)
			assert.Equal(t, hex.InvalidByteError('n'), invalidByte)
			f.pegIn.AssertNotCalled(t, "RequiredPegInFronting", mock.Anything, mock.Anything)
			f.assertExpectations(t)
		})
	}
}

type claimStep struct {
	name    string
	succeed func(f *claimPegInFixtures)
	fail    func(f *claimPegInFixtures)
}

// nolint:funlen
func claimSteps() []claimStep {
	return []claimStep{
		{
			name:    "stored claim read",
			succeed: (*claimPegInFixtures).expectNoStoredClaim,
			fail: func(f *claimPegInFixtures) {
				f.claims.EXPECT().Get(mock.Anything, claimRskAddress, claimDepositTxID).Return(nil, assert.AnError).Once()
			},
		},
		{
			name:    "deposit read",
			succeed: func(f *claimPegInFixtures) { f.expectDepositInfo(claimDepositAmount(), claimRequiredConfirmations) },
			fail: func(f *claimPegInFixtures) {
				f.btcRpc.On("GetTransactionInfo", claimDepositTxID).Return(blockchain.BitcoinTransactionInformation{}, assert.AnError).Once()
			},
		},
		{
			name:    "confirmation tier read",
			succeed: func(f *claimPegInFixtures) { f.expectConfirmationTier(claimDepositAmount()) },
			fail: func(f *claimPegInFixtures) {
				f.configurations.EXPECT().GetRequiredPegInBtcConfirmations(claimDepositAmount()).Return(0, assert.AnError).Once()
			},
		},
		{
			name: "pause level read",
			succeed: func(f *claimPegInFixtures) {
				f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.pauseRegistry.EXPECT().PauseLevel().Return(blockchain.PauseLevelNone, assert.AnError).Once()
			},
		},
		{
			name: "raw transaction read",
			succeed: func(f *claimPegInFixtures) {
				f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(claimRawTx, nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.btcRpc.On("GetRawTransaction", claimDepositTxID).Return(nil, assert.AnError).Once()
			},
		},
		{
			name: "configuration read",
			succeed: func(f *claimPegInFixtures) {
				f.configurations.EXPECT().GetPegInConfiguration().Return(claimConfiguration(), nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.configurations.EXPECT().GetPegInConfiguration().Return(blockchain.PegInConfiguration{}, assert.AnError).Once()
			},
		},
		{
			name: "fee read",
			succeed: func(f *claimPegInFixtures) {
				f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(claimFee(), nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.configurations.EXPECT().CalculatePegInFee(claimDepositAmount()).Return(nil, assert.AnError).Once()
			},
		},
		{
			name: "block read",
			succeed: func(f *claimPegInFixtures) {
				f.btcRpc.On("GetTransactionBlockInfo", claimDepositTxID).
					Return(blockchain.BitcoinBlockInformation{Hash: claimBlockHash, Height: big.NewInt(800)}, nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.btcRpc.On("GetTransactionBlockInfo", claimDepositTxID).Return(blockchain.BitcoinBlockInformation{}, assert.AnError).Once()
			},
		},
		{
			name: "merkle branch read",
			succeed: func(f *claimPegInFixtures) {
				f.btcRpc.On("BuildMerkleBranch", claimDepositTxID).Return(claimMerkleBranch, nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.btcRpc.On("BuildMerkleBranch", claimDepositTxID).Return(blockchain.MerkleBranch{}, assert.AnError).Once()
			},
		},
		{
			name: "gas price read",
			succeed: func(f *claimPegInFixtures) {
				f.rskRpc.EXPECT().GasPrice(mock.Anything).Return(claimGasPrice(), nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.rskRpc.EXPECT().GasPrice(mock.Anything).Return(nil, assert.AnError).Once()
			},
		},
		{
			name: "minimum gas price read",
			succeed: func(f *claimPegInFixtures) {
				f.rskRpc.EXPECT().MinimumGasPrice(mock.Anything).Return(claimMinimumGasPrice(), nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.rskRpc.EXPECT().MinimumGasPrice(mock.Anything).Return(nil, assert.AnError).Once()
			},
		},
		{
			name:    "fronting simulation",
			succeed: func(f *claimPegInFixtures) { f.expectFronting(claimValue(), nil) },
			fail:    func(f *claimPegInFixtures) { f.expectFronting(nil, assert.AnError) },
		},
		{
			name: "gas estimate",
			succeed: func(f *claimPegInFixtures) {
				f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(claimValue(), 0, claimGasPrice()), claimParams()).
					Return(claimGasLimit, nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(claimValue(), 0, claimGasPrice()), claimParams()).
					Return(0, assert.AnError).Once()
			},
		},
		{
			name: "wallet balance read",
			succeed: func(f *claimPegInFixtures) {
				f.wallet.EXPECT().GetBalance(mock.Anything).Return(claimRequiredBalance(), nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.wallet.EXPECT().GetBalance(mock.Anything).Return(nil, assert.AnError).Once()
			},
		},
		{
			name: "repriced gas price read",
			succeed: func(f *claimPegInFixtures) {
				f.rskRpc.EXPECT().GasPrice(mock.Anything).Return(claimGasPrice(), nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.rskRpc.EXPECT().GasPrice(mock.Anything).Return(nil, assert.AnError).Once()
			},
		},
		{
			name: "repriced minimum gas price read",
			succeed: func(f *claimPegInFixtures) {
				f.rskRpc.EXPECT().MinimumGasPrice(mock.Anything).Return(claimMinimumGasPrice(), nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.rskRpc.EXPECT().MinimumGasPrice(mock.Anything).Return(nil, assert.AnError).Once()
			},
		},
		{
			name:    "repriced fronting simulation",
			succeed: func(f *claimPegInFixtures) { f.expectFrontingFor(claimValue(), claimValue(), nil) },
			fail:    func(f *claimPegInFixtures) { f.expectFrontingFor(claimValue(), nil, assert.AnError) },
		},
		{
			name: "repriced gas estimate",
			succeed: func(f *claimPegInFixtures) {
				f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(claimValue(), 0, claimGasPrice()), claimParams()).
					Return(claimGasLimit, nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.pegIn.EXPECT().EstimateRequestPegInGas(blockchain.NewTransactionConfig(claimValue(), 0, claimGasPrice()), claimParams()).
					Return(0, assert.AnError).Once()
			},
		},
		{
			name: "repriced wallet balance read",
			succeed: func(f *claimPegInFixtures) {
				f.wallet.EXPECT().GetBalance(mock.Anything).Return(claimRequiredBalance(), nil).Once()
			},
			fail: func(f *claimPegInFixtures) {
				f.wallet.EXPECT().GetBalance(mock.Anything).Return(nil, assert.AnError).Once()
			},
		},
		{
			name:    "submitting claim insert",
			succeed: func(f *claimPegInFixtures) { f.expectAdd(nil) },
			fail:    func(f *claimPegInFixtures) { f.expectAdd(assert.AnError) },
		},
	}
}

func TestClaimPegInUseCase_Run_ReturnsTheErrorOfEachStep(t *testing.T) {
	steps := claimSteps()
	for i, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			f := newClaimPegInFixtures()
			for _, previous := range steps[:i] {
				previous.succeed(f)
			}
			step.fail(f)

			err := f.run()
			require.ErrorIs(t, err, assert.AnError)
			require.ErrorContains(t, err, string(usecases.ClaimPegInId))
			f.pegIn.AssertNotCalled(t, "RequestPegIn", mock.Anything, mock.Anything)
			assert.True(t, f.walletMutex.TryLock(), "the wallet mutex is released after a failed step")
			f.assertExpectations(t)
		})
	}
}
