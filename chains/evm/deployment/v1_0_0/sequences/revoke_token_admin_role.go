package sequences

import (
	"errors"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/tokens/tokenimpl"
	datastore_utils_evm "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/datastore"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	cciputils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	evm_contract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	cldf_deployment "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcms_types "github.com/smartcontractkit/mcms/types"
)

var RevokeTokenAdminRole = cldf_ops.NewSequence(
	"evm-revoke-token-admin-role",
	cciputils.Version_1_0_0,
	"Revoke an admin role from an EVM token",
	func(b cldf_ops.Bundle, chains cldf_chain.BlockChains, input tokensapi.RevokeTokenAdminRoleSequenceInput) (sequences.OnChainOutput, error) {
		// Validate the chain
		chain, ok := chains.EVMChains()[input.ChainSelector]
		if !ok {
			return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not found among provided EVM chains", input.ChainSelector)
		}
		if !datastore_utils.IsAddressRefFullyPopulated(input.TokenRef) {
			return sequences.OnChainOutput{}, fmt.Errorf("token ref is incomplete: %v", input.TokenRef)
		}

		// Validate the token address
		tokenAddress, err := datastore_utils_evm.ToEVMAddress(input.TokenRef)
		if err != nil {
			return sequences.OnChainOutput{}, fmt.Errorf("failed to convert token ref to EVM address: %w", err)
		}
		if tokenAddress == (common.Address{}) {
			return sequences.OnChainOutput{}, errors.New("token address cannot be the zero address")
		}

		// Validate timelock address (if it exists)
		timelockAddress := common.Address{}
		if input.TimelockAddress != "" {
			if !common.IsHexAddress(input.TimelockAddress) {
				return sequences.OnChainOutput{}, fmt.Errorf("timelock address %q is not a valid hex address", input.TimelockAddress)
			} else {
				timelockAddress = common.HexToAddress(input.TimelockAddress)
			}
		}

		// Validate the fallback address (if provided)
		fallbackAddress := common.Address{}
		if input.FallbackAddress != "" {
			if !common.IsHexAddress(input.FallbackAddress) {
				return sequences.OnChainOutput{}, fmt.Errorf("fallback address %q is not a valid hex address", input.FallbackAddress)
			} else {
				fallbackAddress = common.HexToAddress(input.FallbackAddress)
			}
		}

		// Validate that the token type supports admin role management
		tokenImpl, ok := tokenimpl.Get(cldf_deployment.ContractType(input.TokenRef.Type))
		if !ok {
			return sequences.OnChainOutput{}, fmt.Errorf("unsupported token type %q for token address %q on chain %d", input.TokenRef.Type, input.TokenRef.Address, input.TokenRef.ChainSelector)
		}
		caps := tokenImpl.Capabilities()
		if !caps.SupportsAdminRole {
			return sequences.OnChainOutput{}, fmt.Errorf("token %s on chain %d with type %s does not support admin role management", tokenAddress.Hex(), input.ChainSelector, input.TokenRef.Type)
		}

		// UsesAsyncRoleManagement tokens (e.g. BurnMintERC20Transparent) have no equivalent for an
		// independent "revoke admin from address X" operation: grantRole/revokeRole revert
		// unconditionally for their admin role, and completing a transfer via
		// acceptDefaultAdminTransfer requires the *target* admin's own signature, which this
		// sequence has no way to guarantee for an arbitrary AdminAddress/FallbackAddress. Fail
		// clearly rather than attempting a synchronous revoke that would revert on-chain.
		//
		// Tokens that additionally set SupportsRevokeBurnMintAdminRole expose a separate,
		// synchronously revocable role, so RevokeBurnMintAdminRole can target that and the
		// revocation is allowed.
		if caps.UsesAsyncRoleManagement && !caps.SupportsRevokeBurnMintAdminRole {
			return sequences.OnChainOutput{}, fmt.Errorf("token %s on chain %d with type %s uses async role management and does not support revoking an admin role via this changeset", tokenAddress.Hex(), input.ChainSelector, input.TokenRef.Type)
		}

		// This operation will be run by either timelock or the deployer key, so we need to ensure that
		// the account running the operation has sufficient access to perform the operation. If this is
		// not the case, then we return no operations and log a warning instead of returning an error.
		timelockHasAdminRole := false
		if timelockAddress != (common.Address{}) {
			if hasRole, err := tokenImpl.HasAdminRole(b, chain, tokenAddress, timelockAddress); err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to check admin role for timelock %s on token %s: %w", timelockAddress.Hex(), tokenAddress.Hex(), err)
			} else {
				timelockHasAdminRole = hasRole
			}
		}
		deployerHasAdminRole := false
		if chain.DeployerKey.From != (common.Address{}) {
			if hasRole, err := tokenImpl.HasAdminRole(b, chain, tokenAddress, chain.DeployerKey.From); err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to check admin role for deployer %s on token %s: %w", chain.DeployerKey.From.Hex(), tokenAddress.Hex(), err)
			} else {
				deployerHasAdminRole = hasRole
			}
		}
		if !timelockHasAdminRole && !deployerHasAdminRole {
			b.Logger.Warnf("neither timelock %s nor deployer %s has an admin role on token %s on chain %d; skipping revoke since there is no account with sufficient permissions to perform the operation", timelockAddress.Hex(), chain.DeployerKey.From.Hex(), tokenAddress.Hex(), input.ChainSelector)
			return sequences.OnChainOutput{}, nil
		}

		// Resolve the account to revoke the burn/mint admin role from. An explicit AdminAddress
		// wins. Otherwise, for tokens with a distinct burn/mint admin role, target whichever of
		// the timelock / deployer holds it; for all other tokens, target the configured timelock,
		// falling back to the deployer only when no timelock is configured.
		var revokeAddress common.Address
		switch {
		case input.AdminAddress != "":
			if !common.IsHexAddress(input.AdminAddress) {
				return sequences.OnChainOutput{}, fmt.Errorf("admin address %q is not a valid hex address", input.AdminAddress)
			}
			revokeAddress = common.HexToAddress(input.AdminAddress)
			if revokeAddress == (common.Address{}) {
				return sequences.OnChainOutput{}, errors.New("admin address cannot be the zero address")
			}
		case caps.SupportsRevokeBurnMintAdminRole:
			// The revocable role can be held by an account that no longer holds DEFAULT_ADMIN_ROLE,
			// so resolve the target by the revocable role rather than by the admin role. The
			// account that executes the revoke is chosen separately (by IsAllowedCaller) and may be
			// a different one (e.g. the timelock, which is the role admin of BURN_MINT_ADMIN).
			timelockHoldsBurnMintAdminRole, err := tokenImpl.HasBurnMintAdminRole(b, chain, tokenAddress, timelockAddress)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to check burn mint admin role for timelock %s on token %s: %w", timelockAddress.Hex(), tokenAddress.Hex(), err)
			}
			deployerHoldsBurnMintAdminRole, err := tokenImpl.HasBurnMintAdminRole(b, chain, tokenAddress, chain.DeployerKey.From)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to check burn mint admin role for deployer %s on token %s: %w", chain.DeployerKey.From.Hex(), tokenAddress.Hex(), err)
			}
			switch {
			case timelockHoldsBurnMintAdminRole:
				revokeAddress = timelockAddress
			case deployerHoldsBurnMintAdminRole:
				revokeAddress = chain.DeployerKey.From
			}
		case timelockAddress != (common.Address{}):
			// Legacy behavior: target the configured timelock; the later "does the target hold the
			// role" check skips when it doesn't.
			revokeAddress = timelockAddress
		case input.TimelockAddress != "":
			// A timelock address was resolved but is the zero address: reject rather than falling
			// through to the deployer, which could strip the token's last admin.
			return sequences.OnChainOutput{}, fmt.Errorf("timelock address %q resolved to the zero address on chain %d", input.TimelockAddress, input.ChainSelector)
		default:
			revokeAddress = chain.DeployerKey.From
		}
		if revokeAddress == (common.Address{}) {
			// Only reachable for tokens with a distinct burn/mint admin role: neither the timelock
			// nor the deployer holds it (e.g. a repeat run after the role was already revoked).
			b.Logger.Infof("neither the timelock %s nor the deployer %s holds the burn mint admin role on token %s on chain %d; skipping revoke", timelockAddress.Hex(), chain.DeployerKey.From.Hex(), tokenAddress.Hex(), input.ChainSelector)
			return sequences.OnChainOutput{}, nil
		}

		// If the fallback address is unspecified OR the fallback and revoke addresses are the
		// same, then we skip the grant operation and assume the user wants to bypass all role
		// protections. If the fallback and revoke addresses differ, then the token admin role
		// is granted to the fallback address (if applicable) and we proceed with revoking the
		// admin role from the revoke address. The fallback address is an extra safety measure
		// that ensures there's at least one account with the admin role on the token contract.
		// If the target does not hold the burn/mint admin role there is nothing to revoke, so return
		// before the fallback logic: starting an ownership handover with no accompanying revocation
		// would be a surprising side effect (e.g. re-running a completed revocation). This only
		// applies to tokens whose revocable role is separate from DEFAULT_ADMIN_ROLE; for every other
		// token type the fallback grant below must still run (documented behavior).
		revokeAccountHoldsBurnMintAdminRole, err := tokenImpl.HasBurnMintAdminRole(b, chain, tokenAddress, revokeAddress)
		if err != nil {
			return sequences.OnChainOutput{}, fmt.Errorf("failed to check burn mint admin role for %s on token %s: %w", revokeAddress.Hex(), tokenAddress.Hex(), err)
		}
		if !revokeAccountHoldsBurnMintAdminRole && caps.SupportsRevokeBurnMintAdminRole {
			b.Logger.Infof("admin %s does not hold the burn mint admin role on token %s on chain %d; nothing to revoke", revokeAddress.Hex(), tokenAddress.Hex(), input.ChainSelector)
			return sequences.OnChainOutput{}, nil
		}

		var writes []evm_contract.WriteOutput
		switch {
		case caps.SupportsRevokeBurnMintAdminRole:
			// These tokens separate the revocable burn/mint admin role from DEFAULT_ADMIN_ROLE,
			// which can only be transferred. Begin the DEFAULT_ADMIN transfer to the fallback so
			// the revoke is a full handover rather than leaving the target as owner. Skip when the
			// fallback already holds the role or any transfer is already in flight: an in-flight
			// transfer is never overwritten here (use GrantTokenAdminRole to retarget deliberately).
			if fallbackAddress == (common.Address{}) || fallbackAddress == revokeAddress {
				b.Logger.Warnf("no fallback address provided (or it equals the revoke target) for token %s on chain %d; revoking the burn/mint admin role only — DEFAULT_ADMIN_ROLE remains with its current holder", tokenAddress.Hex(), input.ChainSelector)
				break
			}
			fallbackHasAdminRole, err := tokenImpl.HasAdminRole(b, chain, tokenAddress, fallbackAddress)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to check admin role for fallback address %s on token %s: %w", fallbackAddress.Hex(), tokenAddress.Hex(), err)
			}
			pendingTarget, err := tokenImpl.PendingAdminRoleTarget(b, chain, tokenAddress)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to check pending admin transfer for token %s: %w", tokenAddress.Hex(), err)
			}
			switch {
			case fallbackHasAdminRole:
				b.Logger.Infof("fallback address %s already holds the admin role on token %s on chain %d; skipping default admin transfer", fallbackAddress.Hex(), tokenAddress.Hex(), input.ChainSelector)
			case pendingTarget == fallbackAddress:
				b.Logger.Infof("a default admin transfer to fallback address %s is already pending on token %s on chain %d; skipping", fallbackAddress.Hex(), tokenAddress.Hex(), input.ChainSelector)
			case pendingTarget != (common.Address{}):
				b.Logger.Warnf("a default admin transfer to %s is already pending on token %s on chain %d; not overwriting it with fallback %s (use GrantTokenAdminRole to retarget deliberately)", pendingTarget.Hex(), tokenAddress.Hex(), input.ChainSelector, fallbackAddress.Hex())
			default:
				output, err := tokenImpl.GrantAdminRole(b, chain, tokenAddress, fallbackAddress)
				if err != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to begin default admin transfer to fallback %s on token %s: %w", fallbackAddress.Hex(), tokenAddress.Hex(), err)
				}
				writes = append(writes, output...)
			}
		case fallbackAddress != (common.Address{}) && fallbackAddress != revokeAddress:
			fallbackAccountHasAdminRole, err := tokenImpl.HasAdminRole(b, chain, tokenAddress, fallbackAddress)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to check admin role for fallback address %s on token %s: %w", fallbackAddress.Hex(), tokenAddress.Hex(), err)
			}
			if !fallbackAccountHasAdminRole {
				if output, err := tokenImpl.GrantAdminRole(b, chain, tokenAddress, fallbackAddress); err != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to grant admin role to fallback address %s on token %s: %w", fallbackAddress.Hex(), tokenAddress.Hex(), err)
				} else {
					writes = append(writes, output...)
				}
			} else {
				b.Logger.Infof("fallback address %s already has an admin role on token %s on chain %d; skipping grant", fallbackAddress.Hex(), tokenAddress.Hex(), input.ChainSelector)
			}
		default:
			b.Logger.Warnf("no fallback address provided or fallback address is the same as revoke address for token %s on chain %d; skipping grant operation and proceeding directly to revoke (this can be dangerous if the revoke address is the only account with admin role on the token)", tokenAddress.Hex(), input.ChainSelector)
		}

		if revokeAccountHoldsBurnMintAdminRole {
			if output, err := tokenImpl.RevokeBurnMintAdminRole(b, chain, tokenAddress, revokeAddress); err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to revoke burn mint admin role from %s on token %s: %w", revokeAddress.Hex(), tokenAddress.Hex(), err)
			} else {
				writes = append(writes, output...)
			}
		} else {
			b.Logger.Infof("admin %s does not hold the burn mint admin role on token %s on chain %d; skipping revoke", revokeAddress.Hex(), tokenAddress.Hex(), input.ChainSelector)
		}

		if len(writes) == 0 {
			b.Logger.Infof("no writes generated for revoking admin role from %s on token %s on chain %d; skipping operation", revokeAddress.Hex(), tokenAddress.Hex(), input.ChainSelector)
			return sequences.OnChainOutput{}, nil
		}

		batchOp, err := evm_contract.NewBatchOperationFromWrites(writes)
		if err != nil {
			return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation for token admin role revocation: %w", err)
		}

		return sequences.OnChainOutput{BatchOps: []mcms_types.BatchOperation{batchOp}}, nil
	},
)
