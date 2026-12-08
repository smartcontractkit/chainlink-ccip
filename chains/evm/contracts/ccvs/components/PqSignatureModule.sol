// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {IVerifierModule} from "../../interfaces/IVerifierModule.sol";

import {Ownable2StepMsgSender} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2StepMsgSender.sol";

import {IERC165} from "@openzeppelin/contracts@5.3.0/utils/introspection/IERC165.sol";
import {EnumerableSet} from "@openzeppelin/contracts@5.3.0/utils/structs/EnumerableSet.sol";

/// @notice PROOF-OF-CONCEPT post-quantum proof module. NOT audited and NOT recommended for production use.
/// @dev Hash-based (Winternitz one-time signature leaves under a Merkle tree, XMSS/LMS-inspired) signature
/// verification. Hash-based signatures are the most EVM-friendly post-quantum family: they only require a
/// collision-resistant hash (keccak256, ~256-bit security against Grover) and no expensive lattice arithmetic, so
/// verification is a few hundred hashes rather than millions of gas of big-integer math. XMSS (RFC 8391) and LMS
/// (RFC 8554) are the standardized schemes this mirrors; this contract is a simplified variant and is deliberately
/// not wire-compatible with either.
/// @dev Supports a threshold quorum of independent signers. Each signer owns a separate Merkle tree (its own public
/// key) and signs the same message digest on its own; signers never communicate or share state. The only shared input
/// is the message digest, which is public. A proof simply carries one self-contained signature per participating
/// signer, tagged with the signer's index, so no ordering or coordination between signers is required.
/// @dev Proof structure expected in the segment the verifier forwards:
///      `[count (2 bytes)][signature_0]...[signature_{count-1}]`
///      where each `signature` is
///      `[signerIndex (1 byte)][leafIndex (4 bytes)][wotsSignature (LEN * 32 bytes)][authPath (treeHeight * 32 bytes)]`.
///      The hosting verifier forwards only this segment, along with the proof type it selected.
/// @dev WARNING - ONE-TIME KEYS. Winternitz (WOTS) keys are ONE-TIME: signing two different messages with the same
/// leaf index leaks that leaf's private key. A view verifier cannot detect reuse, so signing nodes MUST track the next
/// unused leaf off-chain, keep that state consistent across every chain that shares a root, and rotate to a fresh root
/// after `2 ** i_treeHeight` signatures. This operational burden is the real cost of a stateful hash-based scheme and
/// the main argument for the stateless SLH-DSA module.
/// @dev Simplifications vs. standardized schemes: no WOTS+ key bitmasks/randomization (which weakens resistance to
/// multi-target attacks), fixed Winternitz parameter (w = 16). A production design would use the full WOTS+
/// construction and a larger tree height.
contract PqSignatureModule is IVerifierModule, Ownable2StepMsgSender {
  using EnumerableSet for EnumerableSet.UintSet;

  /// @dev Hash output size in bytes.
  uint256 internal constant N = 32;
  /// @dev Winternitz parameter (each digit is log2(W) = 4 bits).
  uint256 internal constant W = 16;
  /// @dev Number of message digits: 8 * N / log2(W).
  uint256 internal constant LEN1 = 64;
  /// @dev Number of checksum digits.
  uint256 internal constant LEN2 = 3;
  /// @dev Total number of Winternitz chains per signature.
  uint256 internal constant LEN = LEN1 + LEN2;
  /// @dev Length of a single Winternitz signature.
  uint256 internal constant WOTS_SIGNATURE_BYTES = LEN * N;
  /// @dev Length of the count, signer-index and leaf-index fields.
  uint256 internal constant COUNT_BYTES = 2;
  uint256 internal constant SIGNER_INDEX_BYTES = 1;
  uint256 internal constant LEAF_INDEX_BYTES = 4;
  /// @dev Maximum number of signers per source chain (the duplicate-signer bitmap is a single word).
  uint256 internal constant MAX_SIGNERS = 256;

  error InvalidTreeHeight();
  error InvalidProofType(bytes4 proofType);
  error InvalidSignerConfig();
  error SourceNotConfigured(uint64 sourceChainSelector);
  error InvalidVerifierResults();
  error WrongNumberOfSignatures();
  error InvalidSigner(uint256 signerIndex);
  error DuplicateSigner(uint256 signerIndex);
  error InvalidProof();

  /// @param sourceChainSelector The source chain the signer configuration applies to.
  /// @param roots One Merkle root per signer.
  /// @param threshold The number of valid signatures required.
  event SignerConfigSet(uint64 indexed sourceChainSelector, bytes32[] roots, uint8 threshold);

  /// @dev The authorized signers (Merkle roots) and threshold for a source chain.
  struct SignerConfig {
    bytes32[] roots; // One Merkle root per signer.
    uint8 threshold; // The number of valid signatures required.
  }

  /// @dev A signer configuration update. Empty roots remove the configuration.
  // solhint-disable-next-line gas-struct-packing
  struct SignerConfigArgs {
    uint64 sourceChainSelector;
    bytes32[] roots;
    uint8 threshold;
  }

  /// @dev The proof type this module accepts.
  bytes4 internal immutable i_proofType;
  /// @dev Height of each signer's Merkle tree; each signer can produce up to `2 ** i_treeHeight` signatures.
  uint256 internal immutable i_treeHeight;
  /// @dev Precomputed length of a Merkle authentication path.
  uint256 internal immutable i_authPathBytes;
  /// @dev Precomputed length of a single signer's signature block.
  uint256 internal immutable i_signatureBytes;

  /// @dev The signer configuration per source chain.
  mapping(uint64 sourceChainSelector => SignerConfig cfg) private s_signerConfigs;
  /// @dev The set of configured source chains.
  EnumerableSet.UintSet private s_configuredChains;

  constructor(
    uint256 treeHeight,
    bytes4 proofType
  ) {
    if (treeHeight == 0 || treeHeight > 32) revert InvalidTreeHeight();
    i_proofType = proofType;
    i_treeHeight = treeHeight;
    i_authPathBytes = treeHeight * N;
    i_signatureBytes = SIGNER_INDEX_BYTES + LEAF_INDEX_BYTES + WOTS_SIGNATURE_BYTES + i_authPathBytes;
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

    if (verifierResults.length < COUNT_BYTES + count * i_signatureBytes) {
      revert InvalidVerifierResults();
    }

    // Only the first `threshold` signatures are validated; any extras are ignored, as in the ECDSA module.
    _verifySignatures(
      cfg,
      threshold,
      // The proof type is bound into the digest for domain separation.
      keccak256(bytes.concat(proofType, messageHash)),
      verifierResults
    );
  }

  /// @dev Verifies the first `count` signer blocks against their Merkle roots.
  function _verifySignatures(
    SignerConfig storage cfg,
    uint256 count,
    bytes32 digest,
    bytes calldata verifierResults
  ) internal view {
    uint256 rootsLength = cfg.roots.length;
    // Bitmap of signer indices already seen, to reject duplicate signatures.
    uint256 seen;
    uint256 offset = COUNT_BYTES;

    for (uint256 i; i < count; ++i) {
      uint8 signerIndex = uint8(verifierResults[offset]);
      if (signerIndex >= rootsLength) {
        revert InvalidSigner(signerIndex);
      }

      uint256 bit = 1 << signerIndex;
      if (seen & bit != 0) {
        revert DuplicateSigner(signerIndex);
      }
      seen |= bit;

      _verifySignature(cfg, signerIndex, offset, digest, verifierResults);

      offset += i_signatureBytes;
    }
  }

  /// @dev Verifies one signer's signature block (located at `offset`) against the signer's Merkle root.
  function _verifySignature(
    SignerConfig storage cfg,
    uint256 signerIndex,
    uint256 offset,
    bytes32 digest,
    bytes calldata verifierResults
  ) internal view {
    uint32 leafIndex =
      uint32(bytes4(verifierResults[offset + SIGNER_INDEX_BYTES:offset + SIGNER_INDEX_BYTES + LEAF_INDEX_BYTES]));

    bytes calldata wotsSignature = verifierResults[
      offset + SIGNER_INDEX_BYTES
        + LEAF_INDEX_BYTES:offset + SIGNER_INDEX_BYTES + LEAF_INDEX_BYTES + WOTS_SIGNATURE_BYTES
    ];
    bytes calldata authPath =
      verifierResults[offset + SIGNER_INDEX_BYTES + LEAF_INDEX_BYTES + WOTS_SIGNATURE_BYTES:offset + i_signatureBytes];

    bytes32 leaf = _computeLeaf(leafIndex, digest, wotsSignature);
    if (_computeRoot(leaf, leafIndex, authPath) != cfg.roots[signerIndex]) {
      revert InvalidProof();
    }
  }

  /// @notice Recomputes the Winternitz public key from a signature and hashes it into the Merkle leaf.
  function _computeLeaf(
    uint32 leafIndex,
    bytes32 digest,
    bytes calldata wotsSignature
  ) internal pure returns (bytes32) {
    bytes memory publicKey = _wotsPublicKey(digest, wotsSignature);
    // Domain-separated leaf hash, binding the leaf index to prevent leaf swapping.
    return keccak256(abi.encodePacked(bytes1(0x00), leafIndex, publicKey));
  }

  /// @dev Recomputes the Winternitz public key by completing each hash chain from the revealed signature values.
  function _wotsPublicKey(
    bytes32 digest,
    bytes calldata wotsSignature
  ) internal pure returns (bytes memory publicKey) {
    publicKey = new bytes(WOTS_SIGNATURE_BYTES);

    uint256 checksum;
    for (uint256 j; j < LEN1; ++j) {
      uint8 byteValue = uint8(digest[j >> 1]);
      uint8 digit = (j & 1 == 0) ? byteValue >> 4 : byteValue & 0x0F;
      checksum += W - 1 - digit;

      bytes32 candidate = _chain(bytes32(wotsSignature[j * N:(j + 1) * N]), W - 1 - digit);
      _writeWord(publicKey, j, candidate);
    }

    for (uint256 j; j < LEN2; ++j) {
      uint8 digit = uint8((checksum >> (4 * (LEN2 - 1 - j))) & 0x0F);
      uint256 index = LEN1 + j;

      bytes32 candidate = _chain(bytes32(wotsSignature[index * N:(index + 1) * N]), W - 1 - digit);
      _writeWord(publicKey, index, candidate);
    }

    return publicKey;
  }

  /// @dev Walks the Merkle authentication path to recompute the root.
  function _computeRoot(
    bytes32 leaf,
    uint32 leafIndex,
    bytes calldata authPath
  ) internal view returns (bytes32 node) {
    node = leaf;
    uint32 index = leafIndex;

    for (uint256 i; i < i_treeHeight; ++i) {
      bytes32 sibling = bytes32(authPath[i * N:(i + 1) * N]);
      // Domain-separated internal node hash.
      node = index & 1 == 1
        ? keccak256(abi.encodePacked(bytes1(0x01), sibling, node))
        : keccak256(abi.encodePacked(bytes1(0x01), node, sibling));
      index >>= 1;
    }

    return node;
  }

  /// @dev Applies `steps` iterations of keccak256 to a value.
  function _chain(
    bytes32 value,
    uint256 steps
  ) internal pure returns (bytes32 result) {
    result = value;
    assembly {
      for { let i := 0 } lt(i, steps) { i := add(i, 1) } {
        mstore(0x00, result)
        result := keccak256(0x00, 0x20)
      }
    }

    return result;
  }

  /// @dev Writes a 32-byte word into a `bytes` buffer at a given word index.
  function _writeWord(
    bytes memory data,
    uint256 index,
    bytes32 value
  ) internal pure {
    assembly {
      mstore(add(add(data, 32), mul(index, 32)), value)
    }
  }

  /// @notice Returns the proof type this module accepts.
  function getProofType() external view returns (bytes4) {
    return i_proofType;
  }

  /// @notice Returns the signer configuration for a source chain.
  /// @return roots One Merkle root per signer.
  /// @return threshold The number of valid signatures required.
  function getSignerConfig(
    uint64 sourceChainSelector
  ) external view returns (bytes32[] memory roots, uint8 threshold) {
    SignerConfig storage cfg = s_signerConfigs[sourceChainSelector];
    return (cfg.roots, cfg.threshold);
  }

  /// @notice Returns all configured signer configurations.
  function getAllSignerConfigs() external view returns (SignerConfigArgs[] memory configs) {
    uint256[] memory selectors = s_configuredChains.values();
    configs = new SignerConfigArgs[](selectors.length);

    for (uint256 i; i < selectors.length; ++i) {
      uint64 sourceChainSelector = uint64(selectors[i]);
      SignerConfig storage cfg = s_signerConfigs[sourceChainSelector];
      configs[i] =
        SignerConfigArgs({sourceChainSelector: sourceChainSelector, roots: cfg.roots, threshold: cfg.threshold});
    }

    return configs;
  }

  /// @notice Sets or clears the signer configuration per source chain.
  /// @param configs The desired signer configurations. Empty roots remove the configuration.
  function applySignerConfigUpdates(
    SignerConfigArgs[] calldata configs
  ) external onlyOwner {
    for (uint256 i; i < configs.length; ++i) {
      SignerConfigArgs calldata config = configs[i];
      uint64 sourceChainSelector = config.sourceChainSelector;

      if (config.roots.length == 0) {
        if (s_configuredChains.remove(sourceChainSelector)) {
          delete s_signerConfigs[sourceChainSelector];
          emit SignerConfigSet(sourceChainSelector, new bytes32[](0), 0);
        }
        continue;
      }

      if (config.threshold == 0 || config.threshold > config.roots.length || config.roots.length > MAX_SIGNERS) {
        revert InvalidSignerConfig();
      }

      // Reject zero and duplicate roots: otherwise one signer listed k times would satisfy a threshold of k.
      for (uint256 j; j < config.roots.length; ++j) {
        if (config.roots[j] == bytes32(0)) {
          revert InvalidSignerConfig();
        }
        for (uint256 k = j + 1; k < config.roots.length; ++k) {
          if (config.roots[j] == config.roots[k]) {
            revert InvalidSignerConfig();
          }
        }
      }

      s_signerConfigs[sourceChainSelector] = SignerConfig({roots: config.roots, threshold: config.threshold});
      s_configuredChains.add(sourceChainSelector);

      emit SignerConfigSet(sourceChainSelector, config.roots, config.threshold);
    }
  }

  /// @inheritdoc IERC165
  function supportsInterface(
    bytes4 interfaceId
  ) external pure virtual override returns (bool) {
    return interfaceId == type(IVerifierModule).interfaceId || interfaceId == type(IERC165).interfaceId;
  }
}
