package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/archimoebius/fishyfs/fs"
)

func main() {
	// Create fishyfs manager with base directory
	baseDir := "/var/lib/fishyfs"
	mgr := fs.NewManager(baseDir)

	// Optional: Set custom mount timeout (default is 24 hours)
	mgr.SetMountTimeout(12 * time.Hour)

	// Start cleanup goroutine for idle mounts
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.CleanupIdleMounts(ctx)

	// Example 1: Get or create mount for a user
	username := "alice"
	mountPoint, err := mgr.GetMountPoint(username)
	if err != nil {
		log.Fatalf("Failed to get mount point for %s: %v", username, err)
	}
	log.Printf("Mount point for %s: %s", username, mountPoint)

	// Example 2: Get mirror directory (for forensics/logging)
	mirrorDir, err := mgr.GetMirrorDir(username)
	if err != nil {
		log.Fatalf("Failed to get mirror dir for %s: %v", username, err)
	}
	log.Printf("Mirror directory for %s: %s", username, mirrorDir)

	// Example 3: Create mounts for multiple users
	users := []string{"bob", "charlie", "dave"}
	for _, user := range users {
		info, err := mgr.GetOrCreateMount(user)
		if err != nil {
			log.Printf("Failed to create mount for %s: %v", user, err)
			continue
		}
		log.Printf("Created mount for %s at %s", user, info.MountPoint)
	}

	// Example 4: List all active mounts
	activeMounts := mgr.GetActiveMounts()
	log.Printf("Active mounts: %d", len(activeMounts))
	for _, info := range activeMounts {
		log.Printf("  - %s: mount=%s, source=%s, mirror=%s, created=%s, last_access=%s",
			info.Username,
			info.MountPoint,
			info.SourceDir,
			info.MirrorDir,
			info.CreatedAt.Format(time.RFC3339),
			info.LastAccess.Format(time.RFC3339),
		)
	}

	// Example 5: Get detailed mount info
	if info, err := mgr.GetMountInfo("alice"); err == nil {
		log.Printf("Alice's mount info:")
		log.Printf("  Username: %s", info.Username)
		log.Printf("  MountPoint: %s", info.MountPoint)
		log.Printf("  SourceDir: %s", info.SourceDir)
		log.Printf("  MirrorDir: %s", info.MirrorDir)
		log.Printf("  CreatedAt: %s", info.CreatedAt.Format(time.RFC3339))
		log.Printf("  LastAccess: %s", info.LastAccess.Format(time.RFC3339))
	}

	// Example 6: Test writing to the mount
	testFile := fmt.Sprintf("%s/test.txt", mountPoint)
	if err := os.WriteFile(testFile, []byte("Hello, FishyFS!"), 0644); err != nil {
		log.Printf("Failed to write test file: %v", err)
	} else {
		log.Printf("Successfully wrote to %s", testFile)

		// Check that file exists in mirror
		// Mirror dir structure: baseDir/mirror/username/
		// File should be mirrored with same relative path
		mirrorFile := fmt.Sprintf("%s/test.txt", mirrorDir)
		if data, err := os.ReadFile(mirrorFile); err == nil {
			log.Printf("Mirror file content: %s", string(data))
		} else {
			log.Printf("Mirror file not found (may need to close file handle): %v", err)
		}
	}

	// Example 7: Graceful shutdown handling
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	log.Println("Manager running. Press Ctrl+C to stop.")
	log.Println("Directory structure:")
	log.Printf("  Base: %s", baseDir)
	log.Printf("  Source: %s/source/{username}/", baseDir)
	log.Printf("  Mirror: %s/mirror/{username}/", baseDir)
	log.Printf("  Mount: %s/mount/{username}/", baseDir)

	// Wait for signal
	sig := <-sigCh
	log.Printf("Received signal %s, shutting down...", sig)

	// Example 8: Unmount specific user
	if err := mgr.UnmountUser("bob"); err != nil {
		log.Printf("Failed to unmount bob: %v", err)
	} else {
		log.Println("Successfully unmounted bob")
	}

	// Example 9: Unmount all filesystems on shutdown
	cancel() // Stop cleanup goroutine
	if err := mgr.UnmountAll(); err != nil {
		log.Printf("Error unmounting all: %v", err)
	} else {
		log.Println("Successfully unmounted all filesystems")
	}

	log.Println("Shutdown complete")
}
