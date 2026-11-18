package create2_factory

import (
	"github.com/ethereum/go-ethereum/common"
	chainsel "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/operations/contract"
	create2_factory_tron "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v2_0_0/create2_factory_tron"
	cldf_deployment "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
)

var DeployTron = contract.NewDeploy(contract.DeployParams[ConstructorArgs]{
	Name:             "create2-factory:deploy-tron",
	Version:          Version,
	Description:      "Deploys the CREATE2Factory contract with TVM CREATE2 address derivation",
	ContractMetadata: create2_factory_tron.CREATE2FactoryTronMetaData,
	BytecodeByTypeAndVersion: map[string]contract.Bytecode{
		cldf_deployment.NewTypeAndVersion(ContractType, *Version).String(): {
			EVM: common.FromHex(create2_factory_tron.CREATE2FactoryTronBin),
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
