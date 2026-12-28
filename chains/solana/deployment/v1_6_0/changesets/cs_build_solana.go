package changesets

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gagliardetto/solana-go"

	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/utils"

	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"

	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/shared"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/solutils"
)

// Configuration
const (
	repoURL   = "https://github.com/smartcontractkit/chainlink-ccip.git"
	cloneDir  = "./temp-repo"
	anchorDir = "chains/solana/contracts" // Path to the Anchor project within the repo
	deployDir = "chains/solana/contracts/target/deploy"
)

// Map program names to their Rust file paths (relative to the Anchor project root)
// Needed for upgrades in place
var programToFileMap = map[cldf.ContractType]string{
	shared.Router:                     "programs/ccip-router/src/lib.rs",
	shared.CCIPCommon:                 "programs/ccip-common/src/lib.rs",
	shared.FeeQuoter:                  "programs/fee-quoter/src/lib.rs",
	shared.OffRamp:                    "programs/ccip-offramp/src/lib.rs",
	shared.BurnMintTokenPool:          "programs/burnmint-token-pool/src/lib.rs",
	shared.LockReleaseTokenPool:       "programs/lockrelease-token-pool/src/lib.rs",
	shared.RMNRemote:                  "programs/rmn-remote/src/lib.rs",
	utils.AccessControllerProgramType: "programs/access-controller/src/lib.rs",
	utils.McmProgramType:              "programs/mcm/src/lib.rs",
	utils.TimelockProgramType:         "programs/timelock/src/lib.rs",
	shared.CCTPTokenPool:              "programs/cctp-token-pool/src/lib.rs",
}

var programToVanityKey = map[cldf.ContractType]string{
	shared.Router:    "Ccip",
	shared.FeeQuoter: "FeeQ",
	shared.OffRamp:   "off",
	shared.RMNRemote: "Rmn",
}

type LocalBuildConfig struct {
	BuildLocally         bool
	CleanDestinationDir  bool
	CreateDestinationDir bool
	// Forces re-clone of git directory. Useful for forcing regeneration of keys
	CleanGitDir        bool
	GenerateVanityKeys bool
	// GenerateProgramKeys generates a fresh keypair for each program type when missing from the
	// local build and writes its declare_id! accordingly. Needed to deploy a new program instance
	// (for example a new partner token pool), because release artifact tarballs do not include
	// keypairs. Requires BuildLocally.
	GenerateProgramKeys []cldf.ContractType
	// When building locally, this will be used to replace the keys in the Rust files for upgrade
	UpgradeKeys map[cldf.ContractType]string
}

type BuildSolanaConfig struct {
	SolanaContractVersion string // Get the commit sha with utils.VersionToFullCommitSHA[VersionSolanaV0_1_2]
	// when running using CLD, this should be same as the secret (solana_program_path) or envvar (SOLANA_PROGRAM_PATH)
	DestinationDir string
	LocalBuild     LocalBuildConfig
}

func (c BuildSolanaConfig) Validate() error {
	if err := utils.ValidateDeployableContractVersion(c.SolanaContractVersion); err != nil {
		return err
	}
	if len(c.LocalBuild.GenerateProgramKeys) == 0 {
		return nil
	}
	if !c.LocalBuild.BuildLocally {
		return errors.New("localBuild.generateProgramKeys requires localBuild.buildLocally=true: release artifacts do not include program keypairs")
	}
	seen := make(map[cldf.ContractType]struct{}, len(c.LocalBuild.GenerateProgramKeys))
	for _, program := range c.LocalBuild.GenerateProgramKeys {
		if _, ok := getTypeToProgramDeployName()[program]; !ok {
			return fmt.Errorf("unknown program type %q in localBuild.generateProgramKeys", program)
		}
		if _, dup := seen[program]; dup {
			return fmt.Errorf("duplicate program type %q in localBuild.generateProgramKeys", program)
		}
		seen[program] = struct{}{}
		if _, ok := c.LocalBuild.UpgradeKeys[program]; ok {
			return fmt.Errorf("cannot set both localBuild.upgradeKeys and localBuild.generateProgramKeys for %s", program)
		}
		if c.LocalBuild.GenerateVanityKeys {
			if _, ok := programToVanityKey[program]; ok {
				return fmt.Errorf("cannot set both localBuild.generateVanityKeys and localBuild.generateProgramKeys for %s", program)
			}
		}
	}
	return nil
}

// Run a command in a specific directory
func RunCommand(command string, args []string, workDir string) (string, error) {
	cmd := exec.CommandContext(context.Background(), command, args...)
	cmd.Dir = workDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stderr.String(), err
	}
	return stdout.String(), nil
}

