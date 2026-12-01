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

package deployment

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
	"go.yaml.in/yaml/v3"

	"github.com/suse/elemental/v3/pkg/archive"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
	"github.com/suse/elemental/v3/pkg/uri"
)

type ImageSrcType int

const (
	Dir ImageSrcType = iota + 1
	OCI
	Raw
	Tar
	// File is a local path whose type is determined by Resolve
	File
)

// ParseSrcImageType parses the type of a local image source. An empty string
// selects File, whose actual type is inferred from the filesystem by Resolve.
func ParseSrcImageType(i string) (ImageSrcType, error) {
	switch i {
	case "":
		return File, nil
	case "dir":
		return Dir, nil
	case "raw":
		return Raw, nil
	case "tar":
		return Tar, nil
	default:
		return ImageSrcType(0), fmt.Errorf("image source type not supported: %q; supported types: 'dir', 'raw', 'tar'", i)
	}
}

func (i ImageSrcType) String() string {
	switch i {
	case OCI:
		return "oci"
	case Dir:
		return "dir"
	case Raw:
		return "raw"
	case Tar:
		return "tar"
	case File:
		return "file"
	default:
		return Unknown
	}
}

// ImageSource is the location of an image: an OCI image reference
// (oci://<ref>) or a local path, given as a file URI or as a URI reference
// without a scheme. Local sources carry a type (dir, raw or tar) that is
// either set explicitly or inferred from the filesystem by Resolve.
type ImageSource struct {
	uri     string
	digest  string
	srcType ImageSrcType
}

var (
	_ yaml.Marshaler   = ImageSource{}
	_ yaml.Unmarshaler = (*ImageSource)(nil)
)

func (i *ImageSource) SetDigest(digest string) {
	i.digest = digest
}

func (i ImageSource) GetDigest() string {
	return i.digest
}

// URI returns the OCI image reference or the local path of the source.
func (i ImageSource) URI() string {
	return i.uri
}

func (i ImageSource) Type() ImageSrcType {
	return i.srcType
}

func (i ImageSource) IsOCI() bool {
	return i.srcType == OCI
}

func (i ImageSource) IsDir() bool {
	return i.srcType == Dir
}

func (i ImageSource) IsRaw() bool {
	return i.srcType == Raw
}

func (i ImageSource) IsTar() bool {
	return i.srcType == Tar
}

// IsLocal reports whether the source is a local path.
func (i ImageSource) IsLocal() bool {
	switch i.srcType {
	case Dir, Raw, Tar, File:
		return true
	default:
		return false
	}
}

func (i ImageSource) IsEmpty() bool {
	if i.srcType == 0 {
		return true
	}
	if i.uri == "" {
		return true
	}
	return false
}

// String returns the source as a URI: oci://<ref> for OCI images, a file URI
// for absolute local paths and a relative reference for relative ones.
func (i ImageSource) String() string {
	switch {
	case i.IsEmpty():
		return ""
	case i.IsOCI():
		return fmt.Sprintf("%s://%s", uri.OCI, i.uri)
	case filepath.IsAbs(i.uri):
		return (&url.URL{Scheme: uri.File, Path: i.uri}).String()
	default:
		return (&url.URL{Path: i.uri}).String()
	}
}

// NewSrcFromURI parses an image source URI whose type, for local paths, is
// inferred by Resolve.
func NewSrcFromURI(ref string) (*ImageSource, error) {
	return NewSrc(ref, "")
}

// NewSrc parses an image source URI. srcType sets the type of a local path
// ('dir', 'raw' or 'tar'); if empty, Resolve infers it from the filesystem.
// Relative paths are kept relative until Resolve.
func NewSrc(ref, srcType string) (*ImageSource, error) {
	src := &ImageSource{}
	if err := src.parse(ref, srcType); err != nil {
		return &ImageSource{}, err
	}
	return src, nil
}

func NewEmptySrc() *ImageSource {
	return &ImageSource{}
}

func NewOCISrc(src string) *ImageSource {
	return &ImageSource{uri: src, srcType: OCI}
}

func NewRawSrc(src string) *ImageSource {
	return &ImageSource{uri: src, srcType: Raw}
}

func NewDirSrc(src string) *ImageSource {
	return &ImageSource{uri: src, srcType: Dir}
}

func NewTarSrc(src string) *ImageSource {
	return &ImageSource{uri: src, srcType: Tar}
}

