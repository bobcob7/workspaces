package atomicfile

// SyncDir does nothing: NTFS journals the rename, and FlushFileBuffers
// refuses a directory handle.
func SyncDir(string) error { return nil }
