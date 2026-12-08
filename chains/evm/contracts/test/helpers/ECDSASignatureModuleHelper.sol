// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ECDSASignatureModule} from "../../ccvs/components/ECDSASignatureModule.sol";

contract ECDSASignatureModuleHelper is ECDSASignatureModule {
  constructor(
    bytes4 _versionTag
  ) ECDSASignatureModule(_versionTag) {}

  function validateSignatures(
    uint64 sourceChainSelector,
    bytes32 reportHash,
    bytes calldata signatures
  ) external view {
    _validateSignatures(sourceChainSelector, reportHash, signatures);
  }
}
