// Code generated - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package create2_factory_tron

import (
	"errors"
	"math/big"
	"strings"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/event"
)

// Reference imports to suppress errors if they are not otherwise used.
var (
	_ = errors.New
	_ = big.NewInt
	_ = strings.NewReader
	_ = ethereum.NotFound
	_ = bind.Bind
	_ = common.Big1
	_ = types.BloomLookup
	_ = event.NewSubscription
	_ = abi.ConvertType
)

// CREATE2FactoryTronMetaData contains all meta data concerning the CREATE2FactoryTron contract.
var CREATE2FactoryTronMetaData = &bind.MetaData{
	ABI: "[{\"type\":\"constructor\",\"inputs\":[{\"name\":\"allowList\",\"type\":\"address[]\",\"internalType\":\"address[]\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"acceptOwnership\",\"inputs\":[],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"applyAllowListUpdates\",\"inputs\":[{\"name\":\"removes\",\"type\":\"address[]\",\"internalType\":\"address[]\"},{\"name\":\"adds\",\"type\":\"address[]\",\"internalType\":\"address[]\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"computeAddress\",\"inputs\":[{\"name\":\"creationCode\",\"type\":\"bytes\",\"internalType\":\"bytes\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"createAndCall\",\"inputs\":[{\"name\":\"creationCode\",\"type\":\"bytes\",\"internalType\":\"bytes\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"calls\",\"type\":\"bytes[]\",\"internalType\":\"bytes[]\"}],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"createAndTransferOwnership\",\"inputs\":[{\"name\":\"creationCode\",\"type\":\"bytes\",\"internalType\":\"bytes\"},{\"name\":\"salt\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"},{\"name\":\"to\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"getAllowList\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address[]\",\"internalType\":\"address[]\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"owner\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"transferOwnership\",\"inputs\":[{\"name\":\"to\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"typeAndVersion\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"string\",\"internalType\":\"string\"}],\"stateMutability\":\"view\"},{\"type\":\"event\",\"name\":\"CallerAdded\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"CallerRemoved\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"ContractDeployed\",\"inputs\":[{\"name\":\"contractAddress\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"OwnershipTransferRequested\",\"inputs\":[{\"name\":\"from\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"to\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"OwnershipTransferred\",\"inputs\":[{\"name\":\"from\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"to\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"error\",\"name\":\"CallFailed\",\"inputs\":[{\"name\":\"index\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"result\",\"type\":\"bytes\",\"internalType\":\"bytes\"}]},{\"type\":\"error\",\"name\":\"CallerNotAllowed\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"internalType\":\"address\"}]},{\"type\":\"error\",\"name\":\"CannotTransferToSelf\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"Create2EmptyBytecode\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"FailedDeployment\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"InsufficientBalance\",\"inputs\":[{\"name\":\"balance\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"needed\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"MustBeProposedOwner\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"OnlyCallableByOwner\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"OwnerCannotBeZero\",\"inputs\":[]}]",
	Bin: "0x608060405234801561001057600080fd5b5060405161139e38038061139e83398101604081905261002f916103f5565b803360008161005157604051639b15e16f60e01b815260040160405180910390fd5b600180546001600160a01b0319166001600160a01b038481169190911790915581161561008157610081816100a3565b505060408051600081526020810190915261009c908261011c565b5050610511565b336001600160a01b038216036100cc57604051636d6c4ee560e11b815260040160405180910390fd5b600080546001600160a01b0319166001600160a01b03838116918217835560015460405192939116917fed8889f560326eb138920d842192f0eb3dd22b4f139c87a2c57538e05bae12789190a350565b60005b82518110156101b25761015583828151811061013d5761013d6104c4565b6020026020010151600261024e60201b90919060201c565b156101aa5782818151811061016c5761016c6104c4565b60200260200101516001600160a01b03167f50c35a67b454d38c20800d5b55e320f58f4c9c86a28d8ab20f03045d1a38d99a60405160405180910390a25b60010161011f565b5060005b8151811015610249576101ec8282815181106101d4576101d46104c4565b6020026020010151600261026c60201b90919060201c565b1561024157818181518110610203576102036104c4565b60200260200101516001600160a01b03167ff7762e85af7b409451f9a76004c5f755642902434eb11351ae67eb9746888b6960405160405180910390a25b6001016101b6565b505050565b6000610263836001600160a01b038416610281565b90505b92915050565b6000610263836001600160a01b038416610374565b6000818152600183016020526040812054801561036a5760006102a56001836104da565b85549091506000906102b9906001906104da565b905080821461031e5760008660000182815481106102d9576102d96104c4565b90600052602060002001549050808760000184815481106102fc576102fc6104c4565b6000918252602080832090910192909255918252600188019052604090208390555b855486908061032f5761032f6104fb565b600190038181906000526020600020016000905590558560010160008681526020019081526020016000206000905560019350505050610266565b6000915050610266565b60008181526001830160205260408120546103bb57508154600181810184556000848152602080822090930184905584548482528286019093526040902091909155610266565b506000610266565b634e487b7160e01b600052604160045260246000fd5b80516001600160a01b03811681146103f057600080fd5b919050565b60006020828403121561040757600080fd5b81516001600160401b0381111561041d57600080fd5b8201601f8101841361042e57600080fd5b80516001600160401b03811115610447576104476103c3565b604051600582901b90603f8201601f191681016001600160401b0381118282101715610475576104756103c3565b60405291825260208184018101929081018784111561049357600080fd5b6020850194505b838510156104b9576104ab856103d9565b81526020948501940161049a565b509695505050505050565b634e487b7160e01b600052603260045260246000fd5b8181038181111561026657634e487b7160e01b600052601160045260246000fd5b634e487b7160e01b600052603160045260246000fd5b610e7e806105206000396000f3fe608060405234801561001057600080fd5b50600436106100935760003560e01c806381b72a661161006657806381b72a66146101295780638da5cb5b1461013c578063a7cd63b71461014d578063e4a9848d14610162578063f2fde38b1461017557600080fd5b8063181f5a77146100985780633e4b9f7a146100e157806354c8a4f31461010c57806379ba509714610121575b600080fd5b6100cb60405180604001604052806014815260200173043524541544532466163746f727920322e302e360641b81525081565b6040516100d891906109ec565b60405180910390f35b6100f46100ef366004610ab6565b610188565b6040516001600160a01b0390911681526020016100d8565b61011f61011a366004610b47565b6101e3565b005b61011f61025e565b6100f4610137366004610c16565b6102e1565b6001546001600160a01b03166100f4565b61015561038a565b6040516100d89190610c73565b6100f4610170366004610cbf565b61039b565b61011f610183366004610dcc565b6103b2565b815160208084019190912060408051604160f81b818501523060601b6bffffffffffffffffffffffff191660218201526035810185905260558082019390935281518082039093018352607501905280519101205b92915050565b6101eb6103c6565b610258848480806020026020016040519081016040528093929190818152602001838360200280828437600092019190915250506040805160208088028281018201909352878252909350879250869182918501908490808284376000920191909152506103f392505050565b50505050565b6000546001600160a01b031633146102895760405163015aa1e360e11b815260040160405180910390fd5b600180546001600160a01b0319808216339081179093556000805490911681556040516001600160a01b03909216929183917f8be0079c531659141344cd1fd0a4f28419497f9722a3daafe3b4186f6b6457e091a350565b604080516001808252818301909252600091829190816020015b60608152602001906001900390816102fb575050604080516001600160a01b0386166024808301919091528251808303909101815260449091019091526020810180516001600160e01b031663f2fde38b60e01b179052815191925090829060009061036957610369610de7565b602002602001018190525061038086868684610525565b9695505050505050565b6060610396600261068e565b905090565b60006103a985858585610525565b95945050505050565b6103ba6103c6565b6103c3816106a2565b50565b6001546001600160a01b031633146103f1576040516315ae3a6f60e11b815260040160405180910390fd5b565b60005b82518110156104895761042c83828151811061041457610414610de7565b6020026020010151600261071b90919063ffffffff16565b156104815782818151811061044357610443610de7565b60200260200101516001600160a01b03167f50c35a67b454d38c20800d5b55e320f58f4c9c86a28d8ab20f03045d1a38d99a60405160405180910390a25b6001016103f6565b5060005b8151811015610520576104c38282815181106104ab576104ab610de7565b6020026020010151600261073090919063ffffffff16565b15610518578181815181106104da576104da610de7565b60200260200101516001600160a01b03167ff7762e85af7b409451f9a76004c5f755642902434eb11351ae67eb9746888b6960405160405180910390a25b60010161048d565b505050565b6000610532600233610745565b610556576040516373aabd2960e11b81523360048201526024015b60405180910390fd5b600061059a60008588888080601f01602080910402602001604051908101604052809392919081815260200183838082843760009201919091525061076792505050565b6040519091506001600160a01b038216907f8ffcdc15a283d706d38281f500270d8b5a656918f555de0913d7455e3e6bc1bf90600090a260005b835181101561068457600080836001600160a01b03168684815181106105fc576105fc610de7565b60200260200101516040516106119190610dfd565b6000604051808303816000865af19150503d806000811461064e576040519150601f19603f3d011682016040523d82523d6000602084013e610653565b606091505b50915091508161067a578281604051635c0dee5d60e01b815260040161054d929190610e19565b50506001016105d4565b5095945050505050565b6060600061069b836107fe565b9392505050565b336001600160a01b038216036106cb57604051636d6c4ee560e11b815260040160405180910390fd5b600080546001600160a01b0319166001600160a01b03838116918217835560015460405192939116917fed8889f560326eb138920d842192f0eb3dd22b4f139c87a2c57538e05bae12789190a350565b600061069b836001600160a01b03841661085a565b600061069b836001600160a01b03841661094d565b6001600160a01b0381166000908152600183016020526040812054151561069b565b6000834710156107935760405163cf47918160e01b81524760048201526024810185905260440161054d565b81516000036107b557604051631328927760e21b815260040160405180910390fd5b8282516020840186f590503d1519811516156107d7576040513d6000823e3d81fd5b6001600160a01b03811661069b5760405163b06ebf3d60e01b815260040160405180910390fd5b60608160000180548060200260200160405190810160405280929190818152602001828054801561084e57602002820191906000526020600020905b81548152602001906001019080831161083a575b50505050509050919050565b6000818152600183016020526040812054801561094357600061087e600183610e3a565b855490915060009061089290600190610e3a565b90508082146108f75760008660000182815481106108b2576108b2610de7565b90600052602060002001549050808760000184815481106108d5576108d5610de7565b6000918252602080832090910192909255918252600188019052604090208390555b855486908061090857610908610e5b565b6001900381819060005260206000200160009055905585600101600086815260200190815260200160002060009055600193505050506101dd565b60009150506101dd565b6000818152600183016020526040812054610994575081546001818101845560008481526020808220909301849055845484825282860190935260409020919091556101dd565b5060006101dd565b60005b838110156109b757818101518382015260200161099f565b50506000910152565b600081518084526109d881602086016020860161099c565b601f01601f19169290920160200192915050565b60208152600061069b60208301846109c0565b634e487b7160e01b600052604160045260246000fd5b604051601f8201601f1916810167ffffffffffffffff81118282101715610a3e57610a3e6109ff565b604052919050565b600082601f830112610a5757600080fd5b813567ffffffffffffffff811115610a7157610a716109ff565b610a84601f8201601f1916602001610a15565b818152846020838601011115610a9957600080fd5b816020850160208301376000918101602001919091529392505050565b60008060408385031215610ac957600080fd5b823567ffffffffffffffff811115610ae057600080fd5b610aec85828601610a46565b95602094909401359450505050565b60008083601f840112610b0d57600080fd5b50813567ffffffffffffffff811115610b2557600080fd5b6020830191508360208260051b8501011115610b4057600080fd5b9250929050565b60008060008060408587031215610b5d57600080fd5b843567ffffffffffffffff811115610b7457600080fd5b610b8087828801610afb565b909550935050602085013567ffffffffffffffff811115610ba057600080fd5b610bac87828801610afb565b95989497509550505050565b60008083601f840112610bca57600080fd5b50813567ffffffffffffffff811115610be257600080fd5b602083019150836020828501011115610b4057600080fd5b80356001600160a01b0381168114610c1157600080fd5b919050565b60008060008060608587031215610c2c57600080fd5b843567ffffffffffffffff811115610c4357600080fd5b610c4f87828801610bb8565b90955093505060208501359150610c6860408601610bfa565b905092959194509250565b602080825282518282018190526000918401906040840190835b81811015610cb45783516001600160a01b0316835260209384019390920191600101610c8d565b509095945050505050565b60008060008060608587031215610cd557600080fd5b843567ffffffffffffffff811115610cec57600080fd5b610cf887828801610bb8565b90955093505060208501359150604085013567ffffffffffffffff811115610d1f57600080fd5b8501601f81018713610d3057600080fd5b803567ffffffffffffffff811115610d4a57610d4a6109ff565b8060051b610d5a60208201610a15565b9182526020818401810192908101908a841115610d7657600080fd5b6020850192505b83831015610dbd57823567ffffffffffffffff811115610d9c57600080fd5b610dab8c602083890101610a46565b83525060209283019290910190610d7d565b979a9699509497505050505050565b600060208284031215610dde57600080fd5b61069b82610bfa565b634e487b7160e01b600052603260045260246000fd5b60008251610e0f81846020870161099c565b9190910192915050565b828152604060208201526000610e3260408301846109c0565b949350505050565b818103818111156101dd57634e487b7160e01b600052601160045260246000fd5b634e487b7160e01b600052603160045260246000fdfea164736f6c634300081a000a",
}

