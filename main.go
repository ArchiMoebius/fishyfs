package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	myfs "github.com/archimoebius/fishyfs/fs"
	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

func main() {
	var (
		rootPath   string
		mirrorPath string
		mountPath  string
	)

	flag.StringVar(&rootPath, "root", "/tmp/honeypot", "Underlying honeypot filesystem root")
	flag.StringVar(&mirrorPath, "mirror", "/tmp/mirror", "Write-only host mirror path")
	flag.StringVar(&mountPath, "mount", "/mnt/fishyfs", "FUSE mount point")
	flag.Parse()

	log.Printf("Starting fishyfs")
	log.Printf("  root   = %s", rootPath)
	log.Printf("  mirror = %s", mirrorPath)
	log.Printf("  mount  = %s", mountPath)

	// Ensure paths exist
	for _, p := range []string{rootPath, mirrorPath, mountPath} {
		if err := os.MkdirAll(p, 0755); err != nil {
			log.Fatalf("Failed to create %s: %v", p, err)
		}
	}

	// Create the root DirNode directly
	rootNode := &myfs.DirNode{
		FS: &myfs.SimpleFS{
			RootPath: rootPath,
			HostPath: mirrorPath,
			Logger:   myfs.NewLogger(),
		},
		Path: rootPath,
	}

	// Mount options
	opts := &fs.Options{
		MountOptions: fuse.MountOptions{
			AllowOther: true,
			FsName:     "fishyfs",
			Debug:      false,
			Options:    []string{"rw"},
		},
	}

	// Mount the filesystem
	server, err := fs.Mount(mountPath, rootNode, opts)
	if err != nil {
		log.Fatalf("Mount failed: %v", err)
	}

	// Handle Ctrl+C / SIGTERM
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("Received signal %s, unmounting %s", sig, mountPath)
		server.Unmount()
	}()

	log.Printf("Mounted fishyfs at %s", mountPath)
	server.Wait()
	log.Println("Filesystem unmounted, exiting")
}
