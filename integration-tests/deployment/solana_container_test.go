package deployment

import (
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/onchain"
)

// solanaContainerConfig runs the validator with Alpenglow and 100 ms slots.
// Keep the image tag equal to devenv/env.toml and the CI build step.
var solanaContainerConfig = onchain.SolanaContainerConfig{
	Image: "solana-validator:agave-4.4.1",
	DockerCmdParamsOverrides: []string{
		"--alpenglow",
		"--ticks-per-slot", "16",
		"--limit-blockstore-size", "200000000",
	},
}