// CREATE2FactoryTronABI is the input ABI used to generate the binding from.
// Deprecated: Use CREATE2FactoryTronMetaData.ABI instead.
var CREATE2FactoryTronABI = CREATE2FactoryTronMetaData.ABI

// CREATE2FactoryTronBin is the compiled bytecode used for deploying new contracts.
// Deprecated: Use CREATE2FactoryTronMetaData.Bin instead.
var CREATE2FactoryTronBin = CREATE2FactoryTronMetaData.Bin

// DeployCREATE2FactoryTron deploys a new Ethereum contract, binding an instance of CREATE2FactoryTron to it.
func DeployCREATE2FactoryTron(auth *bind.TransactOpts, backend bind.ContractBackend, allowList []common.Address) (common.Address, *types.Transaction, *CREATE2FactoryTron, error) {
	parsed, err := CREATE2FactoryTronMetaData.GetAbi()
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	if parsed == nil {
		return common.Address{}, nil, nil, errors.New("GetABI returned nil")
	}

	address, tx, contract, err := bind.DeployContract(auth, *parsed, common.FromHex(CREATE2FactoryTronBin), backend, allowList)
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	return address, tx, &CREATE2FactoryTron{CREATE2FactoryTronCaller: CREATE2FactoryTronCaller{contract: contract}, CREATE2FactoryTronTransactor: CREATE2FactoryTronTransactor{contract: contract}, CREATE2FactoryTronFilterer: CREATE2FactoryTronFilterer{contract: contract}}, nil
}

