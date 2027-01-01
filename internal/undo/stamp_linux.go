//go:build linux

package undo

import (
	"io/fs"
	"syscall"
)

// stamp says, without reading a file, whether it may have changed: its size, its times and its
// inode. The change time catches a write that put the modification time back.
type stamp struct {
	Size  int64  `json:"size"`
	Mod   int64  `json:"mod"`
	Ctime int64  `json:"ctime"`
	Ino   uint64 `json:"ino"`
	Mode  uint32 `json:"mode"`
}

func stampOf(info fs.FileInfo) stamp {
	st := stamp{Size: info.Size(), Mod: info.ModTime().UnixNano(), Mode: uint32(info.Mode())}
	if sys, ok := info.Sys().(*syscall.Stat_t); ok {
		st.Ino = sys.Ino
		st.Ctime = sys.Ctim.Sec*1e9 + sys.Ctim.Nsec
	}
	return st
}
