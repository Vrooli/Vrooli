package wordpress

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// wordpressStateSchemaDigest pins the stored shape of this store's format. The digest is
// derived from the types, so a stored field change moves it. A deliberate change
// must bump the store's write version and re-pin.
const wordpressStateSchemaDigest = "77c7159a64f0ccded1225d5b71054d09c8af9b91ec0eb593fbdac9e637e203b6"

// StateFormat describes the WordPress content-audit and content-migration receipts. They live under the WordPress resource data tree, which the resource store owns, so this store declares the contract only.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[ContentAuditReceipt](),
		reflect.TypeFor[ContentMigrationRecord](),
		reflect.TypeFor[ContentMigrationReceipt](),
		reflect.TypeFor[ContentMigrationPlanReceipt](),
		reflect.TypeFor[ContentMetricUpdateReceipt](),
		reflect.TypeFor[ContentTermUpdateReceipt](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "wordpress-state",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			string(ContentConflict),
			string(ContentCreated),
			string(ContentDuplicate),
			string(ContentMigrationConflict),
			string(ContentMigrationCreated),
			string(ContentMigrationDuplicate),
			string(ContentMigrationUpdated),
			string(ContentUpdated),
			string(SubmissionConflict),
			string(SubmissionCreated),
			string(SubmissionDuplicate),
			databaseContainerPrefix,
			databaseVolumePrefix,
			imageReservationOwner,
			labelObjectKind,
			labelResource,
			labelSiteID,
			resourceLabelValue,
			siteContainerPrefix,
			siteVolumePrefix,
			wordpressNetworkPrefix,
		),
		ContractOnly: true,
	}, nil
}
