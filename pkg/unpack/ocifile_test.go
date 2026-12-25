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
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// entry is a tar entry: a regular file with content, or a link with "->" (symlink) or "=>" (hard
// link) then the target, or a directory if it ends with "/".
type entry struct{ name, spec string }

func file(name, content string) entry   { return entry{name, content} }
func symlink(name, target string) entry { return entry{name, "->" + target} }
func hardlink(name, target string) entry {
	return entry{name, "=>" + target}
}
func dir(name string) entry { return entry{name + "/", ""} }

func tarStream(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0644}
		switch {
		case strings.HasSuffix(e.name, "/"):
			h.Typeflag, h.Mode = tar.TypeDir, 0555
		case strings.HasPrefix(e.spec, "->"):
			h.Typeflag, h.Linkname = tar.TypeSymlink, e.spec[2:]
		case strings.HasPrefix(e.spec, "=>"):
			h.Typeflag, h.Linkname = tar.TypeLink, e.spec[2:]
		default:
			h.Typeflag, h.Size = tar.TypeReg, int64(len(e.spec))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.spec)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type result struct {
	file    string
	content string
	reads   int
	err     error
}

func extract(t *testing.T, ctx context.Context, stream []byte, patterns ...string) result {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()

	var res result
	open := func() (io.ReadCloser, error) {
		res.reads++
		return io.NopCloser(bytes.NewReader(stream)), nil
	}
	res.file, _, res.err = extractFile(ctx, open, patterns, out)
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	res.content = string(data)
	return res
}

