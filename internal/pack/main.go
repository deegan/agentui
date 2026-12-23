// Command pack turns the binaries from make dist into single-file downloads.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("expected at least one OS-architecture target")
	}
	if err := pack("dist", os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

// Use an explicit list of targets. The build directory may also contain
// older binaries, patches, or other files that must stay out of a release.
func pack(root string, targets []string) error {
	out := filepath.Join(root, "release")
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	var sums strings.Builder
	for _, target := range targets {
		binary, ext := "agentui", ".tar.gz"
		if strings.HasPrefix(target, "windows-") {
			binary, ext = "agentui.exe", ".zip"
		}
		data, err := os.ReadFile(filepath.Join(root, target, binary))
		if err != nil {
			return err
		}
		if len(data) == 0 {
			return fmt.Errorf("empty binary for %s", target)
		}
		var buf bytes.Buffer
		if err := archive(&buf, binary, data); err != nil {
			return fmt.Errorf("pack %s: %w", target, err)
		}
		name := "agentui-" + target + ext
		if err := os.WriteFile(filepath.Join(out, name), buf.Bytes(), 0644); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(buf.Bytes()), name)
	}
	return os.WriteFile(filepath.Join(out, "SHA256SUMS"), []byte(sums.String()), 0644)
}

// Fixed headers preserve execute permissions without including the build
// machine's paths, user names or timestamps.
func archive(buf *bytes.Buffer, name string, data []byte) error {
	// ZIP timestamps start in 1980. A zero header produces an invalid date.
	stamp := time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC)
	if name == "agentui.exe" {
		z := zip.NewWriter(buf)
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: stamp})
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			return err
		}
		return z.Close()
	}
	gz := gzip.NewWriter(buf)
	t := tar.NewWriter(gz)
	if err := t.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data)), ModTime: stamp}); err != nil {
		return err
	}
	if _, err := t.Write(data); err != nil {
		return err
	}
	if err := t.Close(); err != nil {
		return err
	}
	return gz.Close()
}
