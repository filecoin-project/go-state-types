package migration

import (
	"context"

	"github.com/filecoin-project/go-address"
	"github.com/filecoin-project/go-state-types/builtin"
	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
	"golang.org/x/xerrors"
)

type migrationJob struct {
	address.Address
	// This assumes ActorV5, which is relatively stable.
	builtin.ActorV5
	ActorMigration
	cache MigrationCache
}

type migrationJobResult struct {
	address.Address
	inputCode cid.Cid
	builtin.ActorV5
}

func (job *migrationJob) run(ctx context.Context, store cbor.IpldStore) (*migrationJobResult, error) {
	result, err := job.MigrateState(ctx, store, ActorMigrationInput{
		Address: job.Address,
		Head:    job.Head,
		Cache:   job.cache,
	})
	if err != nil {
		return nil, xerrors.Errorf("state migration failed for actor code %s, addr %s: %w",
			job.Code, job.Address, err)
	}

	// Set up new actor record with the migrated state.
	return &migrationJobResult{
		Address:   job.Address,
		inputCode: job.Code,
		ActorV5: builtin.ActorV5{
			Code:             result.NewCodeCID,
			Head:             result.NewHead,
			CallSeqNum:       job.CallSeqNum,       // Unchanged
			Balance:          job.Balance,          // Unchanged
			DelegatedAddress: job.DelegatedAddress, // Unchanged
		},
	}, nil
}
