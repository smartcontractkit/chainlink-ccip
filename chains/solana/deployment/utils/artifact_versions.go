package utils

import (
	"fmt"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// MinimumDeployableSolanaContractVersion is the oldest Solana contracts release that can be
// deployed: 1.6.5 is the first release built for sBPFv3, and sBPFv0 binaries are rejected once
// sBPFv3 is enabled.
const MinimumDeployableSolanaContractVersion = "1.6.5"

// Mapping between Semver Tags and commit SHA from chainlink-ccip repository for Solana Contracts.
// Source tags (GitHub releases):
// - solana-v1.6.5
// - solana-v1.6.4
// - solana-v1.6.3
// - solana-v1.6.2
// - solana-v1.6.1
// - solana-v1.6.0
// - solana-v0.1.2
// - solana-v0.1.1-cctp
// - solana-v0.1.1
// - solana-v0.1.0

// Public version constants.
const (
	// Versions for Chainlink CCIP Solana contracts
	VersionSolanaV1_6_5           = "solana-v1.6.5"
	VersionSolanaV1_6_4           = "solana-v1.6.4"
	VersionSolanaV1_6_3           = "solana-v1.6.3"
	VersionSolanaV1_6_2           = "solana-v1.6.2"
	VersionSolanaV1_6_1           = "solana-v1.6.1"
	VersionSolanaV1_6_0           = "solana-v1.6.0"
	VersionSolanaV0_1_2           = "solana-v0.1.2"
	VersionSolanaV0_1_1           = "solana-v0.1.1-cctp"
	VersionSolanaV0_1_1TokenPools = "solana-v0.1.1"
	VersionSolanaV0_1_0           = "solana-v0.1.0"
)

// VersionToShortCommitSHA maps a version tag to its corresponding short commit SHA.
var VersionToShortCommitSHA = map[string]string{
	VersionSolanaV1_6_5:           "5504392e106e",
	VersionSolanaV1_6_4:           "c73892d4d339",
	VersionSolanaV1_6_3:           "1f9fb0b2d9e5",
	VersionSolanaV1_6_2:           "9546a59bd0a3",
	VersionSolanaV1_6_1:           "cb23ec38649f",
	VersionSolanaV1_6_0:           "d0d81df31957",
	VersionSolanaV0_1_2:           "b96a80a69ad2",
	VersionSolanaV0_1_1:           "7f8a0f403c3a",
	VersionSolanaV0_1_1TokenPools: "ee587a6c0562",
	VersionSolanaV0_1_0:           "be8d09930aaa",
}

var VersionToFullCommitSHA = map[string]string{
	VersionSolanaV1_6_5:           "5504392e106ef7c57d93792d28446795bb29e241",
	VersionSolanaV1_6_4:           "c73892d4d33926195eee87b77013883e650a833c",
	VersionSolanaV1_6_3:           "1f9fb0b2d9e57626d5bb2d5c64840415228be732",
	VersionSolanaV1_6_2:           "9546a59bd0a3cee4ddc8ae4042da533e62225b78",
	VersionSolanaV1_6_1:           "cb23ec38649f9d23aabd0350e30d3d649ebc2174",
	VersionSolanaV1_6_0:           "d0d81df3195728091cad1b0569a2980201a92e97",
	VersionSolanaV0_1_2:           "b96a80a69ad2696c48d645d0cf7807fd02a212c8",
	VersionSolanaV0_1_1:           "7f8a0f403c3acbf740fa6d50d71bfb80a8b12ab8",
	VersionSolanaV0_1_1TokenPools: "ee587a6c056204009310019b790ed6d474825316",
	VersionSolanaV0_1_0:           "be8d09930aaaae31b574ef316ca73021fe272b08",
}

var minimumDeployableSolanaContractSemver = semver.MustParse(MinimumDeployableSolanaContractVersion)

// ValidateDeployableContractSemver rejects contract versions older than
// MinimumDeployableSolanaContractVersion. A nil version is allowed because upgrade configs only
// specify the programs they upgrade.
func ValidateDeployableContractSemver(version *semver.Version) error {
	if version == nil {
		return nil
	}
	if version.LessThan(minimumDeployableSolanaContractSemver) {
		return fmt.Errorf("solana contract version %s is not deployable: minimum supported version is %s", version, MinimumDeployableSolanaContractVersion)
	}
	return nil
}

// ValidateDeployableContractVersion rejects contract versions that cannot be resolved to
// artifacts or that are older than MinimumDeployableSolanaContractVersion.
func ValidateDeployableContractVersion(version string) error {
	if version == "" {
		return fmt.Errorf("solana contract version is required")
	}
	raw, ok := strings.CutPrefix(version, "solana-v")
	if !ok {
		return fmt.Errorf("invalid solana contract version %q: expected a tag like %q", version, VersionSolanaV1_6_5)
	}
	parsed, err := semver.StrictNewVersion(raw)
	if err != nil {
		return fmt.Errorf("invalid solana contract version %q: %w", version, err)
	}
	if err := ValidateDeployableContractSemver(parsed); err != nil {
		return fmt.Errorf("%s (expected tag %s)", err, VersionSolanaV1_6_5)
	}
	if _, ok := VersionToShortCommitSHA[version]; !ok {
		return fmt.Errorf("unknown solana contract version %q: add it to artifact_versions.go", version)
	}
	if _, ok := VersionToFullCommitSHA[version]; !ok {
		return fmt.Errorf("unknown solana contract version %q: add it to artifact_versions.go", version)
	}
	return nil
}
