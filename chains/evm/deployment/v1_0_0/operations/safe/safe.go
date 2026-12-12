package safe

import (
	"math/big"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
)

var (
	ContractType deployment.ContractType = "Safe"
	// Version is the Safe release that the tests run against.
	// The functions in SafeABI have the same signature in Safe 1.3.0.
	Version = semver.MustParse("1.4.1")
)

// SafeABI holds only the Safe functions that the operations in this package call.
const SafeABI = `[
	{"type":"function","name":"approveHash","inputs":[{"name":"hashToApprove","type":"bytes32"}],
		"outputs":[],"stateMutability":"nonpayable"},
	{"type":"function","name":"approvedHashes","inputs":[{"name":"","type":"address"},{"name":"","type":"bytes32"}],
		"outputs":[{"name":"","type":"uint256"}],"stateMutability":"view"},
	{"type":"function","name":"getOwners","inputs":[],
		"outputs":[{"name":"","type":"address[]"}],"stateMutability":"view"}
]`

// SafeContract binds calls to a Safe multisig.
type SafeContract struct {
	address  common.Address
	contract *bind.BoundContract
}

func NewSafeContract(address common.Address, backend bind.ContractBackend) (*SafeContract, error) {
	parsed, err := abi.JSON(strings.NewReader(SafeABI))
	if err != nil {
		return nil, err
	}

	return &SafeContract{
		address:  address,
		contract: bind.NewBoundContract(address, parsed, backend, backend, backend),
	}, nil
}

func (c *SafeContract) Address() common.Address {
	return c.address
}

func (c *SafeContract) GetOwners(opts *bind.CallOpts) ([]common.Address, error) {
	var out []any
	if err := c.contract.Call(opts, &out, "getOwners"); err != nil {
		return nil, err
	}

	return *abi.ConvertType(out[0], new([]common.Address)).(*[]common.Address), nil
}

func (c *SafeContract) ApprovedHashes(opts *bind.CallOpts, owner common.Address, hash common.Hash) (*big.Int, error) {
	var out []any
	if err := c.contract.Call(opts, &out, "approvedHashes", owner, hash); err != nil {
		return nil, err
	}

	return *abi.ConvertType(out[0], new(*big.Int)).(**big.Int), nil
}

func (c *SafeContract) ApproveHash(opts *bind.TransactOpts, hash common.Hash) (*types.Transaction, error) {
	return c.contract.Transact(opts, "approveHash", hash)
}

// ApprovedHashesArgs selects one entry of the Safe approvedHashes mapping.
type ApprovedHashesArgs struct {
	Owner common.Address
	Hash  common.Hash
}

var GetOwners = contract.NewRead(contract.ReadParams[struct{}, []common.Address, *SafeContract]{
	Name:         "safe:get-owners",
	Version:      Version,
	Description:  "Calls getOwners on the Safe",
	ContractType: ContractType,
	NewContract:  NewSafeContract,
	CallContract: func(c *SafeContract, opts *bind.CallOpts, _ struct{}) ([]common.Address, error) {
		return c.GetOwners(opts)
	},
})

var ApprovedHashes = contract.NewRead(contract.ReadParams[ApprovedHashesArgs, *big.Int, *SafeContract]{
	Name:         "safe:approved-hashes",
	Version:      Version,
	Description:  "Calls approvedHashes on the Safe",
	ContractType: ContractType,
	NewContract:  NewSafeContract,
	CallContract: func(c *SafeContract, opts *bind.CallOpts, args ApprovedHashesArgs) (*big.Int, error) {
		return c.ApprovedHashes(opts, args.Owner, args.Hash)
	},
})

// ApproveHash always returns an MCMS transaction. The Safe records the approval for msg.sender, so the deployer key
// must never send it in place of the timelock, even when the deployer is also a Safe owner.
var ApproveHash = contract.NewWrite(contract.WriteParams[common.Hash, *SafeContract]{
	Name:            "safe:approve-hash",
	Version:         Version,
	Description:     "Calls approveHash on the Safe",
	ContractType:    ContractType,
	ContractABI:     SafeABI,
	NewContract:     NewSafeContract,
	IsAllowedCaller: contract.NoCallersAllowed[*SafeContract, common.Hash],
	CallContract: func(c *SafeContract, opts *bind.TransactOpts, hash common.Hash) (*types.Transaction, error) {
		return c.ApproveHash(opts, hash)
	},
})
