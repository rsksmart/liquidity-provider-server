// Code generated via abigen V2 - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package bindings

import (
	"bytes"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Reference imports to suppress errors if they are not otherwise used.
var (
	_ = bytes.Equal
	_ = errors.New
	_ = big.NewInt
	_ = common.Big1
	_ = types.BloomLookup
	_ = abi.ConvertType
)

// IPegInCommitFirstPegInClaim is an auto generated low-level Go binding around an user-defined struct.
type IPegInCommitFirstPegInClaim struct {
	Claimer       common.Address
	Success       bool
	FrontedAmount *big.Int
	FeeAtClaim    *big.Int
	GasFeeAtClaim *big.Int
	RequestBlock  *big.Int
}

// PeginCommitFirstContractMetaData contains all meta data concerning the PeginCommitFirstContract contract.
var PeginCommitFirstContractMetaData = bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"getBridgeMinDepositSats\",\"inputs\":[],\"outputs\":[{\"name\":\"bridgeMinDepositSats\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getPegInClaim\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"claim\",\"type\":\"tuple\",\"internalType\":\"structIPegInCommitFirst.PegInClaim\",\"components\":[{\"name\":\"claimer\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"success\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"frontedAmount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"feeAtClaim\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"gasFeeAtClaim\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"requestBlock\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"requestPegIn\",\"inputs\":[{\"name\":\"rskAddr\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"btcTxSerialized\",\"type\":\"bytes\",\"internalType\":\"bytes\"},{\"name\":\"btcBlockHash\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"merkleBranchPath\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"merkleBranchHashes\",\"type\":\"bytes32[]\",\"internalType\":\"bytes32[]\"}],\"outputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"resolvePegIn\",\"inputs\":[{\"name\":\"rskAddr\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"btcRawTransaction\",\"type\":\"bytes\",\"internalType\":\"bytes\"},{\"name\":\"partialMerkleTree\",\"type\":\"bytes\",\"internalType\":\"bytes\"},{\"name\":\"height\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[{\"name\":\"registerResult\",\"type\":\"int256\",\"internalType\":\"int256\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"event\",\"name\":\"BridgeCapExceeded\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"errorCode\",\"type\":\"int256\",\"indexed\":true,\"internalType\":\"int256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"GlobalSlashSkipped\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"PegInRequested\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"claimer\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"rskAddr\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"netToUser\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"callSuccess\",\"type\":\"bool\",\"indexed\":false,\"internalType\":\"bool\"},{\"name\":\"destination\",\"type\":\"address\",\"indexed\":false,\"internalType\":\"address\"},{\"name\":\"gasFee\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"PegInResolved\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"claimer\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"registrant\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"released\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"claimerPayout\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"registrantFee\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"userPayout\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"UnclaimedPegInSettled\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"rskAddr\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"released\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"UserRemainderRefunded\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"indexed\":true,\"internalType\":\"bytes32\"},{\"name\":\"rskAddr\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"success\",\"type\":\"bool\",\"indexed\":false,\"internalType\":\"bool\"}],\"anonymous\":false},{\"type\":\"error\",\"name\":\"AddressNotRegistered\",\"inputs\":[{\"name\":\"rskAddr\",\"type\":\"address\",\"internalType\":\"address\"}]},{\"type\":\"error\",\"name\":\"BridgeValidationFailed\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"CallGasOutOfRange\",\"inputs\":[{\"name\":\"maxGasLimit\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"maxCallGas\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"DepositBelowBridgeMinimum\",\"inputs\":[{\"name\":\"smallestOutputSats\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"bridgeMinSats\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"DepositOutputNotFound\",\"inputs\":[{\"name\":\"rskAddr\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"btcTxHash\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}]},{\"type\":\"error\",\"name\":\"GasFeeTooHigh\",\"inputs\":[{\"name\":\"gasFee\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"remainingAmount\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"IncorrectFronting\",\"inputs\":[{\"name\":\"expected\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"actual\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"InsufficientCallGas\",\"inputs\":[{\"name\":\"gasLeft\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"required\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"InsufficientConfirmations\",\"inputs\":[{\"name\":\"have\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"required\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"InvalidOpReturn\",\"inputs\":[{\"name\":\"fault\",\"type\":\"uint8\",\"internalType\":\"enumBtcTransactionReader.OpReturnFault\"}]},{\"type\":\"error\",\"name\":\"PegInAlreadyProcessed\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}]},{\"type\":\"error\",\"name\":\"PegInBelowMinimum\",\"inputs\":[{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"minAmount\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"PegInNotClaimed\",\"inputs\":[{\"name\":\"pegInId\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}]},{\"type\":\"error\",\"name\":\"UnableToGetConfirmations\",\"inputs\":[{\"name\":\"errorCode\",\"type\":\"int256\",\"internalType\":\"int256\"}]},{\"type\":\"error\",\"name\":\"UnexpectedBridgeError\",\"inputs\":[{\"name\":\"errorCode\",\"type\":\"int256\",\"internalType\":\"int256\"}]}]",
	ID:  "PeginCommitFirstContract",
}

