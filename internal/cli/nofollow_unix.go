//go:build !windows

package cli

import "syscall"

// noFollow makes open fail, instead of following it, when the last element
// of the path is a symlink.
const noFollow = syscall.O_NOFOLLOW