// CREATE2FactoryTron is an auto generated Go binding around an Ethereum contract.
type CREATE2FactoryTron struct {
	CREATE2FactoryTronCaller     // Read-only binding to the contract
	CREATE2FactoryTronTransactor // Write-only binding to the contract
	CREATE2FactoryTronFilterer   // Log filterer for contract events
}

// CREATE2FactoryTronCaller is an auto generated read-only Go binding around an Ethereum contract.
type CREATE2FactoryTronCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// CREATE2FactoryTronTransactor is an auto generated write-only Go binding around an Ethereum contract.
type CREATE2FactoryTronTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// CREATE2FactoryTronFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type CREATE2FactoryTronFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// CREATE2FactoryTronSession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type CREATE2FactoryTronSession struct {
	Contract     *CREATE2FactoryTron // Generic contract binding to set the session for
	CallOpts     bind.CallOpts       // Call options to use throughout this session
	TransactOpts bind.TransactOpts   // Transaction auth options to use throughout this session
}

// CREATE2FactoryTronCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type CREATE2FactoryTronCallerSession struct {
	Contract *CREATE2FactoryTronCaller // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts             // Call options to use throughout this session
}

// CREATE2FactoryTronTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type CREATE2FactoryTronTransactorSession struct {
	Contract     *CREATE2FactoryTronTransactor // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts             // Transaction auth options to use throughout this session
}

