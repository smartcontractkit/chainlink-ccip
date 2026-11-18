// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {Test} from "forge-std/Test.sol";

import {CREATE2FactoryTron} from "../../CREATE2FactoryTron.sol";

contract CREATE2FactoryTronTest is Test {
  function test_computeAddressUsesTronPrefix() public {
    CREATE2FactoryTron factory = new CREATE2FactoryTron(new address[](0));
    bytes memory creationCode = hex"60006000";
    bytes32 salt = keccak256("SALT");

    address expected = address(
      uint160(uint256(keccak256(abi.encodePacked(bytes1(0x41), address(factory), salt, keccak256(creationCode)))))
    );

    assertEq(factory.computeAddress(creationCode, salt), expected);
  }
}
