package tokenimpl

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/cross_chain_token"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

type tokenCrossChainToken struct{}

func (tokenCrossChainToken) ContractType() deployment.ContractType {
	return cross_chain_token.ContractType
}

func (tokenCrossChainToken) Capabilities() CapabilitySet {
	return CapabilitySet{
		ParticipatesInPoolRoleGrant: true,
		UsesAsyncRoleManagement:     true,
		// BURN_MINT_ADMIN_ROLE is a normal, synchronously revocable role distinct from the async
		// DEFAULT_ADMIN_ROLE, so RevokeAdminRole can target it. It is also what authorizes
		// GrantPoolRoles, unlike the transparent variants where DEFAULT_ADMIN does.
		SupportsRevokeAdminRole: true,
		// CrossChainToken uses OZ AccessControlDefaultAdminRules (non-upgradeable): grantRole/
		// revokeRole revert unconditionally for DEFAULT_ADMIN_ROLE, and the role can only move via
		// beginDefaultAdminTransfer (deployer-signed) + acceptDefaultAdminTransfer (signed by the
		// new admin). Same 2-step constraint as the BurnMintERC20Transparent variants.
		SupportsAdminRole: true,
		SupportsCCIPAdmin: true,
		SupportsPreMint:   true,
	}
}

// HasAdminRole checks DEFAULT_ADMIN_ROLE (the zero bytes32 constant for every OZ AccessControl
// contract, so no read is needed to look it up). This is the "is the token admin" check used by
// TidyTokenRoles / canAdministerTokenRoles. Note the asymmetry with RevokeAdminRole below.
func (tokenCrossChainToken) HasAdminRole(b operations.Bundle, chain evm.Chain, token, user common.Address) (bool, error) {
	report, err := operations.ExecuteOperation(
		b, cross_chain_token.HasRole, chain,
		contract.FunctionInput[cross_chain_token.RoleAssignment]{
			ChainSelector: chain.Selector,
			Address:       token,
			Args: cross_chain_token.RoleAssignment{
				Role: [32]byte{},
				To:   user,
			},
		},
		operations.WithRetryConfig(getRetryConfig[cross_chain_token.RoleAssignment](b, chain, token.Hex())),
	)
	if err != nil {
		return false, fmt.Errorf("failed to check default admin role for %s: %w", user.Hex(), err)
	}
	return report.Output, nil
}

// RevokeAdminRole revokes BURN_MINT_ADMIN_ROLE — NOT DEFAULT_ADMIN_ROLE, which cannot be revoked
// (only transferred). Used to remove our burn/mint-admin authority while we still hold
// DEFAULT_ADMIN. The caller must hold DEFAULT_ADMIN (the role admin of BURN_MINT_ADMIN).
func (tokenCrossChainToken) RevokeAdminRole(b operations.Bundle, chain evm.Chain, token, user common.Address) ([]contract.WriteOutput, error) {
	role, err := operations.ExecuteOperation(
		b, cross_chain_token.GetBurnMintAdminRole, chain,
		contract.FunctionInput[struct{}]{
			ChainSelector: chain.Selector,
			Address:       token,
			Args:          struct{}{},
		},
		operations.WithRetryConfig(getRetryConfig[struct{}](b, chain, token.Hex())),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get burn mint admin role: %w", err)
	}

	report, err := operations.ExecuteOperation(
		b, cross_chain_token.RevokeRole, chain,
		contract.FunctionInput[cross_chain_token.RoleAssignment]{
			ChainSelector: chain.Selector,
			Address:       token,
			Args: cross_chain_token.RoleAssignment{
				Role: role.Output,
				To:   user,
			},
		},
		operations.WithRetryConfig(getRetryConfig[cross_chain_token.RoleAssignment](b, chain, token.Hex())),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to revoke burn mint admin role: %w", err)
	}
	return []contract.WriteOutput{report.Output}, nil
}

// GrantAdminRole starts the 2-step DEFAULT_ADMIN_ROLE transfer. Deployer-signed: onlyRole(
// DEFAULT_ADMIN_ROLE) and the deployer holds it right after deploy.
func (tokenCrossChainToken) GrantAdminRole(b operations.Bundle, chain evm.Chain, token, externalAdmin common.Address) ([]contract.WriteOutput, error) {
	report, err := operations.ExecuteOperation(
		b, cross_chain_token.BeginDefaultAdminTransfer, chain,
		contract.FunctionInput[common.Address]{
			ChainSelector: chain.Selector,
			Address:       token,
			Args:          externalAdmin,
		},
		operations.WithRetryConfig(getRetryConfig[common.Address](b, chain, token.Hex())),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to begin default admin transfer: %w", err)
	}
	return []contract.WriteOutput{report.Output}, nil
}

