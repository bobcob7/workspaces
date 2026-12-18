//go:build windows

package cli

// noFollow is 0 on Windows, which has no O_NOFOLLOW; openNoFollow's Lstat
// check is the guard there.
const noFollow = 0
