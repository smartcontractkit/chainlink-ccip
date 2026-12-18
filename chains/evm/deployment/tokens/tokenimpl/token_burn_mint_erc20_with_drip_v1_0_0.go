package tokenimpl

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20_with_drip"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

// Deprecated: BurnMintERC20WithDripToken has no actual drip functionality - it
// is retained only for compatibility with existing tests and should be removed
// in a future cleanup.
type tokenBurnMintERC20WithDripV1_0_0 struct{}

func (tokenBurnMintERC20WithDripV1_0_0) ContractType() deployment.ContractType {
	return burn_mint_erc20_with_drip.ContractType
}

func (tokenBurnMintERC20WithDripV1_0_0) Capabilities() CapabilitySet {
	return CapabilitySet{
		ParticipatesInPoolRoleGrant: true,
		SupportsAdminRole:           true,
		SupportsCCIPAdmin:           true,
		SupportsPreMint:             true,
	}
}

func (tokenBurnMintERC20WithDripV1_0_0) RevokeAdminRole(b operations.Bundle, chain evm.Chain, token, externalAdmin common.Address) ([]contract.WriteOutput, error) {
	return revokeDefaultAdminRoleBurnMintERC20(b, chain, token, externalAdmin)
}

func (t tokenBurnMintERC20WithDripV1_0_0) HasBurnMintAdminRole(b operations.Bundle, chain evm.Chain, token, user common.Address) (bool, error) {
	return t.HasAdminRole(b, chain, token, user)
}

func (t tokenBurnMintERC20WithDripV1_0_0) RevokeBurnMintAdminRole(b operations.Bundle, chain evm.Chain, token, user common.Address) ([]contract.WriteOutput, error) {
	return t.RevokeAdminRole(b, chain, token, user)
}

func (tokenBurnMintERC20WithDripV1_0_0) HasAdminRole(b operations.Bundle, chain evm.Chain, token, user common.Address) (bool, error) {
	return hasDefaultAdminRoleBurnMintERC20(b, chain, token, user)
}

func (tokenBurnMintERC20WithDripV1_0_0) AcceptAdminRole(_ operations.Bundle, _ evm.Chain, _ common.Address) ([]contract.WriteOutput, error) {
	return nil, nil
}

func (tokenBurnMintERC20WithDripV1_0_0) PendingAdminRoleTarget(_ operations.Bundle, _ evm.Chain, _ common.Address) (common.Address, error) {
	return common.Address{}, nil
}

func (tokenBurnMintERC20WithDripV1_0_0) GrantAdminRole(b operations.Bundle, chain evm.Chain, token, externalAdmin common.Address) ([]contract.WriteOutput, error) {
	return grantDefaultAdminRoleBurnMintERC20(b, chain, token, externalAdmin)
}

func (tokenBurnMintERC20WithDripV1_0_0) GrantPoolRoles(b operations.Bundle, chain evm.Chain, token, pool, _ common.Address) ([]contract.WriteOutput, error) {
	return grantMintAndBurnRolesBurnMintERC20(b, chain, token, pool)
}

func (tokenBurnMintERC20WithDripV1_0_0) SetCCIPAdmin(b operations.Bundle, chain evm.Chain, token, ccipAdmin common.Address) ([]contract.WriteOutput, error) {
	return setCCIPAdminBurnMintERC20(b, chain, token, ccipAdmin)
}

func (tokenBurnMintERC20WithDripV1_0_0) Transfer(b operations.Bundle, chain evm.Chain, token, to common.Address, scaledAmount *big.Int) ([]contract.WriteOutput, error) {
	// NOTE: BnM ERC20 drip tokens inherit from a standard ERC20 implementation, so we can use the same transfer helper function as the plain ERC20 token.
	return transferTokensERC20(b, chain, token, to, scaledAmount)
}

func (tokenBurnMintERC20WithDripV1_0_0) Deploy(b operations.Bundle, chain evm.Chain, in tokensapi.DeployTokenInput) (datastore.AddressRef, []contract.WriteOutput, error) {
	maxSupply := big.NewInt(0)
	if in.Supply != nil {
		maxSupply = tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(*in.Supply), in.Decimals)
	}

	preMint := big.NewInt(0)
	if in.PreMint != nil {
		preMint = tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(*in.PreMint), in.Decimals)
	}

	ref, err := contract.MaybeDeployContract(b, burn_mint_erc20_with_drip.Deploy, chain,
		contract.DeployInput[burn_mint_erc20_with_drip.ConstructorArgs]{
			TypeAndVersion: deployment.NewTypeAndVersion(burn_mint_erc20_with_drip.ContractType, *utils.Version_1_0_0),
			ChainSelector:  chain.Selector,
			Qualifier:      &in.Symbol,
			Args: burn_mint_erc20_with_drip.ConstructorArgs{
				Name:      in.Name,
				Symbol:    in.Symbol,
				Decimals:  in.Decimals,
				MaxSupply: maxSupply,
				PreMint:   preMint,
			},
		},
		nil,
	)
	if err != nil {
		return datastore.AddressRef{}, nil, fmt.Errorf("failed to deploy BurnMintERC20WithDripToken token: %w", err)
	}

	return ref, nil, nil
}
