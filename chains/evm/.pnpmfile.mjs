// Strips unused transitive dependencies from @chainlink/contracts.
// We only consume its Solidity sources; its declared deps are never imported.
function readPackage(pkg) {
  if (pkg.name === '@chainlink/contracts') {
    pkg.dependencies = {};
  }
  return pkg;
}

export const hooks = {
  readPackage,
};
