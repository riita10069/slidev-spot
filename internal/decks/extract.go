package decks

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

// The limits of one dist archive. They are variables so tests can lower
// them.
var (
	// maxDistBytes caps the unpacked size of all the files together.
	maxDistBytes int64 = 200_000_000
	// maxDistEntries caps the files and directories created, the parents
	// of a deep path included, so a small archive cannot fill the disk's
	// inodes.
	maxDistEntries = 50_000
)

// Extract unpacks the gzip-compressed tar from r into dir, which it creates
// and which must not exist yet. It takes plain files and directories only,
// copies the bytes unchanged, and needs index.html at the root. A leading
// "./" is dropped and the "." entry is skipped, so `tar -czf - -C dist .`
// gives a usable archive.
//
// It refuses, with ErrInvalidArchive, data that is not a gzip tar, absolute
// paths, ".." segments, backslashes, NUL bytes, names over 255 bytes, paths
// over 4096 bytes, links and every other entry
// type, and a path that comes twice; with ErrMissingIndex an archive without
// index.html; and with ErrTooLarge more than 200,000,000 unpacked bytes or
// more than 50,000 files and directories, the parents of a deep path
// included.
// Errors from r are wrapped in ErrInvalidArchive and stay reachable with
// errors.As. On an error dir may hold part of the files; the caller
// removes it.
func Extract(r io.Reader, dir string) error {
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	// The paths are checked below; os.Root keeps every write inside dir
	// even so.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	zr, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidArchive, err)
	}
	tr := tar.NewReader(zr)
	seen := map[string]byte{} // listed path -> type flag
	made := map[string]bool{} // directories created, listed or not
	var total int64
	count := 0 // files and directories created
	add := func() error {
		if count == maxDistEntries {
			return fmt.Errorf("%w: more than %d files and directories", ErrTooLarge, maxDistEntries)
		}
		count++
		return nil
	}
	// mkdirs creates dir with its parents, counting each new one.
	mkdirs := func(dir string) error {
		var missing []string
		for d := dir; d != "." && !made[d]; d = path.Dir(d) {
			missing = append(missing, d)
		}
		if len(missing) == 0 {
			return nil
		}
		for _, d := range missing {
			if err := add(); err != nil {
				return err
			}
			made[d] = true
		}
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidArchive, err)
		}
		return nil
	}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidArchive, err)
		}
		name, ok := entryPath(h.Name)
		if !ok {
			return fmt.Errorf("%w: unsafe path %q", ErrInvalidArchive, h.Name)
		}
		if name == "" {
			if h.Typeflag == tar.TypeDir {
				continue // the "." entry
			}
			return fmt.Errorf("%w: unsafe path %q", ErrInvalidArchive, h.Name)
		}
		if _, dup := seen[name]; dup {
			return fmt.Errorf("%w: %q comes twice", ErrInvalidArchive, name)
		}
		seen[name] = h.Typeflag

		switch h.Typeflag {
		case tar.TypeDir:
			if err := mkdirs(name); err != nil {
				return err
			}
		case tar.TypeReg:
			if h.Size > maxDistBytes-total {
				return fmt.Errorf("%w: more than %d bytes unpacked", ErrTooLarge, maxDistBytes)
			}
			total += h.Size
			if err := mkdirs(path.Dir(name)); err != nil {
				return err
			}
			if err := add(); err != nil {
				return err
			}
			if err := writeFile(root, name, tr); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: %q is not a file or a directory", ErrInvalidArchive, name)
		}
	}
	if seen["index.html"] != tar.TypeReg {
		return ErrMissingIndex
	}
	return nil
}

// Common filesystem limits on a name and a path; a longer name is refused
// as the archive's fault rather than failing on the disk.
const (
	maxSegmentBytes = 255
	maxPathBytes    = 4096
)

// entryPath returns the archive path name as a relative slash path without
// a leading "./" or a trailing "/", "" for the root itself, or false when it
// is not a clean, safe relative path.
func entryPath(name string) (string, bool) {
	if strings.ContainsAny(name, "\\\x00") {
		return "", false
	}
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	if strings.HasPrefix(name, "/") {
		return "", false // "/a", and ".//a" after the "./" goes
	}
	name = strings.TrimSuffix(name, "/")
	if name == "" || name == "." {
		return "", true
	}
	if path.Clean(name) != name {
		return "", false // "a//b", "a/./b", "a/../b" and the like
	}
	if len(name) > maxPathBytes {
		return "", false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." || len(seg) > maxSegmentBytes {
			return "", false
		}
	}
	return name, true
}

// writeFile creates the new file name inside root, whose directory exists,
// and copies the entry's bytes into it.
func writeFile(root *os.Root, name string, r io.Reader) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		// A directory an earlier entry implied has this name.
		return fmt.Errorf("%w: %w", ErrInvalidArchive, err)
	}
	if err != nil {
		return err
	}
	src := &sourceReader{r: r}
	if _, err := io.Copy(f, src); err != nil {
		f.Close()
		if src.err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidArchive, src.err)
		}
		return err
	}
	return f.Close()
}

// sourceReader remembers the error of its reader, so a broken archive is
// told apart from a failing disk.
type sourceReader struct {
	r   io.Reader
	err error
}

func (s *sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && err != io.EOF {
		s.err = err
	}
	return n, err
}