func TestExtractFile(t *testing.T) {
	for _, c := range []struct {
		desc     string
		entries  []entry
		patterns []string
		file     string
		content  string
		reads    int
		err      string
	}{{
		desc:     "regular file, read once",
		entries:  []entry{file("usr/bin/sh", "sh"), file("iso/os.iso", "iso")},
		patterns: []string{"/iso/*.iso"},
		file:     "/iso/os.iso", content: "iso", reads: 1,
	}, {
		desc:     "first match in walk order although later in the stream, read once",
		entries:  []entry{file("file3.yaml", "3"), file("file2.yaml", "2"), file("file4.yaml", "4")},
		patterns: []string{"file*.yaml"},
		file:     "/file2.yaml", content: "2", reads: 1,
	}, {
		desc:     "walk order is per path component",
		entries:  []entry{file("a-c/f.yaml", "dash"), file("a/f.yaml", "plain")},
		patterns: []string{"/*/f.yaml"},
		file:     "/a/f.yaml", content: "plain", reads: 1,
	}, {
		desc:     "the later of two entries with the same path wins",
		entries:  []entry{file("iso/os.iso", "old"), file("iso/os.iso", "new")},
		patterns: []string{"/iso/*.iso"},
		file:     "/iso/os.iso", content: "new", reads: 1,
	}, {
		desc: "the later of two entries with the same path wins through a link too",
		entries: []entry{
			file("iso/os.iso", "old"), file("/iso/os.iso", "new"), symlink("os.iso", "iso/os.iso"),
		},
		patterns: []string{"/os.iso"},
		file:     "/iso/os.iso", content: "new", reads: 2,
	}, {
		desc: "nothing follows a component that is not a directory, as in the kernel",
		entries: []entry{
			file("not-a-dir", "x"), file("real.iso", "unrelated"),
			symlink("iso/a.iso", "../not-a-dir/../real.iso"), file("iso/b.iso", "b"),
		},
		patterns: []string{"/iso/*.iso"},
		file:     "/iso/b.iso", content: "b", reads: 1,
	}, {
		desc:     "patterns are tried in order",
		entries:  []entry{file("release_manifest.yaml", "root"), file("etc/release-manifest/release_manifest.yaml", "etc")},
		patterns: []string{"/etc/release-manifest/release_manifest*.yaml", "release_manifest*.yaml"},
		file:     "/etc/release-manifest/release_manifest.yaml", content: "etc", reads: 1,
	}, {
		desc:     "relative symlink",
		entries:  []entry{symlink("iso/os.iso", "../usr/share/iso/os-6.2.iso"), file("usr/share/iso/os-6.2.iso", "iso")},
		patterns: []string{"/iso/*.iso"},
		file:     "/usr/share/iso/os-6.2.iso", content: "iso", reads: 2,
	}, {
		desc:     "absolute symlink resolves within the image",
		entries:  []entry{file("etc/rm/real.yaml", "real"), symlink("release_manifest.yaml", "/etc/rm/real.yaml")},
		patterns: []string{"release_manifest*.yaml"},
		file:     "/etc/rm/real.yaml", content: "real", reads: 2,
	}, {
		desc: "chain of symlinks through linked directories",
		entries: []entry{
			symlink("usr/share/current", "versions/2"), file("usr/share/versions/2/m.yaml", "v2"),
			symlink("etc/m", "../usr/share/current"), symlink("m.yaml", "etc/m/m.yaml"),
		},
		patterns: []string{"/m.yaml"},
		file:     "/usr/share/versions/2/m.yaml", content: "v2", reads: 2,
	}, {
		desc: "linked directory part of the pattern",
		entries: []entry{
			file("usr/share/rm/release_manifest.yaml", "rm"), symlink("etc/release-manifest", "../usr/share/rm"),
		},
		patterns: []string{"etc/release-manifest/release_manifest*.yaml"},
		file:     "/usr/share/rm/release_manifest.yaml", content: "rm", reads: 2,
	}, {
		desc:     "hard link",
		entries:  []entry{file("data/os.iso", "iso"), hardlink("iso/os.iso", "data/os.iso")},
		patterns: []string{"/iso/*.iso"},
		file:     "/data/os.iso", content: "iso", reads: 2,
	}, {
		desc: "hard link through a linked directory",
		entries: []entry{
			symlink("lib", "usr/lib"), file("usr/lib/manifest.yaml", "rm"),
			hardlink("release_manifest.yaml", "lib/manifest.yaml"),
		},
		patterns: []string{"release_manifest*.yaml"},
		file:     "/usr/lib/manifest.yaml", content: "rm", reads: 2,
	}, {
		desc: "chain of hard links",
		entries: []entry{
			file("data/os.iso", "iso"), hardlink("data/os2.iso", "data/os.iso"), hardlink("iso/os.iso", "data/os2.iso"),
		},
		patterns: []string{"/iso/*.iso"},
		file:     "/data/os.iso", content: "iso", reads: 2,
	}, {
		desc: "hard link to a relative symlink resolves from the hard link",
		entries: []entry{
			file("a/target.iso", "a"), file("iso/target.iso", "iso"),
			symlink("a/link", "target.iso"), hardlink("iso/os.iso", "a/link"),
		},
		patterns: []string{"/iso/os.iso"},
		file:     "/iso/target.iso", content: "iso", reads: 2,
	}, {
		desc: "hard link to an absolute symlink",
		entries: []entry{
			file("data/os.iso", "iso"), symlink("a/link", "/data/os.iso"), hardlink("iso/os.iso", "a/link"),
		},
		patterns: []string{"/iso/*.iso"},
		file:     "/data/os.iso", content: "iso", reads: 2,
	}, {
		desc: "hard link to a symlink to a directory, in the directory part of the pattern",
		entries: []entry{
			file("usr/share/rm/release_manifest.yaml", "rm"), symlink("usr/rm", "/usr/share/rm"),
			hardlink("etc/rm", "usr/rm"),
		},
		patterns: []string{"/etc/rm/release_manifest*.yaml"},
		file:     "/usr/share/rm/release_manifest.yaml", content: "rm", reads: 2,
	}, {
		desc: "hard link to a symlink, through a hard link to a symlink to a directory",
		entries: []entry{
			file("usr/share/data/os.iso", "iso"), symlink("usr/data", "/usr/share/data"), hardlink("d", "usr/data"),
			symlink("usr/share/data/link", "../usr/share/data/os.iso"), hardlink("iso/os.iso", "d/link"),
		},
		patterns: []string{"/iso/*.iso"},
		file:     "/usr/share/data/os.iso", content: "iso", reads: 2,
	}, {
		desc:     "hard link loop",
		entries:  []entry{hardlink("iso/a.iso", "iso/b.iso"), hardlink("iso/b.iso", "iso/a.iso")},
		patterns: []string{"/iso/*.iso"},
		err:      "failed to find file matching",
	}, {
		desc: "hard link loop through the directory part of the targets",
		entries: []entry{
			hardlink("c", "a/h"), hardlink("a/h", "c/h2"), symlink("iso/os.iso", "/a/h"),
		},
		patterns: []string{"/iso/*.iso"},
		err:      "failed to find file matching",
	}, {
		desc:     "symlink to a hard link",
		entries:  []entry{file("data/os.iso", "iso"), hardlink("data/os2.iso", "data/os.iso"), symlink("iso/os.iso", "/data/os2.iso")},
		patterns: []string{"/iso/*.iso"},
		file:     "/data/os.iso", content: "iso", reads: 2,
	}, {
		desc:     "a link climbing above the root stays in the image",
		entries:  []entry{file("etc/passwd", "image"), symlink("iso/os.iso", "../../../../../etc/passwd")},
		patterns: []string{"/iso/*.iso"},
		file:     "/etc/passwd", content: "image", reads: 2,
	}, {
		desc:     "matches that are not files are skipped",
		entries:  []entry{dir("iso/a.iso"), symlink("iso/b.iso", "missing"), symlink("iso/c.iso", "/iso"), file("iso/d.iso", "d")},
		patterns: []string{"/iso/*.iso"},
		file:     "/iso/d.iso", content: "d", reads: 1,
	}, {
		desc:     "links below the directory part are not descended, as vfs.FindFile",
		entries:  []entry{file("b/f.yaml", "b"), symlink("a/l", "/b")},
		patterns: []string{"/a/*/f.yaml"},
		err:      "failed to find file matching [/a/*/f.yaml]",
	}, {
		desc:     "symlink loop",
		entries:  []entry{symlink("iso/a.iso", "b.iso"), symlink("iso/b.iso", "a.iso")},
		patterns: []string{"/iso/*.iso"},
		err:      "failed to find file matching",
	}, {
		desc:     "no match",
		entries:  []entry{file("etc/os-release", "os")},
		patterns: []string{"/iso/*.iso", "release_manifest*.yaml"},
		err:      "failed to find file matching [/iso/*.iso /release_manifest*.yaml]",
	}, {
		desc:     "malformed pattern",
		entries:  []entry{file("x", "x")},
		patterns: []string{"[bad"},
		err:      "pattern '[bad'",
	}} {
		t.Run(c.desc, func(t *testing.T) {
			res := extract(t, context.Background(), tarStream(t, c.entries...), c.patterns...)
			if c.err != "" {
				if res.err == nil || !strings.Contains(res.err.Error(), c.err) {
					t.Fatalf("got error %v, want one containing %q", res.err, c.err)
				}
				return
			}
			if res.err != nil {
				t.Fatal(res.err)
			}
			if res.file != c.file || res.content != c.content || res.reads != c.reads {
				t.Errorf("got %s %q in %d reads, want %s %q in %d reads",
					res.file, res.content, res.reads, c.file, c.content, c.reads)
			}
		})
	}
}

func TestExtractFileCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := extract(t, ctx, tarStream(t, file("iso/os.iso", "iso")), "/iso/*.iso")
	if !errors.Is(res.err, context.Canceled) {
		t.Fatalf("got error %v, want context.Canceled", res.err)
	}
}

// errAfter returns the stream, then fails as mutate.Extract does when a layer fails between two entries: the end of
// the archive is written before the error is reported.
type errAfter struct {
	r   io.Reader
	err error
}

func (e *errAfter) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if errors.Is(err, io.EOF) {
		return n, e.err
	}
	return n, err
}

func TestExtractFileErrorAfterEndOfArchive(t *testing.T) {
	layerErr := errors.New("layer digest mismatch")
	stream := tarStream(t, file("iso/os.iso", "iso"))
	for _, c := range []struct {
		desc     string
		patterns []string
	}{
		{"found while indexing", []string{"/iso/*.iso"}},
		{"not found", []string{"/none"}},
	} {
		t.Run(c.desc, func(t *testing.T) {
			out, err := os.Create(filepath.Join(t.TempDir(), "out"))
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			open := func() (io.ReadCloser, error) {
				return io.NopCloser(&errAfter{r: bytes.NewReader(stream), err: layerErr}), nil
			}
			_, _, err = extractFile(context.Background(), open, c.patterns, out)
			if !errors.Is(err, layerErr) {
				t.Fatalf("got error %v, want %v", err, layerErr)
			}
		})
	}
}
