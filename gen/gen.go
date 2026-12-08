package main

import (
	"github.com/filecoin-project/go-state-types/builtin"
	gen "github.com/whyrusleeping/cbor-gen"

	"github.com/filecoin-project/go-state-types/abi"
)

func main() {
	// Common types
	if err := gen.WriteTupleEncodersToFile("./abi/cbor_gen.go", "abi",
		abi.PieceInfo{},
		abi.SectorID{},
		abi.AddrPairKey{},
		abi.DealIDList{},
	); err != nil {
		panic(err)
	}
	// The only text field in the actor records is the FIP-0123 type name.
	actorGen := gen.Gen{MaxStringLength: 16}
	if err := actorGen.WriteTupleEncodersToFile("./builtin/cbor_gen.go", "builtin",
		builtin.ActorV4{},
		builtin.ActorV5{},
		builtin.ActorV6{},
		builtin.ActorTypes{},
	); err != nil {
		panic(err)
	}
}
