package migration

import (
	addr "github.com/filecoin-project/go-address"
	"github.com/filecoin-project/go-state-types/abi"
	"github.com/filecoin-project/go-state-types/big"
	"github.com/filecoin-project/go-state-types/builtin"
	"github.com/filecoin-project/go-state-types/manifest"
	"github.com/ipfs/go-cid"
	"golang.org/x/xerrors"
)

func transferBalanceAndDeleteVerifregDataCap(actorsIn *builtin.ActorTree, inputNames map[cid.Cid]string) error {
	rootVerifierAddr, err := addr.NewIDAddress(80)
	if err != nil {
		return xerrors.Errorf("failed to create verifreg root address: %w", err)
	}
	verifierAddr, err := addr.NewIDAddress(81)
	if err != nil {
		return xerrors.Errorf("failed to create genesis verifier address: %w", err)
	}

	actorsToDelete := []struct {
		name          string
		address       addr.Address
		required      bool
		forbiddenType string
	}{
		{"Verifreg", builtin.VerifiedRegistryActorAddr, true, manifest.DatacapKey},
		{"Datacap", builtin.DatacapActorAddr, true, manifest.VerifregKey},
		{"Verifreg Root", rootVerifierAddr, false, ""},
		{"Genesis Verifier", verifierAddr, false, ""},
	}

	burntFundsActor, found, err := actorsIn.GetActorV5(builtin.BurntFundsActorAddr)
	if err != nil {
		return xerrors.Errorf("failed to get burnt funds actor from store: %w", err)
	}

	if !found {
		return xerrors.Errorf("burnt funds actor not found")
	}

	for _, entry := range actorsToDelete {
		removedActor, found, err := actorsIn.GetActorV5(entry.address)
		if err != nil {
			return xerrors.Errorf("failed to get %s actor from store: %w", entry.name, err)
		}
		if !found {
			if entry.required {
				return xerrors.Errorf("%s actor not found", entry.name)
			}
			continue
		}
		if entry.forbiddenType != "" && inputNames[removedActor.Code] == entry.forbiddenType {
			return xerrors.Errorf("unexpected %s code at %s", entry.forbiddenType, entry.address)
		}
		if err := actorsIn.Map.Delete(abi.AddrKey(entry.address)); err != nil {
			return xerrors.Errorf("failed to delete %s actor from store: %w", entry.name, err)
		}
		burntFundsActor.Balance = big.Add(burntFundsActor.Balance, removedActor.Balance)
	}

	return actorsIn.SetActorV5(builtin.BurntFundsActorAddr, burntFundsActor)
}
