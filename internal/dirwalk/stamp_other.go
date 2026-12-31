//go:build !darwin && !linux

package dirwalk

// readStamp has no reliable change time to offer here, so directories are
// always listed.
func readStamp(string) (stamp, bool) { return stamp{}, false }
