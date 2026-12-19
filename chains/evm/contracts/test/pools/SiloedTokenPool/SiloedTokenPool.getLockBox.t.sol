// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {SiloedTokenPool} from "../../../pools/SiloedTokenPool.sol";
import {SiloedTokenPoolSetup} from "./SiloedTokenPoolSetup.t.sol";

contract SiloedTokenPool_getLockBox is SiloedTokenPoolSetup {
  function test_getLockBox() public view {
    assertEq(address(s_siloedLockReleaseTokenPool.getLockBox(DEST_CHAIN_SELECTOR)), address(s_lockBox));
    assertEq(address(s_siloedLockReleaseTokenPool.getLockBox(SILOED_CHAIN_SELECTOR)), address(s_siloLockBox));
  }

  function test_getLockBox_RevertWhen_LockBoxNotConfigured() public {
    uint64 unconfiguredChainSelector = 999;
    vm.expectRevert(abi.encodeWithSelector(SiloedTokenPool.LockBoxNotConfigured.selector, unconfiguredChainSelector));
    s_siloedLockReleaseTokenPool.getLockBox(unconfiguredChainSelector);
  }
}

