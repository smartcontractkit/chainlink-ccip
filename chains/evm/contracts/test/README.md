# Foundry Test Guidelines

We're using Foundry to test our CCIP smart contracts here. This enables us to test in Solidity. See [invariants/CONTEXT.md](../invariants/CONTEXT.md) for the protocol invariants these tests should uphold.

## Directory Structure

The test directory structure mimics the source contract file structure as closely as possible. Example:

`./offRamp/SomeOffRamp.sol` should have a test contract `./test/offRamp/SomeOffRamp.t.sol`.

## Test File Structure

Break the test file down into multiple contracts, each contract testing a specific function inside the source contract.

For Example, here's a source contract `SomeOffRamp`:

```
contract SomeOffRamp {

  constructor() {
    ... set some state
  }

  function firstFunction() public {
    ...
  }

  function theNextFunction() public {
    ...
  }

  function _anInternalFunction() internal {
    ...
  }
}
```

Our test file `SomeOffRamp.t.sol` should be structured like this:

```
contract SomeOffRamp_constructor {
  // constructor state setup tests here
}

contract SomeOffRamp_firstFunction {
  // first function tests here
}

contract SomeOffRamp_theNextFunction {
  // tests here too...
}

contract SomeOffRamp_anInternalFunction {
  // This function will require a helper contract to expose it.
}
```

## Test Structure

Inside each test contract, put success cases first and failure cases after a `// Reverts` comment.

```
contract SomeOffRamp_firstFunction {
  function test_firstFunction_ZeroValue() public {
    ...
  }

  ...

  // Reverts

  function test_firstFunction_RevertWhen_CallerIsNotOwner() public {
    // test that an ownable function reverts when not called by the owner
    ...
  }

  ...

}
```

Test function names follow the pattern `test_{functionName}_{description}` and `test_{functionName}_RevertWhen_{condition}` for revert cases. Fuzz tests use the `testFuzz_{functionName}_{description}` prefix. Revert tests describe the exact error name in the condition where possible, adding detail only when multiple tests cover the same error. Do not write tests named `testSuccess` or append `Success` to success test names; always include a description of what is being tested.

Try to cover all the code paths present in each function being tested. In most cases, this will result in many more failure tests than success tests.

If a test file requires a complicated setUp, or if it requires many helper functions (like `_generateAMessageWithNoTokensStruct()`), create a separate file to perform this setup in. Using the example above, `SomeOffRampSetup.t.sol`. Inherit this and call the setUp function in the test file.
