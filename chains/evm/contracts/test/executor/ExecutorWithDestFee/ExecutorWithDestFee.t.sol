// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {Executor} from "../../../executor/Executor.sol";
import {ExecutorWithDestFee} from "../../../executor/ExecutorWithDestFee.sol";
import {FinalityCodec} from "../../../libraries/FinalityCodec.sol";
import {BaseTest} from "../../BaseTest.t.sol";

contract ExecutorWithDestFeeTest is BaseTest {
  address internal constant INITIAL_CCV = address(121212);
  address internal constant FEE_AGGREGATOR = address(999999);
  uint8 internal constant INITIAL_MAX_CCVS = 1;
  bytes4 internal s_minFinalityConfig = FinalityCodec._encodeBlockDepth(50);

  ExecutorWithDestFee internal s_executor;

  function setUp() public virtual override {
    super.setUp();

    s_executor = new ExecutorWithDestFee(
      INITIAL_MAX_CCVS,
      Executor.DynamicConfig({
        feeAggregator: FEE_AGGREGATOR, allowedFinalityConfig: s_minFinalityConfig, ccvAllowlistEnabled: true
      })
    );

    address[] memory ccvs = new address[](1);
    ccvs[0] = INITIAL_CCV;
    s_executor.applyAllowedCCVUpdates(new address[](0), ccvs, true);

    Executor.RemoteChainConfigArgs[] memory remoteChains = new Executor.RemoteChainConfigArgs[](1);
    remoteChains[0] = Executor.RemoteChainConfigArgs({
      destChainSelector: DEST_CHAIN_SELECTOR, config: Executor.RemoteChainConfig({usdCentsFee: 123, enabled: true})
    });
    s_executor.applyDestChainUpdates(new uint64[](0), remoteChains);
  }

  function test_getFee_ReturnsZeroAfterValidation() public view {
    address[] memory ccvs = new address[](1);
    ccvs[0] = INITIAL_CCV;

    uint16 fee = s_executor.getFee(DEST_CHAIN_SELECTOR, FinalityCodec.WAIT_FOR_FINALITY_FLAG, ccvs, "", address(0));
    assertEq(fee, 0);
  }

  function test_getFee_RevertWhen_InvalidDestChain() public {
    address[] memory ccvs = new address[](1);
    ccvs[0] = INITIAL_CCV;

    vm.expectRevert(abi.encodeWithSelector(Executor.InvalidDestChain.selector, DEST_CHAIN_SELECTOR + 1));
    s_executor.getFee(DEST_CHAIN_SELECTOR + 1, FinalityCodec.WAIT_FOR_FINALITY_FLAG, ccvs, "", address(0));
  }

  function test_getFee_RevertWhen_InvalidRequestedFinality() public {
    bytes4 requestedFinality = FinalityCodec._encodeBlockDepth(49);
    address[] memory ccvs = new address[](1);
    ccvs[0] = INITIAL_CCV;

    vm.expectRevert(
      abi.encodeWithSelector(FinalityCodec.InvalidRequestedFinality.selector, requestedFinality, s_minFinalityConfig)
    );
    s_executor.getFee(DEST_CHAIN_SELECTOR, requestedFinality, ccvs, "", address(0));
  }

  function test_getFee_RevertWhen_UnsupportedCCV() public {
    address unsupportedCCV = makeAddr("unsupportedCCV");
    address[] memory ccvs = new address[](1);
    ccvs[0] = unsupportedCCV;

    vm.expectRevert(abi.encodeWithSelector(Executor.InvalidCCV.selector, unsupportedCCV));
    s_executor.getFee(DEST_CHAIN_SELECTOR, FinalityCodec.WAIT_FOR_FINALITY_FLAG, ccvs, "", address(0));
  }
}