// PeginCommitFirstContract is an auto generated Go binding around an Ethereum contract.
type PeginCommitFirstContract struct {
	abi abi.ABI
}

// NewPeginCommitFirstContract creates a new instance of PeginCommitFirstContract.
func NewPeginCommitFirstContract() *PeginCommitFirstContract {
	parsed, err := PeginCommitFirstContractMetaData.ParseABI()
	if err != nil {
		panic(errors.New("invalid ABI: " + err.Error()))
	}
	return &PeginCommitFirstContract{abi: *parsed}
}

// Instance creates a wrapper for a deployed contract instance at the given address.
// Use this to create the instance object passed to abigen v2 library functions Call, Transact, etc.
func (c *PeginCommitFirstContract) Instance(backend bind.ContractBackend, addr common.Address) *bind.BoundContract {
	return bind.NewBoundContract(addr, c.abi, backend, backend, backend)
}

// PackGetBridgeMinDepositSats is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x23387b04.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getBridgeMinDepositSats() view returns(uint256 bridgeMinDepositSats)
func (peginCommitFirstContract *PeginCommitFirstContract) PackGetBridgeMinDepositSats() []byte {
	enc, err := peginCommitFirstContract.abi.Pack("getBridgeMinDepositSats")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetBridgeMinDepositSats is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x23387b04.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getBridgeMinDepositSats() view returns(uint256 bridgeMinDepositSats)
func (peginCommitFirstContract *PeginCommitFirstContract) TryPackGetBridgeMinDepositSats() ([]byte, error) {
	return peginCommitFirstContract.abi.Pack("getBridgeMinDepositSats")
}

// UnpackGetBridgeMinDepositSats is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x23387b04.
//
// Solidity: function getBridgeMinDepositSats() view returns(uint256 bridgeMinDepositSats)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackGetBridgeMinDepositSats(data []byte) (*big.Int, error) {
	out, err := peginCommitFirstContract.abi.Unpack("getBridgeMinDepositSats", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PackGetPegInClaim is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2b62153a.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function getPegInClaim(bytes32 pegInId) view returns((address,bool,uint256,uint256,uint256,uint256) claim)
func (peginCommitFirstContract *PeginCommitFirstContract) PackGetPegInClaim(pegInId [32]byte) []byte {
	enc, err := peginCommitFirstContract.abi.Pack("getPegInClaim", pegInId)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackGetPegInClaim is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x2b62153a.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function getPegInClaim(bytes32 pegInId) view returns((address,bool,uint256,uint256,uint256,uint256) claim)
func (peginCommitFirstContract *PeginCommitFirstContract) TryPackGetPegInClaim(pegInId [32]byte) ([]byte, error) {
	return peginCommitFirstContract.abi.Pack("getPegInClaim", pegInId)
}

// UnpackGetPegInClaim is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x2b62153a.
//
// Solidity: function getPegInClaim(bytes32 pegInId) view returns((address,bool,uint256,uint256,uint256,uint256) claim)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackGetPegInClaim(data []byte) (IPegInCommitFirstPegInClaim, error) {
	out, err := peginCommitFirstContract.abi.Unpack("getPegInClaim", data)
	if err != nil {
		return *new(IPegInCommitFirstPegInClaim), err
	}
	out0 := *abi.ConvertType(out[0], new(IPegInCommitFirstPegInClaim)).(*IPegInCommitFirstPegInClaim)
	return out0, nil
}

// PackRequestPegIn is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfc73bbd3.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function requestPegIn(address rskAddr, bytes btcTxSerialized, bytes32 btcBlockHash, uint256 merkleBranchPath, bytes32[] merkleBranchHashes) payable returns(bytes32 pegInId)
func (peginCommitFirstContract *PeginCommitFirstContract) PackRequestPegIn(rskAddr common.Address, btcTxSerialized []byte, btcBlockHash [32]byte, merkleBranchPath *big.Int, merkleBranchHashes [][32]byte) []byte {
	enc, err := peginCommitFirstContract.abi.Pack("requestPegIn", rskAddr, btcTxSerialized, btcBlockHash, merkleBranchPath, merkleBranchHashes)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackRequestPegIn is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xfc73bbd3.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function requestPegIn(address rskAddr, bytes btcTxSerialized, bytes32 btcBlockHash, uint256 merkleBranchPath, bytes32[] merkleBranchHashes) payable returns(bytes32 pegInId)
func (peginCommitFirstContract *PeginCommitFirstContract) TryPackRequestPegIn(rskAddr common.Address, btcTxSerialized []byte, btcBlockHash [32]byte, merkleBranchPath *big.Int, merkleBranchHashes [][32]byte) ([]byte, error) {
	return peginCommitFirstContract.abi.Pack("requestPegIn", rskAddr, btcTxSerialized, btcBlockHash, merkleBranchPath, merkleBranchHashes)
}

// UnpackRequestPegIn is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xfc73bbd3.
//
// Solidity: function requestPegIn(address rskAddr, bytes btcTxSerialized, bytes32 btcBlockHash, uint256 merkleBranchPath, bytes32[] merkleBranchHashes) payable returns(bytes32 pegInId)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackRequestPegIn(data []byte) ([32]byte, error) {
	out, err := peginCommitFirstContract.abi.Unpack("requestPegIn", data)
	if err != nil {
		return *new([32]byte), err
	}
	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)
	return out0, nil
}

// PackResolvePegIn is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1747d75e.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function resolvePegIn(address rskAddr, bytes btcRawTransaction, bytes partialMerkleTree, uint256 height) returns(int256 registerResult)
func (peginCommitFirstContract *PeginCommitFirstContract) PackResolvePegIn(rskAddr common.Address, btcRawTransaction []byte, partialMerkleTree []byte, height *big.Int) []byte {
	enc, err := peginCommitFirstContract.abi.Pack("resolvePegIn", rskAddr, btcRawTransaction, partialMerkleTree, height)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackResolvePegIn is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x1747d75e.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function resolvePegIn(address rskAddr, bytes btcRawTransaction, bytes partialMerkleTree, uint256 height) returns(int256 registerResult)
func (peginCommitFirstContract *PeginCommitFirstContract) TryPackResolvePegIn(rskAddr common.Address, btcRawTransaction []byte, partialMerkleTree []byte, height *big.Int) ([]byte, error) {
	return peginCommitFirstContract.abi.Pack("resolvePegIn", rskAddr, btcRawTransaction, partialMerkleTree, height)
}

// UnpackResolvePegIn is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x1747d75e.
//
// Solidity: function resolvePegIn(address rskAddr, bytes btcRawTransaction, bytes partialMerkleTree, uint256 height) returns(int256 registerResult)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackResolvePegIn(data []byte) (*big.Int, error) {
	out, err := peginCommitFirstContract.abi.Unpack("resolvePegIn", data)
	if err != nil {
		return new(big.Int), err
	}
	out0 := abi.ConvertType(out[0], new(big.Int)).(*big.Int)
	return out0, nil
}

// PeginCommitFirstContractBridgeCapExceeded represents a BridgeCapExceeded event raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractBridgeCapExceeded struct {
	PegInId   [32]byte
	ErrorCode *big.Int
	Raw       *types.Log // Blockchain specific contextual infos
}

