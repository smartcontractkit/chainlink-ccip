// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ICrossChainVerifierV1} from "../interfaces/ICrossChainVerifierV1.sol";
import {IVerifierModule} from "../interfaces/IVerifierModule.sol";

import {FeeTokenHandler} from "../libraries/FeeTokenHandler.sol";
import {MessageV1Codec} from "../libraries/MessageV1Codec.sol";
import {BaseVerifier} from "./components/BaseVerifier.sol";

import {Ownable2StepMsgSender} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2StepMsgSender.sol";

import {EnumerableSet} from "@openzeppelin/contracts@5.3.0/utils/structs/EnumerableSet.sol";

/// @notice The CommitteeVerifier is a proof-agnostic verifier that verifies a message against an allowed combination
/// of proof modules.
/// @dev The proof-agnostic responsibilities (RMN checks, lane/allowlist gating, fee and storage configuration) live
/// here and in `BaseVerifier`. Each concrete proof structure (e.g. an ECDSA signature quorum, a hash-based
/// post-quantum scheme, a ZK proof, a light-client update) is implemented by a separate `IVerifierModule` contract.
/// This contract intentionally knows nothing about any specific proof structure.
/// @dev Multi-protocol verification: a message may be verified by an ordered combination of one or more schemes. The
/// allowed combinations are registered explicitly; each is a `bytes32` packing an ordered, strictly ascending list of
/// 4-byte proof-type ids (up to `MAX_SCHEMES`). The `verifierResults` are laid out as
/// `[versionTag (4 bytes)][combination (32 bytes)][segmentLength (4 bytes)][segment]...`: the leading version tag lets
/// the `VersionedVerifierResolver` route to this verifier, and the verifier forwards only the relevant segment to each
/// scheme's module.
/// @dev SECURITY EQUALS THE WEAKEST ALLOWED COMBINATION. A message is accepted only if its combination is allowed, so
/// this verifier is only as strong as its weakest allowed combination. Adding a combination that includes a weak or
/// experimental scheme lowers the bar for every message that may select it, so only allow combinations whose every
/// scheme is trusted for the value being secured.
/// @dev The version tag is NOT part of the signed data. It identifies this verifier for the `VersionedVerifierResolver`
/// and is re-checked on the destination; it is not a signature domain separator. Signers sign
/// `keccak256(proofType || messageHash)`, so the proof type is the domain separator. Run multiple instances only with
/// non-overlapping signer sets and non-overlapping proof types.
/// @dev Source and destination responsibilities are combined to enable a single proxy address for a CCV on each chain.
contract CommitteeVerifier is Ownable2StepMsgSender, ICrossChainVerifierV1, BaseVerifier {
  using EnumerableSet for EnumerableSet.Bytes32Set;

  error InvalidVerifierResults();
  error InvalidVerifierVersion(bytes4 version);
  error OnlyCallableByOwnerOrAllowlistAdmin();
  error MustBeProposedStorageLocationsAdmin();
  error OnlyCallableByStorageLocationsAdmin();
  error UnsupportedProofType(bytes4 proofType);
  error InvalidProofType(bytes4 proofType);
  error InvalidCombination(bytes32 combination);
  error CombinationNotAllowed(bytes32 combination);
  error CannotRemovePreferredCombination(bytes32 combination);
  error CannotRemoveProofTypeInUse(bytes4 proofType);

  event ConfigSet(DynamicConfig dynamicConfig);
  event StorageLocationsAdminTransferRequested(address indexed from, address indexed to);
  event StorageLocationsAdminTransferred(address indexed from, address indexed to);
  event VerifierModuleSet(bytes4 indexed proofType, address module);
  event VerifierModuleRemoved(bytes4 indexed proofType);
  event VerifierCombinationSet(bytes32 indexed combination, bool allowed);
  event PreferredCombinationSet(bytes32 combination);

  /// @dev Defines upgradeable configuration parameters.
  struct DynamicConfig {
    address feeAggregator; // The entity receiving the withdrawn fees.
    address allowlistAdmin; // Entity capable adding or removing allowed senders.
  }

  /// @dev A proof module registration or removal.
  struct VerifierModuleArgs {
    bytes4 proofType; // ─╮ The 4-byte proof-type signal this module handles.
    IVerifierModule module; // ╯ The module contract. Zero address removes the registration.
  }

  /// @dev An allowed-combination registration or removal.
  struct VerifierCombinationArgs {
    bytes32 combination; // A packed, ordered list of up to MAX_SCHEMES 4-byte proof types.
    bool allowed; // True to allow the combination, false to remove it.
  }

  // STATIC CONFIG
  string public constant override typeAndVersion = "CommitteeVerifier 2.2.0";

  /// @dev The number of bytes in the leading verifier version tag, used by the resolver to route inbound traffic.
  uint256 internal constant VERSION_TAG_BYTES = 4;
  /// @dev The number of bytes in a proof-type (scheme) id.
  uint256 internal constant SCHEME_ID_BYTES = 4;
  /// @dev The number of bytes in a combination (a packed, ordered list of scheme ids).
  uint256 internal constant COMBINATION_BYTES = 32;
  /// @dev The maximum number of schemes in a combination.
  uint256 internal constant MAX_SCHEMES = COMBINATION_BYTES / SCHEME_ID_BYTES;
  /// @dev The number of bytes in each segment's length prefix.
  uint256 internal constant SEGMENT_LENGTH_BYTES = 4;
  /// @dev The offset at which the combination starts, after the version tag.
  uint256 internal constant COMBINATION_OFFSET = VERSION_TAG_BYTES;

  // DYNAMIC CONFIG
  DynamicConfig private s_dynamicConfig;

  /// @dev Account capable of changing the storage location, and transferring admin.
  address private s_storageLocationsAdmin;
  /// @dev Pending storage locations admin.
  address private s_pendingStorageLocationsAdmin;

  /// @dev Registered proof modules, keyed by the 4-byte proof-type signal.
  mapping(bytes4 proofType => IVerifierModule module) private s_verifierModules;
  /// @dev The set of currently registered proof types.
  EnumerableSet.Bytes32Set private s_supportedProofTypes;
  /// @dev The set of allowed combinations (packed, ordered lists of proof types).
  EnumerableSet.Bytes32Set private s_allowedCombinations;
  /// @dev The combination off-chain executors should produce verification results for. Unset (zero) until the owner
  /// explicitly sets it; it is never defaulted.
  bytes32 private s_preferredCombination;

  constructor(
    DynamicConfig memory dynamicConfig,
    string[] memory storageLocations,
    address rmn,
    bytes4 versionTag,
    bytes32[] memory allowedCombinations,
    bytes32 preferredCombination
  ) BaseVerifier(storageLocations, rmn, versionTag) {
    _setDynamicConfig(dynamicConfig);
    s_storageLocationsAdmin = msg.sender;

    // Register the initial allowed combinations.
    for (uint256 i; i < allowedCombinations.length; ++i) {
      _validateCombination(allowedCombinations[i]);
      s_allowedCombinations.add(allowedCombinations[i]);
      emit VerifierCombinationSet(allowedCombinations[i], true);
    }

    // The preferred combination, if set, must be one of the allowed combinations.
    if (preferredCombination != bytes32(0)) {
      if (!s_allowedCombinations.contains(preferredCombination)) {
        revert CombinationNotAllowed(preferredCombination);
      }
      s_preferredCombination = preferredCombination;
      emit PreferredCombinationSet(preferredCombination);
    }
  }

  /// @inheritdoc ICrossChainVerifierV1
  function forwardToVerifier(
    MessageV1Codec.MessageV1 calldata message,
    bytes32, // messageId
    address, // feeToken
    uint256, // feeTokenAmount
    bytes calldata // verifierArgs
  ) external view virtual returns (bytes memory verifierReturnData) {
    _assertNotCursedByRMN(message.destChainSelector);

    // For EVM, sender is abi encoded.
    address senderAddress = abi.decode(message.sender, (address));
    _assertSenderIsAllowed(message.destChainSelector, senderAddress);

    return abi.encodePacked(versionTag());
  }

  /// @inheritdoc ICrossChainVerifierV1
  function verifyMessage(
    MessageV1Codec.MessageV1 calldata message,
    bytes32 messageHash,
    bytes calldata verifierResults
  ) external view virtual {
    _assertNotCursedByRMN(message.sourceChainSelector);

    if (verifierResults.length < VERSION_TAG_BYTES + COMBINATION_BYTES) {
      revert InvalidVerifierResults();
    }

    // The leading version tag lets the resolver route to this verifier; re-check it here for direct calls.
    bytes4 version = bytes4(verifierResults[:VERSION_TAG_BYTES]);
    if (version != versionTag()) {
      revert InvalidVerifierVersion(version);
    }

    bytes32 combination = bytes32(verifierResults[VERSION_TAG_BYTES:VERSION_TAG_BYTES + COMBINATION_BYTES]);
    if (!s_allowedCombinations.contains(combination)) {
      revert CombinationNotAllowed(combination);
    }

    // Walk the packed combination in order, routing each length-prefixed segment to its scheme's module. Routing is
    // strict: an unregistered scheme reverts.
    uint256 offset = VERSION_TAG_BYTES + COMBINATION_BYTES;
    for (uint256 i; i < MAX_SCHEMES; ++i) {
      bytes4 proofType = bytes4(combination << (i * SCHEME_ID_BYTES * 8));
      // A zero scheme id terminates the packed combination.
      if (proofType == bytes4(0)) break;

      if (verifierResults.length < offset + SEGMENT_LENGTH_BYTES) {
        revert InvalidVerifierResults();
      }

      uint256 segmentLength = uint32(bytes4(verifierResults[offset:offset + SEGMENT_LENGTH_BYTES]));
      offset += SEGMENT_LENGTH_BYTES;
      if (verifierResults.length < offset + segmentLength) {
        revert InvalidVerifierResults();
      }

      IVerifierModule module = s_verifierModules[proofType];
      if (address(module) == address(0)) {
        revert UnsupportedProofType(proofType);
      }

      // Only the relevant segment is forwarded to the module, along with the proof type it must confirm.
      module.verifyMessage(
        message.sourceChainSelector, messageHash, proofType, verifierResults[offset:offset + segmentLength]
      );
      offset += segmentLength;
    }
  }

  // ================================================================
  // │                       Proof modules                          │
  // ================================================================

  /// @notice Adds or removes proof modules.
  /// @param verifierModuleArgs Array of module registrations. A zero module address removes the proof type.
  /// @dev Proof modules define how a specific proof structure is encoded and validated.
  function applyVerifierModuleUpdates(
    VerifierModuleArgs[] calldata verifierModuleArgs
  ) external onlyOwner {
    for (uint256 i; i < verifierModuleArgs.length; ++i) {
      VerifierModuleArgs calldata arg = verifierModuleArgs[i];

      if (arg.proofType == bytes4(0)) {
        revert InvalidProofType(arg.proofType);
      }

      if (address(arg.module) == address(0)) {
        if (s_supportedProofTypes.contains(bytes32(arg.proofType))) {
          // A proof type referenced by any allowed combination (which includes the preferred one) cannot be removed.
          if (_isProofTypeInUse(arg.proofType)) {
            revert CannotRemoveProofTypeInUse(arg.proofType);
          }

          s_supportedProofTypes.remove(bytes32(arg.proofType));
          delete s_verifierModules[arg.proofType];
          emit VerifierModuleRemoved(arg.proofType);
        }
      } else {
        s_verifierModules[arg.proofType] = arg.module;
        s_supportedProofTypes.add(bytes32(arg.proofType));
        emit VerifierModuleSet(arg.proofType, address(arg.module));
      }
    }
  }

  /// @notice Adds or removes allowed proof combinations.
  /// @param combinationArgs Array of combination registrations. Each combination is a packed, ordered list of
  /// proof-type ids; a combination may contain at most `MAX_SCHEMES` schemes and must be non-empty.
  function applyVerifierCombinationUpdates(
    VerifierCombinationArgs[] calldata combinationArgs
  ) external onlyOwner {
    for (uint256 i; i < combinationArgs.length; ++i) {
      VerifierCombinationArgs calldata arg = combinationArgs[i];

      if (arg.allowed) {
        _validateCombination(arg.combination);
        s_allowedCombinations.add(arg.combination);
        emit VerifierCombinationSet(arg.combination, true);
      } else if (s_allowedCombinations.remove(arg.combination)) {
        // The preferred combination must remain allowed so executors have a valid target.
        if (arg.combination == s_preferredCombination) {
          revert CannotRemovePreferredCombination(arg.combination);
        }
        emit VerifierCombinationSet(arg.combination, false);
      }
    }
  }

  /// @notice Returns the module registered for a proof type.
  /// @param proofType The proof-type signal.
  /// @return module The registered module address, or zero if none.
  function getVerifierModule(
    bytes4 proofType
  ) external view returns (address module) {
    return address(s_verifierModules[proofType]);
  }

  /// @notice Returns all registered proof modules.
  function getAllVerifierModules() external view returns (VerifierModuleArgs[] memory modules) {
    uint256 length = s_supportedProofTypes.length();
    modules = new VerifierModuleArgs[](length);

    for (uint256 i; i < length; ++i) {
      bytes4 proofType = bytes4(s_supportedProofTypes.at(i));
      modules[i] = VerifierModuleArgs({proofType: proofType, module: s_verifierModules[proofType]});
    }

    return modules;
  }

  /// @notice Returns whether a combination is allowed.
  function isCombinationAllowed(
    bytes32 combination
  ) external view returns (bool) {
    return s_allowedCombinations.contains(combination);
  }

  /// @notice Returns all allowed combinations and the preferred combination.
  /// @return combinations The allowed combinations.
  /// @return preferredCombination The combination off-chain executors should produce verification results for.
  function getAllowedCombinations()
    external
    view
    returns (bytes32[] memory combinations, bytes32 preferredCombination)
  {
    return (s_allowedCombinations.values(), s_preferredCombination);
  }

  /// @notice Sets the preferred combination.
  /// @param combination The combination off-chain executors should produce verification results for.
  /// @dev The combination must already be allowed.
  function setPreferredCombination(
    bytes32 combination
  ) external onlyOwner {
    if (!s_allowedCombinations.contains(combination)) {
      revert CombinationNotAllowed(combination);
    }

    s_preferredCombination = combination;

    emit PreferredCombinationSet(combination);
  }

  /// @dev Validates that a combination is a non-empty packed list of scheme ids in strictly ascending order: one or
  /// more non-zero 4-byte ids, strictly increasing, followed only by zero padding. Strictly ascending ids reject
  /// duplicates ({A, A}) and reorderings ({A, B} vs {B, A}) for free.
  function _validateCombination(
    bytes32 combination
  ) internal pure {
    uint32 previous;
    bool ended;

    for (uint256 i; i < MAX_SCHEMES; ++i) {
      uint32 proofType = uint32(bytes4(combination << (i * SCHEME_ID_BYTES * 8)));
      if (proofType == 0) {
        ended = true;
      } else if (ended || proofType <= previous) {
        revert InvalidCombination(combination);
      } else {
        previous = proofType;
      }
    }

    // A combination must contain at least one scheme.
    if (previous == 0) {
      revert InvalidCombination(combination);
    }
  }

  /// @dev Returns true if the proof type appears in any allowed combination.
  function _isProofTypeInUse(
    bytes4 proofType
  ) internal view returns (bool) {
    bytes32[] memory combinations = s_allowedCombinations.values();

    for (uint256 i; i < combinations.length; ++i) {
      for (uint256 j; j < MAX_SCHEMES; ++j) {
        bytes4 id = bytes4(combinations[i] << (j * SCHEME_ID_BYTES * 8));
        if (id == bytes4(0)) break;
        if (id == proofType) return true;
      }
    }

    return false;
  }

  // ================================================================
  // │                           Config                             │
  // ================================================================

  /// @notice Returns the dynamic config.
  /// @return dynamicConfig the dynamic configuration.
  function getDynamicConfig() external view returns (DynamicConfig memory dynamicConfig) {
    return s_dynamicConfig;
  }

  /// @notice Sets the dynamic configuration.
  /// @param dynamicConfig The configuration.
  /// @dev FeeTokenHandler will revert if feeAggregator is zero when withdrawing fees.
  /// @dev A zero address fee aggregator is valid, and intentionally reverts calls to withdraw fee tokens.
  function setDynamicConfig(
    DynamicConfig memory dynamicConfig
  ) external onlyOwner {
    _setDynamicConfig(dynamicConfig);
  }

  /// @notice Internal version of setDynamicConfig to allow for reuse in the constructor.
  /// @dev FeeTokenHandler will revert if feeAggregator is zero when withdrawing fees.
  /// @dev A zero address fee aggregator is valid, and intentionally reverts calls to withdraw fee tokens.
  function _setDynamicConfig(
    DynamicConfig memory dynamicConfig
  ) internal {
    s_dynamicConfig = dynamicConfig;

    emit ConfigSet(dynamicConfig);
  }

  /// @notice Updates remote chains specific configs.
  /// @param remoteChainConfigArgs Array of remote chain specific configs.
  function applyRemoteChainConfigUpdates(
    RemoteChainConfigArgs[] calldata remoteChainConfigArgs
  ) external onlyOwner {
    _applyRemoteChainConfigUpdates(remoteChainConfigArgs);
  }

  /// @notice Updates allowlistConfig for Senders.
  /// @dev configuration used to set the list of senders who are authorized to send messages.
  /// @param allowlistConfigArgsItems Array of AllowlistConfigArguments where each item is for a destChainSelector.
  function applyAllowlistUpdates(
    AllowlistConfigArgs[] calldata allowlistConfigArgsItems
  ) external {
    if (msg.sender != owner()) {
      if (msg.sender != s_dynamicConfig.allowlistAdmin) {
        revert OnlyCallableByOwnerOrAllowlistAdmin();
      }
    }

    _applyAllowlistUpdates(allowlistConfigArgsItems);
  }

  /// @notice Sets the finality config according to the FinalityCodec library encoding.
  /// @param allowedFinality The finality settings allowed by this verifier.
  function setAllowedFinalityConfig(
    bytes4 allowedFinality
  ) external onlyOwner {
    _setAllowedFinalityConfig(allowedFinality);
  }

  /// @notice Returns the account currently authorized to manage the storage location.
  /// @return storageLocationsAdmin The active storage locations admin.
  function getStorageLocationsAdmin() external view returns (address storageLocationsAdmin) {
    return s_storageLocationsAdmin;
  }

  /// @notice Returns the account that has been nominated as the next storage locations admin.
  /// @return pendingStorageLocationsAdmin The address that must call acceptStorageLocationsAdmin.
  function getPendingStorageLocationsAdmin() external view returns (address pendingStorageLocationsAdmin) {
    return s_pendingStorageLocationsAdmin;
  }

  /// @notice Initiates the two-step transfer for the storage locations admin role.
  /// @param to The address proposed to become the next admin.
  function transferStorageLocationsAdmin(
    address to
  ) external {
    address currentAdmin = s_storageLocationsAdmin;
    if (msg.sender != currentAdmin) revert OnlyCallableByStorageLocationsAdmin();
    if (to == msg.sender) revert CannotTransferToSelf();

    s_pendingStorageLocationsAdmin = to;

    emit StorageLocationsAdminTransferRequested(currentAdmin, to);
  }

  /// @notice Completes the transfer of the storage locations admin role.
  /// @dev Only the nominated pending admin can call this function.
  function acceptStorageLocationsAdmin() external {
    if (msg.sender != s_pendingStorageLocationsAdmin) revert MustBeProposedStorageLocationsAdmin();

    address oldAdmin = s_storageLocationsAdmin;
    s_storageLocationsAdmin = msg.sender;
    s_pendingStorageLocationsAdmin = address(0);

    emit StorageLocationsAdminTransferred(oldAdmin, msg.sender);
  }

  /// @notice Updates the storage locations identifiers.
  /// @dev Caller must be the storage locations admin.
  /// @param newLocations The new storage locations identifiers.
  function updateStorageLocations(
    string[] memory newLocations
  ) external {
    if (msg.sender != s_storageLocationsAdmin) revert OnlyCallableByStorageLocationsAdmin();

    _setStorageLocations(newLocations);
  }

  // ================================================================
  // │                             Fees                             │
  // ================================================================

  /// @notice Withdraws the outstanding fee token balances to the fee aggregator.
  /// @param feeTokens The fee tokens to withdraw.
  /// @dev This function can be permissionless as it only transfers tokens to the fee aggregator which is a trusted address.
  function withdrawFeeTokens(
    address[] calldata feeTokens
  ) external {
    FeeTokenHandler._withdrawFeeTokens(feeTokens, s_dynamicConfig.feeAggregator);
  }
}
