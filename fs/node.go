package fs

import (
	"context"
	"os"
	"path/filepath"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

// SimpleFS holds filesystem configuration
type SimpleFS struct {
	RootPath string
	HostPath string
	Logger   *Logger
}

// DirNode represents a directory
type DirNode struct {
	fs.Inode
	FS   *SimpleFS
	Path string
}

// Ensure DirNode implements necessary interfaces
var _ = (fs.NodeLookuper)((*DirNode)(nil))
var _ = (fs.NodeReaddirer)((*DirNode)(nil))
var _ = (fs.NodeGetattrer)((*DirNode)(nil))
var _ = (fs.NodeMkdirer)((*DirNode)(nil))
var _ = (fs.NodeRmdirer)((*DirNode)(nil))
var _ = (fs.NodeUnlinker)((*DirNode)(nil))
var _ = (fs.NodeRenamer)((*DirNode)(nil))
var _ = (fs.NodeCreater)((*DirNode)(nil))

func (d *DirNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	fullPath := filepath.Join(d.Path, name)

	st := syscall.Stat_t{}
	err := syscall.Lstat(fullPath, &st)
	if err != nil {
		return nil, fs.ToErrno(err)
	}

	out.Attr.FromStat(&st)

	var child fs.InodeEmbedder
	if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		child = &DirNode{FS: d.FS, Path: fullPath}
	} else {
		rel, _ := filepath.Rel(d.FS.RootPath, fullPath)
		child = &FileNode{
			FS:         d.FS,
			Path:       fullPath,
			MirrorPath: filepath.Join(d.FS.HostPath, rel),
		}
	}

	return d.NewInode(ctx, child, fs.StableAttr{
		Mode: st.Mode,
		Ino:  st.Ino,
	}), 0
}

func (d *DirNode) Readdir(ctx context.Context) (fs.DirStream, syscall.Errno) {
	f, err := os.Open(d.Path)
	if err != nil {
		return nil, fs.ToErrno(err)
	}
	defer f.Close()

	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, fs.ToErrno(err)
	}

	entries := make([]fuse.DirEntry, len(names))
	for i, name := range names {
		entries[i] = fuse.DirEntry{Name: name}
	}

	return fs.NewListDirStream(entries), 0
}

func (d *DirNode) Getattr(ctx context.Context, fh fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	st := syscall.Stat_t{}
	err := syscall.Lstat(d.Path, &st)
	if err != nil {
		return fs.ToErrno(err)
	}
	out.Attr.FromStat(&st)
	return 0
}

func (d *DirNode) Mkdir(ctx context.Context, name string, mode uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	fullPath := filepath.Join(d.Path, name)
	rel, _ := filepath.Rel(d.FS.RootPath, fullPath)
	mirrorPath := filepath.Join(d.FS.HostPath, rel)

	if err := os.Mkdir(fullPath, os.FileMode(mode)); err != nil {
		return nil, fs.ToErrno(err)
	}

	if err := os.MkdirAll(filepath.Dir(mirrorPath), 0755); err == nil {
		os.Mkdir(mirrorPath, os.FileMode(mode))
	}

	st := syscall.Stat_t{}
	if err := syscall.Lstat(fullPath, &st); err != nil {
		return nil, fs.ToErrno(err)
	}

	out.Attr.FromStat(&st)

	child := &DirNode{FS: d.FS, Path: fullPath}
	inode := d.NewInode(ctx, child, fs.StableAttr{
		Mode: st.Mode,
		Ino:  st.Ino,
	})

	if d.FS.Logger != nil {
		d.FS.Logger.Log(ctx, "mkdir", fullPath, mode)
	}

	return inode, 0
}

func (d *DirNode) Rmdir(ctx context.Context, name string) syscall.Errno {
	fullPath := filepath.Join(d.Path, name)
	if err := syscall.Rmdir(fullPath); err != nil {
		return fs.ToErrno(err)
	}

	if d.FS.Logger != nil {
		d.FS.Logger.Log(ctx, "rmdir", fullPath, nil)
	}

	return 0
}

func (d *DirNode) Unlink(ctx context.Context, name string) syscall.Errno {
	fullPath := filepath.Join(d.Path, name)
	if err := syscall.Unlink(fullPath); err != nil {
		return fs.ToErrno(err)
	}

	if d.FS.Logger != nil {
		d.FS.Logger.Log(ctx, "unlink", fullPath, nil)
	}

	return 0
}

func (d *DirNode) Rename(ctx context.Context, oldName string, newParent fs.InodeEmbedder, newName string, flags uint32) syscall.Errno {
	oldPath := filepath.Join(d.Path, oldName)

	newDir, ok := newParent.(*DirNode)
	if !ok {
		return syscall.EINVAL
	}

	newPath := filepath.Join(newDir.Path, newName)

	if err := os.Rename(oldPath, newPath); err != nil {
		return fs.ToErrno(err)
	}

	if d.FS.Logger != nil {
		d.FS.Logger.Log(ctx, "rename", oldPath, map[string]any{"to": newPath})
	}

	return 0
}

