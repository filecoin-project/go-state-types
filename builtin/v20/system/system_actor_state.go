package system

import "github.com/filecoin-project/go-state-types/builtin/v20/util/adt"

type State struct{}

func ConstructState(_ adt.Store) (*State, error) {
	return &State{}, nil
}
