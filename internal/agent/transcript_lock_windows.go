//go:build windows

package agent

import "os"

// lockFile is a no-op on Windows, so the seq guarantee between two handles
// does not hold there: a LockFileEx lock is mandatory there and
// would block the other handle's read of the file. Agents run on unix, so two
// handles on one transcript are not guarded on Windows.
func lockFile(*os.File) (func(), error) {
	return func() {}, nil
}