func (d *DirNode) Create(ctx context.Context, name string, flags uint32, mode uint32, out *fuse.EntryOut) (*fs.Inode, fs.FileHandle, uint32, syscall.Errno) {
	fullPath := filepath.Join(d.Path, name)
	rel, _ := filepath.Rel(d.FS.RootPath, fullPath)
	mirrorPath := filepath.Join(d.FS.HostPath, rel)

	if d.FS.Logger != nil {
		d.FS.Logger.Log(ctx, "create", fullPath, map[string]any{"flags": flags, "mode": mode})
	}

	// Ensure parent directories exist
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
		return nil, nil, 0, fs.ToErrno(err)
	}
	if err := os.MkdirAll(filepath.Dir(mirrorPath), 0755); err != nil {
		return nil, nil, 0, fs.ToErrno(err)
	}

	// Map FUSE flags to OS flags
	osFlags := mapFUSEFlagsToOS(flags) | syscall.O_CREAT

	// Create the file
	fd, err := syscall.Open(fullPath, osFlags, mode)
	if err != nil {
		return nil, nil, 0, fs.ToErrno(err)
	}
	file := os.NewFile(uintptr(fd), fullPath)

	// Create mirror file
	mfd, err := syscall.Open(mirrorPath, syscall.O_CREAT|syscall.O_WRONLY|syscall.O_APPEND, mode)
	var mirror *os.File
	if err == nil {
		mirror = os.NewFile(uintptr(mfd), mirrorPath)
	}

	// Get file stats
	st := syscall.Stat_t{}
	if err := syscall.Fstat(fd, &st); err != nil {
		file.Close()
		if mirror != nil {
			mirror.Close()
		}
		return nil, nil, 0, fs.ToErrno(err)
	}

	out.Attr.FromStat(&st)

	// Create file node
	child := &FileNode{
		FS:         d.FS,
		Path:       fullPath,
		MirrorPath: mirrorPath,
	}

	inode := d.NewInode(ctx, child, fs.StableAttr{
		Mode: st.Mode,
		Ino:  st.Ino,
	})

	// Return file handle
	var fh fs.FileHandle
	if mirror != nil {
		fh = NewTeeFileHandle(file, mirror)
	} else {
		fh = fs.NewLoopbackFile(fd)
	}

	return inode, fh, 0, 0
}

// FileNode represents a file
type FileNode struct {
	fs.Inode
	FS         *SimpleFS
	Path       string
	MirrorPath string
}

var _ = (fs.NodeOpener)((*FileNode)(nil))
var _ = (fs.NodeGetattrer)((*FileNode)(nil))
var _ = (fs.NodeSetattrer)((*FileNode)(nil))

func (f *FileNode) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	osFlags := mapFUSEFlagsToOS(flags)

	fd, err := syscall.Open(f.Path, osFlags, 0)
	if err != nil {
		return nil, 0, fs.ToErrno(err)
	}

	file := os.NewFile(uintptr(fd), f.Path)

	// If writing, open mirror too
	if osFlags&(syscall.O_WRONLY|syscall.O_RDWR) != 0 {
		mfd, err := syscall.Open(f.MirrorPath, syscall.O_CREAT|syscall.O_WRONLY|syscall.O_APPEND, 0644)
		if err == nil {
			mirror := os.NewFile(uintptr(mfd), f.MirrorPath)
			return NewTeeFileHandle(file, mirror), 0, 0
		}
	}

	return fs.NewLoopbackFile(fd), 0, 0
}

func (f *FileNode) Getattr(ctx context.Context, fh fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	st := syscall.Stat_t{}
	err := syscall.Lstat(f.Path, &st)
	if err != nil {
		return fs.ToErrno(err)
	}
	out.Attr.FromStat(&st)
	return 0
}

func (f *FileNode) Setattr(ctx context.Context, fh fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	// Handle size changes
	if sz, ok := in.GetSize(); ok {
		if err := syscall.Truncate(f.Path, int64(sz)); err != nil {
			return fs.ToErrno(err)
		}
	}

	// Handle mode changes
	if perms, ok := in.GetMode(); ok {
		if err := syscall.Chmod(f.Path, perms); err != nil {
			return fs.ToErrno(err)
		}
	}

	// Handle time changes
	if mtime, ok := in.GetMTime(); ok {
		atime := mtime
		if a, ok := in.GetATime(); ok {
			atime = a
		}
		ts := []syscall.Timespec{
			{Sec: int64(atime.Unix()), Nsec: int64(atime.Nanosecond())},
			{Sec: int64(mtime.Unix()), Nsec: int64(mtime.Nanosecond())},
		}
		if err := syscall.UtimesNano(f.Path, ts); err != nil {
			return fs.ToErrno(err)
		}
	}

	return f.Getattr(ctx, fh, out)
}

// mapFUSEFlagsToOS converts FUSE flags to OS flags
func mapFUSEFlagsToOS(flags uint32) int {
	osFlags := int(flags & syscall.O_ACCMODE)

	if flags&syscall.O_APPEND != 0 {
		osFlags |= syscall.O_APPEND
	}
	if flags&syscall.O_CREAT != 0 {
		osFlags |= syscall.O_CREAT
	}
	if flags&syscall.O_TRUNC != 0 {
		osFlags |= syscall.O_TRUNC
	}
	if flags&syscall.O_EXCL != 0 {
		osFlags |= syscall.O_EXCL
	}
	if flags&syscall.O_SYNC != 0 {
		osFlags |= syscall.O_SYNC
	}

	return osFlags
}
