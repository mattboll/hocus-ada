//go:build !linux

package undo

import "io/fs"

// stamp says, without reading a file, whether it may have changed: its size, its modification
// time and its mode.
type stamp struct {
	Size  int64  `json:"size"`
	Mod   int64  `json:"mod"`
	Ctime int64  `json:"ctime"`
	Ino   uint64 `json:"ino"`
	Mode  uint32 `json:"mode"`
}

func stampOf(info fs.FileInfo) stamp {
	return stamp{Size: info.Size(), Mod: info.ModTime().UnixNano(), Mode: uint32(info.Mode())}
}