// CREATE2FactoryTronRaw is an auto generated low-level Go binding around an Ethereum contract.
type CREATE2FactoryTronRaw struct {
	Contract *CREATE2FactoryTron // Generic contract binding to access the raw methods on
}

// CREATE2FactoryTronCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type CREATE2FactoryTronCallerRaw struct {
	Contract *CREATE2FactoryTronCaller // Generic read-only contract binding to access the raw methods on
}

// CREATE2FactoryTronTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type CREATE2FactoryTronTransactorRaw struct {
	Contract *CREATE2FactoryTronTransactor // Generic write-only contract binding to access the raw methods on
}

// NewCREATE2FactoryTron creates a new instance of CREATE2FactoryTron, bound to a specific deployed contract.
func NewCREATE2FactoryTron(address common.Address, backend bind.ContractBackend) (*CREATE2FactoryTron, error) {
	contract, err := bindCREATE2FactoryTron(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTron{CREATE2FactoryTronCaller: CREATE2FactoryTronCaller{contract: contract}, CREATE2FactoryTronTransactor: CREATE2FactoryTronTransactor{contract: contract}, CREATE2FactoryTronFilterer: CREATE2FactoryTronFilterer{contract: contract}}, nil
}

// NewCREATE2FactoryTronCaller creates a new read-only instance of CREATE2FactoryTron, bound to a specific deployed contract.
func NewCREATE2FactoryTronCaller(address common.Address, caller bind.ContractCaller) (*CREATE2FactoryTronCaller, error) {
	contract, err := bindCREATE2FactoryTron(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTronCaller{contract: contract}, nil
}

// NewCREATE2FactoryTronTransactor creates a new write-only instance of CREATE2FactoryTron, bound to a specific deployed contract.
func NewCREATE2FactoryTronTransactor(address common.Address, transactor bind.ContractTransactor) (*CREATE2FactoryTronTransactor, error) {
	contract, err := bindCREATE2FactoryTron(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTronTransactor{contract: contract}, nil
}

// NewCREATE2FactoryTronFilterer creates a new log filterer instance of CREATE2FactoryTron, bound to a specific deployed contract.
func NewCREATE2FactoryTronFilterer(address common.Address, filterer bind.ContractFilterer) (*CREATE2FactoryTronFilterer, error) {
	contract, err := bindCREATE2FactoryTron(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTronFilterer{contract: contract}, nil
}

// bindCREATE2FactoryTron binds a generic wrapper to an already deployed contract.
func bindCREATE2FactoryTron(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := CREATE2FactoryTronMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_CREATE2FactoryTron *CREATE2FactoryTronRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _CREATE2FactoryTron.Contract.CREATE2FactoryTronCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_CREATE2FactoryTron *CREATE2FactoryTronRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.CREATE2FactoryTronTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_CREATE2FactoryTron *CREATE2FactoryTronRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.CREATE2FactoryTronTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_CREATE2FactoryTron *CREATE2FactoryTronCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _CREATE2FactoryTron.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.contract.Transact(opts, method, params...)
}

// ComputeAddress is a free data retrieval call binding the contract method 0x3e4b9f7a.
//
// Solidity: function computeAddress(bytes creationCode, bytes32 salt) view returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronCaller) ComputeAddress(opts *bind.CallOpts, creationCode []byte, salt [32]byte) (common.Address, error) {
	var out []interface{}
	err := _CREATE2FactoryTron.contract.Call(opts, &out, "computeAddress", creationCode, salt)

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// ComputeAddress is a free data retrieval call binding the contract method 0x3e4b9f7a.
//
// Solidity: function computeAddress(bytes creationCode, bytes32 salt) view returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) ComputeAddress(creationCode []byte, salt [32]byte) (common.Address, error) {
	return _CREATE2FactoryTron.Contract.ComputeAddress(&_CREATE2FactoryTron.CallOpts, creationCode, salt)
}

// ComputeAddress is a free data retrieval call binding the contract method 0x3e4b9f7a.
//
// Solidity: function computeAddress(bytes creationCode, bytes32 salt) view returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronCallerSession) ComputeAddress(creationCode []byte, salt [32]byte) (common.Address, error) {
	return _CREATE2FactoryTron.Contract.ComputeAddress(&_CREATE2FactoryTron.CallOpts, creationCode, salt)
}

// GetAllowList is a free data retrieval call binding the contract method 0xa7cd63b7.
//
// Solidity: function getAllowList() view returns(address[])
func (_CREATE2FactoryTron *CREATE2FactoryTronCaller) GetAllowList(opts *bind.CallOpts) ([]common.Address, error) {
	var out []interface{}
	err := _CREATE2FactoryTron.contract.Call(opts, &out, "getAllowList")

	if err != nil {
		return *new([]common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new([]common.Address)).(*[]common.Address)

	return out0, err

}

// GetAllowList is a free data retrieval call binding the contract method 0xa7cd63b7.
//
// Solidity: function getAllowList() view returns(address[])
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) GetAllowList() ([]common.Address, error) {
	return _CREATE2FactoryTron.Contract.GetAllowList(&_CREATE2FactoryTron.CallOpts)
}

// GetAllowList is a free data retrieval call binding the contract method 0xa7cd63b7.
//
// Solidity: function getAllowList() view returns(address[])
func (_CREATE2FactoryTron *CREATE2FactoryTronCallerSession) GetAllowList() ([]common.Address, error) {
	return _CREATE2FactoryTron.Contract.GetAllowList(&_CREATE2FactoryTron.CallOpts)
}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronCaller) Owner(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _CREATE2FactoryTron.contract.Call(opts, &out, "owner")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) Owner() (common.Address, error) {
	return _CREATE2FactoryTron.Contract.Owner(&_CREATE2FactoryTron.CallOpts)
}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronCallerSession) Owner() (common.Address, error) {
	return _CREATE2FactoryTron.Contract.Owner(&_CREATE2FactoryTron.CallOpts)
}