// AcceptAdminRole prepares the acceptDefaultAdminTransfer() call. The deployer is never the
// pending admin, so this is left unexecuted and folded into the caller's MCMS batch — the timelock
// executes it later, satisfying the pendingDefaultAdmin check. Intentionally NOT retried.
func (tokenCrossChainToken) AcceptAdminRole(b operations.Bundle, chain evm.Chain, token common.Address) ([]contract.WriteOutput, error) {
	report, err := operations.ExecuteOperation(
		b, cross_chain_token.AcceptDefaultAdminTransfer, chain,
		contract.FunctionInput[struct{}]{
			ChainSelector: chain.Selector,
			Address:       token,
			Args:          struct{}{},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare accept default admin transfer: %w", err)
	}
	return []contract.WriteOutput{report.Output}, nil
}

func (tokenCrossChainToken) PendingAdminRoleTarget(b operations.Bundle, chain evm.Chain, token common.Address) (common.Address, error) {
	report, err := operations.ExecuteOperation(
		b, cross_chain_token.PendingDefaultAdmin, chain,
		contract.FunctionInput[struct{}]{
			ChainSelector: chain.Selector,
			Address:       token,
			Args:          struct{}{},
		},
		operations.WithRetryConfig(getRetryConfig[struct{}](b, chain, token.Hex())),
	)
	if err != nil {
		return common.Address{}, fmt.Errorf("failed to get pending default admin: %w", err)
	}
	return report.Output, nil
}

// GrantPoolRoles grants the pool MINTER_ROLE and BURNER_ROLE. Requires BURN_MINT_ADMIN_ROLE,
// which the deployer holds at deploy time.
func (tokenCrossChainToken) GrantPoolRoles(b operations.Bundle, chain evm.Chain, token, pool, _ common.Address) ([]contract.WriteOutput, error) {
	report, err := operations.ExecuteOperation(
		b, cross_chain_token.GrantMintAndBurnRoles, chain,
		contract.FunctionInput[common.Address]{
			ChainSelector: chain.Selector,
			Address:       token,
			Args:          pool,
		},
		operations.WithRetryConfig(getRetryConfig[common.Address](b, chain, token.Hex())),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to grant mint and burn roles: %w", err)
	}
	return []contract.WriteOutput{report.Output}, nil
}

func (tokenCrossChainToken) SetCCIPAdmin(b operations.Bundle, chain evm.Chain, token, ccipAdmin common.Address) ([]contract.WriteOutput, error) {
	report, err := operations.ExecuteOperation(
		b, cross_chain_token.SetCCIPAdmin, chain,
		contract.FunctionInput[string]{
			ChainSelector: chain.Selector,
			Address:       token,
			Args:          ccipAdmin.Hex(),
		},
		operations.WithRetryConfig(getRetryConfig[string](b, chain, token.Hex())),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to set CCIP admin: %w", err)
	}
	return []contract.WriteOutput{report.Output}, nil
}

func (tokenCrossChainToken) Transfer(b operations.Bundle, chain evm.Chain, token, to common.Address, scaledAmount *big.Int) ([]contract.WriteOutput, error) {
	// CrossChainToken inherits a standard ERC20 with an ABI-compatible transfer(address,uint256).
	return transferTokensERC20(b, chain, token, to, scaledAmount)
}

func (tokenCrossChainToken) Deploy(b operations.Bundle, chain evm.Chain, in tokensapi.DeployTokenInput) (datastore.AddressRef, []contract.WriteOutput, error) {
	maxSupply := big.NewInt(0)
	if in.Supply != nil {
		maxSupply = tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(*in.Supply), in.Decimals)
	}

	preMint := big.NewInt(0)
	if in.PreMint != nil {
		preMint = tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(*in.PreMint), in.Decimals)
	}

	// The constructor mints preMint to preMintRecipient. The generic DeployToken sequence then
	// transfers it to the configured sender, signed by the deployer — so the deployer must be the
	// recipient. preMint == 0 requires the recipient to be the zero address.
	preMintRecipient := common.Address{}
	if preMint.Sign() > 0 {
		preMintRecipient = chain.DeployerKey.From
	}

	// Set owner + burnMintRoleAdmin to the deployer so the pool roles can be granted and the
	// admin handover can be initiated. ccipAdmin starts as the deployer; the sequence sets the
	// real one via SetCCIPAdmin.
	ref, err := contract.MaybeDeployContract(b, cross_chain_token.Deploy, chain,
		contract.DeployInput[cross_chain_token.ConstructorArgs]{
			TypeAndVersion: deployment.NewTypeAndVersion(cross_chain_token.ContractType, *cross_chain_token.Version),
			ChainSelector:  chain.Selector,
			Qualifier:      &in.Symbol,
			Args: cross_chain_token.ConstructorArgs{
				BaseERC20: cross_chain_token.BaseERC20ConstructorArgs{
					Name:             in.Name,
					Symbol:           in.Symbol,
					MaxSupply:        maxSupply,
					PreMint:          preMint,
					PreMintRecipient: preMintRecipient,
					Decimals:         in.Decimals,
					CcipAdmin:        chain.DeployerKey.From,
				},
				BurnMintRoleAdmin: chain.DeployerKey.From,
				Owner:             chain.DeployerKey.From,
			},
		},
		nil,
	)
	if err != nil {
		return datastore.AddressRef{}, nil, fmt.Errorf("failed to deploy CrossChainToken: %w", err)
	}
	return ref, nil, nil
}
