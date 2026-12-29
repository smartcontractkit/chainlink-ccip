// Code generated - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package erc20_burn_box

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

type AuthorizedCallersAuthorizedCallerArgs struct {
	AddedCallers   []common.Address
	RemovedCallers []common.Address
}

var ERC20BurnBoxMetaData = &bind.MetaData{
	ABI: "[{\"type\":\"constructor\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"acceptOwnership\",\"inputs\":[],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"applyAuthorizedCallerUpdates\",\"inputs\":[{\"name\":\"authorizedCallerArgs\",\"type\":\"tuple\",\"internalType\":\"struct AuthorizedCallers.AuthorizedCallerArgs\",\"components\":[{\"name\":\"addedCallers\",\"type\":\"address[]\",\"internalType\":\"address[]\"},{\"name\":\"removedCallers\",\"type\":\"address[]\",\"internalType\":\"address[]\"}]}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"applyChainSelectorUpdates\",\"inputs\":[{\"name\":\"chainSelectorsToRemove\",\"type\":\"uint64[]\",\"internalType\":\"uint64[]\"},{\"name\":\"chainSelectorsToAdd\",\"type\":\"uint64[]\",\"internalType\":\"uint64[]\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"deposit\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"remoteChainSelector\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"getAllAuthorizedCallers\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address[]\",\"internalType\":\"address[]\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getAllowedChainSelectors\",\"inputs\":[],\"outputs\":[{\"name\":\"chainSelectors\",\"type\":\"uint64[]\",\"internalType\":\"uint64[]\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getToken\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"contract IERC20\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isChainSelectorAllowed\",\"inputs\":[{\"name\":\"remoteChainSelector\",\"type\":\"uint64\",\"internalType\":\"uint64\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isTokenSupported\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"owner\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"transferOwnership\",\"inputs\":[{\"name\":\"to\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"typeAndVersion\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"string\",\"internalType\":\"string\"}],\"stateMutability\":\"pure\"},{\"type\":\"function\",\"name\":\"withdraw\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"remoteChainSelector\",\"type\":\"uint64\",\"internalType\":\"uint64\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"recipient\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"event\",\"name\":\"AuthorizedCallerAdded\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":false,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"AuthorizedCallerRemoved\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":false,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"ChainSelectorAdded\",\"inputs\":[{\"name\":\"chainSelector\",\"type\":\"uint64\",\"indexed\":true,\"internalType\":\"uint64\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"ChainSelectorRemoved\",\"inputs\":[{\"name\":\"chainSelector\",\"type\":\"uint64\",\"indexed\":true,\"internalType\":\"uint64\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Deposit\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"depositor\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"OwnershipTransferRequested\",\"inputs\":[{\"name\":\"from\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"to\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"OwnershipTransferred\",\"inputs\":[{\"name\":\"from\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"to\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Withdrawal\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"recipient\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"error\",\"name\":\"CannotTransferToSelf\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"ChainSelectorAlreadyAllowed\",\"inputs\":[{\"name\":\"remoteChainSelector\",\"type\":\"uint64\",\"internalType\":\"uint64\"}]},{\"type\":\"error\",\"name\":\"ChainSelectorNotAllowed\",\"inputs\":[{\"name\":\"remoteChainSelector\",\"type\":\"uint64\",\"internalType\":\"uint64\"}]},{\"type\":\"error\",\"name\":\"InsufficientBalance\",\"inputs\":[{\"name\":\"requested\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"available\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"type\":\"error\",\"name\":\"MustBeProposedOwner\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"OnlyCallableByOwner\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"OwnerCannotBeZero\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"RecipientCannotBeZeroAddress\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"TokenAmountCannotBeZero\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"UnauthorizedCaller\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"internalType\":\"address\"}]},{\"type\":\"error\",\"name\":\"UnsupportedToken\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"}]},{\"type\":\"error\",\"name\":\"ZeroAddressNotAllowed\",\"inputs\":[]}]",
	Bin: "0x60a0604052346101d9576117c96020813803918261001c816101de565b9384928339810103126101d957516001600160a01b038116908190036101d957602090610048826101de565b9160008352600036813733156101c857600180546001600160a01b03191633179055610073816101de565b60008152600036813760408051949085016001600160401b038111868210176101b2576040528452808285015260005b815181101561010a576001906001600160a01b036100c18285610203565b5116846100cd82610245565b6100da575b5050016100a3565b7fc3803387881faad271c47728894e3e36fac830ffc8602ca6fc07733cbda7758091604051908152a138846100d2565b5050915160005b8151811015610182576001600160a01b0361012c8284610203565b5116908115610171577feb1b9b92e50b7f88f9ff25d56765095ac6e91540eee214906f4036a908ffbdef8583610163600195610343565b50604051908152a101610111565b6342bcdf7f60e11b60005260046000fd5b8280156101715760805260405161142590816103a4823960805181818161063901528181610afe0152610fb10152f35b634e487b7160e01b600052604160045260246000fd5b639b15e16f60e01b60005260046000fd5b600080fd5b6040519190601f01601f191682016001600160401b038111838210176101b257604052565b80518210156102175760209160051b010190565b634e487b7160e01b600052603260045260246000fd5b80548210156102175760005260206000200190600090565b600081815260036020526040902054801561033c57600019810181811161032657600254600019810191908211610326578082036102d5575b50505060025480156102bf576000190161029981600261022d565b8154906000199060031b1b19169055600255600052600360205260006040812055600190565b634e487b7160e01b600052603160045260246000fd5b61030e6102e66102f793600261022d565b90549060031b1c928392600261022d565b819391549060031b91821b91600019901b19161790565b9055600052600360205260406000205538808061027e565b634e487b7160e01b600052601160045260246000fd5b5050600090565b8060005260036020526040600020541560001461039d57600254680100000000000000008110156101b2576103846102f7826001859401600255600261022d565b9055600254906000526003602052604060002055600190565b5060009056fe6080604052600436101561001257600080fd5b6000803560e01c8063018ed57314610bf2578063181f5a7714610b2257806321df0da714610ab35780632451a627146109e757806362000f911461084f5780636a7d0d08146107f057806374fd18ac1461065e57806375151b63146105ce57806379ba5097146104e95780638da5cb5b1461049757806391a2749a146102a5578063a36a7fee1461019b5763f2fde38b146100ac57600080fd5b346101985760207ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc3601126101985773ffffffffffffffffffffffffffffffffffffffff6100f8610d88565b610100610f32565b1633811461017057807fffffffffffffffffffffffff000000000000000000000000000000000000000083541617825573ffffffffffffffffffffffffffffffffffffffff600154167fed8889f560326eb138920d842192f0eb3dd22b4f139c87a2c57538e05bae12788380a380f35b6004827fdad89dca000000000000000000000000000000000000000000000000000000008152fd5b80fd5b50346101985760607ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc360112610198576101d3610d88565b73ffffffffffffffffffffffffffffffffffffffff6101f0610d71565b916101ff604435809483610f7d565b16803b15610296576040517f79cc6790000000000000000000000000000000000000000000000000000000008152336004820152602481018390528390818160448183875af1801561029a57610281575b50506040519182527f5548c837ab068cf56a2c2479df0882a4922fd203edb7517321831d95078c5f6260203393a380f35b8161028b91610df6565b610296578238610250565b8280fd5b6040513d84823e3d90fd5b50346101985760207ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc3601126101985760043567ffffffffffffffff81116104935760407ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc8236030112610493576040519061032082610dab565b806004013567ffffffffffffffff811161048f576103449060043691840101610e4f565b825260248101359067ffffffffffffffff821161048f57600461036a9236920101610e4f565b60208201908152610379610f32565b5191805b83518110156103f0578073ffffffffffffffffffffffffffffffffffffffff6103a860019387610eca565b51166103b381611348565b6103bf575b500161037d565b60207fc3803387881faad271c47728894e3e36fac830ffc8602ca6fc07733cbda7758091604051908152a1386103b8565b509051815b815181101561048b5773ffffffffffffffffffffffffffffffffffffffff61041d8284610eca565b5116801561046357907feb1b9b92e50b7f88f9ff25d56765095ac6e91540eee214906f4036a908ffbdef60208361045560019561130f565b50604051908152a1016103f5565b6004847f8579befe000000000000000000000000000000000000000000000000000000008152fd5b8280f35b8380fd5b5080fd5b503461019857807ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc36011261019857602073ffffffffffffffffffffffffffffffffffffffff60015416604051908152f35b503461019857807ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc36011261019857805473ffffffffffffffffffffffffffffffffffffffff811633036105a6577fffffffffffffffffffffffff000000000000000000000000000000000000000060015491338284161760015516825573ffffffffffffffffffffffffffffffffffffffff3391167f8be0079c531659141344cd1fd0a4f28419497f9722a3daafe3b4186f6b6457e08380a380f35b6004827f02b543c6000000000000000000000000000000000000000000000000000000008152fd5b50346101985760207ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc360112610198576020610608610d88565b73ffffffffffffffffffffffffffffffffffffffff604051911673ffffffffffffffffffffffffffffffffffffffff7f000000000000000000000000000000000000000000000000000000000000000016148152f35b50346101985760807ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc36011261019857610696610d88565b61069e610d71565b906044356064359173ffffffffffffffffffffffffffffffffffffffff8316938484036107ec57826106d09183610f7d565b83156107c45773ffffffffffffffffffffffffffffffffffffffff169184833b15610198576040517f40c10f1900000000000000000000000000000000000000000000000000000000815273ffffffffffffffffffffffffffffffffffffffff929092166004830152602482018390528160448183875af180156107b957610782575b5060207f2717ead6b9200dd235aad468c9809ea400fe33ac69b5bfaa6d3e90fc922b639891604051908152a380f35b846107b17f2717ead6b9200dd235aad468c9809ea400fe33ac69b5bfaa6d3e90fc922b63989396602093610df6565b949150610753565b6040513d87823e3d90fd5b6004857fd8707052000000000000000000000000000000000000000000000000000000008152fd5b8580fd5b50346101985760207ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc3601126101985760043567ffffffffffffffff811680910361049357816040916020935081526005835220541515604051908152f35b50346101985760407ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc3601126101985760043567ffffffffffffffff81116104935761089f903690600401610d3b565b9060243567ffffffffffffffff811161048f576108c0903690600401610d3b565b9190926108cb610f32565b845b81811061096857505050825b8181106108e4578380f35b67ffffffffffffffff6109006108fb838587610f0d565b610f1d565b1661090a816112d0565b1561093d57906001917f6ce9b4dda1a396a1e08009bbd610b75b33f10171ca06d9d261959738596364a98680a2016108d9565b7ff6a96e3a000000000000000000000000000000000000000000000000000000008552600452602484fd5b67ffffffffffffffff61097f6108fb838587610f0d565b166109898161116a565b156109bc57906001917f489cbdb4a41d0f01921ac1a9b59baf9d844209be7a4145cf4dade327c45f00968880a2016108cd565b7f57b1f5cc000000000000000000000000000000000000000000000000000000008752600452602486fd5b503461019857807ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc36011261019857604051600254808252602082018091600285526020852090855b818110610a9d5750505082610a46910383610df6565b604051928392602084019060208552518091526040840192915b818110610a6e575050500390f35b825173ffffffffffffffffffffffffffffffffffffffff16845285945060209384019390920191600101610a60565b8254845260209093019260019283019201610a30565b503461019857807ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc36011261019857602060405173ffffffffffffffffffffffffffffffffffffffff7f0000000000000000000000000000000000000000000000000000000000000000168152f35b503461019857807ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc36011261019857604051610b5d81610dab565b601281527f45524332304275726e426f7820322e322e3000000000000000000000000000006020820152604051809260208252825192836020840152815b848110610bda575050601f837fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffe092604080968601015201168101030190f35b60208282018101516040888401015286945001610b9b565b503461019857807ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffc36011261019857604051906004548083528260208101600484526020842092845b818110610d22575050610c5092500383610df6565b8151610c74610c5e82610e37565b91610c6c6040519384610df6565b808352610e37565b917fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffe0602083019301368437805b8451811015610cd3578067ffffffffffffffff610cc060019388610eca565b5116610ccc8286610eca565b5201610ca1565b50925090604051928392602084019060208552518091526040840192915b818110610cff575050500390f35b825167ffffffffffffffff16845285945060209384019390920191600101610cf1565b8454835260019485019487945060209093019201610c3b565b9181601f84011215610d6c5782359167ffffffffffffffff8311610d6c576020808501948460051b010111610d6c57565b600080fd5b6024359067ffffffffffffffff82168203610d6c57565b6004359073ffffffffffffffffffffffffffffffffffffffff82168203610d6c57565b6040810190811067ffffffffffffffff821117610dc757604052565b7f4e487b7100000000000000000000000000000000000000000000000000000000600052604160045260246000fd5b90601f7fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffe0910116810190811067ffffffffffffffff821117610dc757604052565b67ffffffffffffffff8111610dc75760051b60200190565b9080601f83011215610d6c57813590610e6782610e37565b92610e756040519485610df6565b82845260208085019360051b820101918211610d6c57602001915b818310610e9d5750505090565b823573ffffffffffffffffffffffffffffffffffffffff81168103610d6c57815260209283019201610e90565b8051821015610ede5760209160051b010190565b7f4e487b7100000000000000000000000000000000000000000000000000000000600052603260045260246000fd5b9190811015610ede5760051b0190565b3567ffffffffffffffff81168103610d6c5790565b73ffffffffffffffffffffffffffffffffffffffff600154163303610f5357565b7f2b5c74de0000000000000000000000000000000000000000000000000000000060005260046000fd5b9091156110955773ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff7f0000000000000000000000000000000000000000000000000000000000000000168103611068575067ffffffffffffffff168060005260056020526040600020541561103b57503360005260036020526040600020541561100d57565b7fd86ad9cf000000000000000000000000000000000000000000000000000000006000523360045260246000fd5b7f57b1f5cc0000000000000000000000000000000000000000000000000000000060005260045260246000fd5b7fbf16aab60000000000000000000000000000000000000000000000000000000060005260045260246000fd5b7f8b1fa9dd0000000000000000000000000000000000000000000000000000000060005260046000fd5b8054821015610ede5760005260206000200190600090565b8054801561113b577fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff019061110c82826110bf565b7fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff82549160031b1b1916905555565b7f4e487b7100000000000000000000000000000000000000000000000000000000600052603160045260246000fd5b600081815260056020526040902054801561129e577fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff810181811161126f57600454907fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff820191821161126f57818103611200575b5050506111ec60046110d7565b600052600560205260006040812055600190565b6112576112116112229360046110bf565b90549060031b1c92839260046110bf565b81939154907fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff9060031b92831b921b19161790565b905560005260056020526040600020553880806111df565b7f4e487b7100000000000000000000000000000000000000000000000000000000600052601160045260246000fd5b5050600090565b80549068010000000000000000821015610dc757816112229160016112cc940181556110bf565b9055565b80600052600560205260406000205415600014611309576112f28160046112a5565b600454906000526005602052604060002055600190565b50600090565b80600052600360205260406000205415600014611309576113318160026112a5565b600254906000526003602052604060002055600190565b600081815260036020526040902054801561129e577fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff810181811161126f57600254907fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff820191821161126f578082036113de575b5050506113ca60026110d7565b600052600360205260006040812055600190565b6114006113ef6112229360026110bf565b90549060031b1c92839260026110bf565b905560005260036020526040600020553880806113bd56fea164736f6c634300081a000a",
}

