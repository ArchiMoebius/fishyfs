package fs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

// Manager handles FUSE filesystem mounts per user
type Manager struct {
	baseDir      string
	mounts       map[string]*MountInfo
	mu           sync.RWMutex
	mountTimeout time.Duration
}

// MountInfo contains information about a mounted filesystem
type MountInfo struct {
	Username   string
	SourceDir  string
	MirrorDir  string
	MountPoint string
	Server     *fuse.Server
	CreatedAt  time.Time
	LastAccess time.Time
}

// NewManager creates a new fishyfs manager
func NewManager(baseDir string) *Manager {
	return &Manager{
		baseDir:      baseDir,
		mounts:       make(map[string]*MountInfo),
		mountTimeout: 24 * time.Hour, // Default timeout
	}
}

// SetMountTimeout sets the timeout for idle mounts
func (m *Manager) SetMountTimeout(timeout time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mountTimeout = timeout
}

// GetOrCreateMount gets an existing mount or creates a new one for the user
func (m *Manager) GetOrCreateMount(username string) (*MountInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Check if mount already exists
	if info, exists := m.mounts[username]; exists {
		info.LastAccess = time.Now()
		return info, nil
	}

	// Create directories
	sourceDir := filepath.Join(m.baseDir, "source", username)
	mirrorDir := filepath.Join(m.baseDir, "mirror", username)
	mountPoint := filepath.Join(m.baseDir, "mount", username)

	for _, dir := range []string{sourceDir, mirrorDir, mountPoint} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	// Create the filesystem
	rootNode := &DirNode{
		FS: &SimpleFS{
			RootPath: sourceDir,
			HostPath: mirrorDir,
			Logger:   NewLogger(),
		},
		Path: sourceDir,
	}

	// Mount options
	opts := &fs.Options{
		MountOptions: fuse.MountOptions{
			AllowOther: true,
			FsName:     fmt.Sprintf("fishyfs-%s", username),
			Debug:      false,
		},
	}

	// Mount the filesystem
	server, err := fs.Mount(mountPoint, rootNode, opts)
	if err != nil {
		return nil, fmt.Errorf("mount failed: %w", err)
	}

	// Create mount info
	info := &MountInfo{
		Username:   username,
		SourceDir:  sourceDir,
		MirrorDir:  mirrorDir,
		MountPoint: mountPoint,
		Server:     server,
		CreatedAt:  time.Now(),
		LastAccess: time.Now(),
	}

	m.mounts[username] = info

	// Start a goroutine to handle unmounting
	go func() {
		server.Wait()
		m.mu.Lock()
		delete(m.mounts, username)
		m.mu.Unlock()
	}()

	return info, nil
}

// GetMountPoint returns the mount point for a user (creates mount if needed)
func (m *Manager) GetMountPoint(username string) (string, error) {
	info, err := m.GetOrCreateMount(username)
	if err != nil {
		return "", err
	}
	return info.MountPoint, nil
}

// GetMirrorDir returns the mirror directory for a user
func (m *Manager) GetMirrorDir(username string) (string, error) {
	info, err := m.GetOrCreateMount(username)
	if err != nil {
		return "", err
	}
	return info.MirrorDir, nil
}

// UnmountUser unmounts the filesystem for a specific user
func (m *Manager) UnmountUser(username string) error {
	m.mu.Lock()
	info, exists := m.mounts[username]
	if !exists {
		m.mu.Unlock()
		return fmt.Errorf("no mount found for user %s", username)
	}
	delete(m.mounts, username)
	m.mu.Unlock()

	if err := info.Server.Unmount(); err != nil {
		return fmt.Errorf("unmount failed: %w", err)
	}

	return nil
}

// UnmountAll unmounts all filesystems
func (m *Manager) UnmountAll() error {
	m.mu.Lock()
	mounts := make([]*MountInfo, 0, len(m.mounts))
	for _, info := range m.mounts {
		mounts = append(mounts, info)
	}
	m.mounts = make(map[string]*MountInfo)
	m.mu.Unlock()

	var lastErr error
	for _, info := range mounts {
		if err := info.Server.Unmount(); err != nil {
			lastErr = err
		}
	}

	return lastErr
}

// CleanupIdleMounts removes mounts that haven't been accessed recently
func (m *Manager) CleanupIdleMounts(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			now := time.Now()
			toRemove := make([]string, 0)

			for username, info := range m.mounts {
				if now.Sub(info.LastAccess) > m.mountTimeout {
					toRemove = append(toRemove, username)
				}
			}

			for _, username := range toRemove {
				if info, exists := m.mounts[username]; exists {
					delete(m.mounts, username)
					go info.Server.Unmount()
				}
			}
			m.mu.Unlock()
		}
	}
}

// GetActiveMounts returns a list of currently active mounts
func (m *Manager) GetActiveMounts() []MountInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]MountInfo, 0, len(m.mounts))
	for _, info := range m.mounts {
		result = append(result, *info)
	}
	return result
}

// GetMountInfo returns mount information for a specific user
func (m *Manager) GetMountInfo(username string) (*MountInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	info, exists := m.mounts[username]
	if !exists {
		return nil, fmt.Errorf("no mount found for user %s", username)
	}

	// Update last access
	info.LastAccess = time.Now()
	return info, nil
}
