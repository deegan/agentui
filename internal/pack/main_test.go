package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloads(t *testing.T) {
	root := t.TempDir()
	targets := []string{"linux-amd64", "darwin-amd64", "darwin-arm64", "windows-amd64", "windows-arm64"}
	for _, target := range targets {
		dir := filepath.Join(root, target)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		name := "agentui"
		if strings.HasPrefix(target, "windows-") {
			name += ".exe"
		}
		for _, file := range []string{name, "unrelated.patch"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(target), 0755); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := pack(root, targets); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(root, "release")
	var checksums strings.Builder
	for _, target := range targets {
		name := "agentui-" + target
		if strings.HasPrefix(target, "windows-") {
			name += ".zip"
		} else {
			name += ".tar.gz"
		}
		content, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := unpack(t, name, content); got != target {
			t.Fatalf("wrong binary in %s: %q", name, got)
		}
		fmt.Fprintf(&checksums, "%x  %s\n", sha256.Sum256(content), name)
	}
	sums, err := os.ReadFile(filepath.Join(out, "SHA256SUMS"))
	if err != nil || string(sums) != checksums.String() {
		t.Fatalf("invalid checksums: %s %v", sums, err)
	}
}

func unpack(t *testing.T, name string, content []byte) string {
	t.Helper()
	r := bytes.NewReader(content)
	if strings.HasSuffix(name, ".zip") {
		z, err := zip.NewReader(r, r.Size())
		if err != nil {
			t.Fatal(err)
		}
		if len(z.File) != 1 || z.File[0].Name != "agentui.exe" || z.File[0].Modified.Year() < 1980 {
			t.Fatalf("unexpected contents of %s", name)
		}
		f, err := z.File[0].Open()
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	gz, err := gzip.NewReader(r)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	h, err := tr.Next()
	if err != nil || h.Name != "agentui" || h.Mode != 0755 || h.Typeflag != tar.TypeReg {
		t.Fatalf("bad executable in %s: %v %v", name, h, err)
	}
	data, err := io.ReadAll(tr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("expected just one entry in %s", name)
	}
	return string(data)
}

func TestMissingBuild(t *testing.T) {
	if err := pack(t.TempDir(), []string{"linux-amd64"}); err == nil {
		t.Fatal("packaged a missing binary")
	}
}
