/*
Copyright © 2025-2026 SUSE LLC
SPDX-License-Identifier: Apache-2.0

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package unpack

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/schollz/progressbar/v3"
)

// maxSymlinks bounds the symlinks followed while resolving one path, as MAXSYMLINKS does in Linux.
const maxSymlinks = 40

// ExtractFile writes to dest the content of the first file of the image matching one of the
// patterns, tried in order. Patterns are absolute paths or globs, matched as vfs.FindFile matches
// them: entries are visited in lexical order, a link in the directory part of a pattern is
// followed, a link in a matching entry is followed to its target and links in subdirectories
// below the directory part are not descended. Links are resolved within the image, never on the
// host. Matches that do not resolve to a regular file are skipped.
//
// Nothing but dest is written: links are resolved from an index of the tar headers of the
// flattened image, which is read a second time only if the file is reached through a link. Owners
// are not restored, so no privilege is needed.
//
// It returns the digest of the image and the path in the image of the file whose content was
// written, which differs from the matching path if that is a link. It returns
// errors.ErrUnsupported for images mounted from containerd.
func (o OCI) ExtractFile(ctx context.Context, patterns []string, dest string) (digest, file string, err error) {
	if o.ctrdSock != "" {
		return "", "", fmt.Errorf("extracting a single file from a containerd image: %w", errors.ErrUnsupported)
	}

	img, err := o.image(ctx)
	if err != nil {
		return "", "", err
	}

	configName, err := img.ConfigName()
	if err != nil {
		return "", "", err
	}

	out, err := o.s.FS().OpenFile(dest, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return "", "", err
	}
	defer func() {
		if e := out.Close(); err == nil && e != nil {
			err = e
		}
	}()

	open := func() (io.ReadCloser, error) {
		return mutate.Extract(img), nil
	}
	file, mode, err := extractFile(ctx, open, patterns, out)
	if err != nil {
		return "", "", err
	}
	if err = out.Chmod(mode.Perm() | 0600); err != nil {
		return "", "", err
	}
	return configName.String(), file, nil
}

// truncWriter is where extractFile writes the content to, an *os.File.
type truncWriter interface {
	io.Writer
	io.Seeker
	Truncate(size int64) error
}

// extractFile writes to w the content of the first file matching one of the patterns (see
// OCI.ExtractFile) in the tar stream that open returns, and returns its path in the stream and its
// mode. The stream is opened a second time only if the content could not be written while
// indexing it: when the match is reached through a link, or when the first match in walk order
// comes later in the stream than another match.
func extractFile(ctx context.Context, open func() (io.ReadCloser, error), patterns []string, w truncWriter) (string, fs.FileMode, error) {
	normalized := make([]string, len(patterns))
	for i, p := range patterns {
		normalized[i] = filepath.Join("/", p)
		if _, err := filepath.Match(normalized[i], ""); err != nil {
			return "", 0, fmt.Errorf("pattern '%s': %w", p, err)
		}
	}

	// While indexing, the best direct match (a regular file whose own path matches) seen so far is
	// written to w, so that the common case reads the stream once.
	idx := newTarIndex()
	written := ""
	writtenRank := rank{pattern: len(normalized)}
	err := walkTar(ctx, open, "Indexing", func(h *tar.Header, r io.Reader) error {
		name := idx.add(h)
		if name == "" || h.Typeflag != tar.TypeReg {
			return nil
		}
		for i, pattern := range normalized {
			if i > writtenRank.pattern {
				break
			}
			if match, _ := filepath.Match(pattern, name); !match {
				continue
			}
			// An equal rank is the same path seen again: the later entry wins, as on extraction.
			candidate := rank{pattern: i, path: strings.Split(name, "/")}
			if writtenRank.before(candidate) {
				break
			}
			if err := writeContent(w, r); err != nil {
				return err
			}
			written, writtenRank = name, candidate
			break
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}

	content, err := idx.find(normalized)
	if err != nil {
		return "", 0, err
	}
	mode := idx.entries[content].mode
	if content == written {
		return content, mode, nil
	}

	// Every entry with the path is written: the later one wins, as in the index and on extraction.
	found := false
	err = walkTar(ctx, open, "Extracting", func(h *tar.Header, r io.Reader) error {
		if h.Typeflag != tar.TypeReg || tarPath(h.Name) != content {
			return nil
		}
		found = true
		return writeContent(w, r)
	})
	if err != nil {
		return "", 0, err
	}
	if !found {
		return "", 0, fmt.Errorf("file '%s' vanished from the image on a second read", content)
	}
	return content, mode, nil
}

// walkTar calls fn on each entry of the tar stream that open returns. The stream is read to its end, past the end of
// the archive: mutate.Extract writes the end of the archive before it reports an error that occurs between two
// entries, such as a layer that cannot be fetched or does not match its digest.
func walkTar(ctx context.Context, open func() (io.ReadCloser, error), description string, fn func(h *tar.Header, r io.Reader) error) error {
	rc, err := open()
	if err != nil {
		return err
	}
	defer rc.Close()

	bar := progressbar.DefaultBytes(-1, description)
	defer bar.Close()
	pr := progressbar.NewReader(rc, bar)

	src := &ctxReader{ctx: ctx, r: &pr}
	tr := tar.NewReader(src)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			if _, err := io.Copy(io.Discard, src); err != nil {
				return fmt.Errorf("reading image content: %w", err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading image content: %w", err)
		}
		if err := fn(h, tr); err != nil {
			return err
		}
	}
}

func writeContent(w truncWriter, r io.Reader) error {
	if _, err := w.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := w.Truncate(0); err != nil {
		return err
	}
	_, err := io.Copy(w, r)
	return err
}

// ctxReader stops reading once the context is done: the content of an image can be large.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// rank orders matches as the search does: by pattern, then in walk order.
type rank struct {
	pattern int
	path    []string
}

func (r rank) before(o rank) bool {
	if r.pattern != o.pattern {
		return r.pattern < o.pattern
	}
	return slices.Compare(r.path, o.path) < 0
}

// tarPath is the absolute, clean path of a tar entry name. It cannot climb above the root.
func tarPath(name string) string {
	return filepath.Join("/", name)
}

type tarEntry struct {
	typ byte
	// link is the raw target of a symlink, or the tarPath of the target of a hard link.
	link string
	mode fs.FileMode
}

// tarIndex is the file tree of a tar stream, without the content. Directories that have no entry
// of their own are implied by the paths below them.
type tarIndex struct {
	entries  map[string]tarEntry
	children map[string][]string
}

func newTarIndex() *tarIndex {
	return &tarIndex{
		entries:  map[string]tarEntry{"/": {typ: tar.TypeDir, mode: fs.ModeDir | 0755}},
		children: map[string][]string{},
	}
}

// add indexes an entry and returns its path, or "" if the entry is not part of the tree.
func (ix *tarIndex) add(h *tar.Header) string {
	name := tarPath(h.Name)
	if name == "/" {
		return ""
	}
	e := tarEntry{typ: h.Typeflag, mode: h.FileInfo().Mode()}
	switch h.Typeflag {
	case tar.TypeSymlink:
		e.link = h.Linkname
	case tar.TypeLink:
		e.link = tarPath(h.Linkname)
	}

	_, known := ix.entries[name]
	ix.entries[name] = e
	if known {
		return name
	}
	for p := name; ; {
		parent := filepath.Dir(p)
		ix.children[parent] = append(ix.children[parent], filepath.Base(p))
		if _, ok := ix.entries[parent]; ok {
			break
		}
		ix.entries[parent] = tarEntry{typ: tar.TypeDir, mode: fs.ModeDir | 0755}
		p = parent
	}
	return name
}

// errLinkLoop is returned when resolving a path follows more than maxSymlinks links.
var errLinkLoop = errors.New("too many levels of links")

// errNotDir is returned when a path continues below an entry that is not a directory.
var errNotDir = errors.New("not a directory")

// resolve follows every symlink in p, as the kernel would with the image root as root directory.
// A hard link to a symlink is a symlink too. The last component is returned as is if it is a hard
// link to anything else: content finds the entry holding the content.
func (ix *tarIndex) resolve(p string) (string, error) {
	links := 0
	return ix.resolveLinks(p, &links)
}

// resolveLinks is resolve, counting the links followed in links, shared with the hard link targets
// it resolves on the way: a hard link target is resolved through other links, so the count bounds
// the whole resolution, however the links are nested.
func (ix *tarIndex) resolveLinks(p string, links *int) (string, error) {
	cur := "/"
	pending := strings.Split(p, "/")
	for len(pending) > 0 {
		c := pending[0]
		pending = pending[1:]
		switch c {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, c)
		_, e, err := ix.hardLinked(next, links)
		if err != nil {
			return "", fmt.Errorf("resolving '%s': %w", p, err)
		}
		if e.typ == tar.TypeSymlink {
			if *links++; *links > maxSymlinks {
				return "", fmt.Errorf("resolving '%s': %w", p, errLinkLoop)
			}
			// A relative target is relative to the directory the link is reached from, which for
			// a hard link is that of the hard link, not that of the symlink it links to.
			if filepath.IsAbs(e.link) {
				cur = "/"
			}
			pending = append(strings.Split(e.link, "/"), pending...)
			continue
		}
		// As the kernel does: nothing, not even "..", follows a component that is not a directory.
		if e.typ != tar.TypeDir && len(pending) > 0 {
			return "", fmt.Errorf("resolving '%s': %s: %w", p, next, errNotDir)
		}
		cur = next
	}
	return cur, nil
}

// hardLinked follows the chain of hard links starting at p and returns the path and the entry it
// ends at, p and its own entry if it is not a hard link. As link(2) does, symlinks in the
// directory part of a hard link target are followed, but not its last component, so the chain
// can end at a symlink.
func (ix *tarIndex) hardLinked(p string, links *int) (string, tarEntry, error) {
	for {
		e, ok := ix.entries[p]
		if !ok {
			return "", tarEntry{}, fmt.Errorf("%s: %w", p, fs.ErrNotExist)
		}
		if e.typ != tar.TypeLink {
			return p, e, nil
		}
		if *links++; *links > maxSymlinks {
			return "", tarEntry{}, errLinkLoop
		}
		dir, err := ix.resolveLinks(filepath.Dir(e.link), links)
		if err != nil {
			return "", tarEntry{}, err
		}
		p = filepath.Join(dir, filepath.Base(e.link))
	}
}

// content returns the path of the entry holding the content of the regular file at the resolved
// path p, following hard links.
func (ix *tarIndex) content(p string) (string, bool) {
	links := 0
	p, e, err := ix.hardLinked(p, &links)
	if err != nil || e.typ != tar.TypeReg {
		return "", false
	}
	return p, true
}

// find returns the path of the entry holding the content of the first match of the patterns,
// which must be absolute and valid.
func (ix *tarIndex) find(patterns []string) (string, error) {
	for _, pattern := range patterns {
		base := patternBase(pattern)
		loc, err := ix.resolve(base)
		if err != nil {
			continue
		}
		if content, ok := ix.walk(base, loc, pattern, pathDepth(pattern)); ok {
			return content, nil
		}
	}
	return "", fmt.Errorf("failed to find file matching %v in the image", patterns)
}

// walk visits virt, found at loc, and the entries below it in lexical order, and returns the
// content of the first one matching the pattern. loc is resolved for the root of the walk only:
// links below it are not descended. Entries deeper than the pattern cannot match and are skipped.
func (ix *tarIndex) walk(virt, loc, pattern string, depth int) (string, bool) {
	if match, _ := filepath.Match(pattern, virt); match {
		if resolved, err := ix.resolve(loc); err == nil {
			if content, ok := ix.content(resolved); ok {
				return content, true
			}
		}
	}

	if ix.entries[loc].typ != tar.TypeDir || pathDepth(virt) >= depth {
		return "", false
	}
	children := slices.Clone(ix.children[loc])
	slices.Sort(children)
	for _, c := range children {
		if content, ok := ix.walk(filepath.Join(virt, c), filepath.Join(loc, c), pattern, depth); ok {
			return content, true
		}
	}
	return "", false
}

// pathDepth is the number of components of an absolute, clean path.
func pathDepth(p string) int {
	if p == "/" {
		return 0
	}
	return strings.Count(p, "/")
}

// patternBase is the directory part of an absolute pattern: up to the last separator before the
// first magic character, or the whole pattern if it has none.
func patternBase(pattern string) string {
	i := strings.IndexAny(pattern, `*?[`)
	if i < 0 {
		return pattern
	}
	return filepath.Dir(pattern[:i])
}
