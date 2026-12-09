package init

import (
	"github.com/ipfs/go-cid"
	cbg "github.com/whyrusleeping/cbor-gen"

	addr "github.com/filecoin-project/go-address"
	"github.com/filecoin-project/go-state-types/abi"
	"github.com/filecoin-project/go-state-types/builtin"
	"github.com/filecoin-project/go-state-types/builtin/v20/util/adt"
	"github.com/filecoin-project/go-state-types/manifest"
)

type StateSummary struct {
	AddrIDs map[addr.Address]abi.ActorID
	NextID  abi.ActorID
}

// CheckStateInvariants checks Init's address map against the supplied actor tree.
func CheckStateInvariants(st *State, tree *builtin.ActorTree, actorCodes map[string]cid.Cid) (*StateSummary, *builtin.MessageAccumulator) {
	acc := &builtin.MessageAccumulator{}
	store := tree.Store

	acc.Require(len(st.NetworkName) > 0, "network name is empty")
	acc.Require(st.NextID >= builtin.FirstNonSingletonActorId, "next id %d is too low", st.NextID)

	initSummary := &StateSummary{
		AddrIDs: nil,
		NextID:  st.NextID,
	}

	lut, err := adt.AsMap(store, st.AddressMap, builtin.DefaultHamtBitwidth)
	if err != nil {
		acc.Addf("error loading address map: %v", err)
		// Stop here, it's hard to make other useful checks.
		return initSummary, acc
	}

	initSummary.AddrIDs = map[addr.Address]abi.ActorID{}
	reverse := map[abi.ActorID]addr.Address{}
	var value cbg.CborInt
	err = lut.ForEach(&value, func(key string) error {
		actorId := abi.ActorID(value)
		keyAddr, err := addr.NewFromBytes([]byte(key))
		if err != nil {
			return err
		}

		acc.Require(keyAddr.Protocol() != addr.ID, "key %v is an ID address", keyAddr)
		acc.Require(keyAddr.Protocol() <= addr.Delegated, "unknown address protocol for key %v", keyAddr)
		acc.Require(actorId >= builtin.FirstNonSingletonActorId, "unexpected singleton ID value %v", actorId)

		foundAddr, found := reverse[actorId]
		isPair := (keyAddr.Protocol() == addr.Actor && foundAddr.Protocol() == addr.Delegated) ||
			(keyAddr.Protocol() == addr.Delegated && foundAddr.Protocol() == addr.Actor)
		dup := found && !isPair
		acc.Require(!dup, "duplicate mapping to ID %v: %v, %v", actorId, keyAddr, foundAddr)
		reverse[actorId] = keyAddr

		initSummary.AddrIDs[keyAddr] = actorId

		idaddr, err := addr.NewIDAddress(uint64(actorId))
		acc.RequireNoError(err, "unable to convert actorId %v to id address", actorId)
		actor, found, err := tree.GetActorV6(idaddr)
		acc.RequireNoError(err, "unable to retrieve actor with idaddr %v", idaddr)
		// Init keeps the address-to-ID mapping after self-destruct. The Fil+ migration preserves it too.
		if err != nil || !found {
			return nil
		}
		_, knownType := actorCodes[actor.Type]
		acc.Require(knownType, "actor type %q at %v is missing from the state manifest", actor.Type, idaddr)
		canHaveDelegatedAddress := actor.Type == manifest.EthAccountKey || actor.Type == manifest.EvmKey || actor.Type == manifest.PlaceholderKey
		if keyAddr.Protocol() == addr.Delegated {
			acc.Require(canHaveDelegatedAddress, "actor %v not supposed to have a delegated address", idaddr)
		}
		if canHaveDelegatedAddress && keyAddr.Protocol() != addr.Actor {
			acc.Require(actor.DelegatedAddress != nil && *actor.DelegatedAddress == keyAddr,
				"address field in actor state differs from addr available in init actor map: actor=%v, init=%v", actor.DelegatedAddress, keyAddr)
		}

		return nil
	})
	acc.RequireNoError(err, "error iterating address map")
	return initSummary, acc
}
