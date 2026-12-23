// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {IExecutor} from "../interfaces/IExecutor.sol";

import {FinalityCodec} from "../libraries/FinalityCodec.sol";

import {Executor} from "./Executor.sol";
import {EnumerableSet} from "@openzeppelin/contracts@5.3.0/utils/structs/EnumerableSet.sol";

/// @notice Executor variant with a zero flat source fee.
/// @dev IMPORTANT: The existing `OnRamp` still adds the destination execution gas cost to the executor receipt for any
/// executor other than `Client.NO_EXECUTION_ADDRESS`. Returning zero from `getFee` only removes the flat executor fee;
/// it does not remove the source-side gas charge. To avoid charging execution gas on source with the unmodified
/// `OnRamp`, senders must select `Client.NO_EXECUTION_ADDRESS` (and may set the receiver gas limit to zero), then let
/// the destination `ReceiverPaymaster` sponsor execution. This contract is kept as a zero-flat-fee executor conforming
/// to the existing `IExecutor` interface and validation rules.
contract ExecutorWithDestFee is Executor {
  using EnumerableSet for EnumerableSet.AddressSet;

  constructor(
    uint8 maxCCVsPerMsg,
    DynamicConfig memory dynamicConfig
  ) Executor(maxCCVsPerMsg, dynamicConfig) {}

  /// @inheritdoc IExecutor
  /// @dev Performs the same validation as `Executor.getFee` and returns zero.
  function getFee(
    uint64 destChainSelector,
    bytes4 requestedFinality,
    address[] calldata ccvs,
    bytes calldata, // extraArgs
    address // feeToken
  ) external view override returns (uint16) {
    RemoteChainConfig memory remoteChainConfig = s_remoteChainConfigs[destChainSelector];
    if (!remoteChainConfig.enabled) {
      revert InvalidDestChain(destChainSelector);
    }
    FinalityCodec._ensureRequestedFinalityAllowed(requestedFinality, s_dynamicConfig.allowedFinalityConfig);

    if (s_dynamicConfig.ccvAllowlistEnabled) {
      for (uint256 i = 0; i < ccvs.length; ++i) {
        if (!s_allowedCCVs.contains(ccvs[i])) {
          revert InvalidCCV(ccvs[i]);
        }
      }
    }

    if (ccvs.length > i_maxCCVsPerMsg) {
      revert ExceedsMaxCCVs(ccvs.length, i_maxCCVsPerMsg);
    }

    return 0;
  }
}
