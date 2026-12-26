//go:build !linux

package virt

import "os"

func freeSpace(*os.File) int64 { return 1 << 50 }
