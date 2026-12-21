package testutils

import (
	"bytes"
	"fmt"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/utils"
	"github.com/smartcontractkit/freeport"
)

// SetupLocalSolNode sets up a local solana node via solana cli, and returns the url
func SetupLocalSolNode(t *testing.T) string {
	t.Helper()

	url, _ := SetupLocalSolNodeWithFlags(t)

	return url
}

// helper function to get a set of different random open ports
func getPorts(t *testing.T) (rpcPort, wsPort, faucetPort, gossipPort string) {
	t.Helper()

	const attempts = 5

	for range attempts {
		rpc := freeport.GetOne(t)
		ws := freeport.GetOne(t)

		rpcPort = strconv.Itoa(rpc)
		wsPort = strconv.Itoa(ws)

		if !utils.IsPortOpen(t, rpcPort) {
			continue
		}
		if !utils.IsPortOpen(t, wsPort) {
			continue
		}

		ports := freeport.GetN(t, 2)
		faucetPort = strconv.Itoa(ports[0])
		gossipPort = strconv.Itoa(ports[1])

		if faucetPort == rpcPort || faucetPort == wsPort {
			continue
		}
		if gossipPort == rpcPort || gossipPort == wsPort {
			continue
		}

		return
	}

	panic(fmt.Sprintf("unable to find unique open ports after %d attempts", attempts))
}

// SetupLocalSolNode sets up a local solana node via solana cli, and returns the url
func SetupLocalSolNodeWithFlags(t *testing.T, flags ...string) (string, string) {
	t.Helper()

	rpcPort, wsPort, faucetPort, gossipPort := getPorts(t)

	url := "http://127.0.0.1:" + rpcPort
	wsURL := "ws://127.0.0.1:" + wsPort

	args := append([]string{
		"--reset",
		"--rpc-port", rpcPort,
		"--faucet-port", faucetPort,
		"--gossip-port", gossipPort,
		"--ledger", t.TempDir(),
		// Run on Alpenglow consensus, which finalizes blocks immediately.
		"--alpenglow",
		// Alpenglow needs a slot time longer than 56ms. Use 16 ticks per slot to get
		// 100ms slots. With 8 ticks per slot the validator stops producing blocks.
		"--ticks-per-slot", "16",
		// Keep blocks for backfill and finality checks.
		"--limit-blockstore-size", "200000000",
		// account data direct mapping feature is disabled on mainnet,
		// so we disable it here to make the local cluster more similar to mainnet
		"--deactivate-feature", "EenyoWx9UMXYKpR8mW5Jmfmy2fRjzUtM7NduYMY8bx33",
	}, flags...)

	ctx := t.Context()
	cmd := exec.CommandContext(ctx, "solana-test-validator", args...)

	var stdErr bytes.Buffer
	cmd.Stderr = &stdErr
	var stdOut bytes.Buffer
	cmd.Stdout = &stdOut
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		assert.NoError(t, cmd.Process.Kill())
		if err2 := cmd.Wait(); assert.Error(t, err2) {
			if !assert.Contains(t, err2.Error(), "signal: killed", cmd.ProcessState.String()) {
				t.Logf("solana-test-validator\n stdout: %s\n stderr: %s", stdOut.String(), stdErr.String())
			}
		}
	})

	// Wait for api server to boot
	var ready bool
	for i := range 30 {
		time.Sleep(time.Second)
		client := rpc.New(url)
		out, err := client.GetHealth(t.Context())
		if err != nil || out != rpc.HealthOk {
			t.Logf("API server not ready yet (attempt %d)\n", i+1)
			continue
		}
		ready = true
		break
	}
	if !ready {
		t.Logf("Cmd output: %s\nCmd error: %s\n", stdOut.String(), stdErr.String())
	}
	require.True(t, ready)

	return url, wsURL
}

func FundTestAccounts(t *testing.T, keys []solana.PublicKey, url string) {
	t.Helper()

	ctx := t.Context()

	for i := range keys {
		account := keys[i].String()
		_, err := exec.CommandContext(
			ctx,
			"solana", "airdrop", "100",
			account,
			"--url", url,
		).Output()
		require.NoError(t, err)
	}
}