// Clone and checkout the specific revision of the repo
func cloneRepo(e cldf.Environment, revision string, forceClean bool) error {
	// Check if the repository already exists
	if forceClean {
		e.Logger.Debugw("Cleaning repository", "dir", cloneDir)
		if err := os.RemoveAll(cloneDir); err != nil {
			return fmt.Errorf("failed to clean repository: %w", err)
		}
	}
	if _, err := os.Stat(filepath.Join(cloneDir, ".git")); err == nil {
		e.Logger.Debugw("Repository already exists, discarding local changes and updating", "dir", cloneDir)

		// Discard any local changes
		_, err := RunCommand("git", []string{"reset", "--hard"}, cloneDir)
		if err != nil {
			return fmt.Errorf("failed to discard local changes: %w", err)
		}

		// Fetch the latest changes from the remote
		_, err = RunCommand("git", []string{"fetch", "origin"}, cloneDir)
		if err != nil {
			return fmt.Errorf("failed to fetch origin: %w", err)
		}
	} else {
		// Repository does not exist, clone it
		e.Logger.Debugw("Cloning repository", "url", repoURL, "revision", revision)
		_, err := RunCommand("git", []string{"clone", repoURL, cloneDir}, ".")
		if err != nil {
			return fmt.Errorf("failed to clone repository: %w", err)
		}
	}

	e.Logger.Debugw("Checking out revision", "revision", revision)
	_, err := RunCommand("git", []string{"checkout", revision}, cloneDir)
	if err != nil {
		return fmt.Errorf("failed to checkout revision %s: %w", revision, err)
	}

	return nil
}

// Replace keys in Rust files
func replaceKeys(e cldf.Environment) error {
	solanaDir := filepath.Join(cloneDir, anchorDir, "..")
	e.Logger.Debugw("Replacing keys", "solanaDir", solanaDir)
	output, err := RunCommand("make", []string{"docker-update-contracts"}, solanaDir)
	if err != nil {
		return fmt.Errorf("anchor key replacement failed: %s %w", output, err)
	}
	return nil
}

func replaceKeysForUpgrade(e cldf.Environment, keys map[cldf.ContractType]string) error {
	e.Logger.Debug("Replacing keys in Rust files...")
	for program, key := range keys {
		programStr := string(program)
		filePath, exists := programToFileMap[program]
		if !exists {
			return fmt.Errorf("no file path found for program %s", programStr)
		}

		fullPath := filepath.Join(cloneDir, anchorDir, filePath)
		content, err := os.ReadFile(fullPath)
		if err != nil {
			return fmt.Errorf("failed to read file %s: %w", fullPath, err)
		}

		// Replace declare_id!("..."); with the new key
		updatedContent := regexp.MustCompile(`declare_id!\(".*?"\);`).ReplaceAllString(string(content), fmt.Sprintf(`declare_id!("%s");`, key))
		err = os.WriteFile(fullPath, []byte(updatedContent), 0o600) //nolint:gosec // G703: false positive, path is within the freshly cloned repo dir
		if err != nil {
			return fmt.Errorf("failed to write updated keys to file %s: %w", fullPath, err)
		}
		e.Logger.Debugf("Updated key for program %s in file %s\n", programStr, filePath)
	}
	return nil
}

