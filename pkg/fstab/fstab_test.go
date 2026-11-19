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

package fstab_test

import (
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/format"

	"github.com/suse/elemental/v3/pkg/fstab"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/sys"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

func TestFstabSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Fstab test suite")
}

const fstabFile = `/dev/device   /     ext2  ro,defaults             0 1
LABEL=mylabel /data btrfs defaults,subvol=/@/data 0 0
UUID=afadf    /etc  btrfs defaults,subvol=/@/etc  0 0
`

const updatedFstab = `/dev/device /     ext2  ro,defaults                     0 1
UUID=uuid   /data btrfs defaults,subvol=/@/new/data     0 0
UUID=afadf  /etc  btrfs defaults,subvol=/@/new/path/etc 0 0
`

var _ = Describe("Fstab", Label("fstab"), func() {
	var tfs vfs.FS
	var s *sys.System
	var cleanup func()
	var err error
	var lines []fstab.Line
	BeforeEach(func() {
		tfs, cleanup, err = sysmock.TestFS(nil)
		Expect(err).NotTo(HaveOccurred())
		s, err = sys.NewSystem(sys.WithFS(tfs), sys.WithLogger(log.New(log.WithDiscardAll())))
		Expect(err).NotTo(HaveOccurred())
		Expect(vfs.MkdirAll(tfs, "/etc", vfs.DirPerm)).To(Succeed())

		lines = []fstab.Line{{
			Device:     "/dev/device",
			MountPoint: "/",
			FileSystem: "ext2",
			Options:    []string{"ro", "defaults"},
			FsckOrder:  1,
		}, {
			Device:     "LABEL=mylabel",
			MountPoint: "/data",
			FileSystem: "btrfs",
			Options:    []string{"defaults", "subvol=/@/data"},
		}, {
			Device:     "UUID=afadf",
			MountPoint: "/etc",
			FileSystem: "btrfs",
			Options:    []string{"defaults", "subvol=/@/etc"},
		}}
		format.TruncatedDiff = false
	})
	AfterEach(func() {
		cleanup()
	})
	It("creates an fstab file with the given lines", func() {
		Expect(fstab.Write(s, fstab.File, lines)).To(Succeed())
		data, err := tfs.ReadFile(fstab.File)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal(fstabFile))
	})
	It("fails to write fstab file on a read-only filesystem", func() {
		tfs, err := sysmock.ReadOnlyTestFS(tfs)
		Expect(err).NotTo(HaveOccurred())
		s, err = sys.NewSystem(sys.WithFS(tfs), sys.WithLogger(log.New(log.WithDiscardAll())))
		Expect(err).NotTo(HaveOccurred())

		err = fstab.Write(s, fstab.File, lines)
		Expect(err).To(HaveOccurred())
		Expect(err).To(MatchError("creating file: Create /etc/fstab: operation not permitted"))
	})
	It("updates the fstab file with a new line", func() {
		Expect(fstab.Write(s, fstab.File, lines)).To(Succeed())
		Expect(fstab.Update(
			s, fstab.File, []fstab.Line{
				{MountPoint: "/etc"}, {MountPoint: "/data"},
			}, []fstab.Line{
				{
					Device:     "UUID=afadf",
					MountPoint: "/etc",
					FileSystem: "btrfs",
					Options:    []string{"defaults", "subvol=/@/new/path/etc"},
				},
				{
					Device:     "UUID=uuid",
					MountPoint: "/data",
					FileSystem: "btrfs",
					Options:    []string{"defaults", "subvol=/@/new/data"},
				},
			},
		)).To(Succeed())
		data, err := tfs.ReadFile(fstab.File)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal(updatedFstab))
	})
	It("keeps comment and blank lines when updating", func() {
		Expect(fstab.Write(s, fstab.File, lines)).To(Succeed())
		orig, err := tfs.ReadFile(fstab.File)
		Expect(err).NotTo(HaveOccurred())
		entries := strings.SplitAfter(string(orig), "\n")
		Expect(len(entries)).To(BeNumerically(">", 2))

		header := "# added by another tool\n#\tdevice\tmountpoint\n"
		middle := "\n\t# a comment\tbetween entries\n"
		trailer := "\n  # trailing comment\n"
		withComments := header + entries[0] + middle + strings.Join(entries[1:], "") + trailer
		Expect(tfs.WriteFile(fstab.File, []byte(withComments), 0644)).To(Succeed())

		By("writing the file back unchanged when no line matches")
		Expect(fstab.Update(
			s, fstab.File, []fstab.Line{{MountPoint: "/not/there"}}, []fstab.Line{{MountPoint: "/not/there"}},
		)).To(Succeed())
		data, err := tfs.ReadFile(fstab.File)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(HavePrefix(header))
		Expect(string(data)).To(ContainSubstring(middle))
		Expect(string(data)).To(HaveSuffix(trailer))
		Expect(strings.Fields(string(data))).To(Equal(strings.Fields(withComments)))

		By("replacing the matching entry only")
		Expect(fstab.Update(
			s, fstab.File, []fstab.Line{{MountPoint: "/etc"}}, []fstab.Line{{
				Device: "UUID=afadf", MountPoint: "/etc", FileSystem: "btrfs",
				Options: []string{"defaults", "subvol=/@/new/path/etc"},
			}},
		)).To(Succeed())
		data, err = tfs.ReadFile(fstab.File)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(HavePrefix(header))
		Expect(string(data)).To(ContainSubstring(middle))
		Expect(string(data)).To(HaveSuffix(trailer))
		Expect(string(data)).To(ContainSubstring("subvol=/@/new/path/etc"))
		Expect(strings.Count(string(data), "\n")).To(Equal(strings.Count(withComments, "\n")))
	})
	It("aligns entries across comment and blank lines", func() {
		in := "UUID=a-long-device / btrfs defaults 0 0\n" +
			"#\tcomment\twith tabs\n" +
			"\n" +
			"UUID=b /home xfs defaults 0 0\n"
		Expect(tfs.WriteFile(fstab.File, []byte(in), 0644)).To(Succeed())
		Expect(fstab.Update(
			s, fstab.File, []fstab.Line{{MountPoint: "/not/there"}}, []fstab.Line{{MountPoint: "/not/there"}},
		)).To(Succeed())
		data, err := tfs.ReadFile(fstab.File)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal(
			"UUID=a-long-device /     btrfs defaults 0 0\n" +
				"#\tcomment\twith tabs\n" +
				"\n" +
				"UUID=b             /home xfs   defaults 0 0\n",
		))
	})
	It("does not replace a commented entry", func() {
		commented := "#UUID=afadf /etc btrfs defaults,subvol=/@/old/path/etc 0 0\n"
		Expect(tfs.WriteFile(fstab.File, []byte(commented), 0644)).To(Succeed())
		Expect(fstab.Update(
			s, fstab.File, []fstab.Line{{}}, []fstab.Line{{
				Device: "UUID=afadf", MountPoint: "/etc", FileSystem: "btrfs",
				Options: []string{"defaults", "subvol=/@/new/path/etc"},
			}},
		)).To(Succeed())
		data, err := tfs.ReadFile(fstab.File)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal(commented))
	})
	It("fails to update fstab file on a read-only filesystem", func() {
		Expect(fstab.Write(s, fstab.File, lines)).To(Succeed())
		tfs, err := sysmock.ReadOnlyTestFS(tfs)
		Expect(err).NotTo(HaveOccurred())
		s, err = sys.NewSystem(sys.WithFS(tfs), sys.WithLogger(log.New(log.WithDiscardAll())))
		Expect(err).NotTo(HaveOccurred())

		err = fstab.Update(s, fstab.File, lines, lines)
		Expect(err).To(HaveOccurred())
		Expect(err).To(MatchError("opening file: OpenFile /etc/fstab: operation not permitted"))
	})
})
