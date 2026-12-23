package offramp

import (
	"testing"

	"github.com/gagliardetto/solana-go"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/ccip_offramp"
	deployops "github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	"github.com/smartcontractkit/chainlink-common/pkg/types/ccipocr3"
)

func TestIsOcr3ConfigSet(t *testing.T) {
	signers := [][20]byte{{1}, {2}, {3}, {4}}
	transmitters := []solana.PublicKey{{5}, {6}, {7}, {8}}
	digest := [32]byte{9}

	// The program stores oracles reverse-sorted and zero-padded.
	stored := func(verifySignatures bool) ccip_offramp.Ocr3Config {
		cfg := ccip_offramp.Ocr3Config{
			ConfigInfo: ccip_offramp.Ocr3ConfigInfo{
				ConfigDigest:                   digest,
				F:                              1,
				IsSignatureVerificationEnabled: btoi(verifySignatures),
			},
		}
		for i := range transmitters {
			cfg.Transmitters[i] = transmitters[len(transmitters)-1-i]
		}
		if verifySignatures {
			for i := range signers {
				cfg.Signers[i] = signers[len(signers)-1-i]
			}
		}
		return cfg
	}
	want := func(verifySignatures bool) deployops.OCR3ConfigArgs {
		pluginType := ccipocr3.PluginTypeCCIPExec
		if verifySignatures {
			pluginType = ccipocr3.PluginTypeCCIPCommit
		}
		return deployops.OCR3ConfigArgs{
			ConfigDigest:                   digest,
			PluginType:                     pluginType,
			F:                              1,
			IsSignatureVerificationEnabled: verifySignatures,
		}
	}

	t.Run("commit config already set", func(t *testing.T) {
		require.True(t, isOcr3ConfigSet(stored(true), want(true), signers, transmitters))
	})
	t.Run("exec config ignores signers", func(t *testing.T) {
		require.True(t, isOcr3ConfigSet(stored(false), want(false), signers, transmitters))
	})
	t.Run("nothing set yet", func(t *testing.T) {
		require.False(t, isOcr3ConfigSet(ccip_offramp.Ocr3Config{}, want(true), signers, transmitters))
	})
	t.Run("different digest", func(t *testing.T) {
		arg := want(true)
		arg.ConfigDigest = [32]byte{10}
		require.False(t, isOcr3ConfigSet(stored(true), arg, signers, transmitters))
	})
	t.Run("different F", func(t *testing.T) {
		arg := want(true)
		arg.F = 2
		require.False(t, isOcr3ConfigSet(stored(true), arg, signers, transmitters))
	})
	t.Run("replaced signer", func(t *testing.T) {
		changed := [][20]byte{{1}, {2}, {3}, {11}}
		require.False(t, isOcr3ConfigSet(stored(true), want(true), changed, transmitters))
	})
	t.Run("removed signer", func(t *testing.T) {
		require.False(t, isOcr3ConfigSet(stored(true), want(true), signers[:3], transmitters))
	})
	t.Run("added transmitter", func(t *testing.T) {
		added := append(append([]solana.PublicKey{}, transmitters...), solana.PublicKey{12})
		require.False(t, isOcr3ConfigSet(stored(true), want(true), signers, added))
	})
}