// TypeAndVersion is a free data retrieval call binding the contract method 0x181f5a77.
//
// Solidity: function typeAndVersion() view returns(string)
func (_CREATE2FactoryTron *CREATE2FactoryTronCaller) TypeAndVersion(opts *bind.CallOpts) (string, error) {
	var out []interface{}
	err := _CREATE2FactoryTron.contract.Call(opts, &out, "typeAndVersion")

	if err != nil {
		return *new(string), err
	}

	out0 := *abi.ConvertType(out[0], new(string)).(*string)

	return out0, err

}

// TypeAndVersion is a free data retrieval call binding the contract method 0x181f5a77.
//
// Solidity: function typeAndVersion() view returns(string)
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) TypeAndVersion() (string, error) {
	return _CREATE2FactoryTron.Contract.TypeAndVersion(&_CREATE2FactoryTron.CallOpts)
}

// TypeAndVersion is a free data retrieval call binding the contract method 0x181f5a77.
//
// Solidity: function typeAndVersion() view returns(string)
func (_CREATE2FactoryTron *CREATE2FactoryTronCallerSession) TypeAndVersion() (string, error) {
	return _CREATE2FactoryTron.Contract.TypeAndVersion(&_CREATE2FactoryTron.CallOpts)
}

// AcceptOwnership is a paid mutator transaction binding the contract method 0x79ba5097.
//
// Solidity: function acceptOwnership() returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactor) AcceptOwnership(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _CREATE2FactoryTron.contract.Transact(opts, "acceptOwnership")
}

// AcceptOwnership is a paid mutator transaction binding the contract method 0x79ba5097.
//
// Solidity: function acceptOwnership() returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) AcceptOwnership() (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.AcceptOwnership(&_CREATE2FactoryTron.TransactOpts)
}

// AcceptOwnership is a paid mutator transaction binding the contract method 0x79ba5097.
//
// Solidity: function acceptOwnership() returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactorSession) AcceptOwnership() (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.AcceptOwnership(&_CREATE2FactoryTron.TransactOpts)
}

// ApplyAllowListUpdates is a paid mutator transaction binding the contract method 0x54c8a4f3.
//
// Solidity: function applyAllowListUpdates(address[] removes, address[] adds) returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactor) ApplyAllowListUpdates(opts *bind.TransactOpts, removes []common.Address, adds []common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.contract.Transact(opts, "applyAllowListUpdates", removes, adds)
}

// ApplyAllowListUpdates is a paid mutator transaction binding the contract method 0x54c8a4f3.
//
// Solidity: function applyAllowListUpdates(address[] removes, address[] adds) returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) ApplyAllowListUpdates(removes []common.Address, adds []common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.ApplyAllowListUpdates(&_CREATE2FactoryTron.TransactOpts, removes, adds)
}

// ApplyAllowListUpdates is a paid mutator transaction binding the contract method 0x54c8a4f3.
//
// Solidity: function applyAllowListUpdates(address[] removes, address[] adds) returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactorSession) ApplyAllowListUpdates(removes []common.Address, adds []common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.ApplyAllowListUpdates(&_CREATE2FactoryTron.TransactOpts, removes, adds)
}

// CreateAndCall is a paid mutator transaction binding the contract method 0xe4a9848d.
//
// Solidity: function createAndCall(bytes creationCode, bytes32 salt, bytes[] calls) returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactor) CreateAndCall(opts *bind.TransactOpts, creationCode []byte, salt [32]byte, calls [][]byte) (*types.Transaction, error) {
	return _CREATE2FactoryTron.contract.Transact(opts, "createAndCall", creationCode, salt, calls)
}

// CreateAndCall is a paid mutator transaction binding the contract method 0xe4a9848d.
//
// Solidity: function createAndCall(bytes creationCode, bytes32 salt, bytes[] calls) returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) CreateAndCall(creationCode []byte, salt [32]byte, calls [][]byte) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.CreateAndCall(&_CREATE2FactoryTron.TransactOpts, creationCode, salt, calls)
}

// CreateAndCall is a paid mutator transaction binding the contract method 0xe4a9848d.
//
// Solidity: function createAndCall(bytes creationCode, bytes32 salt, bytes[] calls) returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactorSession) CreateAndCall(creationCode []byte, salt [32]byte, calls [][]byte) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.CreateAndCall(&_CREATE2FactoryTron.TransactOpts, creationCode, salt, calls)
}

// CreateAndTransferOwnership is a paid mutator transaction binding the contract method 0x81b72a66.
//
// Solidity: function createAndTransferOwnership(bytes creationCode, bytes32 salt, address to) returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactor) CreateAndTransferOwnership(opts *bind.TransactOpts, creationCode []byte, salt [32]byte, to common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.contract.Transact(opts, "createAndTransferOwnership", creationCode, salt, to)
}

