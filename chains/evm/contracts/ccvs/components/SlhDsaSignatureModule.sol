// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {IVerifierModule} from "../../interfaces/IVerifierModule.sol";

import {Ownable2StepMsgSender} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2StepMsgSender.sol";

import {IERC165} from "@openzeppelin/contracts@5.3.0/utils/introspection/IERC165.sol";
import {EnumerableSet} from "@openzeppelin/contracts@5.3.0/utils/structs/EnumerableSet.sol";

/// @notice PROOF-OF-CONCEPT SLH-DSA proof module. NOT audited and NOT recommended for production use.
/// @dev Thin adapter over the EIP-8800 SLH-DSA verification precompile. EIP-8800 ("Precompiles for SLH-DSA
/// Verification") defines three precompiles, one per SHA2 small parameter set, so a contract verifies a hash-based
/// signature in a single call instead of tens of thousands of on-chain hash compressions. This module targets
/// SLH-DSA-SHA2-128s (FIPS 205; public key 32 bytes, signature 7856 bytes).
/// @dev Precompile contract (EIP-8800):
///      - Input: `publicKey ++ signature ++ message`, concatenated with NO length prefixes.
///      - Output: a 32-byte word that is `1` on a valid signature and `0` otherwise.
///      - It verifies the pure SLH-DSA variant with an empty context (per FIPS 205).
///      Because the input carries no length prefixes, this module enforces the exact public key (32 bytes) and
///      signature (7856 bytes) lengths so a caller cannot shift the bytes that are treated as the message.
/// @dev Polygon Chain already exposes ML-DSA-65 (FIPS 204) and SLH-DSA-SHA2-128s (FIPS 205) precompiles on devnet
/// (Bor PR #2516), with Amoy and mainnet to follow. Ethereum's EIP-8800 is a draft.
/// @dev Supports a threshold quorum of independent signers, each with its own public key, so it fits the committee
/// model. The proof carries one signature per participating signer; the first `threshold` are verified, with
/// signature `i` checked against public key `i`.
contract SlhDsaSignatureModule is IVerifierModule, Ownable2StepMsgSender {
  using EnumerableSet for EnumerableSet.UintSet;

  /// @dev SLH-DSA-SHA2-128s sizes (FIPS 205).
  uint256 internal constant PUBLIC_KEY_BYTES = 32;
  uint256 internal constant SIGNATURE_BYTES = 7856;
  /// @dev The number of bytes in the signature count prefix.
  uint256 internal constant COUNT_BYTES = 2;
  /// @dev Maximum number of signers per source chain.
  uint256 internal constant MAX_SIGNERS = 256;

  error InvalidProofType(bytes4 proofType);
  error InvalidSignerConfig();
  error SourceNotConfigured(uint64 sourceChainSelector);
  error InvalidVerifierResults();
  error WrongNumberOfSignatures();
  error InvalidProof();

  /// @param sourceChainSelector The source chain the signer configuration applies to.
  /// @param publicKeys One SLH-DSA public key per signer.
  /// @param threshold The number of valid signatures required.
  event SignerConfigSet(uint64 indexed sourceChainSelector, bytes32[] publicKeys, uint8 threshold);

  /// @dev The authorized signers (public keys) and threshold for a source chain.
  struct SignerConfig {
    bytes32[] publicKeys; // One 32-byte SLH-DSA public key per signer.
    uint8 threshold; // The number of valid signatures required.
  }

  /// @dev A signer configuration update. Empty public keys remove the configuration.
  // solhint-disable-next-line gas-struct-packing
  struct SignerConfigArgs {
    uint64 sourceChainSelector;
    bytes32[] publicKeys;
    uint8 threshold;
  }

  /// @dev The EIP-8800 SLH-DSA-SHA2-128s verification precompile address.
  address internal immutable i_precompile;
  /// @dev The proof type this module handles. Bound into the signed message for domain separation.
  bytes4 internal immutable i_proofType;

  /// @dev The signer configuration per source chain.
  mapping(uint64 sourceChainSelector => SignerConfig cfg) private s_signerConfigs;
  /// @dev The set of configured source chains.
  EnumerableSet.UintSet private s_configuredChains;

  constructor(
    address precompile,
    bytes4 proofType
  ) {
    i_precompile = precompile;
    i_proofType = proofType;
  }

  /// @inheritdoc IVerifierModule
  function verifyMessage(
    uint64 sourceChainSelector,
    bytes32 messageHash,
    bytes4 proofType,
    bytes calldata verifierResults
  ) external view virtual {
    if (proofType != i_proofType) {
      revert InvalidProofType(proofType);
    }

    SignerConfig storage cfg = s_signerConfigs[sourceChainSelector];
    uint256 threshold = cfg.threshold;
    if (threshold == 0) {
      revert SourceNotConfigured(sourceChainSelector);
    }

    if (verifierResults.length < COUNT_BYTES) {
      revert InvalidVerifierResults();
    }

    uint256 count = uint16(bytes2(verifierResults[:COUNT_BYTES]));
    if (count < threshold) {
      revert WrongNumberOfSignatures();
    }
    // Exact length: the precompile input has no length prefixes, so extra or missing bytes would shift the message.
    if (verifierResults.length != COUNT_BYTES + count * SIGNATURE_BYTES) {
      revert InvalidVerifierResults();
    }

    // The proof type is bound into the message for domain separation.
    bytes memory message = abi.encodePacked(proofType, messageHash);
    bytes32[] storage publicKeys = cfg.publicKeys;

    // Only the first `threshold` signatures are validated; any extras are ignored.
    for (uint256 i; i < threshold; ++i) {
      bytes calldata signature =
        verifierResults[COUNT_BYTES + i * SIGNATURE_BYTES:COUNT_BYTES + (i + 1) * SIGNATURE_BYTES];

      (bool success, bytes memory result) = i_precompile.staticcall(abi.encodePacked(publicKeys[i], signature, message));
      if (!success || result.length != 32 || abi.decode(result, (uint256)) != 1) {
        revert InvalidProof();
      }
    }
  }

  /// @notice Returns the proof type this module handles.
  function getProofType() external view returns (bytes4) {
    return i_proofType;
  }

  /// @notice Returns the configured SLH-DSA verification precompile address.
  function getPrecompile() external view returns (address) {
    return i_precompile;
  }

  /// @notice Returns the signer configuration for a source chain.
  /// @return publicKeys One SLH-DSA public key per signer.
  /// @return threshold The number of valid signatures required.
  function getSignerConfig(
    uint64 sourceChainSelector
  ) external view returns (bytes32[] memory publicKeys, uint8 threshold) {
    SignerConfig storage cfg = s_signerConfigs[sourceChainSelector];
    return (cfg.publicKeys, cfg.threshold);
  }

  /// @notice Returns all configured signer configurations.
  function getAllSignerConfigs() external view returns (SignerConfigArgs[] memory configs) {
    uint256[] memory selectors = s_configuredChains.values();
    configs = new SignerConfigArgs[](selectors.length);

    for (uint256 i; i < selectors.length; ++i) {
      uint64 sourceChainSelector = uint64(selectors[i]);
      SignerConfig storage cfg = s_signerConfigs[sourceChainSelector];
      configs[i] = SignerConfigArgs({
        sourceChainSelector: sourceChainSelector, publicKeys: cfg.publicKeys, threshold: cfg.threshold
      });
    }

    return configs;
  }

  /// @notice Sets or clears the signer configuration per source chain.
  /// @param configs The desired signer configurations. Empty public keys remove the configuration.
  function applySignerConfigUpdates(
    SignerConfigArgs[] calldata configs
  ) external onlyOwner {
    for (uint256 i; i < configs.length; ++i) {
      SignerConfigArgs calldata config = configs[i];
      uint64 sourceChainSelector = config.sourceChainSelector;

      if (config.publicKeys.length == 0) {
        if (s_configuredChains.remove(sourceChainSelector)) {
          delete s_signerConfigs[sourceChainSelector];
          emit SignerConfigSet(sourceChainSelector, new bytes32[](0), 0);
        }
        continue;
      }

      if (
        config.threshold == 0 || config.threshold > config.publicKeys.length || config.publicKeys.length > MAX_SIGNERS
      ) {
        revert InvalidSignerConfig();
      }

      // Reject zero and duplicate keys: otherwise one key listed k times would satisfy a threshold of k.
      for (uint256 j; j < config.publicKeys.length; ++j) {
        if (config.publicKeys[j] == bytes32(0)) {
          revert InvalidSignerConfig();
        }
        for (uint256 k = j + 1; k < config.publicKeys.length; ++k) {
          if (config.publicKeys[j] == config.publicKeys[k]) {
            revert InvalidSignerConfig();
          }
        }
      }

      s_signerConfigs[sourceChainSelector] = SignerConfig({publicKeys: config.publicKeys, threshold: config.threshold});
      s_configuredChains.add(sourceChainSelector);

      emit SignerConfigSet(sourceChainSelector, config.publicKeys, config.threshold);
    }
  }

  /// @inheritdoc IERC165
  function supportsInterface(
    bytes4 interfaceId
  ) external pure virtual override returns (bool) {
    return interfaceId == type(IVerifierModule).interfaceId || interfaceId == type(IERC165).interfaceId;
  }
}
