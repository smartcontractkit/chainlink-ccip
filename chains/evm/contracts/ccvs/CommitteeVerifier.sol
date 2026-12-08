// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ICrossChainVerifierV1} from "../interfaces/ICrossChainVerifierV1.sol";
import {IVerifierModule} from "../interfaces/IVerifierModule.sol";

import {FeeTokenHandler} from "../libraries/FeeTokenHandler.sol";
import {MessageV1Codec} from "../libraries/MessageV1Codec.sol";
import {BaseVerifier} from "./components/BaseVerifier.sol";

import {Ownable2StepMsgSender} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2StepMsgSender.sol";

import {EnumerableSet} from "@openzeppelin/contracts@5.3.0/utils/structs/EnumerableSet.sol";

/// @notice The CommitteeVerifier is a proof-agnostic verifier that routes message verification to a registered proof
/// module based on the proof-type signal carried in the verifierResults.
/// @dev The proof-agnostic responsibilities (RMN checks, lane/allowlist gating, fee and storage configuration) live
/// here and in `BaseVerifier`. Each concrete proof structure (e.g. an ECDSA signature quorum, a ZK proof, a
/// light-client update) is implemented by a separate `IVerifierModule` contract that the owner can register or remove
/// over time. This contract intentionally knows nothing about any specific proof structure.
/// @dev Routing: the first 4 bytes of `verifierResults` are interpreted as the proof-type signal and used to look up
/// the module. Routing is strict: an unregistered proof type reverts. Legacy verifierResults never reach this verifier
/// because the `VersionedVerifierResolver` routes them to the verifier instance they were produced for.
/// @dev The committeeVerifier does NOT have built in domain separation. This means that if you want to run multiple
/// instances, you should ensure that each has a distinct set of signers. Additional defence in depth can be achieved by
/// ensuring that each instance uses a non-overlapping version tag, as the version tag is included in the signed data
/// and can therefore function as a domain separator. The committeeVerifier is designed to be used with a
/// VersionedVerifierResolver, which will route messages to the correct verifier implementation based on the version tag
/// included in the signed data. Using a version tag for the wrong verifier would likely result in a failure in the
/// resolver, serving as additional protection against exploiting overlapping signer sets. We still highly recommend
/// using non-overlapping signer sets regardless of version tag usage, as this would provide the strongest protection
/// against potential signature replay attacks across different instances of the committeeVerifier.
/// @dev Source and destination responsibilities are combined to enable a single proxy address for a CCV on each chain.
contract CommitteeVerifier is Ownable2StepMsgSender, ICrossChainVerifierV1, BaseVerifier {
  using EnumerableSet for EnumerableSet.Bytes32Set;

  error InvalidVerifierResults();
  error OnlyCallableByOwnerOrAllowlistAdmin();
  error MustBeProposedStorageLocationsAdmin();
  error OnlyCallableByStorageLocationsAdmin();
  error UnsupportedProofType(bytes4 proofType);
  error InvalidProofType(bytes4 proofType);
  error CannotRemovePreferredProofType(bytes4 proofType);

  event ConfigSet(DynamicConfig dynamicConfig);
  event StorageLocationsAdminTransferRequested(address indexed from, address indexed to);
  event StorageLocationsAdminTransferred(address indexed from, address indexed to);
  event VerifierModuleSet(bytes4 indexed proofType, address module);
  event VerifierModuleRemoved(bytes4 indexed proofType);
  event PreferredProofTypeSet(bytes4 proofType);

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

  // STATIC CONFIG
  string public constant override typeAndVersion = "CommitteeVerifier 2.0.0";

  /// @dev The number of bytes allocated to encoding the proof-type signal at the start of verifierResults.
  uint256 internal constant PROOF_TYPE_BYTES = 4;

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

  /// @dev The proof type off-chain executors should produce verification results for. Defaults to the verifier's
  /// version tag. When several proof modules are registered, this selects the single signing scheme an executor
  /// should attach signatures for.
  bytes4 private s_preferredProofType;

  constructor(
    DynamicConfig memory dynamicConfig,
    string[] memory storageLocations,
    address rmn,
    bytes4 versionTag
  ) BaseVerifier(storageLocations, rmn, versionTag) {
    _setDynamicConfig(dynamicConfig);
    s_storageLocationsAdmin = msg.sender;
    s_preferredProofType = versionTag;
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

    _resolveVerifierModule(verifierResults).verifyMessage(message.sourceChainSelector, messageHash, verifierResults);
  }

  /// @notice Resolves the proof module responsible for the given verifierResults.
  /// @param verifierResults The verifierResults whose leading bytes carry the proof-type signal.
  /// @return module The resolved proof module.
  /// @dev Routing is strict: the leading 4 bytes must match a registered proof module. Legacy verifierResults are
  /// routed to their own verifier instance by the `VersionedVerifierResolver`, so this verifier only ever sees the
  /// schema it was deployed for and does not need a backwards-compatibility fallback.
  function _resolveVerifierModule(
    bytes calldata verifierResults
  ) internal view returns (IVerifierModule module) {
    if (verifierResults.length < PROOF_TYPE_BYTES) {
      revert InvalidVerifierResults();
    }

    bytes4 proofType = bytes4(verifierResults[:PROOF_TYPE_BYTES]);
    module = s_verifierModules[proofType];
    if (address(module) == address(0)) {
      revert UnsupportedProofType(proofType);
    }
    return module;
  }

  // ================================================================
  // │                       Proof modules                          │
  // ================================================================

  /// @notice Adds or removes proof modules.
  /// @param verifierModuleArgs Array of module registrations. A zero module address removes the proof type.
  /// @dev Proof modules define how a specific proof structure is encoded and validated. The proof-type signal is the
  /// leading 4 bytes of the verifierResults that are routed to the module.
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
          // The preferred proof type must always remain registered so executors have a valid signing scheme.
          if (arg.proofType == s_preferredProofType) {
            revert CannotRemovePreferredProofType(arg.proofType);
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

  /// @notice Returns the module registered for a proof type.
  /// @param proofType The proof-type signal.
  /// @return module The registered module address, or zero if none.
  function getVerifierModule(
    bytes4 proofType
  ) external view returns (address module) {
    return address(s_verifierModules[proofType]);
  }

  /// @notice Returns all registered proof modules and the preferred proof type.
  /// @return modules The registered proof modules.
  /// @return preferredProofType The proof type off-chain executors should produce verification results for. When
  /// several proof modules are registered, this identifies the single signing scheme an executor should attach
  /// signatures for.
  function getAllVerifierModules()
    external
    view
    returns (VerifierModuleArgs[] memory modules, bytes4 preferredProofType)
  {
    uint256 length = s_supportedProofTypes.length();
    modules = new VerifierModuleArgs[](length);

    for (uint256 i; i < length; ++i) {
      bytes4 proofType = bytes4(s_supportedProofTypes.at(i));
      modules[i] = VerifierModuleArgs({proofType: proofType, module: s_verifierModules[proofType]});
    }

    return (modules, s_preferredProofType);
  }

  /// @notice Sets the preferred proof type.
  /// @param proofType The proof type off-chain executors should produce verification results for.
  /// @dev The proof type must already be registered as a proof module. The preferred proof type cannot be removed
  /// while it remains preferred.
  function setPreferredProofType(
    bytes4 proofType
  ) external onlyOwner {
    if (address(s_verifierModules[proofType]) == address(0)) {
      revert UnsupportedProofType(proofType);
    }

    s_preferredProofType = proofType;

    emit PreferredProofTypeSet(proofType);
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
