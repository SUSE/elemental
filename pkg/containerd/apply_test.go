/*
Copyright © 2026 SUSE LLC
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

package containerd_test

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/pkg/containerd"
)

// ownedTar returns a tar stream with one file owned by uid and gid.
func ownedTar(uid, gid int) *bytes.Reader {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	content := []byte("data\n")

	Expect(tw.WriteHeader(&tar.Header{
		Name:     "file",
		Typeflag: tar.TypeReg,
		Mode:     0o644,
		Size:     int64(len(content)),
		Uid:      uid,
		Gid:      gid,
	})).To(Succeed())
	_, err := tw.Write(content)
	Expect(err).ToNot(HaveOccurred())
	Expect(tw.Close()).To(Succeed())

	return bytes.NewReader(buf.Bytes())
}

func ownerOf(path string) int {
	info, err := os.Lstat(path)
	Expect(err).ToNot(HaveOccurred())
	return int(info.Sys().(*syscall.Stat_t).Uid)
}

// failingReader serves data and then fails with err instead of returning io.EOF.
type failingReader struct {
	data io.Reader
	err  error
}

func (f *failingReader) Read(p []byte) (int, error) {
	n, err := f.data.Read(p)
	if errors.Is(err, io.EOF) {
		return n, f.err
	}
	return n, err
}

// countingReader records whether the underlying reader was consumed until io.EOF.
type countingReader struct {
	r   io.Reader
	eof bool
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if errors.Is(err, io.EOF) {
		c.eof = true
	}
	return n, err
}

var _ = Describe("Apply", func() {
	const owner = 4242
	acceptAll := func(*tar.Header) (bool, error) { return true, nil }
	var dest string

	BeforeEach(func() {
		dest = GinkgoT().TempDir()
	})

	AfterEach(func() {
		Expect(os.RemoveAll(dest)).To(Succeed())
	})

	It("preserves the owners recorded in the archive by default", func() {
		_, err := containerd.Apply(context.Background(), dest, ownedTar(owner, owner), acceptAll)

		if os.Geteuid() == 0 {
			Expect(err).ToNot(HaveOccurred())
			Expect(ownerOf(filepath.Join(dest, "file"))).To(Equal(owner))
		} else {
			// Only root can hand files to other users: unprivileged callers fail
			// rather than silently producing files with the wrong owner.
			Expect(err).To(HaveOccurred())
		}
	})

	It("keeps the files owned by the current user with WithNoSameOwner", func() {
		_, err := containerd.Apply(context.Background(), dest, ownedTar(owner, owner), acceptAll, containerd.WithNoSameOwner())
		Expect(err).ToNot(HaveOccurred())

		Expect(ownerOf(filepath.Join(dest, "file"))).To(Equal(os.Geteuid()))
		data, err := os.ReadFile(filepath.Join(dest, "file"))
		Expect(err).ToNot(HaveOccurred())
		Expect(string(data)).To(Equal("data\n"))
	})

	Describe("read errors after the tar end-of-archive marker", func() {
		var readErr error

		BeforeEach(func() {
			readErr = errors.New("simulated read failure")
		})

		It("returns the read error hidden behind the end of the tar stream", func() {
			r := &failingReader{data: ownedTar(os.Geteuid(), os.Getegid()), err: readErr}

			_, err := containerd.Apply(context.Background(), dest, r, acceptAll, containerd.WithNoSameOwner())
			Expect(err).To(MatchError(ContainSubstring("reading image tar stream")))
		})

		It("returns the read error when the stream ends without a tar trailer", func() {
			var buf bytes.Buffer
			tw := tar.NewWriter(&buf)
			Expect(tw.WriteHeader(&tar.Header{Name: "file", Typeflag: tar.TypeReg, Mode: 0o644, Size: 0})).To(Succeed())
			// No tw.Close(): the end-of-archive marker is never written.
			r := &failingReader{data: bytes.NewReader(buf.Bytes()), err: readErr}

			_, err := containerd.Apply(context.Background(), dest, r, acceptAll, containerd.WithNoSameOwner())
			Expect(err).To(MatchError(ContainSubstring("applying image tar stream")))
		})

		It("drains the remaining stream after the tar end-of-archive marker", func() {
			trailing := bytes.Repeat([]byte{0}, 64*1024)
			data := io.MultiReader(ownedTar(os.Geteuid(), os.Getegid()), bytes.NewReader(trailing))
			r := &countingReader{r: data}

			_, err := containerd.Apply(context.Background(), dest, r, acceptAll, containerd.WithNoSameOwner())
			Expect(err).ToNot(HaveOccurred())
			Expect(r.eof).To(BeTrue(), "reader should be consumed until EOF")
		})
	})
})
