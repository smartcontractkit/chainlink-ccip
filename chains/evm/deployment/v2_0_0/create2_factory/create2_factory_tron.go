package create2_factory

import (
	_ "embed"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	chainsel "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/operations/contract"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v2_0_0/create2_factory"
	cldf_deployment "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
)

// create2FactoryTronBin is generated from CREATE2FactoryTron.sol with:
// forge build contracts/CREATE2FactoryTron.sol
// jq -r '.bytecode.object' foundry-artifacts/CREATE2FactoryTron.sol/CREATE2FactoryTron.json > create2_factory_tron.bin
//
//go:embed create2_factory_tron.bin
var create2FactoryTronBin string

var DeployTron = contract.NewDeploy(contract.DeployParams[ConstructorArgs]{
	Name:             "create2-factory:deploy-tron",
	Version:          Version,
	Description:      "Deploys the CREATE2Factory contract with TVM CREATE2 address derivation",
	ContractMetadata: &bind.MetaData{ABI: create2_factory.CREATE2FactoryABI},
	BytecodeByTypeAndVersion: map[string]contract.Bytecode{
		cldf_deployment.NewTypeAndVersion(ContractType, *Version).String(): {
			EVM: common.FromHex(strings.TrimSpace(create2FactoryTronBin)),
		},
	},
	Validate: func(ConstructorArgs) error { return nil },
})

func IsTronEVMSelector(selector uint64) bool {
	switch selector {
	case chainsel.TRON_DEVNET_EVM.Selector,
		chainsel.TRON_MAINNET_EVM.Selector,
		chainsel.TRON_TESTNET_NILE_EVM.Selector,
		chainsel.TRON_TESTNET_SHASTA_EVM.Selector:
		return true
	default:
		return false
	}
}
