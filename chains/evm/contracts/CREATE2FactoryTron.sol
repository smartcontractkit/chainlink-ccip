// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CREATE2Factory} from "./CREATE2Factory.sol";

/// @notice CREATE2Factory variant for TVM, where CREATE2 uses the 0x41 address prefix.
contract CREATE2FactoryTron is CREATE2Factory {
  constructor(
    address[] memory allowList
  ) CREATE2Factory(allowList) {}

  function computeAddress(
    bytes memory creationCode,
    bytes32 salt
  ) external view override returns (address) {
    return
      address(uint160(uint256(keccak256(abi.encodePacked(bytes1(0x41), address(this), salt, keccak256(creationCode))))));
  }
}
