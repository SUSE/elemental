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

var _ = Describe("Apply", func() {
	const owner = 4242
	acceptAll := func(*tar.Header) (bool, error) { return true, nil }

	It("preserves the owners recorded in the archive by default", func() {
		dest := GinkgoT().TempDir()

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
		dest := GinkgoT().TempDir()

		_, err := containerd.Apply(context.Background(), dest, ownedTar(owner, owner), acceptAll, containerd.WithNoSameOwner())
		Expect(err).ToNot(HaveOccurred())

		Expect(ownerOf(filepath.Join(dest, "file"))).To(Equal(os.Geteuid()))
		data, err := os.ReadFile(filepath.Join(dest, "file"))
		Expect(err).ToNot(HaveOccurred())
		Expect(string(data)).To(Equal("data\n"))
	})
})
