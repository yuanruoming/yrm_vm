//go:build !linux

package virt

import "os"

func ownerOf(os.FileInfo) (uid, gid int, ok bool) { return 0, 0, false }

func freeSpace(*os.File) int64 { return 1 << 50 }

func mountPoints() []string { return nil }