// CreateAndTransferOwnership is a paid mutator transaction binding the contract method 0x81b72a66.
//
// Solidity: function createAndTransferOwnership(bytes creationCode, bytes32 salt, address to) returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) CreateAndTransferOwnership(creationCode []byte, salt [32]byte, to common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.CreateAndTransferOwnership(&_CREATE2FactoryTron.TransactOpts, creationCode, salt, to)
}

// CreateAndTransferOwnership is a paid mutator transaction binding the contract method 0x81b72a66.
//
// Solidity: function createAndTransferOwnership(bytes creationCode, bytes32 salt, address to) returns(address)
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactorSession) CreateAndTransferOwnership(creationCode []byte, salt [32]byte, to common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.CreateAndTransferOwnership(&_CREATE2FactoryTron.TransactOpts, creationCode, salt, to)
}

// TransferOwnership is a paid mutator transaction binding the contract method 0xf2fde38b.
//
// Solidity: function transferOwnership(address to) returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactor) TransferOwnership(opts *bind.TransactOpts, to common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.contract.Transact(opts, "transferOwnership", to)
}

// TransferOwnership is a paid mutator transaction binding the contract method 0xf2fde38b.
//
// Solidity: function transferOwnership(address to) returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronSession) TransferOwnership(to common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.TransferOwnership(&_CREATE2FactoryTron.TransactOpts, to)
}

// TransferOwnership is a paid mutator transaction binding the contract method 0xf2fde38b.
//
// Solidity: function transferOwnership(address to) returns()
func (_CREATE2FactoryTron *CREATE2FactoryTronTransactorSession) TransferOwnership(to common.Address) (*types.Transaction, error) {
	return _CREATE2FactoryTron.Contract.TransferOwnership(&_CREATE2FactoryTron.TransactOpts, to)
}

// CREATE2FactoryTronCallerAddedIterator is returned from FilterCallerAdded and is used to iterate over the raw logs and unpacked data for CallerAdded events raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronCallerAddedIterator struct {
	Event *CREATE2FactoryTronCallerAdded // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *CREATE2FactoryTronCallerAddedIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(CREATE2FactoryTronCallerAdded)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(CREATE2FactoryTronCallerAdded)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *CREATE2FactoryTronCallerAddedIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *CREATE2FactoryTronCallerAddedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// CREATE2FactoryTronCallerAdded represents a CallerAdded event raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronCallerAdded struct {
	Caller common.Address
	Raw    types.Log // Blockchain specific contextual infos
}

// FilterCallerAdded is a free log retrieval operation binding the contract event 0xf7762e85af7b409451f9a76004c5f755642902434eb11351ae67eb9746888b69.
//
// Solidity: event CallerAdded(address indexed caller)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) FilterCallerAdded(opts *bind.FilterOpts, caller []common.Address) (*CREATE2FactoryTronCallerAddedIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.FilterLogs(opts, "CallerAdded", callerRule)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTronCallerAddedIterator{contract: _CREATE2FactoryTron.contract, event: "CallerAdded", logs: logs, sub: sub}, nil
}

// WatchCallerAdded is a free log subscription operation binding the contract event 0xf7762e85af7b409451f9a76004c5f755642902434eb11351ae67eb9746888b69.
//
// Solidity: event CallerAdded(address indexed caller)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) WatchCallerAdded(opts *bind.WatchOpts, sink chan<- *CREATE2FactoryTronCallerAdded, caller []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.WatchLogs(opts, "CallerAdded", callerRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(CREATE2FactoryTronCallerAdded)
				if err := _CREATE2FactoryTron.contract.UnpackLog(event, "CallerAdded", log); err != nil {
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseCallerAdded is a log parse operation binding the contract event 0xf7762e85af7b409451f9a76004c5f755642902434eb11351ae67eb9746888b69.
//
// Solidity: event CallerAdded(address indexed caller)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) ParseCallerAdded(log types.Log) (*CREATE2FactoryTronCallerAdded, error) {
	event := new(CREATE2FactoryTronCallerAdded)
	if err := _CREATE2FactoryTron.contract.UnpackLog(event, "CallerAdded", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// CREATE2FactoryTronCallerRemovedIterator is returned from FilterCallerRemoved and is used to iterate over the raw logs and unpacked data for CallerRemoved events raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronCallerRemovedIterator struct {
	Event *CREATE2FactoryTronCallerRemoved // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *CREATE2FactoryTronCallerRemovedIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(CREATE2FactoryTronCallerRemoved)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(CREATE2FactoryTronCallerRemoved)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *CREATE2FactoryTronCallerRemovedIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *CREATE2FactoryTronCallerRemovedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// CREATE2FactoryTronCallerRemoved represents a CallerRemoved event raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronCallerRemoved struct {
	Caller common.Address
	Raw    types.Log // Blockchain specific contextual infos
}

// FilterCallerRemoved is a free log retrieval operation binding the contract event 0x50c35a67b454d38c20800d5b55e320f58f4c9c86a28d8ab20f03045d1a38d99a.
//
// Solidity: event CallerRemoved(address indexed caller)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) FilterCallerRemoved(opts *bind.FilterOpts, caller []common.Address) (*CREATE2FactoryTronCallerRemovedIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.FilterLogs(opts, "CallerRemoved", callerRule)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTronCallerRemovedIterator{contract: _CREATE2FactoryTron.contract, event: "CallerRemoved", logs: logs, sub: sub}, nil
}

