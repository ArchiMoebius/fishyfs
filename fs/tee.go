package fs

import (
	"context"
	"io"
	"os"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

type TeeFileHandle struct {
	src  *os.File
	dest *os.File
}

func NewTeeFileHandle(src, dest *os.File) fs.FileHandle {
	return &TeeFileHandle{src: src, dest: dest}
}

func (t *TeeFileHandle) Read(ctx context.Context, buf []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	n, err := t.src.ReadAt(buf, off)
	if err != nil && err != io.EOF {
		return nil, syscall.EIO
	}
	return fuse.ReadResultData(buf[:n]), 0
}

func (t *TeeFileHandle) Write(ctx context.Context, buf []byte, off int64) (uint32, syscall.Errno) {
	n, err := t.src.WriteAt(buf, off)
	if err != nil {
		return 0, syscall.EIO
	}

	if t.dest != nil {
		// Append to mirror (since dest is opened with O_APPEND)
		_, _ = t.dest.Write(buf[:n])
	}

	return uint32(n), 0
}

func (t *TeeFileHandle) Flush(ctx context.Context) syscall.Errno {
	if err := t.src.Sync(); err != nil {
		return syscall.EIO
	}
	if t.dest != nil {
		if err := t.dest.Sync(); err != nil {
			return syscall.EIO
		}
	}
	return 0
}

func (t *TeeFileHandle) Release(ctx context.Context) syscall.Errno {
	if err := t.src.Close(); err != nil {
		return syscall.EIO
	}
	if t.dest != nil {
		if err := t.dest.Close(); err != nil {
			return syscall.EIO
		}
	}
	return 0
}
