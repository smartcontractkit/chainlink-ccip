// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ECDSASignatureModule} from "../../../../ccvs/components/ECDSASignatureModule.sol";
import {ECDSASignatureModuleHelper} from "../../../helpers/ECDSASignatureModuleHelper.sol";
import {SignatureValidatorSetup} from "./SignatureValidatorSetup.t.sol";

contract ECDSASignatureModule_constructor is SignatureValidatorSetup {
  function test_constructor_ForkedChainDetection() public {
    ECDSASignatureModuleHelper verifier = new ECDSASignatureModuleHelper(VERSION_TAG);

    address[] memory testSigners = new address[](1);
    testSigners[0] = vm.addr(PRIVATE_KEY_0);
    ECDSASignatureModule.SignatureConfig[] memory updates = _createUpdate(SOURCE_CHAIN_SELECTOR, testSigners, 1);
    verifier.applySignatureConfigs(new uint64[](0), updates);

    uint256 expectedChainId = uint128(block.chainid);
    uint256 newChainId = expectedChainId + 100000;

    // Simulate chain fork by changing chain ID.
    vm.chainId(newChainId);

    bytes32 testHash = keccak256("test");
    (bytes32 r, bytes32 s) = _signWithV27(PRIVATE_KEY_0, testHash);
    bytes memory signature = abi.encodePacked(r, s);

    vm.expectRevert(abi.encodeWithSelector(ECDSASignatureModule.ForkedChain.selector, expectedChainId, newChainId));
    verifier.validateSignatures(SOURCE_CHAIN_SELECTOR, testHash, signature);
  }
}