// WatchCallerRemoved is a free log subscription operation binding the contract event 0x50c35a67b454d38c20800d5b55e320f58f4c9c86a28d8ab20f03045d1a38d99a.
//
// Solidity: event CallerRemoved(address indexed caller)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) WatchCallerRemoved(opts *bind.WatchOpts, sink chan<- *CREATE2FactoryTronCallerRemoved, caller []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.WatchLogs(opts, "CallerRemoved", callerRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(CREATE2FactoryTronCallerRemoved)
				if err := _CREATE2FactoryTron.contract.UnpackLog(event, "CallerRemoved", log); err != nil {
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseCallerRemoved is a log parse operation binding the contract event 0x50c35a67b454d38c20800d5b55e320f58f4c9c86a28d8ab20f03045d1a38d99a.
//
// Solidity: event CallerRemoved(address indexed caller)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) ParseCallerRemoved(log types.Log) (*CREATE2FactoryTronCallerRemoved, error) {
	event := new(CREATE2FactoryTronCallerRemoved)
	if err := _CREATE2FactoryTron.contract.UnpackLog(event, "CallerRemoved", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// CREATE2FactoryTronContractDeployedIterator is returned from FilterContractDeployed and is used to iterate over the raw logs and unpacked data for ContractDeployed events raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronContractDeployedIterator struct {
	Event *CREATE2FactoryTronContractDeployed // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *CREATE2FactoryTronContractDeployedIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(CREATE2FactoryTronContractDeployed)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(CREATE2FactoryTronContractDeployed)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *CREATE2FactoryTronContractDeployedIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *CREATE2FactoryTronContractDeployedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// CREATE2FactoryTronContractDeployed represents a ContractDeployed event raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronContractDeployed struct {
	ContractAddress common.Address
	Raw             types.Log // Blockchain specific contextual infos
}

// FilterContractDeployed is a free log retrieval operation binding the contract event 0x8ffcdc15a283d706d38281f500270d8b5a656918f555de0913d7455e3e6bc1bf.
//
// Solidity: event ContractDeployed(address indexed contractAddress)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) FilterContractDeployed(opts *bind.FilterOpts, contractAddress []common.Address) (*CREATE2FactoryTronContractDeployedIterator, error) {

	var contractAddressRule []interface{}
	for _, contractAddressItem := range contractAddress {
		contractAddressRule = append(contractAddressRule, contractAddressItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.FilterLogs(opts, "ContractDeployed", contractAddressRule)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTronContractDeployedIterator{contract: _CREATE2FactoryTron.contract, event: "ContractDeployed", logs: logs, sub: sub}, nil
}

// WatchContractDeployed is a free log subscription operation binding the contract event 0x8ffcdc15a283d706d38281f500270d8b5a656918f555de0913d7455e3e6bc1bf.
//
// Solidity: event ContractDeployed(address indexed contractAddress)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) WatchContractDeployed(opts *bind.WatchOpts, sink chan<- *CREATE2FactoryTronContractDeployed, contractAddress []common.Address) (event.Subscription, error) {

	var contractAddressRule []interface{}
	for _, contractAddressItem := range contractAddress {
		contractAddressRule = append(contractAddressRule, contractAddressItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.WatchLogs(opts, "ContractDeployed", contractAddressRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(CREATE2FactoryTronContractDeployed)
				if err := _CREATE2FactoryTron.contract.UnpackLog(event, "ContractDeployed", log); err != nil {
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseContractDeployed is a log parse operation binding the contract event 0x8ffcdc15a283d706d38281f500270d8b5a656918f555de0913d7455e3e6bc1bf.
//
// Solidity: event ContractDeployed(address indexed contractAddress)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) ParseContractDeployed(log types.Log) (*CREATE2FactoryTronContractDeployed, error) {
	event := new(CREATE2FactoryTronContractDeployed)
	if err := _CREATE2FactoryTron.contract.UnpackLog(event, "ContractDeployed", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// CREATE2FactoryTronOwnershipTransferRequestedIterator is returned from FilterOwnershipTransferRequested and is used to iterate over the raw logs and unpacked data for OwnershipTransferRequested events raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronOwnershipTransferRequestedIterator struct {
	Event *CREATE2FactoryTronOwnershipTransferRequested // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *CREATE2FactoryTronOwnershipTransferRequestedIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(CREATE2FactoryTronOwnershipTransferRequested)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(CREATE2FactoryTronOwnershipTransferRequested)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *CREATE2FactoryTronOwnershipTransferRequestedIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *CREATE2FactoryTronOwnershipTransferRequestedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// CREATE2FactoryTronOwnershipTransferRequested represents a OwnershipTransferRequested event raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronOwnershipTransferRequested struct {
	From common.Address
	To   common.Address
	Raw  types.Log // Blockchain specific contextual infos
}

// FilterOwnershipTransferRequested is a free log retrieval operation binding the contract event 0xed8889f560326eb138920d842192f0eb3dd22b4f139c87a2c57538e05bae1278.
//
// Solidity: event OwnershipTransferRequested(address indexed from, address indexed to)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) FilterOwnershipTransferRequested(opts *bind.FilterOpts, from []common.Address, to []common.Address) (*CREATE2FactoryTronOwnershipTransferRequestedIterator, error) {

	var fromRule []interface{}
	for _, fromItem := range from {
		fromRule = append(fromRule, fromItem)
	}
	var toRule []interface{}
	for _, toItem := range to {
		toRule = append(toRule, toItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.FilterLogs(opts, "OwnershipTransferRequested", fromRule, toRule)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTronOwnershipTransferRequestedIterator{contract: _CREATE2FactoryTron.contract, event: "OwnershipTransferRequested", logs: logs, sub: sub}, nil
}

// WatchOwnershipTransferRequested is a free log subscription operation binding the contract event 0xed8889f560326eb138920d842192f0eb3dd22b4f139c87a2c57538e05bae1278.
//
// Solidity: event OwnershipTransferRequested(address indexed from, address indexed to)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) WatchOwnershipTransferRequested(opts *bind.WatchOpts, sink chan<- *CREATE2FactoryTronOwnershipTransferRequested, from []common.Address, to []common.Address) (event.Subscription, error) {

	var fromRule []interface{}
	for _, fromItem := range from {
		fromRule = append(fromRule, fromItem)
	}
	var toRule []interface{}
	for _, toItem := range to {
		toRule = append(toRule, toItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.WatchLogs(opts, "OwnershipTransferRequested", fromRule, toRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(CREATE2FactoryTronOwnershipTransferRequested)
				if err := _CREATE2FactoryTron.contract.UnpackLog(event, "OwnershipTransferRequested", log); err != nil {
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseOwnershipTransferRequested is a log parse operation binding the contract event 0xed8889f560326eb138920d842192f0eb3dd22b4f139c87a2c57538e05bae1278.
//
// Solidity: event OwnershipTransferRequested(address indexed from, address indexed to)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) ParseOwnershipTransferRequested(log types.Log) (*CREATE2FactoryTronOwnershipTransferRequested, error) {
	event := new(CREATE2FactoryTronOwnershipTransferRequested)
	if err := _CREATE2FactoryTron.contract.UnpackLog(event, "OwnershipTransferRequested", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// CREATE2FactoryTronOwnershipTransferredIterator is returned from FilterOwnershipTransferred and is used to iterate over the raw logs and unpacked data for OwnershipTransferred events raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronOwnershipTransferredIterator struct {
	Event *CREATE2FactoryTronOwnershipTransferred // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *CREATE2FactoryTronOwnershipTransferredIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(CREATE2FactoryTronOwnershipTransferred)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(CREATE2FactoryTronOwnershipTransferred)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *CREATE2FactoryTronOwnershipTransferredIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *CREATE2FactoryTronOwnershipTransferredIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// CREATE2FactoryTronOwnershipTransferred represents a OwnershipTransferred event raised by the CREATE2FactoryTron contract.
type CREATE2FactoryTronOwnershipTransferred struct {
	From common.Address
	To   common.Address
	Raw  types.Log // Blockchain specific contextual infos
}

// FilterOwnershipTransferred is a free log retrieval operation binding the contract event 0x8be0079c531659141344cd1fd0a4f28419497f9722a3daafe3b4186f6b6457e0.
//
// Solidity: event OwnershipTransferred(address indexed from, address indexed to)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) FilterOwnershipTransferred(opts *bind.FilterOpts, from []common.Address, to []common.Address) (*CREATE2FactoryTronOwnershipTransferredIterator, error) {

	var fromRule []interface{}
	for _, fromItem := range from {
		fromRule = append(fromRule, fromItem)
	}
	var toRule []interface{}
	for _, toItem := range to {
		toRule = append(toRule, toItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.FilterLogs(opts, "OwnershipTransferred", fromRule, toRule)
	if err != nil {
		return nil, err
	}
	return &CREATE2FactoryTronOwnershipTransferredIterator{contract: _CREATE2FactoryTron.contract, event: "OwnershipTransferred", logs: logs, sub: sub}, nil
}

// WatchOwnershipTransferred is a free log subscription operation binding the contract event 0x8be0079c531659141344cd1fd0a4f28419497f9722a3daafe3b4186f6b6457e0.
//
// Solidity: event OwnershipTransferred(address indexed from, address indexed to)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) WatchOwnershipTransferred(opts *bind.WatchOpts, sink chan<- *CREATE2FactoryTronOwnershipTransferred, from []common.Address, to []common.Address) (event.Subscription, error) {

	var fromRule []interface{}
	for _, fromItem := range from {
		fromRule = append(fromRule, fromItem)
	}
	var toRule []interface{}
	for _, toItem := range to {
		toRule = append(toRule, toItem)
	}

	logs, sub, err := _CREATE2FactoryTron.contract.WatchLogs(opts, "OwnershipTransferred", fromRule, toRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(CREATE2FactoryTronOwnershipTransferred)
				if err := _CREATE2FactoryTron.contract.UnpackLog(event, "OwnershipTransferred", log); err != nil {
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseOwnershipTransferred is a log parse operation binding the contract event 0x8be0079c531659141344cd1fd0a4f28419497f9722a3daafe3b4186f6b6457e0.
//
// Solidity: event OwnershipTransferred(address indexed from, address indexed to)
func (_CREATE2FactoryTron *CREATE2FactoryTronFilterer) ParseOwnershipTransferred(log types.Log) (*CREATE2FactoryTronOwnershipTransferred, error) {
	event := new(CREATE2FactoryTronOwnershipTransferred)
	if err := _CREATE2FactoryTron.contract.UnpackLog(event, "OwnershipTransferred", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}
