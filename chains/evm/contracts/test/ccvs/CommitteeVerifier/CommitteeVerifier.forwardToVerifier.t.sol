// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CommitteeVerifier} from "../../../ccvs/CommitteeVerifier.sol";
import {BaseVerifier} from "../../../ccvs/components/BaseVerifier.sol";
import {IVerifierModule} from "../../../interfaces/IVerifierModule.sol";
import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";
import {MockVerifierModule} from "../../mocks/MockVerifierModule.sol";
import {CommitteeVerifierSetup} from "./CommitteeVerifierSetup.t.sol";

contract CommitteeVerifier_forwardToVerifier is CommitteeVerifierSetup {
  function setUp() public override {
    super.setUp();
    vm.stopPrank();
  }

  function test_forwardToVerifier() public {
    (MessageV1Codec.MessageV1 memory message, bytes32 messageId) = _generateBasicMessageV1();

    vm.prank(s_onRamp);
    bytes memory returnData = s_committeeVerifier.forwardToVerifier(message, messageId, s_sourceFeeTokens[0], 1000, "");
    assertEq(returnData, abi.encodePacked(s_committeeVerifier.versionTag()));
  }

  function test_forwardToVerifier_ReturnsVersionTagRegardlessOfPreferredCombination() public {
    bytes4 proofType = 0xAABBCCDD;
    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({
      proofType: proofType, module: IVerifierModule(address(new MockVerifierModule()))
    });
    bytes32 combination = bytes32(proofType);
    CommitteeVerifier.VerifierCombinationArgs[] memory combinationArgs =
      new CommitteeVerifier.VerifierCombinationArgs[](1);
    combinationArgs[0] = CommitteeVerifier.VerifierCombinationArgs({combination: combination, allowed: true});

    vm.startPrank(OWNER);
    s_committeeVerifier.applyVerifierModuleUpdates(args);
    s_committeeVerifier.applyVerifierCombinationUpdates(combinationArgs);
    s_committeeVerifier.setPreferredCombination(combination);
    vm.stopPrank();

    (MessageV1Codec.MessageV1 memory message, bytes32 messageId) = _generateBasicMessageV1();

    vm.prank(s_onRamp);
    bytes memory returnData = s_committeeVerifier.forwardToVerifier(message, messageId, s_sourceFeeTokens[0], 1000, "");
    // The source does not know the destination's combination; it always returns its version tag.
    assertEq(returnData, abi.encodePacked(s_committeeVerifier.versionTag()));
  }

  function test_forwardToVerifier_RevertWhen_CallerIsNotARampOnRouter() public {
    (MessageV1Codec.MessageV1 memory message, bytes32 messageId) = _generateBasicMessageV1();

    vm.prank(STRANGER);
    vm.expectRevert(abi.encodeWithSelector(BaseVerifier.CallerIsNotARampOnRouter.selector, STRANGER));
    s_committeeVerifier.forwardToVerifier(message, messageId, s_sourceFeeTokens[0], 1000, "");
  }

  function test_forwardToVerifier_RevertWhen_CursedByRMN() public {
    (MessageV1Codec.MessageV1 memory message, bytes32 messageId) = _generateBasicMessageV1();

    _setMockRMNChainCurse(message.destChainSelector, true);

    vm.expectRevert(abi.encodeWithSelector(BaseVerifier.CursedByRMN.selector, message.destChainSelector));
    s_committeeVerifier.forwardToVerifier(message, messageId, s_sourceFeeTokens[0], 1000, "");
  }
}
