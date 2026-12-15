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

package extractor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/suse/elemental/v3/pkg/cache"
	"github.com/suse/elemental/v3/pkg/sys"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
	"github.com/suse/elemental/v3/pkg/unpack"
)

type OCIUnpacker interface {
	// Unpack unpacks the file system of a given OCI image to the specified destination
	// and returns its digest
	Unpack(ctx context.Context, uri, dest string, local bool) (digest string, err error)
}

// OCIFileUnpacker is an OCIUnpacker that can also write the content of the first file matching
// the patterns straight to dest, resolving links within the image, without unpacking anything
// else. It returns the digest of the image and the path in the image of the file, or an error
// wrapping errors.ErrUnsupported if it cannot do it for this image. The extractor tries that
// first: it needs no privilege and writes nothing but dest.
type OCIFileUnpacker interface {
	ExtractFile(ctx context.Context, uri string, local bool, patterns []string, dest string) (digest, file string, err error)
}

type ociUnpacker struct {
	system *sys.System
	cache  *cache.Cache
}

func (o *ociUnpacker) Unpack(ctx context.Context, uri, dest string, local bool) (digest string, err error) {
	// Files are only copied out of the image, so their owners do not matter. Not
	// preserving them lets unprivileged users extract files, e.g. a release manifest.
	unpacker := unpack.NewOCIUnpacker(o.system, uri,
		unpack.WithLocalOCI(local),
		unpack.WithCacheOCI(o.cache),
		unpack.WithNoSameOwnerOCI(true),
	)
	return unpacker.Unpack(ctx, dest)
}

func (o *ociUnpacker) ExtractFile(ctx context.Context, uri string, local bool, patterns []string, dest string) (digest, file string, err error) {
	unpacker := unpack.NewOCIUnpacker(o.system, uri, unpack.WithLocalOCI(local), unpack.WithCacheOCI(o.cache))
	return unpacker.ExtractFile(ctx, patterns, dest)
}

type OCIFileExtractor struct {
	// Location to search for the desired file;
	// both globs (e.g. "/foo/file*.yaml")
	// and absolute paths (e.g. "/foo/file.yaml")
	// are supported.
	searchPaths []string
	// Location where all extracted files will be stored.
	// Each file will be stored in a separate directory within
	// this root store path.
	//
	// Defaults to the OS temporary directory.
	store    string
	unpacker OCIUnpacker
	system   *sys.System
	ctx      context.Context
	local    bool
	cache    *cache.Cache
}

type OCIFileExtractorOpts func(o *OCIFileExtractor)

func WithOCIUnpacker(u OCIUnpacker) OCIFileExtractorOpts {
	return func(r *OCIFileExtractor) {
		r.unpacker = u
	}
}

func WithStore(store string) OCIFileExtractorOpts {
	return func(r *OCIFileExtractor) {
		r.store = store
	}
}

func WithContext(ctx context.Context) OCIFileExtractorOpts {
	return func(r *OCIFileExtractor) {
		r.ctx = ctx
	}
}

func WithLocal(local bool) OCIFileExtractorOpts {
	return func(r *OCIFileExtractor) {
		r.local = local
	}
}

func WithCache(c *cache.Cache) OCIFileExtractorOpts {
	return func(r *OCIFileExtractor) {
		r.cache = c
	}
}

// New creates an OCIFileExtractor using the given system to access the filesystem
// and to unpack OCI images for the system platform.
func New(s *sys.System, searchPaths []string, opts ...OCIFileExtractorOpts) (*OCIFileExtractor, error) {
	extr := &OCIFileExtractor{
		system:      s,
		searchPaths: searchPaths,
		ctx:         context.Background(),
	}

	for _, o := range opts {
		o(extr)
	}

	if extr.store != "" {
		if _, err := extr.system.FS().Stat(extr.store); err != nil {
			return nil, fmt.Errorf("store path '%s' does not exist in provided filesystem: %w", extr.store, err)
		}
	} else {
		store, err := vfs.TempDir(extr.system.FS(), "", "extracted-files-")
		if err != nil {
			return nil, fmt.Errorf("setting up default store directory: %w", err)
		}

		extr.store = store
	}

	if extr.unpacker == nil {
		extr.unpacker = &ociUnpacker{
			system: extr.system,
			cache:  extr.cache,
		}
	}

	return extr, nil
}