func syncRouterAndCommon() error {
	routerFileName := programToFileMap[shared.Router]
	commonFileName := programToFileMap[shared.CCIPCommon]
	routerFile := filepath.Join(cloneDir, anchorDir, routerFileName)
	commonFile := filepath.Join(cloneDir, anchorDir, commonFileName)
	file, err := os.Open(routerFile)
	if err != nil {
		return fmt.Errorf("error opening router file: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	declareRegex := regexp.MustCompile(`declare_id!\(\"(.+?)\"\);`)
	var declareID string

	for scanner.Scan() {
		match := declareRegex.FindStringSubmatch(scanner.Text())
		if match != nil {
			declareID = match[0]
			break
		}
	}

	if declareID == "" {
		return errors.New("declare_id not found in router file")
	}

	commonContent, err := os.ReadFile(commonFile)
	if err != nil {
		return fmt.Errorf("error reading common file: %w", err)
	}

	updatedContent := declareRegex.ReplaceAllString(string(commonContent), declareID)

	return os.WriteFile(commonFile, []byte(updatedContent), 0o600) //nolint:gosec // G703: false positive, path is within the freshly cloned repo dir
}

func generateVanityKeys(e cldf.Environment, keys map[cldf.ContractType]string) error {
	e.Logger.Debug("Generating vanity keys...")
	for program, prefix := range programToVanityKey {
		_, exists := keys[program]
		if exists {
			fmt.Printf("Vanity key for program %s already exists, skipping generation.", program)
			continue
		}

		// Construct command arguments
		args := []string{"grind", "--starts-with", prefix + ":1"}

		// Run command using helper function
		output, err := RunCommand("solana-keygen", args, "./")
		if err != nil {
			return fmt.Errorf("failed to generate vanity key for program %s: %w", program, err)
		}

		// Parse output for JSON filename
		scanner := bufio.NewScanner(strings.NewReader(output))
		jsonFilePattern := regexp.MustCompile(`Wrote keypair to (.*\.json)`) // Regex to match output
		var jsonFilePath string

		for scanner.Scan() {
			line := scanner.Text()
			matches := jsonFilePattern.FindStringSubmatch(line)
			if len(matches) > 1 {
				jsonFilePath = matches[1]
				break
			}
		}

		if jsonFilePath == "" {
			return fmt.Errorf("failed to parse output for JSON file path when generating vanity key for program %s", program)
		}

		// Get absolute path
		absPath, err := filepath.Abs(jsonFilePath)
		if err != nil {
			return fmt.Errorf("failed to get absolute path for JSON file: %w", err)
		}

		// Extract file name
		fileName := filepath.Base(absPath)
		keys[program] = strings.TrimSuffix(fileName, ".json")

		destination := filepath.Join(cloneDir, deployDir, getTypeToProgramDeployName()[program]+"-keypair.json")
		if err := os.Rename(absPath, destination); err != nil {
			return fmt.Errorf("failed to move generated vanity key from %s to %s: %w", absPath, destination, err)
		}
		fmt.Println("File copied to:", destination)
	}
	return nil
}

func copyFile(srcFile, destDir string) error {
	output, err := RunCommand("cp", []string{srcFile, destDir}, ".")
	if err != nil {
		return fmt.Errorf("failed to copy file: %s %w", output, err)
	}
	return nil
}

// Build the project with Anchor
func buildProject(e cldf.Environment) error {
	solanaDir := filepath.Join(cloneDir, anchorDir, "..")
	e.Logger.Debugw("Building project", "solanaDir", solanaDir)
	args := []string{"docker-build-contracts"}
	output, err := RunCommand("make", args, solanaDir)
	if err != nil {
		return fmt.Errorf("anchor build failed: %s %w", output, err)
	}
	return nil
}

// generateProgramKeys creates a keypair for every requested program type when missing in the local
// build and records its public key so declare_id! matches after replaceKeysForUpgrade. Existing
// keypairs are reused, keeping the run idempotent.
func generateProgramKeys(e cldf.Environment, programs []cldf.ContractType, keys map[cldf.ContractType]string) error {
	if len(programs) == 0 {
		return nil
	}
	deployPath := filepath.Join(cloneDir, deployDir)
	if err := os.MkdirAll(deployPath, 0o755); err != nil {
		return fmt.Errorf("failed to create deploy directory %s: %w", deployPath, err)
	}
	for _, program := range programs {
		programName, ok := getTypeToProgramDeployName()[program]
		if !ok {
			return fmt.Errorf("no deploy name found for program %s", program)
		}
		keypairPath, err := filepath.Abs(filepath.Join(deployPath, programName+"-keypair.json"))
		if err != nil {
			return fmt.Errorf("failed to resolve keypair path for program %s: %w", program, err)
		}
		if _, err := os.Stat(keypairPath); errors.Is(err, os.ErrNotExist) {
			e.Logger.Debugw("Generating program keypair", "program", program, "path", keypairPath)
			output, err := RunCommand("solana-keygen", []string{
				"new",
				"--silent",
				"--no-bip39-passphrase",
				"--force",
				"-o", keypairPath,
			}, ".")
			if err != nil {
				return fmt.Errorf("failed to generate keypair for program %s: %s %w", program, output, err)
			}
		} else if err != nil {
			return fmt.Errorf("failed to check keypair for program %s at %s: %w", program, keypairPath, err)
		}
		privateKey, err := solana.PrivateKeyFromSolanaKeygenFile(keypairPath)
		if err != nil {
			return fmt.Errorf("failed to read keypair for program %s at %s: %w", program, keypairPath, err)
		}
		keys[program] = privateKey.PublicKey().String()
		e.Logger.Debugw("Using program keypair", "program", program, "programID", keys[program])
	}
	return nil
}

func buildLocally(e cldf.Environment, config BuildSolanaConfig) error {
	e.Logger.Debugw("Starting local build process", "destinationDir", config.DestinationDir)
	// Clone the repository

	commitSha, ok := utils.VersionToFullCommitSHA[config.SolanaContractVersion]
	if !ok {
		return fmt.Errorf("solana Contract Version not Found: %s", config.SolanaContractVersion)
	}

	if err := cloneRepo(e, commitSha, config.LocalBuild.CleanGitDir); err != nil {
		return fmt.Errorf("error cloning repo: %w", err)
	}

	if config.LocalBuild.UpgradeKeys == nil {
		config.LocalBuild.UpgradeKeys = make(map[cldf.ContractType]string)
	}
	if len(config.LocalBuild.GenerateProgramKeys) > 0 {
		if err := generateProgramKeys(e, config.LocalBuild.GenerateProgramKeys, config.LocalBuild.UpgradeKeys); err != nil {
			return fmt.Errorf("error generating program keys: %w", err)
		}
	}

	// Replace keys in Rust files using anchor keys sync
	if err := replaceKeys(e); err != nil {
		return fmt.Errorf("error replacing keys: %w", err)
	}

	if config.LocalBuild.GenerateVanityKeys {
		if err := generateVanityKeys(e, config.LocalBuild.UpgradeKeys); err != nil {
			return fmt.Errorf("error generating vanity keys: %w", err)
		}
	}

	// Replace keys in Rust files for upgrade by replacing the declare_id!() macro explicitly
	// We need to do this so the keys will match the existing deployed program
	if err := replaceKeysForUpgrade(e, config.LocalBuild.UpgradeKeys); err != nil {
		return fmt.Errorf("error replacing keys for upgrade: %w", err)
	}

	// Sync the router and common program files
	if err := syncRouterAndCommon(); err != nil {
		return fmt.Errorf("error syncing router and common program files: %w", err)
	}

	// Build the project with Anchor
	if err := buildProject(e); err != nil {
		return fmt.Errorf("error building project: %w", err)
	}

	if config.LocalBuild.CleanDestinationDir {
		e.Logger.Debugw("Cleaning destination dir", "destinationDir", config.DestinationDir)
		if err := os.RemoveAll(config.DestinationDir); err != nil {
			return fmt.Errorf("error cleaning build folder: %w", err)
		}
		e.Logger.Debugw("Creating destination dir", "destinationDir", config.DestinationDir)
		err := os.MkdirAll(config.DestinationDir, os.ModePerm)
		if err != nil {
			return fmt.Errorf("failed to create build directory: %w", err)
		}
	} else if config.LocalBuild.CreateDestinationDir {
		e.Logger.Debugw("Creating destination dir", "destinationDir", config.DestinationDir)
		err := os.MkdirAll(config.DestinationDir, os.ModePerm)
		if err != nil {
			return fmt.Errorf("failed to create build directory: %w", err)
		}
	}

	deployFilePath := filepath.Join(cloneDir, deployDir)
	e.Logger.Debugw("Reading deploy directory", "deployFilePath", deployFilePath)
	files, err := os.ReadDir(deployFilePath)
	if err != nil {
		return fmt.Errorf("failed to read deploy directory: %w", err)
	}

	for _, file := range files {
		filePath := filepath.Join(deployFilePath, file.Name())
		e.Logger.Debugw("Copying file", "filePath", filePath, "destinationDir", config.DestinationDir)
		err := copyFile(filePath, config.DestinationDir)
		if err != nil {
			return fmt.Errorf("failed to copy file: %w", err)
		}
	}
	return nil
}

func BuildSolana(e cldf.Environment, config BuildSolanaConfig) error {
	if err := config.Validate(); err != nil {
		return fmt.Errorf("invalid solana build config: %w", err)
	}
	if !config.LocalBuild.BuildLocally {
		e.Logger.Debug("Downloading Solana CCIP program artifacts...")
		commitSha, ok := utils.VersionToShortCommitSHA[config.SolanaContractVersion]
		if !ok {
			return fmt.Errorf("solana Contract Version not Found: %s", config.SolanaContractVersion)
		}

		err := solutils.DownloadChainlinkCCIPProgramArtifacts(e.GetContext(), config.DestinationDir, commitSha, e.Logger)
		if err != nil {
			return fmt.Errorf("error downloading solana ccip program artifacts: %w", err)
		}
	} else {
		e.Logger.Debug("Building Solana CCIP program artifacts locally...")
		err := buildLocally(e, config)
		if err != nil {
			return fmt.Errorf("error building solana ccip program artifacts: %w", err)
		}
	}

	return nil
}
