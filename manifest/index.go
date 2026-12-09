package manifest

import (
	"context"
	"fmt"
	"regexp"

	"github.com/ipfs/go-cid"
	cbor "github.com/ipfs/go-ipld-cbor"
)

var actorTypeName = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

// Index maps actor names to code CIDs and back within one bundle.
type Index struct {
	ByName map[string]cid.Cid
	ByCode map[cid.Cid]string
}

// Index rejects duplicate names and code CIDs, which make actor lookup ambiguous.
func (d *ManifestData) Index() (*Index, error) {
	index := &Index{
		ByName: make(map[string]cid.Cid, len(d.Entries)),
		ByCode: make(map[cid.Cid]string, len(d.Entries)),
	}
	for _, entry := range d.Entries {
		if _, ok := index.ByName[entry.Name]; ok {
			return nil, fmt.Errorf("duplicate actor name %q", entry.Name)
		}
		if name, ok := index.ByCode[entry.Code]; ok {
			return nil, fmt.Errorf("duplicate code CID %s for %s and %s", entry.Code, name, entry.Name)
		}
		index.ByCode[entry.Code] = entry.Name
		index.ByName[entry.Name] = entry.Code
	}
	return index, nil
}

// LoadForStateTreeV6 reads the bundle manifest root linked by ActorTypes and
// checks the version, names, and required builtins before returning the code table.
func LoadForStateTreeV6(ctx context.Context, store cbor.IpldStore, root cid.Cid) (*Index, error) {
	var bundle Manifest
	if err := store.Get(ctx, root, &bundle); err != nil {
		return nil, fmt.Errorf("reading manifest %s: %w", root, err)
	}
	if bundle.Version != 1 {
		return nil, fmt.Errorf("unknown manifest version %d in %s", bundle.Version, root)
	}
	var data ManifestData
	if err := store.Get(ctx, bundle.Data, &data); err != nil {
		return nil, fmt.Errorf("reading manifest data %s: %w", bundle.Data, err)
	}
	index, err := data.Index()
	if err != nil {
		return nil, fmt.Errorf("manifest %s: %w", root, err)
	}
	for _, entry := range data.Entries {
		if !actorTypeName.MatchString(entry.Name) {
			return nil, fmt.Errorf("invalid actor name %q in manifest %s", entry.Name, root)
		}
	}
	// FIP-0123 requires these six FVM builtins in every V6 manifest.
	// https://github.com/filecoin-project/FIPs/blob/master/FIPS/fip-0123.md#actortypes
	for _, name := range []string{SystemKey, InitKey, AccountKey, PlaceholderKey, EamKey, EthAccountKey} {
		if _, ok := index.ByName[name]; !ok {
			return nil, fmt.Errorf("required actor %s missing from manifest %s", name, root)
		}
	}
	return index, nil
}
