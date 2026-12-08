// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {IVerifierModule} from "../../interfaces/IVerifierModule.sol";

import {Ownable2StepMsgSender} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2StepMsgSender.sol";

import {IERC165} from "@openzeppelin/contracts@5.3.0/utils/introspection/IERC165.sol";
import {EnumerableSet} from "@openzeppelin/contracts@5.3.0/utils/structs/EnumerableSet.sol";

/// @notice Proof module that verifies an ECDSA signature quorum over a message hash.
/// @dev This module owns one specific proof structure:
///      `[verifierVersion (4 bytes)][signatureLength (2 bytes)][signatures (signatureLength bytes)]`.
///      The leading `verifierVersion` doubles as the proof-type signal used by the hosting verifier to route
///      `verifierResults` to this module. The signers sign `keccak256(verifierVersion || messageHash)`.
/// @dev The module is a standalone contract: it owns its signer configuration and is administered directly by its
/// owner. It is registered with a verifier through the verifier's module registry.
contract SignatureQuorumValidator is IVerifierModule, Ownable2StepMsgSender {
  using EnumerableSet for EnumerableSet.AddressSet;
  using EnumerableSet for EnumerableSet.UintSet;
  using EnumerableSet for EnumerableSet.Bytes32Set;

  /// @param sourceChainSelector The selector of the source chain.
  /// @param signers List of valid signers of which only `threshold` are required to sign each hash.
  /// @param threshold The number of signatures required for a hash to be valid.
  event SignatureConfigSet(uint64 indexed sourceChainSelector, address[] signers, uint8 threshold);

  error InvalidSignatureConfig();
  error SourceNotConfigured(uint64 sourceChainSelector);
  error ForkedChain(uint256 expected, uint256 actual);
  error WrongNumberOfSignatures();
  error UnauthorizedSigner();
  error NonOrderedOrNonUniqueSignatures();
  error SignerCannotBeZeroAddress();
  error InvalidVerifierResults();
  error InvalidCCVVersion(bytes4 verifierVersion);

  /// @dev Struct that contains the signer configuration
  struct SignerConfig {
    EnumerableSet.AddressSet signers; // List of valid signers of which only `threshold` are required to sign each hash.
    uint8 threshold; // The number of signatures required for a hash to be valid.
  }

  struct SignatureConfig {
    uint64 sourceChainSelector; // The source chain selector to apply the updates to.
    uint8 threshold; // The required threshold, must be non-zero and it can not be greater than signers.length.
    address[] signers; // The desired final set of signers for the source chain.
  }

  // STATIC CONFIG
  uint256 internal constant SIGNATURE_LENGTH = 64;
  uint256 internal constant SIGNATURE_COMPONENT_LENGTH = 32;
  uint8 internal constant V_VALUE = 27; // We use ECDSA malleability to have all `v` values be 27.
  /// @dev The number of bytes allocated to encoding the verifier version (and proof type).
  uint256 internal constant VERIFIER_VERSION_BYTES = 4;
  /// @dev The number of bytes allocated to encoding the signature length within the verifierResults.
  uint256 internal constant SIGNATURE_LENGTH_BYTES = 2;

  uint256 internal immutable i_chainID;
  /// @dev The verifier version this module accepts. Also acts as this module's proof-type signal.
  bytes4 internal immutable i_versionTag;

  mapping(uint64 sourceChainSelector => SignerConfig cfg) private s_signerConfigs;

  EnumerableSet.UintSet private s_configuredChains;

  constructor(
    bytes4 _versionTag
  ) {
    i_chainID = block.chainid;
    i_versionTag = _versionTag;
  }

  /// @inheritdoc IVerifierModule
  function verifyMessage(
    uint64 sourceChainSelector,
    bytes32 messageHash,
    bytes calldata verifierResults
  ) external view virtual {
    if (verifierResults.length < VERIFIER_VERSION_BYTES + SIGNATURE_LENGTH_BYTES) {
      revert InvalidVerifierResults();
    }

    // Any verifierResults submitted to this module should have the expected version.
    bytes4 verifierVersion = bytes4(verifierResults[:VERIFIER_VERSION_BYTES]);
    if (verifierVersion != i_versionTag) {
      revert InvalidCCVVersion(verifierVersion);
    }

    uint256 signatureLength =
      uint16(bytes2(verifierResults[VERIFIER_VERSION_BYTES:VERIFIER_VERSION_BYTES + SIGNATURE_LENGTH_BYTES]));
    if (verifierResults.length < VERIFIER_VERSION_BYTES + SIGNATURE_LENGTH_BYTES + signatureLength) {
      revert InvalidVerifierResults();
    }

    // Even though the current version of this module only expects the verifier version and signatures to be included
    // in the verifierResults, bounding it to the given length allows potential forward compatibility with future
    // formats that supply more data.
    _validateSignatures(
      sourceChainSelector,
      // Verifiers sign a concatenation of the verifier version and the message hash.
      // The version is included so that a resolver can return the correct verifier implementation on destination.
      // The version must be signed, otherwise any version could be inserted post-signatures.
      keccak256(bytes.concat(verifierVersion, messageHash)),
      verifierResults[VERIFIER_VERSION_BYTES
          + SIGNATURE_LENGTH_BYTES:VERIFIER_VERSION_BYTES + SIGNATURE_LENGTH_BYTES + signatureLength
      ]
    );
  }

  /// @notice Returns the verifier version (proof type) this module handles.
  function versionTag() external view returns (bytes4) {
    return i_versionTag;
  }

  /// @notice Validates the signatures of a given hash. IMPORTANT: the signatures must be provided in order of their
  /// signer addresses. This is required to efficiently check for duplicated signatures. If any signature is out of
  /// order, this function will revert with `NonOrderedOrNonUniqueSignatures`.
  /// @param sourceChainSelector The selector of the source chain.
  /// @param signedHash The hash that is signed.
  /// @param signatures The concatenated signatures to validate. Each signature is 64 bytes long, consisting of r
  /// (32 bytes) and s (32 bytes). The signatures must be provided in order of their signer addresses. For example, if
  /// the signers are [A, B, C] with addresses [0x1, 0x2, 0x3], the signatures must be provided ordered as [A, B, C].
  /// @dev The v values are assumed to be 27 for all signatures, this can be achieved by using ECDSA malleability.
  function _validateSignatures(
    uint64 sourceChainSelector,
    bytes32 signedHash,
    bytes calldata signatures
  ) internal view {
    SignerConfig storage cfg = s_signerConfigs[sourceChainSelector];
    uint256 threshold = cfg.threshold;
    if (threshold == 0) {
      revert SourceNotConfigured(sourceChainSelector);
    }

    // If the cached chainID at time of deployment doesn't match the current chainID, we reject all signed hashes.
    // This avoids a (rare) scenario where chain A forks into chain A and A', and a hash signed on A is replayed on A'.
    if (i_chainID != block.chainid) revert ForkedChain(i_chainID, block.chainid);

    uint256 numberOfSignatures = signatures.length / SIGNATURE_LENGTH;

    // We allow more signatures than the threshold, but we will only validate up to the threshold to save gas.
    // This still preserves the security properties while adding flexibility.
    if (numberOfSignatures < threshold) revert WrongNumberOfSignatures();

    uint160 lastSigner = 0;

    for (uint256 i; i < threshold; ++i) {
      uint256 offset = i * SIGNATURE_LENGTH;
      // We use ECDSA malleability to only have signatures with a `v` value of 27.
      address signer = ecrecover(
        signedHash,
        V_VALUE,
        bytes32(signatures[offset:offset + SIGNATURE_COMPONENT_LENGTH]),
        bytes32(signatures[offset + SIGNATURE_COMPONENT_LENGTH:offset + SIGNATURE_LENGTH])
      );
      // Check that the signer is registered.
      if (!cfg.signers.contains(signer)) revert UnauthorizedSigner();
      // This requires ordered signatures to check for duplicates. This also disallows the zero address.
      if (uint160(signer) <= lastSigner) revert NonOrderedOrNonUniqueSignatures();
      lastSigner = uint160(signer);
    }
  }

  /// @notice Returns the signer set and threshold.
  function getSignatureConfig(
    uint64 sourceChainSelector
  ) external view returns (address[] memory signers, uint8 threshold) {
    SignerConfig storage cfg = s_signerConfigs[sourceChainSelector];
    return (cfg.signers.values(), cfg.threshold);
  }

  /// @notice Returns all configured signature configurations.
  function getAllSignatureConfigs() external view returns (SignatureConfig[] memory configs) {
    uint256[] memory sourceChainSelectorSet = s_configuredChains.values();
    configs = new SignatureConfig[](sourceChainSelectorSet.length);

    for (uint256 i; i < sourceChainSelectorSet.length; ++i) {
      // Okay to cast down without checking as set is populated using uint64 sourceChainSelector input in `applySignatureConfigs`.
      uint64 sourceChainSelector = uint64(sourceChainSelectorSet[i]);
      SignerConfig storage cfg = s_signerConfigs[sourceChainSelector];
      configs[i] = SignatureConfig({
        sourceChainSelector: sourceChainSelector, threshold: cfg.threshold, signers: cfg.signers.values()
      });
    }

    return configs;
  }

  /// @notice Removes source chain selectors, and applies multiple signers updates.
  /// @dev Last signers update wins. If a source chain selector is repeated in `signatureConfigs` then the last one will be the state set.
  /// @param sourceChainSelectorsToRemove The selectors that should have their signer configuration cleared.
  /// @param signatureConfigs The desired signer configuration updates to apply per source chain selector.
  function applySignatureConfigs(
    uint64[] calldata sourceChainSelectorsToRemove,
    SignatureConfig[] calldata signatureConfigs
  ) external onlyOwner {
    // Handle removals first.
    for (uint256 i = 0; i < sourceChainSelectorsToRemove.length; ++i) {
      if (s_configuredChains.contains(sourceChainSelectorsToRemove[i])) {
        SignerConfig storage cfg = s_signerConfigs[sourceChainSelectorsToRemove[i]];

        // Remove all signers.
        cfg.signers.clear();

        cfg.threshold = 0;
        s_configuredChains.remove(sourceChainSelectorsToRemove[i]);

        emit SignatureConfigSet(sourceChainSelectorsToRemove[i], new address[](0), 0);
      } // else noop
    }

    // Now handle signerUpdates.
    for (uint256 i = 0; i < signatureConfigs.length; ++i) {
      SignatureConfig memory update = signatureConfigs[i];

      if (update.threshold == 0 || update.threshold > update.signers.length) {
        revert InvalidSignatureConfig();
      }

      SignerConfig storage cfg = s_signerConfigs[update.sourceChainSelector];

      // We must remove all current signers first.
      cfg.signers.clear();

      // Add new signers.
      for (uint256 signerIndex = 0; signerIndex < update.signers.length; ++signerIndex) {
        if (update.signers[signerIndex] == address(0)) revert SignerCannotBeZeroAddress();

        // This checks for duplicates.
        if (!cfg.signers.add(update.signers[signerIndex])) {
          revert InvalidSignatureConfig();
        }
      }

      cfg.threshold = update.threshold;
      s_configuredChains.add(update.sourceChainSelector);

      emit SignatureConfigSet(update.sourceChainSelector, update.signers, update.threshold);
    }
  }

  /// @inheritdoc IERC165
  function supportsInterface(
    bytes4 interfaceId
  ) external pure virtual override returns (bool) {
    return interfaceId == type(IVerifierModule).interfaceId || interfaceId == type(IERC165).interfaceId;
  }
}
