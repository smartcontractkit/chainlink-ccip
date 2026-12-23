// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ERC20BurnBox} from "../../../pools/ERC20BurnBox.sol";
import {ERC20LockBox} from "../../../pools/ERC20LockBox.sol";
import {CrossChainToken} from "../../../tokens/CrossChainToken.sol";
import {ERC20LockBoxSetup} from "../ERC20LockBox/ERC20LockBoxSetup.t.sol";

/// @notice Reuses ERC20LockBoxSetup and swaps in the burn mechanism. The mint/burn roles are granted to
/// the deployed box during setup.
contract ERC20BurnBoxSetup is ERC20LockBoxSetup {
  ERC20BurnBox internal s_burnBox;

  function setUp() public virtual override {
    super.setUp();
    s_burnBox = ERC20BurnBox(address(s_erc20LockBox));
  }

  function _deployLockBox(
    address token
  ) internal override returns (ERC20LockBox) {
    ERC20BurnBox box = new ERC20BurnBox(token);
    CrossChainToken(token).grantMintAndBurnRoles(address(box));
    return box;
  }
}
