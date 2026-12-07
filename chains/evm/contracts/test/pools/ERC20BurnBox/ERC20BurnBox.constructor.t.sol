// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ERC20BurnBox} from "../../../pools/ERC20BurnBox.sol";

import {AuthorizedCallers} from "@chainlink/contracts/src/v0.8/shared/access/AuthorizedCallers.sol";
import {Test} from "forge-std/Test.sol";

contract ERC20BurnBox_constructor is Test {
  function test_constructor() public {
    address token = makeAddr("TOKEN");
    ERC20BurnBox box = new ERC20BurnBox(token);
    assertTrue(box.isTokenSupported(token));
    assertEq(address(box.getToken()), token);
  }

  function test_constructor_RevertWhen_TokenIsZeroAddress() public {
    vm.expectRevert(AuthorizedCallers.ZeroAddressNotAllowed.selector);
    new ERC20BurnBox(address(0));
  }

  function test_typeAndVersion() public {
    ERC20BurnBox box = new ERC20BurnBox(makeAddr("TOKEN"));
    assertEq(box.typeAndVersion(), "ERC20BurnBox 2.0.0");
  }
}
