// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CommitteeVerifier} from "../../../ccvs/CommitteeVerifier.sol";
import {SignatureQuorumValidator} from "../../../ccvs/components/SignatureQuorumValidator.sol";
import {IVerifierModule} from "../../../interfaces/IVerifierModule.sol";
import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";
import {MockVerifierModule} from "../../mocks/MockVerifierModule.sol";
import {CommitteeVerifierSetup} from "./CommitteeVerifierSetup.t.sol";
import {Ownable2Step} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2Step.sol";

contract CommitteeVerifier_applyVerifierModuleUpdates is CommitteeVerifierSetup {
  bytes4 internal constant MOCK_PROOF_TYPE = 0xAABBCCDD;
  bytes4 internal constant UNKNOWN_PROOF_TYPE = 0x01020304;

  function _registerMockModule(
    bytes4 proofType
  ) internal returns (MockVerifierModule mock) {
    mock = new MockVerifierModule();

    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: proofType, module: IVerifierModule(address(mock))});
    s_committeeVerifier.applyVerifierModuleUpdates(args);
  }

  function test_getVerifierModule_ReturnsRegisteredModules() public view {
    assertEq(s_committeeVerifier.getVerifierModule(VERSION_TAG_V2_0_0), address(s_signatureQuorumModule));

    CommitteeVerifier.VerifierModuleArgs[] memory modules = s_committeeVerifier.getAllVerifierModules();
    assertEq(modules.length, 1);
    assertEq(modules[0].proofType, VERSION_TAG_V2_0_0);
    assertEq(address(modules[0].module), address(s_signatureQuorumModule));
  }

  function test_applyVerifierModuleUpdates_AddsModule() public {
    MockVerifierModule mock = _registerMockModule(MOCK_PROOF_TYPE);

    assertEq(s_committeeVerifier.getVerifierModule(MOCK_PROOF_TYPE), address(mock));
    assertEq(s_committeeVerifier.getAllVerifierModules().length, 2);
  }

  function test_applyVerifierModuleUpdates_RemovesModule() public {
    _registerMockModule(MOCK_PROOF_TYPE);

    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: MOCK_PROOF_TYPE, module: IVerifierModule(address(0))});
    s_committeeVerifier.applyVerifierModuleUpdates(args);

    assertEq(s_committeeVerifier.getVerifierModule(MOCK_PROOF_TYPE), address(0));
    assertEq(s_committeeVerifier.getAllVerifierModules().length, 1);
  }

  function test_verifyMessage_RoutesToRegisteredModule() public {
    _registerMockModule(MOCK_PROOF_TYPE);

    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);
    bytes memory verifierResults = abi.encodePacked(MOCK_PROOF_TYPE, hex"deadbeef");

    vm.expectRevert(
      abi.encodeWithSelector(
        MockVerifierModule.MockModuleCalled.selector, message.sourceChainSelector, messageHash, verifierResults
      )
    );
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_FallsBackToDefaultModuleForUnknownProofType() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // An unregistered proof type falls back to the default module, which then rejects the mismatched version.
    bytes memory verifierResults = abi.encodePacked(UNKNOWN_PROOF_TYPE, uint16(0));

    vm.expectRevert(abi.encodeWithSelector(SignatureQuorumValidator.InvalidCCVVersion.selector, UNKNOWN_PROOF_TYPE));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RemovingDefaultModuleMakesLegacyProofUnsupported() public {
    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: VERSION_TAG_V2_0_0, module: IVerifierModule(address(0))});
    s_committeeVerifier.applyVerifierModuleUpdates(args);

    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.UnsupportedProofType.selector, VERSION_TAG_V2_0_0));
    s_committeeVerifier.verifyMessage(message, messageHash, abi.encodePacked(VERSION_TAG_V2_0_0, uint16(0)));
  }

  // Reverts

  function test_applyVerifierModuleUpdates_RevertWhen_NotOwner() public {
    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: MOCK_PROOF_TYPE, module: IVerifierModule(address(0x1))});

    vm.stopPrank();
    vm.prank(makeAddr("notOwner"));
    vm.expectRevert(abi.encodeWithSelector(Ownable2Step.OnlyCallableByOwner.selector));
    s_committeeVerifier.applyVerifierModuleUpdates(args);
  }

  function test_applyVerifierModuleUpdates_RevertWhen_ZeroProofType() public {
    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: bytes4(0), module: IVerifierModule(address(0x1))});

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidProofType.selector, bytes4(0)));
    s_committeeVerifier.applyVerifierModuleUpdates(args);
  }

  function test_verifyMessage_RevertWhen_VerifierResultsTooShort() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidVerifierResults.selector));
    s_committeeVerifier.verifyMessage(message, messageHash, hex"0102");
  }
}
