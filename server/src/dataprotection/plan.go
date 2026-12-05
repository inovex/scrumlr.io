package dataprotection

import (
	"scrumlr.io/server/auditlog"
)

// PlanVersion returns the version of a plan: a hex sha256 over the boards sorted by id with their candidate ids
// sorted. Names, roles, counts and the order of the input do not change the version.
func PlanVersion(boards []SoleOwnerBoard) string {
	return ""
}

// NewBackupNotice returns the notice for the configured backup rotation in days; nil gives the general notice.
func NewBackupNotice(days *int) auditlog.BackupNotice {
	return auditlog.BackupNotice{}
}
