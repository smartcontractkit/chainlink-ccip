package adapters

import (
	"fmt"

	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
)

func resolveRouterRef(ds datastore.DataStore, selector uint64) (datastore.AddressRef, error) {
	refs := ds.Addresses().Filter(
		datastore.AddressRefByChainSelector(selector),
		datastore.AddressRefByType(datastore.ContractType(utils.Router)),
	)
	if len(refs) == 0 {
		return datastore.AddressRef{}, fmt.Errorf("no Router ref for chain selector %d", selector)
	}

	// A Router upgrade keeps the program ID, so versions cannot disambiguate different programs.
	for _, ref := range refs[1:] {
		if ref.Address != refs[0].Address {
			return datastore.AddressRef{}, fmt.Errorf("ambiguous Router refs for chain selector %d: distinct program IDs %s and %s", selector, refs[0].Address, ref.Address)
		}
	}

	return datastore_utils.FindLatestVersionRef(refs)
}
