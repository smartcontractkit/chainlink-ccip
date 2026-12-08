// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CommitteeVerifier} from "../../../ccvs/CommitteeVerifier.sol";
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

  function _removeModule(
    bytes4 proofType
  ) internal {
    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: proofType, module: IVerifierModule(address(0))});
    s_committeeVerifier.applyVerifierModuleUpdates(args);
  }

  function test_getAllVerifierModules_ReturnsRegisteredModulesAndPreferred() public view {
    assertEq(s_committeeVerifier.getVerifierModule(VERSION_TAG_V2_0_0), address(s_signatureQuorumModule));

    (CommitteeVerifier.VerifierModuleArgs[] memory modules, bytes4 preferredProofType) =
      s_committeeVerifier.getAllVerifierModules();

    assertEq(modules.length, 1);
    assertEq(modules[0].proofType, VERSION_TAG_V2_0_0);
    assertEq(address(modules[0].module), address(s_signatureQuorumModule));
    assertEq(preferredProofType, VERSION_TAG_V2_0_0);
  }

  function test_applyVerifierModuleUpdates_AddsModule() public {
    MockVerifierModule mock = _registerMockModule(MOCK_PROOF_TYPE);

    assertEq(s_committeeVerifier.getVerifierModule(MOCK_PROOF_TYPE), address(mock));

    (CommitteeVerifier.VerifierModuleArgs[] memory modules,) = s_committeeVerifier.getAllVerifierModules();
    assertEq(modules.length, 2);
  }

  function test_applyVerifierModuleUpdates_RemovesNonPreferredModule() public {
    _registerMockModule(MOCK_PROOF_TYPE);

    _removeModule(MOCK_PROOF_TYPE);

    assertEq(s_committeeVerifier.getVerifierModule(MOCK_PROOF_TYPE), address(0));

    (CommitteeVerifier.VerifierModuleArgs[] memory modules,) = s_committeeVerifier.getAllVerifierModules();
    assertEq(modules.length, 1);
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

  function test_verifyMessage_RevertWhen_UnknownProofType() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // An unregistered proof type is rejected; there is no backwards-compatibility fallback.
    bytes memory verifierResults = abi.encodePacked(UNKNOWN_PROOF_TYPE, uint16(0));

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.UnsupportedProofType.selector, UNKNOWN_PROOF_TYPE));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RemovedModuleBecomesUnsupported() public {
    // Move the preferred type off the default module so it can be removed.
    _registerMockModule(MOCK_PROOF_TYPE);
    s_committeeVerifier.setPreferredProofType(MOCK_PROOF_TYPE);
    _removeModule(VERSION_TAG_V2_0_0);

    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.UnsupportedProofType.selector, VERSION_TAG_V2_0_0));
    s_committeeVerifier.verifyMessage(message, messageHash, abi.encodePacked(VERSION_TAG_V2_0_0, uint16(0)));
  }

  // Preferred proof type

  function test_setPreferredProofType_UpdatesAndEmits() public {
    _registerMockModule(MOCK_PROOF_TYPE);

    vm.expectEmit();
    emit CommitteeVerifier.PreferredProofTypeSet(MOCK_PROOF_TYPE);
    s_committeeVerifier.setPreferredProofType(MOCK_PROOF_TYPE);

    (, bytes4 preferredProofType) = s_committeeVerifier.getAllVerifierModules();
    assertEq(preferredProofType, MOCK_PROOF_TYPE);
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

  function test_applyVerifierModuleUpdates_RevertWhen_RemovingPreferredProofType() public {
    vm.expectRevert(
      abi.encodeWithSelector(CommitteeVerifier.CannotRemovePreferredProofType.selector, VERSION_TAG_V2_0_0)
    );
    _removeModule(VERSION_TAG_V2_0_0);
  }

  function test_setPreferredProofType_RevertWhen_NotOwner() public {
    vm.stopPrank();
    vm.prank(makeAddr("notOwner"));
    vm.expectRevert(abi.encodeWithSelector(Ownable2Step.OnlyCallableByOwner.selector));
    s_committeeVerifier.setPreferredProofType(VERSION_TAG_V2_0_0);
  }

  function test_setPreferredProofType_RevertWhen_Unregistered() public {
    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.UnsupportedProofType.selector, UNKNOWN_PROOF_TYPE));
    s_committeeVerifier.setPreferredProofType(UNKNOWN_PROOF_TYPE);
  }
}
