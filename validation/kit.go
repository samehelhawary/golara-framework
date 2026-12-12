package validation

import "github.com/samehelhawary/golara-framework/validation/internal/vkit"

// The rule packages validation/dbrule and validation/rule reach these
// helpers through validation/internal/vkit.
func init() {
	vkit.Install(vkit.Kit[*Value, PresenceQuery]{
		CountExisting: countExisting,
		CountUnique:   countUnique,
		QueryColumn:   queryColumn,
		UniqueID:      uniqueID,
		ParseTable:    parseTable,
		FormatDate:    formatDate,
	})
}
