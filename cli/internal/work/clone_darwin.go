package work

import "golang.org/x/sys/unix"

// cloneFile makes dst a copy-on-write clone of src, with its mode and times (APFS only).
func cloneFile(src, dst string) error { return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW) }