var ERC20BurnBoxABI = ERC20BurnBoxMetaData.ABI

var ERC20BurnBoxBin = ERC20BurnBoxMetaData.Bin

func DeployERC20BurnBox(auth *bind.TransactOpts, backend bind.ContractBackend, token common.Address) (common.Address, *types.Transaction, *ERC20BurnBox, error) {
	parsed, err := ERC20BurnBoxMetaData.GetAbi()
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	if parsed == nil {
		return common.Address{}, nil, nil, errors.New("GetABI returned nil")
	}

	address, tx, contract, err := bind.DeployContract(auth, *parsed, common.FromHex(ERC20BurnBoxBin), backend, token)
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	return address, tx, &ERC20BurnBox{address: address, abi: *parsed, ERC20BurnBoxCaller: ERC20BurnBoxCaller{contract: contract}, ERC20BurnBoxTransactor: ERC20BurnBoxTransactor{contract: contract}, ERC20BurnBoxFilterer: ERC20BurnBoxFilterer{contract: contract}}, nil
}

type ERC20BurnBox struct {
	address common.Address
	abi     abi.ABI
	ERC20BurnBoxCaller
	ERC20BurnBoxTransactor
	ERC20BurnBoxFilterer
}

type ERC20BurnBoxCaller struct {
	contract *bind.BoundContract
}

