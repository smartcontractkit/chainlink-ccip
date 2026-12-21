package deployment

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/gagliardetto/solana-go"
	solrpc "github.com/gagliardetto/solana-go/rpc"
	"github.com/stretchr/testify/require"

	solcommon "github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/common"
	fchain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	solanachain "github.com/smartcontractkit/chainlink-deployments-framework/chain/solana"
	solanaprov "github.com/smartcontractkit/chainlink-deployments-framework/chain/solana/provider"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/solana/provider/rpcclient"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	"github.com/smartcontractkit/freeport"
)

// withLocalSolana starts a local solana-test-validator process per selector using Agave's
// Alpenglow consensus. Finalization under Alpenglow is effectively immediate, so the
// finalized-commitment code paths used by deployment tooling do not pay the legacy
// confirmation-to-root latency. It also avoids the slow Docker container startup and the
// 15s post-start delay from the framework's CTF provider.
func withLocalSolana(
	t *testing.T, selectors []uint64, programsPath string, programIDs map[string]string,
) environment.LoadOpt {
	t.Helper()

	chains := make([]fchain.BlockChain, 0, len(selectors))
	for _, selector := range selectors {
		chains = append(chains, startLocalSolana(t, selector, programsPath, programIDs))
	}

	return environment.WithChains(chains...)
}

func startLocalSolana(
	t *testing.T, selector uint64, programsPath string, programIDs map[string]string,
) fchain.BlockChain {
	t.Helper()

	validatorBin, err := exec.LookPath("solana-test-validator")
	require.NoError(t, err, "solana-test-validator not found in PATH; install Agave 4.2 or later")

	deployerKey, err := solana.NewRandomPrivateKey()
	require.NoError(t, err)

	// solana-test-validator binds its WebSocket port immediately after the RPC port.
	rpcPort, wsPort := takeAdjacentPorts(t)
	faucetPort := freeport.GetOne(t)
	gossipPort := freeport.GetOne(t)

	args := []string{
		"--reset",
		"--rpc-port", strconv.Itoa(rpcPort),
		"--faucet-port", strconv.Itoa(faucetPort),
		"--gossip-port", strconv.Itoa(gossipPort),
		"--ledger", t.TempDir(),
		// Alpenglow finalizes blocks immediately, matching the finalized-commitment paths
		// used by the deployment tooling.
		"--alpenglow",
		"--deactivate-feature", "EenyoWx9UMXYKpR8mW5Jmfmy2fRjzUtM7NduYMY8bx33",
		"--mint", deployerKey.PublicKey().String(),
	}

	programNames := make([]string, 0, len(programIDs))
	for name := range programIDs {
		programNames = append(programNames, name)
	}
	sort.Strings(programNames)
	for _, name := range programNames {
		args = append(args,
			"--upgradeable-program", programIDs[name],
			filepath.Join(programsPath, name+".so"),
			deployerKey.PublicKey().String(),
		)
	}

	var output bytes.Buffer
	cmd := exec.CommandContext(t.Context(), validatorBin, args...)
	cmd.Stdout = &output
	cmd.Stderr = &output
	require.NoError(t, cmd.Start(), "failed to start solana-test-validator")
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("solana-test-validator output:\n%s", output.String())
		}
	})

	httpURL := "http://127.0.0.1:" + strconv.Itoa(rpcPort)
	wsURL := "ws://127.0.0.1:" + strconv.Itoa(wsPort)
	client := solrpc.New(httpURL)

	readyDeadline := time.Now().Add(30 * time.Second)
	for {
		health, herr := client.GetHealth(t.Context())
		if herr == nil && health == solrpc.HealthOk {
			break
		}
		if time.Now().After(readyDeadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("solana-test-validator did not become healthy: %v\n%s", herr, output.String())
		}
		time.Sleep(200 * time.Millisecond)
	}

	require.Eventually(t, func() bool {
		slot, serr := client.GetSlot(t.Context(), solrpc.CommitmentFinalized)
		return serr == nil && slot > 0
	}, 30*time.Second, 100*time.Millisecond, "solana-test-validator did not finalize its first slot")

	keypairDir := t.TempDir()
	keypairPath := filepath.Join(keypairDir, "solana-keypair.json")
	require.NoError(t, solanaprov.WritePrivateKeyToPath(keypairPath, deployerKey))

	rpcClient := rpcclient.New(client, deployerKey)
	chain := &solanachain.Chain{
		Selector:       selector,
		Client:         rpcClient.Client,
		URL:            httpURL,
		WSURL:          wsURL,
		DeployerKey:    &deployerKey,
		DeployerSigner: rpcClient.Signer,
		ProgramsPath:   programsPath,
		KeypairPath:    keypairPath,
		SendAndConfirm: func(
			ctx context.Context, instructions []solana.Instruction, txMods ...rpcclient.TxModifier,
		) error {
			_, serr := rpcClient.SendAndConfirmTx(ctx, instructions,
				rpcclient.WithTxModifiers(txMods...),
				rpcclient.WithRetry(500, 50*time.Millisecond),
			)
			return serr
		},
		Confirm: func(instructions []solana.Instruction, opts ...solcommon.TxModifier) error {
			emptyLookupTables := map[solana.PublicKey]solana.PublicKeySlice{}
			_, cerr := solcommon.SendAndConfirmWithLookupTablesAndRetries(
				context.Background(),
				rpcClient.Client,
				instructions,
				deployerKey,
				solrpc.CommitmentFinalized,
				emptyLookupTables,
				opts...,
			)
			return cerr
		},
	}

	return chain
}

func takeAdjacentPorts(t *testing.T) (int, int) {
	t.Helper()

	for {
		ports, err := freeport.Take(2)
		require.NoError(t, err)
		if ports[1] == ports[0]+1 {
			t.Cleanup(func() { freeport.Return(ports) })
			return ports[0], ports[1]
		}
		freeport.Return(ports)
		time.Sleep(50 * time.Millisecond)
	}
}
