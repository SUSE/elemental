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

// Package uri implements the URI reference handling shared by every place
// Elemental accepts a location: RFC 3986 relative references resolve against
// the location of whatever refers to them, local files use RFC 8089 file
// URIs, and OCI images use the oci:// scheme.
package uri

import (
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
)

const (
	File = "file"
	OCI  = "oci"
)

// Resolve parses ref as an RFC 3986 URI reference and resolves it against
// baseDir, or the working directory if baseDir is empty. References without a
// scheme and file URIs resolve to canonical file:///<abs-path> URLs; URIs with
// any other scheme are returned as parsed.
func Resolve(ref, baseDir string) (*url.URL, error) {
	u, err := url.Parse(ref)
	if err != nil {
		return nil, fmt.Errorf("parsing uri: %w", err)
	}

	switch u.Scheme {
	case "":
		absBase, err := filepath.Abs(baseDir)
		if err != nil {
			return nil, fmt.Errorf("resolving base directory %q: %w", baseDir, err)
		}

		// The trailing slash makes the base a directory, so references resolve
		// inside it instead of replacing its last segment
		base := &url.URL{Scheme: File, Path: strings.TrimSuffix(absBase, "/") + "/"}
		u = base.ResolveReference(u)
	case File:
	default:
		return u, nil
	}

	p, err := FilePath(u)
	if err != nil {
		return nil, fmt.Errorf("%w in %q", err, ref)
	}
	return &url.URL{Scheme: File, Path: p}, nil
}

// LocalPath returns the cleaned filesystem path named by a file URL or by a
// URI reference without a scheme. Relative references are returned relative.
func LocalPath(u *url.URL) (string, error) {
	switch u.Scheme {
	case File:
		return FilePath(u)
	case "":
		if u.Host != "" || u.User != nil {
			return "", fmt.Errorf("unsupported network-path reference: use a local path")
		}
		return filepath.Clean(u.Path), nil
	default:
		return "", fmt.Errorf("unsupported scheme %q for a local path", u.Scheme)
	}
}

// FilePath returns the cleaned filesystem path a local file URL refers to.
// Only file:///<path> and file://localhost/<path> are accepted.
func FilePath(u *url.URL) (string, error) {
	if u.Opaque != "" || (u.Host != "" && u.Host != "localhost") || u.User != nil {
		return "", fmt.Errorf("unsupported file uri: use %s:///<path> or a relative reference", File)
	}
	return filepath.Clean(u.Path), nil
}

// FileURI returns the canonical file:///<abs-path> URI for the given path.
func FileURI(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolving absolute path of %q: %w", p, err)
	}
	return (&url.URL{Scheme: File, Path: abs}).String(), nil
}

// OCIReference validates the image reference named by an oci:// URL. Both
// oci://<ref> and oci:<ref> are accepted.
func OCIReference(u *url.URL) (name.Reference, error) {
	ref := u.Opaque
	if ref == "" {
		ref = path.Join(u.Host, u.Path)
	}
	r, err := name.ParseReference(ref)
	if err != nil {
		return nil, fmt.Errorf("invalid OCI image reference: %w", err)
	}
	return r, nil
}
