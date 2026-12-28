package utils

import (
	"strings"
	"testing"

	"github.com/Masterminds/semver/v3"
)

func TestValidateDeployableContractVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		wantErr string
	}{
		{name: "minimum supported version", version: VersionSolanaV1_6_5},
		{name: "older version rejected", version: VersionSolanaV1_6_4, wantErr: "minimum supported version is 1.6.5"},
		{name: "legacy 0.1.x rejected", version: VersionSolanaV0_1_2, wantErr: "minimum supported version is 1.6.5"},
		{name: "cctp legacy suffix rejected", version: VersionSolanaV0_1_1, wantErr: "minimum supported version is 1.6.5"},
		{name: "empty version rejected", version: "", wantErr: "solana contract version is required"},
		{name: "invalid tag rejected", version: "v1.6.5", wantErr: "expected a tag like"},
		{name: "unknown version rejected", version: "solana-v9.9.9", wantErr: "unknown solana contract version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateDeployableContractVersion(tt.version)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateDeployableContractVersion(%q) returned error: %v", tt.version, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateDeployableContractVersion(%q) = %v, want error containing %q", tt.version, err, tt.wantErr)
			}
		})
	}
}

func TestValidateDeployableContractSemver(t *testing.T) {
	tests := []struct {
		name    string
		version *semver.Version
		wantErr string
	}{
		{name: "nil version allowed"},
		{name: "minimum supported version", version: semver.MustParse("1.6.5")},
		{name: "newer version allowed", version: semver.MustParse("1.7.0")},
		{name: "older version rejected", version: semver.MustParse("1.6.4"), wantErr: "minimum supported version is 1.6.5"},
		{name: "legacy version rejected", version: semver.MustParse("0.1.2"), wantErr: "minimum supported version is 1.6.5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateDeployableContractSemver(tt.version)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateDeployableContractSemver(%v) returned error: %v", tt.version, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateDeployableContractSemver(%v) = %v, want error containing %q", tt.version, err, tt.wantErr)
			}
		})
	}
}