type ERC20BurnBoxTransactor struct {
	contract *bind.BoundContract
}

type ERC20BurnBoxFilterer struct {
	contract *bind.BoundContract
}

type ERC20BurnBoxSession struct {
	Contract     *ERC20BurnBox
	CallOpts     bind.CallOpts
	TransactOpts bind.TransactOpts
}

type ERC20BurnBoxCallerSession struct {
	Contract *ERC20BurnBoxCaller
	CallOpts bind.CallOpts
}

type ERC20BurnBoxTransactorSession struct {
	Contract     *ERC20BurnBoxTransactor
	TransactOpts bind.TransactOpts
}

type ERC20BurnBoxRaw struct {
	Contract *ERC20BurnBox
}

type ERC20BurnBoxCallerRaw struct {
	Contract *ERC20BurnBoxCaller
}

type ERC20BurnBoxTransactorRaw struct {
	Contract *ERC20BurnBoxTransactor
}

func NewERC20BurnBox(address common.Address, backend bind.ContractBackend) (*ERC20BurnBox, error) {
	abi, err := abi.JSON(strings.NewReader(ERC20BurnBoxABI))
	if err != nil {
		return nil, err
	}
	contract, err := bindERC20BurnBox(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBox{address: address, abi: abi, ERC20BurnBoxCaller: ERC20BurnBoxCaller{contract: contract}, ERC20BurnBoxTransactor: ERC20BurnBoxTransactor{contract: contract}, ERC20BurnBoxFilterer: ERC20BurnBoxFilterer{contract: contract}}, nil
}

func NewERC20BurnBoxCaller(address common.Address, caller bind.ContractCaller) (*ERC20BurnBoxCaller, error) {
	contract, err := bindERC20BurnBox(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxCaller{contract: contract}, nil
}

func NewERC20BurnBoxTransactor(address common.Address, transactor bind.ContractTransactor) (*ERC20BurnBoxTransactor, error) {
	contract, err := bindERC20BurnBox(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxTransactor{contract: contract}, nil
}

func NewERC20BurnBoxFilterer(address common.Address, filterer bind.ContractFilterer) (*ERC20BurnBoxFilterer, error) {
	contract, err := bindERC20BurnBox(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxFilterer{contract: contract}, nil
}

func bindERC20BurnBox(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := ERC20BurnBoxMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

func (_ERC20BurnBox *ERC20BurnBoxRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _ERC20BurnBox.Contract.ERC20BurnBoxCaller.contract.Call(opts, result, method, params...)
}

func (_ERC20BurnBox *ERC20BurnBoxRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.ERC20BurnBoxTransactor.contract.Transfer(opts)
}

func (_ERC20BurnBox *ERC20BurnBoxRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.ERC20BurnBoxTransactor.contract.Transact(opts, method, params...)
}

func (_ERC20BurnBox *ERC20BurnBoxCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _ERC20BurnBox.Contract.contract.Call(opts, result, method, params...)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.contract.Transfer(opts)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.contract.Transact(opts, method, params...)
}

func (_ERC20BurnBox *ERC20BurnBoxCaller) GetAllAuthorizedCallers(opts *bind.CallOpts) ([]common.Address, error) {
	var out []interface{}
	err := _ERC20BurnBox.contract.Call(opts, &out, "getAllAuthorizedCallers")

	if err != nil {
		return *new([]common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new([]common.Address)).(*[]common.Address)

	return out0, err

}

func (_ERC20BurnBox *ERC20BurnBoxSession) GetAllAuthorizedCallers() ([]common.Address, error) {
	return _ERC20BurnBox.Contract.GetAllAuthorizedCallers(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCallerSession) GetAllAuthorizedCallers() ([]common.Address, error) {
	return _ERC20BurnBox.Contract.GetAllAuthorizedCallers(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCaller) GetAllowedChainSelectors(opts *bind.CallOpts) ([]uint64, error) {
	var out []interface{}
	err := _ERC20BurnBox.contract.Call(opts, &out, "getAllowedChainSelectors")

	if err != nil {
		return *new([]uint64), err
	}

	out0 := *abi.ConvertType(out[0], new([]uint64)).(*[]uint64)

	return out0, err

}

func (_ERC20BurnBox *ERC20BurnBoxSession) GetAllowedChainSelectors() ([]uint64, error) {
	return _ERC20BurnBox.Contract.GetAllowedChainSelectors(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCallerSession) GetAllowedChainSelectors() ([]uint64, error) {
	return _ERC20BurnBox.Contract.GetAllowedChainSelectors(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCaller) GetToken(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _ERC20BurnBox.contract.Call(opts, &out, "getToken")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

func (_ERC20BurnBox *ERC20BurnBoxSession) GetToken() (common.Address, error) {
	return _ERC20BurnBox.Contract.GetToken(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCallerSession) GetToken() (common.Address, error) {
	return _ERC20BurnBox.Contract.GetToken(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCaller) IsChainSelectorAllowed(opts *bind.CallOpts, remoteChainSelector uint64) (bool, error) {
	var out []interface{}
	err := _ERC20BurnBox.contract.Call(opts, &out, "isChainSelectorAllowed", remoteChainSelector)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

func (_ERC20BurnBox *ERC20BurnBoxSession) IsChainSelectorAllowed(remoteChainSelector uint64) (bool, error) {
	return _ERC20BurnBox.Contract.IsChainSelectorAllowed(&_ERC20BurnBox.CallOpts, remoteChainSelector)
}

func (_ERC20BurnBox *ERC20BurnBoxCallerSession) IsChainSelectorAllowed(remoteChainSelector uint64) (bool, error) {
	return _ERC20BurnBox.Contract.IsChainSelectorAllowed(&_ERC20BurnBox.CallOpts, remoteChainSelector)
}

func (_ERC20BurnBox *ERC20BurnBoxCaller) IsTokenSupported(opts *bind.CallOpts, token common.Address) (bool, error) {
	var out []interface{}
	err := _ERC20BurnBox.contract.Call(opts, &out, "isTokenSupported", token)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

func (_ERC20BurnBox *ERC20BurnBoxSession) IsTokenSupported(token common.Address) (bool, error) {
	return _ERC20BurnBox.Contract.IsTokenSupported(&_ERC20BurnBox.CallOpts, token)
}

func (_ERC20BurnBox *ERC20BurnBoxCallerSession) IsTokenSupported(token common.Address) (bool, error) {
	return _ERC20BurnBox.Contract.IsTokenSupported(&_ERC20BurnBox.CallOpts, token)
}

func (_ERC20BurnBox *ERC20BurnBoxCaller) Owner(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _ERC20BurnBox.contract.Call(opts, &out, "owner")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

func (_ERC20BurnBox *ERC20BurnBoxSession) Owner() (common.Address, error) {
	return _ERC20BurnBox.Contract.Owner(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCallerSession) Owner() (common.Address, error) {
	return _ERC20BurnBox.Contract.Owner(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCaller) TypeAndVersion(opts *bind.CallOpts) (string, error) {
	var out []interface{}
	err := _ERC20BurnBox.contract.Call(opts, &out, "typeAndVersion")

	if err != nil {
		return *new(string), err
	}

	out0 := *abi.ConvertType(out[0], new(string)).(*string)

	return out0, err

}

func (_ERC20BurnBox *ERC20BurnBoxSession) TypeAndVersion() (string, error) {
	return _ERC20BurnBox.Contract.TypeAndVersion(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxCallerSession) TypeAndVersion() (string, error) {
	return _ERC20BurnBox.Contract.TypeAndVersion(&_ERC20BurnBox.CallOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactor) AcceptOwnership(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _ERC20BurnBox.contract.Transact(opts, "acceptOwnership")
}

func (_ERC20BurnBox *ERC20BurnBoxSession) AcceptOwnership() (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.AcceptOwnership(&_ERC20BurnBox.TransactOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactorSession) AcceptOwnership() (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.AcceptOwnership(&_ERC20BurnBox.TransactOpts)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactor) ApplyAuthorizedCallerUpdates(opts *bind.TransactOpts, authorizedCallerArgs AuthorizedCallersAuthorizedCallerArgs) (*types.Transaction, error) {
	return _ERC20BurnBox.contract.Transact(opts, "applyAuthorizedCallerUpdates", authorizedCallerArgs)
}

func (_ERC20BurnBox *ERC20BurnBoxSession) ApplyAuthorizedCallerUpdates(authorizedCallerArgs AuthorizedCallersAuthorizedCallerArgs) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.ApplyAuthorizedCallerUpdates(&_ERC20BurnBox.TransactOpts, authorizedCallerArgs)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactorSession) ApplyAuthorizedCallerUpdates(authorizedCallerArgs AuthorizedCallersAuthorizedCallerArgs) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.ApplyAuthorizedCallerUpdates(&_ERC20BurnBox.TransactOpts, authorizedCallerArgs)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactor) ApplyChainSelectorUpdates(opts *bind.TransactOpts, chainSelectorsToRemove []uint64, chainSelectorsToAdd []uint64) (*types.Transaction, error) {
	return _ERC20BurnBox.contract.Transact(opts, "applyChainSelectorUpdates", chainSelectorsToRemove, chainSelectorsToAdd)
}

func (_ERC20BurnBox *ERC20BurnBoxSession) ApplyChainSelectorUpdates(chainSelectorsToRemove []uint64, chainSelectorsToAdd []uint64) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.ApplyChainSelectorUpdates(&_ERC20BurnBox.TransactOpts, chainSelectorsToRemove, chainSelectorsToAdd)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactorSession) ApplyChainSelectorUpdates(chainSelectorsToRemove []uint64, chainSelectorsToAdd []uint64) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.ApplyChainSelectorUpdates(&_ERC20BurnBox.TransactOpts, chainSelectorsToRemove, chainSelectorsToAdd)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactor) Deposit(opts *bind.TransactOpts, token common.Address, remoteChainSelector uint64, amount *big.Int) (*types.Transaction, error) {
	return _ERC20BurnBox.contract.Transact(opts, "deposit", token, remoteChainSelector, amount)
}

func (_ERC20BurnBox *ERC20BurnBoxSession) Deposit(token common.Address, remoteChainSelector uint64, amount *big.Int) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.Deposit(&_ERC20BurnBox.TransactOpts, token, remoteChainSelector, amount)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactorSession) Deposit(token common.Address, remoteChainSelector uint64, amount *big.Int) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.Deposit(&_ERC20BurnBox.TransactOpts, token, remoteChainSelector, amount)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactor) TransferOwnership(opts *bind.TransactOpts, to common.Address) (*types.Transaction, error) {
	return _ERC20BurnBox.contract.Transact(opts, "transferOwnership", to)
}

func (_ERC20BurnBox *ERC20BurnBoxSession) TransferOwnership(to common.Address) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.TransferOwnership(&_ERC20BurnBox.TransactOpts, to)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactorSession) TransferOwnership(to common.Address) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.TransferOwnership(&_ERC20BurnBox.TransactOpts, to)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactor) Withdraw(opts *bind.TransactOpts, token common.Address, remoteChainSelector uint64, amount *big.Int, recipient common.Address) (*types.Transaction, error) {
	return _ERC20BurnBox.contract.Transact(opts, "withdraw", token, remoteChainSelector, amount, recipient)
}

func (_ERC20BurnBox *ERC20BurnBoxSession) Withdraw(token common.Address, remoteChainSelector uint64, amount *big.Int, recipient common.Address) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.Withdraw(&_ERC20BurnBox.TransactOpts, token, remoteChainSelector, amount, recipient)
}

func (_ERC20BurnBox *ERC20BurnBoxTransactorSession) Withdraw(token common.Address, remoteChainSelector uint64, amount *big.Int, recipient common.Address) (*types.Transaction, error) {
	return _ERC20BurnBox.Contract.Withdraw(&_ERC20BurnBox.TransactOpts, token, remoteChainSelector, amount, recipient)
}

type ERC20BurnBoxAuthorizedCallerAddedIterator struct {
	Event *ERC20BurnBoxAuthorizedCallerAdded

	contract *bind.BoundContract
	event    string

	logs chan types.Log
	sub  ethereum.Subscription
	done bool
	fail error
}

func (it *ERC20BurnBoxAuthorizedCallerAddedIterator) Next() bool {

	if it.fail != nil {
		return false
	}

	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(ERC20BurnBoxAuthorizedCallerAdded)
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

	select {
	case log := <-it.logs:
		it.Event = new(ERC20BurnBoxAuthorizedCallerAdded)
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

func (it *ERC20BurnBoxAuthorizedCallerAddedIterator) Error() error {
	return it.fail
}

func (it *ERC20BurnBoxAuthorizedCallerAddedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

type ERC20BurnBoxAuthorizedCallerAdded struct {
	Caller common.Address
	Raw    types.Log
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) FilterAuthorizedCallerAdded(opts *bind.FilterOpts) (*ERC20BurnBoxAuthorizedCallerAddedIterator, error) {

	logs, sub, err := _ERC20BurnBox.contract.FilterLogs(opts, "AuthorizedCallerAdded")
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxAuthorizedCallerAddedIterator{contract: _ERC20BurnBox.contract, event: "AuthorizedCallerAdded", logs: logs, sub: sub}, nil
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) WatchAuthorizedCallerAdded(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxAuthorizedCallerAdded) (event.Subscription, error) {

	logs, sub, err := _ERC20BurnBox.contract.WatchLogs(opts, "AuthorizedCallerAdded")
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:

				event := new(ERC20BurnBoxAuthorizedCallerAdded)
				if err := _ERC20BurnBox.contract.UnpackLog(event, "AuthorizedCallerAdded", log); err != nil {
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

func (_ERC20BurnBox *ERC20BurnBoxFilterer) ParseAuthorizedCallerAdded(log types.Log) (*ERC20BurnBoxAuthorizedCallerAdded, error) {
	event := new(ERC20BurnBoxAuthorizedCallerAdded)
	if err := _ERC20BurnBox.contract.UnpackLog(event, "AuthorizedCallerAdded", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

type ERC20BurnBoxAuthorizedCallerRemovedIterator struct {
	Event *ERC20BurnBoxAuthorizedCallerRemoved

	contract *bind.BoundContract
	event    string

	logs chan types.Log
	sub  ethereum.Subscription
	done bool
	fail error
}

func (it *ERC20BurnBoxAuthorizedCallerRemovedIterator) Next() bool {

	if it.fail != nil {
		return false
	}

	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(ERC20BurnBoxAuthorizedCallerRemoved)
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

	select {
	case log := <-it.logs:
		it.Event = new(ERC20BurnBoxAuthorizedCallerRemoved)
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

func (it *ERC20BurnBoxAuthorizedCallerRemovedIterator) Error() error {
	return it.fail
}

func (it *ERC20BurnBoxAuthorizedCallerRemovedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

type ERC20BurnBoxAuthorizedCallerRemoved struct {
	Caller common.Address
	Raw    types.Log
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) FilterAuthorizedCallerRemoved(opts *bind.FilterOpts) (*ERC20BurnBoxAuthorizedCallerRemovedIterator, error) {

	logs, sub, err := _ERC20BurnBox.contract.FilterLogs(opts, "AuthorizedCallerRemoved")
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxAuthorizedCallerRemovedIterator{contract: _ERC20BurnBox.contract, event: "AuthorizedCallerRemoved", logs: logs, sub: sub}, nil
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) WatchAuthorizedCallerRemoved(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxAuthorizedCallerRemoved) (event.Subscription, error) {

	logs, sub, err := _ERC20BurnBox.contract.WatchLogs(opts, "AuthorizedCallerRemoved")
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:

				event := new(ERC20BurnBoxAuthorizedCallerRemoved)
				if err := _ERC20BurnBox.contract.UnpackLog(event, "AuthorizedCallerRemoved", log); err != nil {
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

func (_ERC20BurnBox *ERC20BurnBoxFilterer) ParseAuthorizedCallerRemoved(log types.Log) (*ERC20BurnBoxAuthorizedCallerRemoved, error) {
	event := new(ERC20BurnBoxAuthorizedCallerRemoved)
	if err := _ERC20BurnBox.contract.UnpackLog(event, "AuthorizedCallerRemoved", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

type ERC20BurnBoxChainSelectorAddedIterator struct {
	Event *ERC20BurnBoxChainSelectorAdded

	contract *bind.BoundContract
	event    string

	logs chan types.Log
	sub  ethereum.Subscription
	done bool
	fail error
}

func (it *ERC20BurnBoxChainSelectorAddedIterator) Next() bool {

	if it.fail != nil {
		return false
	}

	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(ERC20BurnBoxChainSelectorAdded)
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

	select {
	case log := <-it.logs:
		it.Event = new(ERC20BurnBoxChainSelectorAdded)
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

func (it *ERC20BurnBoxChainSelectorAddedIterator) Error() error {
	return it.fail
}

func (it *ERC20BurnBoxChainSelectorAddedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

type ERC20BurnBoxChainSelectorAdded struct {
	ChainSelector uint64
	Raw           types.Log
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) FilterChainSelectorAdded(opts *bind.FilterOpts, chainSelector []uint64) (*ERC20BurnBoxChainSelectorAddedIterator, error) {

	var chainSelectorRule []interface{}
	for _, chainSelectorItem := range chainSelector {
		chainSelectorRule = append(chainSelectorRule, chainSelectorItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.FilterLogs(opts, "ChainSelectorAdded", chainSelectorRule)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxChainSelectorAddedIterator{contract: _ERC20BurnBox.contract, event: "ChainSelectorAdded", logs: logs, sub: sub}, nil
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) WatchChainSelectorAdded(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxChainSelectorAdded, chainSelector []uint64) (event.Subscription, error) {

	var chainSelectorRule []interface{}
	for _, chainSelectorItem := range chainSelector {
		chainSelectorRule = append(chainSelectorRule, chainSelectorItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.WatchLogs(opts, "ChainSelectorAdded", chainSelectorRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:

				event := new(ERC20BurnBoxChainSelectorAdded)
				if err := _ERC20BurnBox.contract.UnpackLog(event, "ChainSelectorAdded", log); err != nil {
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

func (_ERC20BurnBox *ERC20BurnBoxFilterer) ParseChainSelectorAdded(log types.Log) (*ERC20BurnBoxChainSelectorAdded, error) {
	event := new(ERC20BurnBoxChainSelectorAdded)
	if err := _ERC20BurnBox.contract.UnpackLog(event, "ChainSelectorAdded", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

type ERC20BurnBoxChainSelectorRemovedIterator struct {
	Event *ERC20BurnBoxChainSelectorRemoved

	contract *bind.BoundContract
	event    string

	logs chan types.Log
	sub  ethereum.Subscription
	done bool
	fail error
}

func (it *ERC20BurnBoxChainSelectorRemovedIterator) Next() bool {

	if it.fail != nil {
		return false
	}

	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(ERC20BurnBoxChainSelectorRemoved)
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

	select {
	case log := <-it.logs:
		it.Event = new(ERC20BurnBoxChainSelectorRemoved)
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

func (it *ERC20BurnBoxChainSelectorRemovedIterator) Error() error {
	return it.fail
}

func (it *ERC20BurnBoxChainSelectorRemovedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

type ERC20BurnBoxChainSelectorRemoved struct {
	ChainSelector uint64
	Raw           types.Log
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) FilterChainSelectorRemoved(opts *bind.FilterOpts, chainSelector []uint64) (*ERC20BurnBoxChainSelectorRemovedIterator, error) {

	var chainSelectorRule []interface{}
	for _, chainSelectorItem := range chainSelector {
		chainSelectorRule = append(chainSelectorRule, chainSelectorItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.FilterLogs(opts, "ChainSelectorRemoved", chainSelectorRule)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxChainSelectorRemovedIterator{contract: _ERC20BurnBox.contract, event: "ChainSelectorRemoved", logs: logs, sub: sub}, nil
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) WatchChainSelectorRemoved(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxChainSelectorRemoved, chainSelector []uint64) (event.Subscription, error) {

	var chainSelectorRule []interface{}
	for _, chainSelectorItem := range chainSelector {
		chainSelectorRule = append(chainSelectorRule, chainSelectorItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.WatchLogs(opts, "ChainSelectorRemoved", chainSelectorRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:

				event := new(ERC20BurnBoxChainSelectorRemoved)
				if err := _ERC20BurnBox.contract.UnpackLog(event, "ChainSelectorRemoved", log); err != nil {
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

func (_ERC20BurnBox *ERC20BurnBoxFilterer) ParseChainSelectorRemoved(log types.Log) (*ERC20BurnBoxChainSelectorRemoved, error) {
	event := new(ERC20BurnBoxChainSelectorRemoved)
	if err := _ERC20BurnBox.contract.UnpackLog(event, "ChainSelectorRemoved", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

type ERC20BurnBoxDepositIterator struct {
	Event *ERC20BurnBoxDeposit

	contract *bind.BoundContract
	event    string

	logs chan types.Log
	sub  ethereum.Subscription
	done bool
	fail error
}

func (it *ERC20BurnBoxDepositIterator) Next() bool {

	if it.fail != nil {
		return false
	}

	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(ERC20BurnBoxDeposit)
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

	select {
	case log := <-it.logs:
		it.Event = new(ERC20BurnBoxDeposit)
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

func (it *ERC20BurnBoxDepositIterator) Error() error {
	return it.fail
}

func (it *ERC20BurnBoxDepositIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

type ERC20BurnBoxDeposit struct {
	Token     common.Address
	Depositor common.Address
	Amount    *big.Int
	Raw       types.Log
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) FilterDeposit(opts *bind.FilterOpts, token []common.Address, depositor []common.Address) (*ERC20BurnBoxDepositIterator, error) {

	var tokenRule []interface{}
	for _, tokenItem := range token {
		tokenRule = append(tokenRule, tokenItem)
	}
	var depositorRule []interface{}
	for _, depositorItem := range depositor {
		depositorRule = append(depositorRule, depositorItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.FilterLogs(opts, "Deposit", tokenRule, depositorRule)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxDepositIterator{contract: _ERC20BurnBox.contract, event: "Deposit", logs: logs, sub: sub}, nil
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) WatchDeposit(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxDeposit, token []common.Address, depositor []common.Address) (event.Subscription, error) {

	var tokenRule []interface{}
	for _, tokenItem := range token {
		tokenRule = append(tokenRule, tokenItem)
	}
	var depositorRule []interface{}
	for _, depositorItem := range depositor {
		depositorRule = append(depositorRule, depositorItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.WatchLogs(opts, "Deposit", tokenRule, depositorRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:

				event := new(ERC20BurnBoxDeposit)
				if err := _ERC20BurnBox.contract.UnpackLog(event, "Deposit", log); err != nil {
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

func (_ERC20BurnBox *ERC20BurnBoxFilterer) ParseDeposit(log types.Log) (*ERC20BurnBoxDeposit, error) {
	event := new(ERC20BurnBoxDeposit)
	if err := _ERC20BurnBox.contract.UnpackLog(event, "Deposit", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

type ERC20BurnBoxOwnershipTransferRequestedIterator struct {
	Event *ERC20BurnBoxOwnershipTransferRequested

	contract *bind.BoundContract
	event    string

	logs chan types.Log
	sub  ethereum.Subscription
	done bool
	fail error
}

func (it *ERC20BurnBoxOwnershipTransferRequestedIterator) Next() bool {

	if it.fail != nil {
		return false
	}

	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(ERC20BurnBoxOwnershipTransferRequested)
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

	select {
	case log := <-it.logs:
		it.Event = new(ERC20BurnBoxOwnershipTransferRequested)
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

func (it *ERC20BurnBoxOwnershipTransferRequestedIterator) Error() error {
	return it.fail
}

func (it *ERC20BurnBoxOwnershipTransferRequestedIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

type ERC20BurnBoxOwnershipTransferRequested struct {
	From common.Address
	To   common.Address
	Raw  types.Log
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) FilterOwnershipTransferRequested(opts *bind.FilterOpts, from []common.Address, to []common.Address) (*ERC20BurnBoxOwnershipTransferRequestedIterator, error) {

	var fromRule []interface{}
	for _, fromItem := range from {
		fromRule = append(fromRule, fromItem)
	}
	var toRule []interface{}
	for _, toItem := range to {
		toRule = append(toRule, toItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.FilterLogs(opts, "OwnershipTransferRequested", fromRule, toRule)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxOwnershipTransferRequestedIterator{contract: _ERC20BurnBox.contract, event: "OwnershipTransferRequested", logs: logs, sub: sub}, nil
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) WatchOwnershipTransferRequested(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxOwnershipTransferRequested, from []common.Address, to []common.Address) (event.Subscription, error) {

	var fromRule []interface{}
	for _, fromItem := range from {
		fromRule = append(fromRule, fromItem)
	}
	var toRule []interface{}
	for _, toItem := range to {
		toRule = append(toRule, toItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.WatchLogs(opts, "OwnershipTransferRequested", fromRule, toRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:

				event := new(ERC20BurnBoxOwnershipTransferRequested)
				if err := _ERC20BurnBox.contract.UnpackLog(event, "OwnershipTransferRequested", log); err != nil {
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

func (_ERC20BurnBox *ERC20BurnBoxFilterer) ParseOwnershipTransferRequested(log types.Log) (*ERC20BurnBoxOwnershipTransferRequested, error) {
	event := new(ERC20BurnBoxOwnershipTransferRequested)
	if err := _ERC20BurnBox.contract.UnpackLog(event, "OwnershipTransferRequested", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

type ERC20BurnBoxOwnershipTransferredIterator struct {
	Event *ERC20BurnBoxOwnershipTransferred

	contract *bind.BoundContract
	event    string

	logs chan types.Log
	sub  ethereum.Subscription
	done bool
	fail error
}

func (it *ERC20BurnBoxOwnershipTransferredIterator) Next() bool {

	if it.fail != nil {
		return false
	}

	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(ERC20BurnBoxOwnershipTransferred)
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

	select {
	case log := <-it.logs:
		it.Event = new(ERC20BurnBoxOwnershipTransferred)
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

func (it *ERC20BurnBoxOwnershipTransferredIterator) Error() error {
	return it.fail
}

func (it *ERC20BurnBoxOwnershipTransferredIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

type ERC20BurnBoxOwnershipTransferred struct {
	From common.Address
	To   common.Address
	Raw  types.Log
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) FilterOwnershipTransferred(opts *bind.FilterOpts, from []common.Address, to []common.Address) (*ERC20BurnBoxOwnershipTransferredIterator, error) {

	var fromRule []interface{}
	for _, fromItem := range from {
		fromRule = append(fromRule, fromItem)
	}
	var toRule []interface{}
	for _, toItem := range to {
		toRule = append(toRule, toItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.FilterLogs(opts, "OwnershipTransferred", fromRule, toRule)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxOwnershipTransferredIterator{contract: _ERC20BurnBox.contract, event: "OwnershipTransferred", logs: logs, sub: sub}, nil
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) WatchOwnershipTransferred(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxOwnershipTransferred, from []common.Address, to []common.Address) (event.Subscription, error) {

	var fromRule []interface{}
	for _, fromItem := range from {
		fromRule = append(fromRule, fromItem)
	}
	var toRule []interface{}
	for _, toItem := range to {
		toRule = append(toRule, toItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.WatchLogs(opts, "OwnershipTransferred", fromRule, toRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:

				event := new(ERC20BurnBoxOwnershipTransferred)
				if err := _ERC20BurnBox.contract.UnpackLog(event, "OwnershipTransferred", log); err != nil {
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

func (_ERC20BurnBox *ERC20BurnBoxFilterer) ParseOwnershipTransferred(log types.Log) (*ERC20BurnBoxOwnershipTransferred, error) {
	event := new(ERC20BurnBoxOwnershipTransferred)
	if err := _ERC20BurnBox.contract.UnpackLog(event, "OwnershipTransferred", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

type ERC20BurnBoxWithdrawalIterator struct {
	Event *ERC20BurnBoxWithdrawal

	contract *bind.BoundContract
	event    string

	logs chan types.Log
	sub  ethereum.Subscription
	done bool
	fail error
}

func (it *ERC20BurnBoxWithdrawalIterator) Next() bool {

	if it.fail != nil {
		return false
	}

	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(ERC20BurnBoxWithdrawal)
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

	select {
	case log := <-it.logs:
		it.Event = new(ERC20BurnBoxWithdrawal)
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

func (it *ERC20BurnBoxWithdrawalIterator) Error() error {
	return it.fail
}

func (it *ERC20BurnBoxWithdrawalIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

type ERC20BurnBoxWithdrawal struct {
	Token     common.Address
	Recipient common.Address
	Amount    *big.Int
	Raw       types.Log
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) FilterWithdrawal(opts *bind.FilterOpts, token []common.Address, recipient []common.Address) (*ERC20BurnBoxWithdrawalIterator, error) {

	var tokenRule []interface{}
	for _, tokenItem := range token {
		tokenRule = append(tokenRule, tokenItem)
	}
	var recipientRule []interface{}
	for _, recipientItem := range recipient {
		recipientRule = append(recipientRule, recipientItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.FilterLogs(opts, "Withdrawal", tokenRule, recipientRule)
	if err != nil {
		return nil, err
	}
	return &ERC20BurnBoxWithdrawalIterator{contract: _ERC20BurnBox.contract, event: "Withdrawal", logs: logs, sub: sub}, nil
}

func (_ERC20BurnBox *ERC20BurnBoxFilterer) WatchWithdrawal(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxWithdrawal, token []common.Address, recipient []common.Address) (event.Subscription, error) {

	var tokenRule []interface{}
	for _, tokenItem := range token {
		tokenRule = append(tokenRule, tokenItem)
	}
	var recipientRule []interface{}
	for _, recipientItem := range recipient {
		recipientRule = append(recipientRule, recipientItem)
	}

	logs, sub, err := _ERC20BurnBox.contract.WatchLogs(opts, "Withdrawal", tokenRule, recipientRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:

				event := new(ERC20BurnBoxWithdrawal)
				if err := _ERC20BurnBox.contract.UnpackLog(event, "Withdrawal", log); err != nil {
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

func (_ERC20BurnBox *ERC20BurnBoxFilterer) ParseWithdrawal(log types.Log) (*ERC20BurnBoxWithdrawal, error) {
	event := new(ERC20BurnBoxWithdrawal)
	if err := _ERC20BurnBox.contract.UnpackLog(event, "Withdrawal", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

func (ERC20BurnBoxAuthorizedCallerAdded) Topic() common.Hash {
	return common.HexToHash("0xeb1b9b92e50b7f88f9ff25d56765095ac6e91540eee214906f4036a908ffbdef")
}

func (ERC20BurnBoxAuthorizedCallerRemoved) Topic() common.Hash {
	return common.HexToHash("0xc3803387881faad271c47728894e3e36fac830ffc8602ca6fc07733cbda77580")
}

func (ERC20BurnBoxChainSelectorAdded) Topic() common.Hash {
	return common.HexToHash("0x6ce9b4dda1a396a1e08009bbd610b75b33f10171ca06d9d261959738596364a9")
}

func (ERC20BurnBoxChainSelectorRemoved) Topic() common.Hash {
	return common.HexToHash("0x489cbdb4a41d0f01921ac1a9b59baf9d844209be7a4145cf4dade327c45f0096")
}

func (ERC20BurnBoxDeposit) Topic() common.Hash {
	return common.HexToHash("0x5548c837ab068cf56a2c2479df0882a4922fd203edb7517321831d95078c5f62")
}

func (ERC20BurnBoxOwnershipTransferRequested) Topic() common.Hash {
	return common.HexToHash("0xed8889f560326eb138920d842192f0eb3dd22b4f139c87a2c57538e05bae1278")
}

func (ERC20BurnBoxOwnershipTransferred) Topic() common.Hash {
	return common.HexToHash("0x8be0079c531659141344cd1fd0a4f28419497f9722a3daafe3b4186f6b6457e0")
}

func (ERC20BurnBoxWithdrawal) Topic() common.Hash {
	return common.HexToHash("0x2717ead6b9200dd235aad468c9809ea400fe33ac69b5bfaa6d3e90fc922b6398")
}

func (_ERC20BurnBox *ERC20BurnBox) Address() common.Address {
	return _ERC20BurnBox.address
}

type ERC20BurnBoxInterface interface {
	GetAllAuthorizedCallers(opts *bind.CallOpts) ([]common.Address, error)

	GetAllowedChainSelectors(opts *bind.CallOpts) ([]uint64, error)

	GetToken(opts *bind.CallOpts) (common.Address, error)

	IsChainSelectorAllowed(opts *bind.CallOpts, remoteChainSelector uint64) (bool, error)

	IsTokenSupported(opts *bind.CallOpts, token common.Address) (bool, error)

	Owner(opts *bind.CallOpts) (common.Address, error)

	TypeAndVersion(opts *bind.CallOpts) (string, error)

	AcceptOwnership(opts *bind.TransactOpts) (*types.Transaction, error)

	ApplyAuthorizedCallerUpdates(opts *bind.TransactOpts, authorizedCallerArgs AuthorizedCallersAuthorizedCallerArgs) (*types.Transaction, error)

	ApplyChainSelectorUpdates(opts *bind.TransactOpts, chainSelectorsToRemove []uint64, chainSelectorsToAdd []uint64) (*types.Transaction, error)

	Deposit(opts *bind.TransactOpts, token common.Address, remoteChainSelector uint64, amount *big.Int) (*types.Transaction, error)

	TransferOwnership(opts *bind.TransactOpts, to common.Address) (*types.Transaction, error)

	Withdraw(opts *bind.TransactOpts, token common.Address, remoteChainSelector uint64, amount *big.Int, recipient common.Address) (*types.Transaction, error)

	FilterAuthorizedCallerAdded(opts *bind.FilterOpts) (*ERC20BurnBoxAuthorizedCallerAddedIterator, error)

	WatchAuthorizedCallerAdded(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxAuthorizedCallerAdded) (event.Subscription, error)

	ParseAuthorizedCallerAdded(log types.Log) (*ERC20BurnBoxAuthorizedCallerAdded, error)

	FilterAuthorizedCallerRemoved(opts *bind.FilterOpts) (*ERC20BurnBoxAuthorizedCallerRemovedIterator, error)

	WatchAuthorizedCallerRemoved(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxAuthorizedCallerRemoved) (event.Subscription, error)

	ParseAuthorizedCallerRemoved(log types.Log) (*ERC20BurnBoxAuthorizedCallerRemoved, error)

	FilterChainSelectorAdded(opts *bind.FilterOpts, chainSelector []uint64) (*ERC20BurnBoxChainSelectorAddedIterator, error)

	WatchChainSelectorAdded(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxChainSelectorAdded, chainSelector []uint64) (event.Subscription, error)

	ParseChainSelectorAdded(log types.Log) (*ERC20BurnBoxChainSelectorAdded, error)

	FilterChainSelectorRemoved(opts *bind.FilterOpts, chainSelector []uint64) (*ERC20BurnBoxChainSelectorRemovedIterator, error)

	WatchChainSelectorRemoved(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxChainSelectorRemoved, chainSelector []uint64) (event.Subscription, error)

	ParseChainSelectorRemoved(log types.Log) (*ERC20BurnBoxChainSelectorRemoved, error)

	FilterDeposit(opts *bind.FilterOpts, token []common.Address, depositor []common.Address) (*ERC20BurnBoxDepositIterator, error)

	WatchDeposit(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxDeposit, token []common.Address, depositor []common.Address) (event.Subscription, error)

	ParseDeposit(log types.Log) (*ERC20BurnBoxDeposit, error)

	FilterOwnershipTransferRequested(opts *bind.FilterOpts, from []common.Address, to []common.Address) (*ERC20BurnBoxOwnershipTransferRequestedIterator, error)

	WatchOwnershipTransferRequested(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxOwnershipTransferRequested, from []common.Address, to []common.Address) (event.Subscription, error)

	ParseOwnershipTransferRequested(log types.Log) (*ERC20BurnBoxOwnershipTransferRequested, error)

	FilterOwnershipTransferred(opts *bind.FilterOpts, from []common.Address, to []common.Address) (*ERC20BurnBoxOwnershipTransferredIterator, error)

	WatchOwnershipTransferred(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxOwnershipTransferred, from []common.Address, to []common.Address) (event.Subscription, error)

	ParseOwnershipTransferred(log types.Log) (*ERC20BurnBoxOwnershipTransferred, error)

	FilterWithdrawal(opts *bind.FilterOpts, token []common.Address, recipient []common.Address) (*ERC20BurnBoxWithdrawalIterator, error)

	WatchWithdrawal(opts *bind.WatchOpts, sink chan<- *ERC20BurnBoxWithdrawal, token []common.Address, recipient []common.Address) (event.Subscription, error)

	ParseWithdrawal(log types.Log) (*ERC20BurnBoxWithdrawal, error)

	Address() common.Address
}
