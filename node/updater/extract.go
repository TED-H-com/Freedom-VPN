package updater

import (
	"archive/tar"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/klauspost/compress/zstd"
)

// maxArchiveEntries is the default member cap (D-034a, D-034f).
const maxArchiveEntries = 4096

// defaultDecompressedCap bounds the extracted file bytes when MaxBytes is unset.
const defaultDecompressedCap = 512 << 20

// archiveEntryOverhead is the per-member allowance on the decompressed tar
// stream: a PAX header, the 512-byte ustar header and block padding, with margin.
const archiveEntryOverhead int64 = 8 << 10

// archiveTrailer is the two 512-byte zero blocks that end a tar, with margin.
const archiveTrailer int64 = 2 << 10

// ExtractOptions bounds a safe extract (§13.5). MaxBytes caps the sum of
// extracted regular-file bytes, which is the manifest's installed_size_bytes.
// The decompressed tar stream is bounded separately at
// MaxBytes + MaxEntries*archiveEntryOverhead + archiveTrailer, so headers and
// padding do not count against the installed size. MaxEntries caps archive
// members; zero means maxArchiveEntries. Deny lists persistent directories
// the archive must not touch.
type ExtractOptions struct {
	MaxBytes   int64
	MaxEntries int
	Deny       []string
	// DiskFull forces ENOSPC-equivalent failure before any file is written.
	// Tests use it; production leaves it false.
	DiskFull bool
}

// ExtractArchive unpacks a tar.zst into dest. The archive may contain only
// regular files and directories (D-047). Symlinks, hard links and every other
// member type are rejected. A directory entry whose cleaned path is "." is
// the archive root, the entry `tar -C dir -cf … .` writes, not an escape.
// Any other "." or ".." segment is rejected before the path is cleaned, so a
// member such as bin/sub/../fvpn-agent is not rewritten into the tree.
// It rejects absolute paths, device files and setuid/setgid/sticky modes.
// It does not follow symlinks and does not execute anything. On error the
// caller removes dest.
func ExtractArchive(r io.Reader, dest string, opt ExtractOptions) error {
	if dest == "" {
		return permanent(apierr.ValidationFailed, "extract destination")
	}
	dest = filepath.Clean(dest)
	for _, d := range opt.Deny {
		if pathsOverlap(dest, d) {
			return permanent(apierr.ValidationFailed, "extract destination overlaps persistent state")
		}
	}
	if opt.DiskFull {
		return transient(apierr.DiskSpaceLow, "extract")
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		if fsutil.IsNoSpace(err) {
			return transient(apierr.DiskSpaceLow, "extract")
		}
		return err
	}
	info, err := os.Lstat(dest)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return permanent(apierr.ValidationFailed, "extract destination is linked or not a directory")
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	dec, err := zstd.NewReader(r)
	if err != nil {
		return permanent(apierr.HashMismatch, "artifact is not zstd")
	}
	defer dec.Close()
	capBytes := opt.MaxBytes
	if capBytes <= 0 {
		capBytes = defaultDecompressedCap
	}
	maxEntries := opt.MaxEntries
	if maxEntries <= 0 {
		maxEntries = maxArchiveEntries
	}
	// File bytes are capped at capBytes. The stream cap adds header overhead
	// so an archive whose installed size equals MaxBytes still extracts.
	stream := decompressedStreamCap(capBytes, maxEntries)
	tr := tar.NewReader(io.LimitReader(dec, stream))
	var written int64
	var count int
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return permanent(apierr.ValidationFailed, "archive")
		}
		count++
		if count > maxEntries {
			return permanent(apierr.ValidationFailed, "archive entry cap")
		}
		if err := extractOne(tr, root, hdr, opt.Deny, capBytes, &written); err != nil {
			return err
		}
	}
}

func extractOne(tr *tar.Reader, root *os.Root, hdr *tar.Header, deny []string, capBytes int64, written *int64) error {
	name := hdr.Name
	if !filepath.IsLocal(name) || strings.ContainsAny(name, "\x00\\") {
		return permanent(apierr.ValidationFailed, "archive path")
	}
	// D-047 forbids even local links. Never resolve a target or accept a
	// link name smuggled in a regular file or directory header.
	if hdr.Linkname != "" {
		return permanent(apierr.ValidationFailed, "archive link target")
	}
	full, err := safeJoin(root.Name(), name)
	if err != nil {
		return err
	}
	// Only the deny list needs the full path. All member operations, including
	// cleanup, stay relative to the open directory even if a parent changes.
	rel, err := filepath.Rel(root.Name(), full)
	if err != nil || !filepath.IsLocal(rel) {
		return permanent(apierr.ValidationFailed, "archive path escapes")
	}
	for _, d := range deny {
		if pathsOverlap(full, d) {
			return permanent(apierr.ValidationFailed, "archive path touches persistent state")
		}
	}
	if hdr.Mode&^0o777 != 0 {
		return permanent(apierr.ValidationFailed, "archive mode")
	}
	switch hdr.Typeflag {
	case tar.TypeDir:
		return mkdirSafe(root, rel, 0o755)
	case tar.TypeReg:
		if rel == "." {
			return permanent(apierr.ValidationFailed, "archive path")
		}
		if hdr.Size < 0 {
			return permanent(apierr.SizeMismatch, "archive member size")
		}
		if capBytes > 0 && *written+hdr.Size > capBytes {
			return permanent(apierr.SizeMismatch, "archive expands past the manifest")
		}
		*written += hdr.Size
		return writeReg(tr, root, rel, hdr)
	default:
		// Symlinks, hard links, devices, fifos and sockets are rejected.
		// Release archives contain regular files and directories only (D-034a).
		return permanent(apierr.ValidationFailed, "archive member type")
	}
}

