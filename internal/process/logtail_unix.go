//go:build unix

package process

import "syscall"

// O_NONBLOCK does not change regular-file reads, but prevents a raced FIFO
// replacement from blocking open before its descriptor type can be checked.
const logTailOpenFlags = syscall.O_NONBLOCK
