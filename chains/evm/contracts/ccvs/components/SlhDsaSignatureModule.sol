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
///      Polygon Chain already exposes ML-DSA-65 (FIPS 204) and SLH-DSA-SHA2-128s (FIPS 205) precompiles on devnet
///      (Bor PR #2516), with Amoy and mainnet to follow. Ethereum's EIP-8800 is a draft.
/// @dev The hosting verifier forwards only this module's segment (the SLH-DSA signature) to it.
contract SlhDsaSignatureModule is IVerifierModule, Ownable2StepMsgSender {
  using EnumerableSet for EnumerableSet.UintSet;

  /// @dev EIP-8800 SLH-DSA-SHA2-128s verification precompile. Addresses are placeholders until an editor assigns
  /// them; the draft revised this to 0x15, 0x16, 0x17 for the 128s/192s/256s sets.
  address public constant SLH_DSA_SHA2_128S_PRECOMPILE = address(0x15);

  error SourceNotConfigured(uint64 sourceChainSelector);
  error InvalidProofType(bytes4 proofType);
  error InvalidProof();

  /// @param sourceChainSelector The source chain the public key applies to.
  /// @param publicKey The SLH-DSA public key. Empty removes the configuration.
  event PublicKeySet(uint64 indexed sourceChainSelector, bytes publicKey);

  /// @dev A public key registration or removal.
  struct PublicKeyConfig {
    uint64 sourceChainSelector;
    bytes publicKey; // Empty removes the configuration.
  }

  /// @dev The proof type this module handles. Bound into the signed message for domain separation.
  bytes4 internal immutable i_proofType;

  /// @dev The authorized SLH-DSA public key (32 bytes for SLH-DSA-SHA2-128s) per source chain.
  mapping(uint64 sourceChainSelector => bytes publicKey) private s_publicKeys;
  /// @dev The set of configured source chains.
  EnumerableSet.UintSet private s_configuredChains;

  constructor(
    bytes4 proofType
  ) {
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

    bytes memory publicKey = s_publicKeys[sourceChainSelector];
    if (publicKey.length == 0) {
      revert SourceNotConfigured(sourceChainSelector);
    }

    // The proof type is bound into the message for domain separation.
    bytes memory message = abi.encodePacked(proofType, messageHash);

    // EIP-8800 input is `publicKey ++ signature ++ message` with no length prefixes.
    (bool success, bytes memory result) =
      SLH_DSA_SHA2_128S_PRECOMPILE.staticcall(abi.encodePacked(publicKey, verifierResults, message));

    // The precompile returns a 32-byte word: 1 on a valid signature, 0 otherwise.
    if (!success || result.length != 32 || abi.decode(result, (uint256)) != 1) {
      revert InvalidProof();
    }
  }

  /// @notice Returns the proof type this module handles.
  function getProofType() external view returns (bytes4) {
    return i_proofType;
  }

  /// @notice Returns the SLH-DSA public key authorized for a source chain.
  function getPublicKey(
    uint64 sourceChainSelector
  ) external view returns (bytes memory publicKey) {
    return s_publicKeys[sourceChainSelector];
  }

  /// @notice Sets or clears the authorized SLH-DSA public key per source chain.
  /// @param configs The desired public key configurations. An empty public key removes the configuration.
  function applyPublicKeyUpdates(
    PublicKeyConfig[] calldata configs
  ) external onlyOwner {
    for (uint256 i; i < configs.length; ++i) {
      PublicKeyConfig calldata config = configs[i];
      uint64 sourceChainSelector = config.sourceChainSelector;

      if (config.publicKey.length == 0) {
        if (s_configuredChains.remove(sourceChainSelector)) {
          delete s_publicKeys[sourceChainSelector];
          emit PublicKeySet(sourceChainSelector, "");
        }
      } else {
        s_publicKeys[sourceChainSelector] = config.publicKey;
        s_configuredChains.add(sourceChainSelector);
        emit PublicKeySet(sourceChainSelector, config.publicKey);
      }
    }
  }

  /// @inheritdoc IERC165
  function supportsInterface(
    bytes4 interfaceId
  ) external pure virtual override returns (bool) {
    return interfaceId == type(IVerifierModule).interfaceId || interfaceId == type(IERC165).interfaceId;
  }
}