// Resolve makes a local source path absolute against baseDir, or the working
// directory if baseDir is empty, and infers the source type from the
// filesystem if it was not set: directories are 'dir', tarballs 'tar' and
// anything else 'raw'. OCI sources are left untouched.
func (i *ImageSource) Resolve(fs vfs.FS, baseDir string) error {
	if !i.IsLocal() {
		return nil
	}

	if !filepath.IsAbs(i.uri) {
		absBase, err := filepath.Abs(baseDir)
		if err != nil {
			return fmt.Errorf("resolving base directory %q: %w", baseDir, err)
		}
		i.uri = filepath.Join(absBase, i.uri)
	}

	if i.srcType != File {
		return nil
	}

	isDir, err := vfs.IsDir(fs, i.uri, true)
	if err != nil {
		return fmt.Errorf("determining the type of image source %q: %w", i.uri, err)
	}
	switch {
	case isDir:
		i.srcType = Dir
	case archive.IsTarball(i.uri):
		i.srcType = Tar
	default:
		i.srcType = Raw
	}
	return nil
}

func (i ImageSource) MarshalYAML() (any, error) {
	type imageSource struct {
		Digest string `yaml:"digest,omitempty"`
		URI    string `yaml:"uri"`
		Type   string `yaml:"type,omitempty"`
	}
	imgSrc := imageSource{
		Digest: i.digest,
		URI:    i.String(),
	}
	switch {
	case !i.IsLocal() || i.srcType == File:
	case filepath.IsAbs(i.uri):
		// legacy-image-source-scheme: installer media are read by the
		// elemental3ctl of the OS image, which may predate the type key, so
		// absolute local sources keep the "<type>:///<path>" form every
		// version understands.
		imgSrc.URI = (&url.URL{Scheme: i.srcType.String(), Path: i.uri}).String()
	default:
		imgSrc.Type = i.srcType.String()
	}

	n := &yaml.Node{}
	err := n.Encode(imgSrc)

	return n, err
}

func (i *ImageSource) UnmarshalYAML(data *yaml.Node) (err error) {
	type img struct {
		URI       string         `yaml:"uri"`
		Type      string         `yaml:"type,omitempty"`
		Digest    string         `yaml:"digest,omitempty"`
		Leftovers map[string]any `yaml:",inline"`
	}

	var imgSrc img
	if err = data.Decode(&imgSrc); err != nil {
		return err
	}

	if len(imgSrc.Leftovers) > 0 {
		return fmt.Errorf("unknown fields in source: %v", imgSrc.Leftovers)
	}

	if imgSrc.URI == "" {
		return fmt.Errorf("no 'uri' provided for the image source: %s", string(data.Value))
	}

	ref, srcType := imgSrc.URI, imgSrc.Type
	// legacy-image-source-scheme: deployment files written by earlier
	// versions encode the type of local sources as the URI scheme
	// (e.g. "raw:///path"). They have to stay readable so systems can upgrade.
	if legacyRef, legacyType, ok := rewriteLegacyTypeScheme(ref); ok {
		if srcType != "" && srcType != legacyType {
			return fmt.Errorf("image source %q conflicts with type %q", ref, srcType)
		}
		ref, srcType = legacyRef, legacyType
	}

	if err = i.parse(ref, srcType); err != nil {
		return err
	}
	i.digest = imgSrc.Digest
	return nil
}

func (i *ImageSource) parse(ref, srcType string) error {
	u, err := url.Parse(ref)
	if err != nil {
		return fmt.Errorf("parsing image source uri: %w", err)
	}

	switch u.Scheme {
	case uri.OCI:
		if srcType != "" {
			return fmt.Errorf("image source type %q applies only to local paths, not to %q", srcType, ref)
		}
		r, err := uri.OCIReference(u)
		if err != nil {
			return err
		}
		i.uri = withDefaultTag(r)
		i.srcType = OCI
	case uri.File, "":
		p, err := uri.LocalPath(u)
		if err != nil {
			return fmt.Errorf("%w in %q", err, ref)
		}
		t, err := ParseSrcImageType(srcType)
		if err != nil {
			return err
		}
		i.uri = p
		i.srcType = t
	default:
		return fmt.Errorf("image source scheme %q not supported in %q: use %s://<reference> for OCI images or a local path", u.Scheme, ref, uri.OCI)
	}
	return nil
}

// withDefaultTag makes the implicit 'latest' tag of a reference explicit.
func withDefaultTag(r name.Reference) string {
	ref := r.String()
	if t, ok := r.(name.Tag); ok && !strings.HasSuffix(ref, ":"+t.TagStr()) {
		ref += ":" + t.TagStr()
	}
	return ref
}

// rewriteLegacyTypeScheme rewrites "<type>:///<path>" as the file URI
// "file:///<path>" and the type it names.
func rewriteLegacyTypeScheme(ref string) (string, string, bool) {
	u, err := url.Parse(ref)
	if err != nil {
		return ref, "", false
	}
	switch u.Scheme {
	case Dir.String(), Raw.String(), Tar.String():
		t := u.Scheme
		u.Scheme = uri.File
		return u.String(), t, true
	default:
		return ref, "", false
	}
}