func writeReg(tr *tar.Reader, root *os.Root, rel string, hdr *tar.Header) error {
	if err := mkdirSafe(root, filepath.Dir(rel), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(hdr.Mode) & 0o777
	if mode == 0 {
		mode = 0o644
	}
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		if fsutil.IsNoSpace(err) {
			return transient(apierr.DiskSpaceLow, "extract")
		}
		return permanent(apierr.ValidationFailed, "archive member exists or is linked")
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = root.Remove(rel)
		}
	}()
	if _, err := io.Copy(f, io.LimitReader(tr, hdr.Size)); err != nil {
		if fsutil.IsNoSpace(err) {
			return transient(apierr.DiskSpaceLow, "extract")
		}
		return err
	}
	// Creation modes are filtered by the caller's umask. Restore the verified
	// archive mode explicitly before syncing or hashing the extracted tree.
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

func safeJoin(dest, name string) (string, error) {
	if name == "" || strings.Contains(name, "\x00") {
		return "", permanent(apierr.ValidationFailed, "archive path")
	}
	slashed := strings.ReplaceAll(name, "\\", "/")
	if path.IsAbs(slashed) || filepath.IsAbs(name) {
		return "", permanent(apierr.ValidationFailed, "absolute archive path")
	}
	// Release trees never contain "." or ".." segments. The only exception is
	// a leading "." for the archive root (`./`). Empty segments from a
	// trailing slash are ignored. path.Clean would otherwise fold
	// bin/sub/../fvpn-agent into bin/fvpn-agent.
	rooted := false
	for _, seg := range strings.Split(slashed, "/") {
		if seg == "" {
			continue
		}
		if seg == "." {
			if !rooted {
				rooted = true
				continue
			}
			return "", permanent(apierr.ValidationFailed, "archive path")
		}
		if seg == ".." {
			return "", permanent(apierr.ValidationFailed, "archive path escapes")
		}
		rooted = true
	}
	clean := path.Clean(slashed)
	// "." is the archive root (`./` from `tar -C dir -cf … .`), not an escape.
	if clean == "." {
		return dest, nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", permanent(apierr.ValidationFailed, "archive path escapes")
	}
	return filepath.Join(dest, filepath.FromSlash(clean)), nil
}

// Root prevents escapes, but release trees must also reject links that
// resolve inside the tree. Inspect each parent without following it.
func mkdirSafe(root *os.Root, dir string, mode os.FileMode) error {
	if dir == "." {
		return nil
	}
	if !filepath.IsLocal(dir) {
		return permanent(apierr.ValidationFailed, "archive directory escapes")
	}
	cur := ""
	for _, part := range strings.Split(dir, string(filepath.Separator)) {
		if part == "" || part == "." || part == ".." {
			return permanent(apierr.ValidationFailed, "archive directory")
		}
		cur = filepath.Join(cur, part)
		fi, err := root.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			if err := root.Mkdir(cur, mode); err != nil {
				if fsutil.IsNoSpace(err) {
					return transient(apierr.DiskSpaceLow, "extract")
				}
				return err
			}
			if err := root.Chmod(cur, mode); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return permanent(apierr.ValidationFailed, "archive path follows a link")
		}
	}
	return nil
}

// decompressedStreamCap is MaxBytes plus per-member header overhead plus the
// tar trailer. The +1 lets a stream that lands exactly on the allowance
// finish; a longer stream ends as an unexpected EOF and is rejected.
// Formula: fileBytes + entries*archiveEntryOverhead + archiveTrailer + 1.
func decompressedStreamCap(fileBytes int64, entries int) int64 {
	if fileBytes < 0 {
		fileBytes = 0
	}
	if entries < 0 {
		entries = 0
	}
	overhead := int64(entries) * archiveEntryOverhead
	sum := saturatingAdd(saturatingAdd(fileBytes, overhead), archiveTrailer)
	return saturatingAdd(sum, 1)
}

func saturatingAdd(a, b int64) int64 {
	if a > (1<<63-1)-b {
		return 1<<63 - 1
	}
	return a + b
}

// pathsOverlap reports whether path and root are the same directory or one
// contains the other. An empty path does not overlap anything (D-034f).
func pathsOverlap(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	path = filepath.Clean(path)
	root = filepath.Clean(root)
	if path == "." || root == "." {
		return false
	}
	sep := string(filepath.Separator)
	return path == root || strings.HasPrefix(path, root+sep) || strings.HasPrefix(root, path+sep)
}
