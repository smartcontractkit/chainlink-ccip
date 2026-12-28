package changesets

import (
	"errors"
	"fmt"

	"github.com/gagliardetto/solana-go"
	solRpc "github.com/gagliardetto/solana-go/rpc"
	mcmsTypes "github.com/smartcontractkit/mcms/types"

	cldf_solana "github.com/smartcontractkit/chainlink-deployments-framework/chain/solana"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"

	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/shared"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/solutils"
	solBurnMintTokenPool "github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/burnmint_token_pool"
	cctp_token_pool "github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/cctp_token_pool"
	solLockReleaseTokenPool "github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/lockrelease_token_pool"
)

// tokenPoolGlobalConfigInit describes how to initialize a missing token pool global config.
type tokenPoolGlobalConfigInit struct {
	Instruction solana.Instruction
	ConfigPDA   solana.PublicKey
	Authority   solana.PublicKey
	// UseMCMS is true when the program upgrade authority is the timelock signer PDA and the
	// instruction must be executed through MCMS. Otherwise the deployer key signs directly.
	UseMCMS bool
}

func accountExists(e cldf.Environment, chain cldf_solana.Chain, account solana.PublicKey) (bool, error) {
	_, err := chain.Client.GetAccountInfo(e.GetContext(), account)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, solRpc.ErrNotFound):
		return false, nil
	default:
		return false, err
	}
}

// prepareTokenPoolGlobalConfigInit checks live on-chain whether the token pool global config PDA
// exists. It returns (nil, nil) when the account already exists, so callers can safely re-run.
// Otherwise it builds the init_global_config instruction signed by the program's upgrade
// authority and reports whether it has to go through MCMS.
func prepareTokenPoolGlobalConfigInit(
	e cldf.Environment,
	chain cldf_solana.Chain,
	tokenPool solana.PublicKey,
	poolType cldf.ContractType,
	routerProgramAddress solana.PublicKey,
	rmnRemoteAddress solana.PublicKey,
) (*tokenPoolGlobalConfigInit, error) {
	if tokenPool.IsZero() {
		return nil, errors.New("token pool program ID is zero")
	}
	configPDA, err := TokenPoolGlobalConfigPDA(tokenPool)
	if err != nil {
		return nil, fmt.Errorf("failed to get solana token pool global config PDA: %w", err)
	}
	exists, err := accountExists(e, chain, configPDA)
	if err != nil {
		return nil, fmt.Errorf("failed to check token pool global config account %s: %w", configPDA, err)
	}
	if exists {
		e.Logger.Infow("Token pool global config already initialized", "tokenPool", tokenPool.String(), "configPDA", configPDA.String())
		return nil, nil
	}

	programDataAddress, err := solutils.GetProgramDataAddress(chain.Client, tokenPool)
	if err != nil {
		return nil, fmt.Errorf("failed to get program data address for token pool %s: %w", tokenPool, err)
	}
	authority, hasAuthority, err := solutils.GetUpgradeAuthority(chain.Client, programDataAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to get upgrade authority for token pool %s: %w", tokenPool, err)
	}
	if !hasAuthority || authority.IsZero() {
		return nil, fmt.Errorf("token pool program %s has no upgrade authority; cannot initialize global config", tokenPool)
	}

	useMCMS := false
	if !authority.Equals(chain.DeployerKey.PublicKey()) {
		timelockSignerPDA, err := FetchTimelockSigner(e, chain.Selector)
		if err != nil {
			return nil, fmt.Errorf("token pool program %s upgrade authority %s is not the deployer key and the timelock signer could not be resolved: %w", tokenPool, authority, err)
		}
		if !authority.Equals(timelockSignerPDA) {
			return nil, fmt.Errorf("token pool program %s upgrade authority %s is neither the deployer key nor the timelock signer %s", tokenPool, authority, timelockSignerPDA)
		}
		useMCMS = true
	}

	var ix solana.Instruction
	switch poolType {
	case shared.BurnMintTokenPool:
		runSafely(func() {
			solBurnMintTokenPool.SetProgramID(tokenPool)
		})
		ix, err = solBurnMintTokenPool.NewInitGlobalConfigInstruction(
			routerProgramAddress,
			rmnRemoteAddress,
			configPDA,
			authority,
			solana.SystemProgramID,
			tokenPool,
			programDataAddress,
		).ValidateAndBuild()
	case shared.LockReleaseTokenPool:
		runSafely(func() {
			solLockReleaseTokenPool.SetProgramID(tokenPool)
		})
		ix, err = solLockReleaseTokenPool.NewInitGlobalConfigInstruction(
			routerProgramAddress,
			rmnRemoteAddress,
			configPDA,
			authority,
			solana.SystemProgramID,
			tokenPool,
			programDataAddress,
		).ValidateAndBuild()
	case shared.CCTPTokenPool:
		runSafely(func() {
			cctp_token_pool.SetProgramID(tokenPool)
		})
		ix, err = cctp_token_pool.NewInitGlobalConfigInstruction(
			configPDA,
			authority,
			solana.SystemProgramID,
			tokenPool,
			programDataAddress,
		).ValidateAndBuild()
	default:
		return nil, fmt.Errorf("invalid token pool type %q: cannot initialize global config", poolType)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to build init global config instruction for token pool %s: %w", tokenPool, err)
	}
	data, err := ix.Data()
	if err != nil {
		return nil, fmt.Errorf("failed to read init global config instruction data for token pool %s: %w", tokenPool, err)
	}
	return &tokenPoolGlobalConfigInit{
		Instruction: solana.NewInstruction(tokenPool, ix.Accounts(), data),
		ConfigPDA:   configPDA,
		Authority:   authority,
		UseMCMS:     useMCMS,
	}, nil
}

// ensureTokenPoolGlobalConfig initializes the token pool global config when the PDA is missing.
// Existing configs are a no-op. When the program upgrade authority is the timelock signer, the
// MCMS transaction is appended to txns so it can be included in the caller's proposal; otherwise
// the instruction is confirmed directly with the deployer key.
func ensureTokenPoolGlobalConfig(
	e cldf.Environment,
	chain cldf_solana.Chain,
	tokenPool solana.PublicKey,
	poolType cldf.ContractType,
	routerProgramAddress solana.PublicKey,
	rmnRemoteAddress solana.PublicKey,
	txns *[]mcmsTypes.Transaction,
) error {
	init, err := prepareTokenPoolGlobalConfigInit(e, chain, tokenPool, poolType, routerProgramAddress, rmnRemoteAddress)
	if err != nil {
		return err
	}
	if init == nil {
		return nil
	}
	if init.UseMCMS {
		if txns == nil {
			return errors.New("cannot add token pool global config MCMS transaction without output slice")
		}
		tx, err := BuildMCMSTxn(init.Instruction, tokenPool.String(), poolType)
		if err != nil {
			return fmt.Errorf("failed to build MCMS transaction for token pool global config: %w", err)
		}
		*txns = append(*txns, *tx)
		return nil
	}
	if err := chain.Confirm([]solana.Instruction{init.Instruction}); err != nil {
		return fmt.Errorf("failed to confirm init global config instruction for token pool %s: %w", tokenPool, err)
	}
	e.Logger.Infow("Initialized token pool global config", "tokenPool", tokenPool.String(), "configPDA", init.ConfigPDA.String())
	return nil
}
