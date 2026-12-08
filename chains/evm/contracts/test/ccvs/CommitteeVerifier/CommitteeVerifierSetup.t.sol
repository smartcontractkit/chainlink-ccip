// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CommitteeVerifier} from "../../../ccvs/CommitteeVerifier.sol";
import {BaseVerifier} from "../../../ccvs/components/BaseVerifier.sol";
import {ECDSASignatureModule} from "../../../ccvs/components/ECDSASignatureModule.sol";
import {IVerifierModule} from "../../../interfaces/IVerifierModule.sol";
import {FinalityCodec} from "../../../libraries/FinalityCodec.sol";
import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";

import {BaseVerifierSetup} from "../components/BaseVerifier/BaseVerifierSetup.t.sol";

contract CommitteeVerifierSetup is BaseVerifierSetup {
  CommitteeVerifier internal s_committeeVerifier;
  ECDSASignatureModule internal s_ecdsaModule;
  bytes4 internal s_versionTag;
  /// @dev The single-scheme combination of the ECDSA module's proof type.
  bytes32 internal s_combination;

  bytes4 internal constant VERSION_TAG_V2_0_0 = bytes4(keccak256("CommitteeVerifier 2.0.0"));

  uint256 internal constant PRIVATE_KEY_0 = 0x60b919c82f0b4791a5b7c6a7275970ace1748759ebdaa8a5c3a4b2f5a8b1e8d1;
  address internal constant MOCK_SENDER = 0x3333333333333333333333333333333333333333;
  address internal constant MOCK_RECEIVER = 0x4444444444444444444444444444444444444444;

  function setUp() public virtual override {
    super.setUp();

    s_committeeVerifier = new CommitteeVerifier(
      _createBasicDynamicConfigArgs(), s_storageLocations, address(s_mockRMNRemote), VERSION_TAG_V2_0_0
    );
    s_versionTag = s_committeeVerifier.versionTag();

    // Deploy the ECDSA signature-quorum proof module and register it under the verifier's version tag.
    s_ecdsaModule = new ECDSASignatureModule(VERSION_TAG_V2_0_0);

    CommitteeVerifier.VerifierModuleArgs[] memory moduleArgs = new CommitteeVerifier.VerifierModuleArgs[](1);
    moduleArgs[0] = CommitteeVerifier.VerifierModuleArgs({
      proofType: VERSION_TAG_V2_0_0, module: IVerifierModule(address(s_ecdsaModule))
    });
    s_committeeVerifier.applyVerifierModuleUpdates(moduleArgs);

    // Allow the single-scheme combination of the ECDSA proof type and make it the preferred combination.
    s_combination = bytes32(VERSION_TAG_V2_0_0);
    CommitteeVerifier.VerifierCombinationArgs[] memory combinationArgs =
      new CommitteeVerifier.VerifierCombinationArgs[](1);
    combinationArgs[0] = CommitteeVerifier.VerifierCombinationArgs({combination: s_combination, allowed: true});
    s_committeeVerifier.applyVerifierCombinationUpdates(combinationArgs);
    s_committeeVerifier.setPreferredCombination(s_combination);

    ECDSASignatureModule.SignatureConfig[] memory updates = new ECDSASignatureModule.SignatureConfig[](1);
    updates[0].sourceChainSelector = SOURCE_CHAIN_SELECTOR;
    updates[0].signers = new address[](1);
    updates[0].signers[0] = vm.addr(PRIVATE_KEY_0);
    updates[0].threshold = 1;

    s_ecdsaModule.applySignatureConfigs(new uint64[](0), updates);

    BaseVerifier.RemoteChainConfigArgs[] memory remoteChainConfigs = new BaseVerifier.RemoteChainConfigArgs[](1);
    remoteChainConfigs[0] = BaseVerifier.RemoteChainConfigArgs({
      router: s_router,
      remoteChainSelector: DEST_CHAIN_SELECTOR,
      allowlistEnabled: false,
      feeUSDCents: DEFAULT_CCV_FEE_USD_CENTS,
      gasForVerification: DEFAULT_CCV_GAS_LIMIT,
      payloadSizeBytes: DEFAULT_CCV_PAYLOAD_SIZE
    });

    s_committeeVerifier.applyRemoteChainConfigUpdates(remoteChainConfigs);
  }

  /// @notice Helper to create a minimal dynamic config.
  function _createBasicDynamicConfigArgs() internal pure returns (CommitteeVerifier.DynamicConfig memory) {
    return CommitteeVerifier.DynamicConfig({feeAggregator: FEE_AGGREGATOR, allowlistAdmin: ALLOWLIST_ADMIN});
  }

  /// @notice Helper to create a dynamic config with custom addresses.
  function _createDynamicConfigArgs(
    address feeAggregator,
    address allowlistAdmin
  ) internal pure returns (CommitteeVerifier.DynamicConfig memory) {
    return CommitteeVerifier.DynamicConfig({feeAggregator: feeAggregator, allowlistAdmin: allowlistAdmin});
  }

  function _generateBasicMessageV1() internal pure returns (MessageV1Codec.MessageV1 memory, bytes32 messageId) {
    MessageV1Codec.MessageV1 memory message = MessageV1Codec.MessageV1({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR,
      destChainSelector: DEST_CHAIN_SELECTOR,
      messageNumber: 1,
      executionGasLimit: 400_000,
      ccipReceiveGasLimit: 200_000,
      finality: FinalityCodec._encodeBlockDepth(100),
      ccvAndExecutorHash: bytes32(0),
      onRampAddress: abi.encode(address(0x1111111111111111111111111111111111111111)),
      offRampAddress: abi.encodePacked(address(0x2222222222222222222222222222222222222222)),
      sender: abi.encode(address(0x3333333333333333333333333333333333333333)),
      receiver: abi.encodePacked(address(0x4444444444444444444444444444444444444444)),
      destBlob: "",
      tokenTransfer: new MessageV1Codec.TokenTransferV1[](0),
      data: ""
    });

    return (message, keccak256(MessageV1Codec._encodeMessageV1(message)));
  }

  /// @notice Helper function to mock fee quoter response for forwardToVerifier tests.
  /// @param isOutOfOrderExecution Whether the message should be processed out of order.
  /// @param destChainSelector The destination chain selector.
  /// @param feeToken The fee token address.
  /// @param feeTokenAmount The fee token amount.
  /// @param extraArgs The extra arguments.
  /// @param receiver The receiver address.
  function _mockFeeQuoterResponse(
    bool isOutOfOrderExecution,
    uint64 destChainSelector,
    address feeToken,
    uint256 feeTokenAmount,
    bytes memory extraArgs,
    address receiver
  ) internal {
    vm.mockCall(
      address(s_feeQuoter),
      abi.encodeWithSelector(
        s_feeQuoter.processMessageArgs.selector,
        destChainSelector,
        feeToken,
        feeTokenAmount,
        extraArgs,
        abi.encode(receiver)
      ),
      abi.encode(0, isOutOfOrderExecution, "", "")
    );
  }

  /// @notice Helper to create a signature with v=27 (required by ECDSASignatureModule).
  /// @param privateKey The private key to sign with.
  /// @param hash The hash to sign.
  /// @return r The r component of the signature.
  /// @return s The s component of the signature (adjusted for v=27).
  function _signWithV27(
    uint256 privateKey,
    bytes32 hash
  ) internal pure returns (bytes32 r, bytes32 s) {
    (uint8 v, bytes32 _r, bytes32 _s) = vm.sign(privateKey, hash);

    // ECDSASignatureModule only supports sigs with v=27, so adjust if necessary.
    // Any valid ECDSA sig (r, s, v) can be "flipped" into (r, s*, v*) without knowing the private key.
    // https://github.com/kadenzipfel/smart-contract-vulnerabilities/blob/master/vulnerabilities/signature-malleability.md
    if (v == 28) {
      uint256 N = 0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141;
      _s = bytes32(N - uint256(_s));
    }

    return (_r, _s);
  }

  function _generateMessageHash(
    MessageV1Codec.MessageV1 memory message
  ) internal pure returns (bytes32) {
    return keccak256(MessageV1Codec._encodeMessageV1(message));
  }
}