const PeginCommitFirstContractBridgeCapExceededEventName = "BridgeCapExceeded"

// ContractEventName returns the user-defined event name.
func (PeginCommitFirstContractBridgeCapExceeded) ContractEventName() string {
	return PeginCommitFirstContractBridgeCapExceededEventName
}

// UnpackBridgeCapExceededEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event BridgeCapExceeded(bytes32 indexed pegInId, int256 indexed errorCode)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackBridgeCapExceededEvent(log *types.Log) (*PeginCommitFirstContractBridgeCapExceeded, error) {
	event := "BridgeCapExceeded"
	if len(log.Topics) == 0 || log.Topics[0] != peginCommitFirstContract.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(PeginCommitFirstContractBridgeCapExceeded)
	if len(log.Data) > 0 {
		if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range peginCommitFirstContract.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// PeginCommitFirstContractGlobalSlashSkipped represents a GlobalSlashSkipped event raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractGlobalSlashSkipped struct {
	PegInId [32]byte
	Raw     *types.Log // Blockchain specific contextual infos
}

const PeginCommitFirstContractGlobalSlashSkippedEventName = "GlobalSlashSkipped"

// ContractEventName returns the user-defined event name.
func (PeginCommitFirstContractGlobalSlashSkipped) ContractEventName() string {
	return PeginCommitFirstContractGlobalSlashSkippedEventName
}

// UnpackGlobalSlashSkippedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event GlobalSlashSkipped(bytes32 indexed pegInId)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackGlobalSlashSkippedEvent(log *types.Log) (*PeginCommitFirstContractGlobalSlashSkipped, error) {
	event := "GlobalSlashSkipped"
	if len(log.Topics) == 0 || log.Topics[0] != peginCommitFirstContract.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(PeginCommitFirstContractGlobalSlashSkipped)
	if len(log.Data) > 0 {
		if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range peginCommitFirstContract.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// PeginCommitFirstContractPegInRequested represents a PegInRequested event raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractPegInRequested struct {
	PegInId     [32]byte
	Claimer     common.Address
	RskAddr     common.Address
	Amount      *big.Int
	NetToUser   *big.Int
	CallSuccess bool
	Destination common.Address
	GasFee      *big.Int
	Raw         *types.Log // Blockchain specific contextual infos
}

const PeginCommitFirstContractPegInRequestedEventName = "PegInRequested"

// ContractEventName returns the user-defined event name.
func (PeginCommitFirstContractPegInRequested) ContractEventName() string {
	return PeginCommitFirstContractPegInRequestedEventName
}

// UnpackPegInRequestedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event PegInRequested(bytes32 indexed pegInId, address indexed claimer, address indexed rskAddr, uint256 amount, uint256 netToUser, bool callSuccess, address destination, uint256 gasFee)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackPegInRequestedEvent(log *types.Log) (*PeginCommitFirstContractPegInRequested, error) {
	event := "PegInRequested"
	if len(log.Topics) == 0 || log.Topics[0] != peginCommitFirstContract.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(PeginCommitFirstContractPegInRequested)
	if len(log.Data) > 0 {
		if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range peginCommitFirstContract.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// PeginCommitFirstContractPegInResolved represents a PegInResolved event raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractPegInResolved struct {
	PegInId       [32]byte
	Claimer       common.Address
	Registrant    common.Address
	Released      *big.Int
	ClaimerPayout *big.Int
	RegistrantFee *big.Int
	UserPayout    *big.Int
	Raw           *types.Log // Blockchain specific contextual infos
}

const PeginCommitFirstContractPegInResolvedEventName = "PegInResolved"

// ContractEventName returns the user-defined event name.
func (PeginCommitFirstContractPegInResolved) ContractEventName() string {
	return PeginCommitFirstContractPegInResolvedEventName
}

// UnpackPegInResolvedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event PegInResolved(bytes32 indexed pegInId, address indexed claimer, address indexed registrant, uint256 released, uint256 claimerPayout, uint256 registrantFee, uint256 userPayout)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackPegInResolvedEvent(log *types.Log) (*PeginCommitFirstContractPegInResolved, error) {
	event := "PegInResolved"
	if len(log.Topics) == 0 || log.Topics[0] != peginCommitFirstContract.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(PeginCommitFirstContractPegInResolved)
	if len(log.Data) > 0 {
		if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range peginCommitFirstContract.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// PeginCommitFirstContractUnclaimedPegInSettled represents a UnclaimedPegInSettled event raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractUnclaimedPegInSettled struct {
	PegInId  [32]byte
	RskAddr  common.Address
	Caller   common.Address
	Released *big.Int
	Raw      *types.Log // Blockchain specific contextual infos
}

const PeginCommitFirstContractUnclaimedPegInSettledEventName = "UnclaimedPegInSettled"

// ContractEventName returns the user-defined event name.
func (PeginCommitFirstContractUnclaimedPegInSettled) ContractEventName() string {
	return PeginCommitFirstContractUnclaimedPegInSettledEventName
}

// UnpackUnclaimedPegInSettledEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event UnclaimedPegInSettled(bytes32 indexed pegInId, address indexed rskAddr, address indexed caller, uint256 released)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackUnclaimedPegInSettledEvent(log *types.Log) (*PeginCommitFirstContractUnclaimedPegInSettled, error) {
	event := "UnclaimedPegInSettled"
	if len(log.Topics) == 0 || log.Topics[0] != peginCommitFirstContract.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(PeginCommitFirstContractUnclaimedPegInSettled)
	if len(log.Data) > 0 {
		if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range peginCommitFirstContract.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// PeginCommitFirstContractUserRemainderRefunded represents a UserRemainderRefunded event raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractUserRemainderRefunded struct {
	PegInId [32]byte
	RskAddr common.Address
	Amount  *big.Int
	Success bool
	Raw     *types.Log // Blockchain specific contextual infos
}

const PeginCommitFirstContractUserRemainderRefundedEventName = "UserRemainderRefunded"

// ContractEventName returns the user-defined event name.
func (PeginCommitFirstContractUserRemainderRefunded) ContractEventName() string {
	return PeginCommitFirstContractUserRemainderRefundedEventName
}

// UnpackUserRemainderRefundedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event UserRemainderRefunded(bytes32 indexed pegInId, address indexed rskAddr, uint256 amount, bool success)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackUserRemainderRefundedEvent(log *types.Log) (*PeginCommitFirstContractUserRemainderRefunded, error) {
	event := "UserRemainderRefunded"
	if len(log.Topics) == 0 || log.Topics[0] != peginCommitFirstContract.abi.Events[event].ID {
		return nil, errors.New("event signature mismatch")
	}
	out := new(PeginCommitFirstContractUserRemainderRefunded)
	if len(log.Data) > 0 {
		if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range peginCommitFirstContract.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// UnpackError attempts to decode the provided error data using user-defined
// error definitions.
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackError(raw []byte) (any, error) {
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["AddressNotRegistered"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackAddressNotRegisteredError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["BridgeValidationFailed"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackBridgeValidationFailedError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["CallGasOutOfRange"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackCallGasOutOfRangeError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["DepositBelowBridgeMinimum"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackDepositBelowBridgeMinimumError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["DepositOutputNotFound"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackDepositOutputNotFoundError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["GasFeeTooHigh"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackGasFeeTooHighError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["IncorrectFronting"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackIncorrectFrontingError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["InsufficientCallGas"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackInsufficientCallGasError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["InsufficientConfirmations"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackInsufficientConfirmationsError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["InvalidOpReturn"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackInvalidOpReturnError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["PegInAlreadyProcessed"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackPegInAlreadyProcessedError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["PegInBelowMinimum"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackPegInBelowMinimumError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["PegInNotClaimed"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackPegInNotClaimedError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["UnableToGetConfirmations"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackUnableToGetConfirmationsError(raw[4:])
	}
	if bytes.Equal(raw[:4], peginCommitFirstContract.abi.Errors["UnexpectedBridgeError"].ID.Bytes()[:4]) {
		return peginCommitFirstContract.UnpackUnexpectedBridgeErrorError(raw[4:])
	}
	return nil, errors.New("Unknown error")
}

// PeginCommitFirstContractAddressNotRegistered represents a AddressNotRegistered error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractAddressNotRegistered struct {
	RskAddr common.Address
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error AddressNotRegistered(address rskAddr)
func PeginCommitFirstContractAddressNotRegisteredErrorID() common.Hash {
	return common.HexToHash("0xf3a8c4eea98f33ac9ed01788a298f73b7cc71b3532c7507ff436e3d37bd70a2a")
}

// UnpackAddressNotRegisteredError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error AddressNotRegistered(address rskAddr)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackAddressNotRegisteredError(raw []byte) (*PeginCommitFirstContractAddressNotRegistered, error) {
	out := new(PeginCommitFirstContractAddressNotRegistered)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "AddressNotRegistered", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractBridgeValidationFailed represents a BridgeValidationFailed error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractBridgeValidationFailed struct {
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error BridgeValidationFailed()
func PeginCommitFirstContractBridgeValidationFailedErrorID() common.Hash {
	return common.HexToHash("0x51a6e2801972fed80ff3faee1bd2072641df490ffa2df1a2eab58dfe4c9f9114")
}

// UnpackBridgeValidationFailedError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error BridgeValidationFailed()
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackBridgeValidationFailedError(raw []byte) (*PeginCommitFirstContractBridgeValidationFailed, error) {
	out := new(PeginCommitFirstContractBridgeValidationFailed)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "BridgeValidationFailed", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractCallGasOutOfRange represents a CallGasOutOfRange error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractCallGasOutOfRange struct {
	MaxGasLimit *big.Int
	MaxCallGas  *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error CallGasOutOfRange(uint256 maxGasLimit, uint256 maxCallGas)
func PeginCommitFirstContractCallGasOutOfRangeErrorID() common.Hash {
	return common.HexToHash("0xfdfab8e3e9c439375c06b12a72956b33ba5318632ac7d3ca499c7b4e8579b1d9")
}

// UnpackCallGasOutOfRangeError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error CallGasOutOfRange(uint256 maxGasLimit, uint256 maxCallGas)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackCallGasOutOfRangeError(raw []byte) (*PeginCommitFirstContractCallGasOutOfRange, error) {
	out := new(PeginCommitFirstContractCallGasOutOfRange)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "CallGasOutOfRange", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractDepositBelowBridgeMinimum represents a DepositBelowBridgeMinimum error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractDepositBelowBridgeMinimum struct {
	SmallestOutputSats *big.Int
	BridgeMinSats      *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error DepositBelowBridgeMinimum(uint256 smallestOutputSats, uint256 bridgeMinSats)
func PeginCommitFirstContractDepositBelowBridgeMinimumErrorID() common.Hash {
	return common.HexToHash("0x4c93adb8b53325c339d68548ce2e11650b227c35d9072a699008ad73f08f4371")
}

// UnpackDepositBelowBridgeMinimumError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error DepositBelowBridgeMinimum(uint256 smallestOutputSats, uint256 bridgeMinSats)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackDepositBelowBridgeMinimumError(raw []byte) (*PeginCommitFirstContractDepositBelowBridgeMinimum, error) {
	out := new(PeginCommitFirstContractDepositBelowBridgeMinimum)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "DepositBelowBridgeMinimum", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractDepositOutputNotFound represents a DepositOutputNotFound error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractDepositOutputNotFound struct {
	RskAddr   common.Address
	BtcTxHash [32]byte
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error DepositOutputNotFound(address rskAddr, bytes32 btcTxHash)
func PeginCommitFirstContractDepositOutputNotFoundErrorID() common.Hash {
	return common.HexToHash("0xf32c452cbd044c3a0dae986f7dc3d620f8532983c066582f2ed2c4593c320ee7")
}

// UnpackDepositOutputNotFoundError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error DepositOutputNotFound(address rskAddr, bytes32 btcTxHash)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackDepositOutputNotFoundError(raw []byte) (*PeginCommitFirstContractDepositOutputNotFound, error) {
	out := new(PeginCommitFirstContractDepositOutputNotFound)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "DepositOutputNotFound", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractGasFeeTooHigh represents a GasFeeTooHigh error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractGasFeeTooHigh struct {
	GasFee          *big.Int
	RemainingAmount *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error GasFeeTooHigh(uint256 gasFee, uint256 remainingAmount)
func PeginCommitFirstContractGasFeeTooHighErrorID() common.Hash {
	return common.HexToHash("0xa00b8ba317e1efe93b8e03e3639fab36054b9431f17d2ae84d3422c595c0b2e7")
}

// UnpackGasFeeTooHighError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error GasFeeTooHigh(uint256 gasFee, uint256 remainingAmount)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackGasFeeTooHighError(raw []byte) (*PeginCommitFirstContractGasFeeTooHigh, error) {
	out := new(PeginCommitFirstContractGasFeeTooHigh)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "GasFeeTooHigh", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractIncorrectFronting represents a IncorrectFronting error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractIncorrectFronting struct {
	Expected *big.Int
	Actual   *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error IncorrectFronting(uint256 expected, uint256 actual)
func PeginCommitFirstContractIncorrectFrontingErrorID() common.Hash {
	return common.HexToHash("0x4c0c9bd9730b66d0ffcd547ddbe6f891acd58a39d5bbd9bd3984d4e760e964fe")
}

// UnpackIncorrectFrontingError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error IncorrectFronting(uint256 expected, uint256 actual)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackIncorrectFrontingError(raw []byte) (*PeginCommitFirstContractIncorrectFronting, error) {
	out := new(PeginCommitFirstContractIncorrectFronting)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "IncorrectFronting", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractInsufficientCallGas represents a InsufficientCallGas error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractInsufficientCallGas struct {
	GasLeft  *big.Int
	Required *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error InsufficientCallGas(uint256 gasLeft, uint256 required)
func PeginCommitFirstContractInsufficientCallGasErrorID() common.Hash {
	return common.HexToHash("0x3f1711dcb4394b664c8b6a47948f2ef636096fe84e56498916e2c890a64a5832")
}

// UnpackInsufficientCallGasError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error InsufficientCallGas(uint256 gasLeft, uint256 required)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackInsufficientCallGasError(raw []byte) (*PeginCommitFirstContractInsufficientCallGas, error) {
	out := new(PeginCommitFirstContractInsufficientCallGas)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "InsufficientCallGas", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractInsufficientConfirmations represents a InsufficientConfirmations error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractInsufficientConfirmations struct {
	Have     *big.Int
	Required *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error InsufficientConfirmations(uint256 have, uint256 required)
func PeginCommitFirstContractInsufficientConfirmationsErrorID() common.Hash {
	return common.HexToHash("0x22c53f1f9da074136409181cd7a7bfae7388312a843098ca3ab118f5de3d1890")
}

// UnpackInsufficientConfirmationsError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error InsufficientConfirmations(uint256 have, uint256 required)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackInsufficientConfirmationsError(raw []byte) (*PeginCommitFirstContractInsufficientConfirmations, error) {
	out := new(PeginCommitFirstContractInsufficientConfirmations)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "InsufficientConfirmations", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractInvalidOpReturn represents a InvalidOpReturn error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractInvalidOpReturn struct {
	Fault uint8
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error InvalidOpReturn(uint8 fault)
func PeginCommitFirstContractInvalidOpReturnErrorID() common.Hash {
	return common.HexToHash("0xea2f43664370607de21a101c3d81ea4f8d22aad7971f9be596fca4bc42817afe")
}

// UnpackInvalidOpReturnError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error InvalidOpReturn(uint8 fault)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackInvalidOpReturnError(raw []byte) (*PeginCommitFirstContractInvalidOpReturn, error) {
	out := new(PeginCommitFirstContractInvalidOpReturn)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "InvalidOpReturn", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractPegInAlreadyProcessed represents a PegInAlreadyProcessed error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractPegInAlreadyProcessed struct {
	PegInId [32]byte
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error PegInAlreadyProcessed(bytes32 pegInId)
func PeginCommitFirstContractPegInAlreadyProcessedErrorID() common.Hash {
	return common.HexToHash("0x61ef28332480fb1a452c181f028122bc7068d7c84387e53bbca7f60f4f3cb6f9")
}

// UnpackPegInAlreadyProcessedError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error PegInAlreadyProcessed(bytes32 pegInId)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackPegInAlreadyProcessedError(raw []byte) (*PeginCommitFirstContractPegInAlreadyProcessed, error) {
	out := new(PeginCommitFirstContractPegInAlreadyProcessed)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "PegInAlreadyProcessed", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractPegInBelowMinimum represents a PegInBelowMinimum error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractPegInBelowMinimum struct {
	Amount    *big.Int
	MinAmount *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error PegInBelowMinimum(uint256 amount, uint256 minAmount)
func PeginCommitFirstContractPegInBelowMinimumErrorID() common.Hash {
	return common.HexToHash("0x2571dcd5276c26db60ed3ed3e0950abcca6f9368dcfd1d63bd2c79cbee20f7b4")
}

// UnpackPegInBelowMinimumError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error PegInBelowMinimum(uint256 amount, uint256 minAmount)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackPegInBelowMinimumError(raw []byte) (*PeginCommitFirstContractPegInBelowMinimum, error) {
	out := new(PeginCommitFirstContractPegInBelowMinimum)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "PegInBelowMinimum", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractPegInNotClaimed represents a PegInNotClaimed error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractPegInNotClaimed struct {
	PegInId [32]byte
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error PegInNotClaimed(bytes32 pegInId)
func PeginCommitFirstContractPegInNotClaimedErrorID() common.Hash {
	return common.HexToHash("0x913cecc833ab31c9001ed04ef71cd13c55d40d8de5a2e4b9ec4ce9bd89ae245d")
}

// UnpackPegInNotClaimedError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error PegInNotClaimed(bytes32 pegInId)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackPegInNotClaimedError(raw []byte) (*PeginCommitFirstContractPegInNotClaimed, error) {
	out := new(PeginCommitFirstContractPegInNotClaimed)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "PegInNotClaimed", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractUnableToGetConfirmations represents a UnableToGetConfirmations error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractUnableToGetConfirmations struct {
	ErrorCode *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error UnableToGetConfirmations(int256 errorCode)
func PeginCommitFirstContractUnableToGetConfirmationsErrorID() common.Hash {
	return common.HexToHash("0xd06e366aa562b88cc28592d73c0fea0b2c6f7f7544f39af59c0d16c892dd5ad4")
}

// UnpackUnableToGetConfirmationsError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error UnableToGetConfirmations(int256 errorCode)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackUnableToGetConfirmationsError(raw []byte) (*PeginCommitFirstContractUnableToGetConfirmations, error) {
	out := new(PeginCommitFirstContractUnableToGetConfirmations)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "UnableToGetConfirmations", raw); err != nil {
		return nil, err
	}
	return out, nil
}

// PeginCommitFirstContractUnexpectedBridgeError represents a UnexpectedBridgeError error raised by the PeginCommitFirstContract contract.
type PeginCommitFirstContractUnexpectedBridgeError struct {
	ErrorCode *big.Int
}

// ErrorID returns the hash of canonical representation of the error's signature.
//
// Solidity: error UnexpectedBridgeError(int256 errorCode)
func PeginCommitFirstContractUnexpectedBridgeErrorErrorID() common.Hash {
	return common.HexToHash("0xab2e19b07f35862bb35f42ec9b8ce9397c135ed8ed749f2117205465c4166a09")
}

// UnpackUnexpectedBridgeErrorError is the Go binding used to decode the provided
// error data into the corresponding Go error struct.
//
// Solidity: error UnexpectedBridgeError(int256 errorCode)
func (peginCommitFirstContract *PeginCommitFirstContract) UnpackUnexpectedBridgeErrorError(raw []byte) (*PeginCommitFirstContractUnexpectedBridgeError, error) {
	out := new(PeginCommitFirstContractUnexpectedBridgeError)
	if err := peginCommitFirstContract.abi.UnpackIntoInterface(out, "UnexpectedBridgeError", raw); err != nil {
		return nil, err
	}
	return out, nil
}