// ExtractFrom locates and extracts a file from the given OCI image.
// The first located file will be extracted to the configured store directory
// and its path will be returned, or an error if the file was not found.
// The underlying OCI image is not retained.
func (o *OCIFileExtractor) ExtractFrom(uri string) (path string, err error) {
	if fu, ok := o.unpacker.(OCIFileUnpacker); ok {
		path, err = o.extractFile(fu, uri)
		if !errors.Is(err, errors.ErrUnsupported) {
			return path, err
		}
	}
	return o.unpackAndExtract(uri)
}

// extractFile has the unpacker write the file to a temporary file in the store, then moves it to
// its place: nothing else of the image is written.
func (o *OCIFileExtractor) extractFile(fu OCIFileUnpacker, uri string) (path string, err error) {
	fs := o.system.FS()

	tmp, err := vfs.TempFile(fs, o.store, ".extracting-")
	if err != nil {
		return "", fmt.Errorf("creating temporary file in store: %w", err)
	}
	// The name of the file is its raw path on the host: keep only its base.
	tmpPath := filepath.Join(o.store, filepath.Base(tmp.Name()))
	_ = tmp.Close()
	defer func() {
		if err != nil {
			_ = fs.Remove(tmpPath)
		}
	}()

	digest, fileInOCI, err := fu.ExtractFile(o.ctx, uri, o.local, o.searchPaths, tmpPath)
	if err != nil {
		return "", fmt.Errorf("extracting file from oci image: %w", err)
	}

	fileStorePath, err := o.generateFileStorePath(digest)
	if err != nil {
		return "", fmt.Errorf("generating file store based on digest: %w", err)
	}

	if err := vfs.MkdirAll(fs, fileStorePath, 0700); err != nil {
		return "", fmt.Errorf("creating file store directory '%s': %w", fileStorePath, err)
	}

	fileInStore := filepath.Join(fileStorePath, filepath.Base(fileInOCI))
	if err := fs.Rename(tmpPath, fileInStore); err != nil {
		return "", fmt.Errorf("moving file to store: %w", err)
	}

	return fileInStore, nil
}

// unpackAndExtract unpacks the whole image, owners included, and copies the file from it. It is
// for unpackers that cannot extract a single file.
func (o *OCIFileExtractor) unpackAndExtract(uri string) (path string, err error) {
	fs := o.system.FS()

	unpackDir, err := vfs.TempDir(fs, "", "unpacked-oci-")
	if err != nil {
		return "", fmt.Errorf("creating oci image unpack directory: %w", err)
	}
	defer func() {
		_ = fs.RemoveAll(unpackDir)
	}()

	digest, err := o.unpacker.Unpack(o.ctx, uri, unpackDir, o.local)
	if err != nil {
		return "", fmt.Errorf("unpacking oci image: %w", err)
	}

	fileInOCI, err := vfs.FindFile(fs, unpackDir, o.searchPaths...)
	if err != nil {
		return "", fmt.Errorf("locating file at unpacked OCI filesystem: %w", err)
	}

	fileStorePath, err := o.generateFileStorePath(digest)
	if err != nil {
		return "", fmt.Errorf("generating file store based on digest: %w", err)
	}

	if err := vfs.MkdirAll(fs, fileStorePath, 0700); err != nil {
		return "", fmt.Errorf("creating file store directory '%s': %w", fileStorePath, err)
	}

	fileInStore := filepath.Join(fileStorePath, filepath.Base(fileInOCI))
	if err := vfs.CopyFile(fs, fileInOCI, fileInStore); err != nil {
		return "", fmt.Errorf("copying file to store: %w", err)
	}

	return fileInStore, nil
}

func (o *OCIFileExtractor) generateFileStorePath(digest string) (string, error) {
	const maxHashLen = 64
	digestSplit := strings.Split(digest, ":")
	if len(digestSplit) != 2 || digestSplit[0] == "" || digestSplit[1] == "" {
		return "", fmt.Errorf("invalid digest format '%s', expected '<algorithm>:<hash>'", digest)
	}

	hash := digestSplit[1]
	if len(hash) > maxHashLen {
		hash = hash[:maxHashLen]
	}
	return filepath.Join(o.store, hash), nil
}
