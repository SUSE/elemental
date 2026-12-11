/*
Copyright © 2022-2026 SUSE LLC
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

package bootloader_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/pkg/bootloader"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/sys"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

var _ = Describe("Grub tests", Label("bootloader", "grub"), func() {
	var tfs vfs.FS
	var s *sys.System
	var cleanup func()
	var grub *bootloader.Grub
	var runner *sysmock.Runner
	var syscall *sysmock.Syscall
	var mounter *sysmock.Mounter
	var i bootloader.InstallCtx
	var extensionBytes []byte
	BeforeEach(func() {
		var err error
		tfs, cleanup, err = sysmock.TestFS(map[string]any{
			"/dev/pts/empty": []byte{},
			"/proc/empty":    []byte{},
			"/sys/empty":     []byte{},
		})
		extensionBytes = []byte("this is an extension")

		Expect(err).NotTo(HaveOccurred())

		runner = sysmock.NewRunner()
		syscall = &sysmock.Syscall{}
		mounter = sysmock.NewMounter()
		s, err = sys.NewSystem(
			sys.WithSyscall(syscall),
			sys.WithRunner(runner),
			sys.WithFS(tfs),
			sys.WithLogger(log.New(log.WithDiscardAll())),
			sys.WithMounter(mounter),
		)
		Expect(err).NotTo(HaveOccurred())

		runner.SideEffect = func(command string, args ...string) ([]byte, error) {
			switch filepath.Base(command) {
			case "grub2-editenv":
				path := args[0]
				switch args[1] {
				case "set":
					// Write args to the file
					content := strings.Join(args[2:], "\n")
					err := tfs.WriteFile(path, []byte(content), vfs.FilePerm)
					Expect(err).NotTo(HaveOccurred())
				case "list":
					return tfs.ReadFile(path)
				}
				return nil, nil
			case "rsync":
				return nil, nil
			}

			return nil, fmt.Errorf("command '%s', %w", command, errors.ErrUnsupported)
		}

		grub = bootloader.NewGrub(s)

		// Setup GRUB and EFI dirs
		Expect(vfs.MkdirAll(tfs, "/target/dir/usr/share/efi/x86_64", vfs.DirPerm)).To(Succeed())
		Expect(vfs.MkdirAll(tfs, "/target/dir/usr/share/efi/aarch64", vfs.DirPerm)).To(Succeed())
		Expect(vfs.MkdirAll(tfs, "/target/dir/usr/share/grub2/x86_64-efi", vfs.DirPerm)).To(Succeed())
		Expect(vfs.MkdirAll(tfs, "/target/dir/usr/share/grub2/arm64-efi", vfs.DirPerm)).To(Succeed())

		Expect(tfs.WriteFile("/target/dir/usr/share/efi/x86_64/shim-opensuse.efi", []byte("x86_64 shim-opensuse.efi"), vfs.FilePerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/usr/share/efi/x86_64/MokManager.efi", []byte("x86_64 MokManager.efi"), vfs.FilePerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/usr/share/grub2/x86_64-efi/grub.efi", []byte("x86_64 grub.efi"), vfs.FilePerm)).To(Succeed())

		Expect(tfs.Symlink("/target/dir/usr/share/efi/x86_64/shim-opensuse.efi", "/target/dir/usr/share/efi/x86_64/shim.efi")).To(Succeed())
		Expect(tfs.Symlink("/target/dir/usr/share/grub2/x86_64-efi/grub.efi", "/target/dir/usr/share/efi/x86_64/grub.efi")).To(Succeed())

		// Setup /etc/os-release file with openSUSE tumbleweed ID
		Expect(vfs.MkdirAll(tfs, "/target/dir/etc", vfs.DirPerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/etc/os-release", []byte("ID=opensuse-tumbleweed\nNAME=openSUSE Tumbleweed"), vfs.FilePerm)).To(Succeed())
		// Setup kernel dirs
		Expect(vfs.MkdirAll(tfs, "/target/dir/usr/lib/modules/6.14.4-1-default", vfs.DirPerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/usr/lib/modules/6.14.4-1-default/vmlinuz", []byte("6.14.4-1-default vmlinux"), vfs.FilePerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/usr/lib/modules/6.14.4-1-default/.vmlinuz.hmac", []byte("6.14.4-1-default .vmlinux.hmac"), vfs.FilePerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/usr/lib/modules/6.14.4-1-default/initrd", []byte("6.14.4-1-default initrd"), vfs.FilePerm)).To(Succeed())
		// Setup an initrd extension
		Expect(vfs.MkdirAll(tfs, "/tmp/extensions", vfs.DirPerm)).To(Succeed())
		Expect(tfs.WriteFile("/tmp/extensions/initrdExt", extensionBytes, vfs.FilePerm)).To(Succeed())

		// Define the bootloader install parameters
		i = bootloader.InstallCtx{
			RootDir:          "/target/dir",
			Target:           "/target/dir/boot",
			ESPLabel:         "EFI",
			EntryID:          "1",
			KernelCmdline:    "kernel-cmdline",
			InitrdExtensions: []string{"/tmp/extensions/initrdExt"},
		}
	})
	AfterEach(func() {
		cleanup()
	})

	It("Copies EFI applications to ESP", func() {
		// without providing a recovery kernel cmdline the recovery entry is not created
		err := grub.Install(i)
		Expect(err).ToNot(HaveOccurred())

		// Shim, MokManager and grub.efi should exist.
		Expect(vfs.Exists(tfs, "/target/dir/boot/EFI/ELEMENTAL/bootx64.efi")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/EFI/ELEMENTAL/MokManager.efi")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/EFI/ELEMENTAL/grub.efi")).To(BeTrue())

		// Kernel and initrd exist
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/vmlinuz")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/.vmlinuz.hmac")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/initrd")).To(BeTrue())
		// Initrd extension is pre-appended
		data, err := tfs.ReadFile("/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/initrd")
		Expect(err).NotTo(HaveOccurred())
		Expect(data[:len(extensionBytes)]).To(Equal(extensionBytes))

		// Grub env and loader entries files exist, no recovery entry
		Expect(vfs.Exists(tfs, "/target/dir/boot/grubenv")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/active")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/recovery")).To(BeFalse())
	})
	It("Installs a kernel without hmac if FIPS is not enabled", func() {
		Expect(tfs.Remove("/target/dir/usr/lib/modules/6.14.4-1-default/.vmlinuz.hmac")).To(Succeed())

		Expect(grub.Install(i)).To(Succeed())

		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/vmlinuz")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/.vmlinuz.hmac")).To(BeFalse())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/initrd")).To(BeTrue())
	})
	DescribeTable("Fails to install a kernel without hmac if FIPS is enabled",
		func(cmdline, recCmdline string) {
			Expect(tfs.Remove("/target/dir/usr/lib/modules/6.14.4-1-default/.vmlinuz.hmac")).To(Succeed())
			i.KernelCmdline = cmdline
			i.RecKernelCmdline = recCmdline

			err := grub.Install(i)
			Expect(err).To(MatchError(ContainSubstring("installing kernel+initrd: finding kernel hmac")))
		},
		Entry("in the kernel command line", "console=ttyS0 fips=1 boot=LABEL=EFI", ""),
		Entry("in the recovery kernel command line", "console=ttyS0", "console=ttyS0 fips=1"),
	)
	It("Fails to install a live kernel without hmac if FIPS is enabled", func() {
		Expect(tfs.Remove("/target/dir/usr/lib/modules/6.14.4-1-default/.vmlinuz.hmac")).To(Succeed())
		i.Target = "/iso/dir"
		i.KernelCmdline = "fips=1"

		err := grub.InstallLive(i)
		Expect(err).To(MatchError(ContainSubstring("installing kernel+initrd: finding kernel hmac")))
	})
	It("Mirrors the kernel device trees to the ESP", func() {
		dtbDir := "/target/dir/usr/lib/modules/6.14.4-1-default/dtb"
		Expect(vfs.MkdirAll(tfs, filepath.Join(dtbDir, "starfive"), vfs.DirPerm)).To(Succeed())
		Expect(tfs.WriteFile(filepath.Join(dtbDir, "starfive", "jh7110-starfive-visionfive-2-v1.3b.dtb"), []byte("dtb"), vfs.FilePerm)).To(Succeed())

		Expect(grub.Install(i)).To(Succeed())

		src, err := tfs.RawPath(dtbDir)
		Expect(err).NotTo(HaveOccurred())
		target, err := tfs.RawPath("/target/dir/boot/dtb")
		Expect(err).NotTo(HaveOccurred())
		Expect(runner.IncludesCmds([][]string{{
			"rsync", "--archive", "--recursive", "--no-links", "--delete", src + "/", target + "/",
		}})).To(Succeed())
		Expect(vfs.IsDir(tfs, "/target/dir/boot/dtb")).To(BeTrue())
	})
	It("Mirrors the kernel device trees to the LiveOS image", func() {
		dtbDir := "/target/dir/usr/lib/modules/6.14.4-1-default/dtb"
		Expect(vfs.MkdirAll(tfs, dtbDir, vfs.DirPerm)).To(Succeed())
		i.Target = "/iso/dir"

		Expect(grub.InstallLive(i)).To(Succeed())

		src, err := tfs.RawPath(dtbDir)
		Expect(err).NotTo(HaveOccurred())
		target, err := tfs.RawPath("/iso/dir/dtb")
		Expect(err).NotTo(HaveOccurred())
		Expect(runner.IncludesCmds([][]string{{
			"rsync", "--archive", "--recursive", "--no-links", "--delete", src + "/", target + "/",
		}})).To(Succeed())
	})
	It("Leaves the ESP device trees untouched if the kernel ships none", func() {
		Expect(grub.Install(i)).To(Succeed())

		target, err := tfs.RawPath("/target/dir/boot/dtb")
		Expect(err).NotTo(HaveOccurred())
		for _, cmd := range runner.GetCmds() {
			Expect(cmd).NotTo(ContainElement(target + "/"))
		}
		Expect(vfs.Exists(tfs, "/target/dir/boot/dtb")).To(BeFalse())
	})
	It("Fails if the device trees can't be synced to the ESP", func() {
		dtbDir := "/target/dir/usr/lib/modules/6.14.4-1-default/dtb"
		Expect(vfs.MkdirAll(tfs, dtbDir, vfs.DirPerm)).To(Succeed())
		src, err := tfs.RawPath(dtbDir)
		Expect(err).NotTo(HaveOccurred())

		runner.SideEffect = func(command string, args ...string) ([]byte, error) {
			switch filepath.Base(command) {
			case "rsync":
				if slices.Contains(args, src+"/") {
					return nil, fmt.Errorf("rsync failed")
				}
				return nil, nil
			case "grub2-editenv":
				return nil, nil
			}
			return nil, fmt.Errorf("command '%s', %w", command, errors.ErrUnsupported)
		}

		err = grub.Install(i)
		Expect(err).To(MatchError(ContainSubstring("installing device trees: syncing device trees")))
	})
	It("Installs grub for LiveOS image", func() {
		i.Target = "/iso/dir"
		err := grub.InstallLive(i)
		Expect(err).ToNot(HaveOccurred())

		// Shim, MokManager and grub.efi should exist.
		Expect(vfs.Exists(tfs, "/iso/dir/EFI/BOOT/bootx64.efi")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/iso/dir/EFI/BOOT/MokManager.efi")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/iso/dir/EFI/BOOT/grub.efi")).To(BeTrue())

		// Kernel and initrd exist
		Expect(vfs.Exists(tfs, "/iso/dir/boot/opensuse-tumbleweed/6.14.4-1-default/vmlinuz")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/iso/dir/boot/opensuse-tumbleweed/6.14.4-1-default/.vmlinuz.hmac")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/iso/dir/boot/opensuse-tumbleweed/6.14.4-1-default/initrd")).To(BeTrue())

		// Grub config is written
		Expect(vfs.Exists(tfs, "/iso/dir/EFI/BOOT/grub.cfg")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/iso/dir/boot/grub2/grub.cfg")).To(BeTrue())
	})
	It("Fails with an error if initrd is not found", func() {
		// Remove initrd
		err := tfs.Remove("/target/dir/usr/lib/modules/6.14.4-1-default/initrd")
		Expect(err).ToNot(HaveOccurred())

		err = grub.Install(i)
		Expect(err).To(HaveOccurred())
		Expect(err).To(MatchError("installing kernel+initrd: finding initrd path: initrd not found"))
	})
	It("Installs grub for netboot from a LiveOS tree", func() {
		i.Target = "/iso/dir"
		Expect(grub.InstallLive(i)).To(Succeed())

		err := grub.InstallNetboot(bootloader.InstallCtx{
			RootDir:       "/iso/dir",
			Target:        "/netboot/dir",
			KernelCmdline: "root=live:http://server/installer.iso rd.neednet=1",
		})
		Expect(err).ToNot(HaveOccurred())

		// Shim, MokManager and grub.efi are copied from the live tree
		Expect(vfs.Exists(tfs, "/netboot/dir/EFI/BOOT/bootx64.efi")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/netboot/dir/EFI/BOOT/MokManager.efi")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/netboot/dir/EFI/BOOT/grub.efi")).To(BeTrue())

		// Kernel and initrd are flattened into /boot and world readable
		Expect(vfs.Exists(tfs, "/netboot/dir/boot/vmlinuz")).To(BeTrue())
		info, err := tfs.Stat("/netboot/dir/boot/initrd")
		Expect(err).ToNot(HaveOccurred())
		Expect(info.Mode().Perm()).To(Equal(os.FileMode(0o644)))

		// Grub config is written to both locations with the full boot entry
		data, err := tfs.ReadFile("/netboot/dir/EFI/BOOT/grub.cfg")
		Expect(err).ToNot(HaveOccurred())
		Expect(string(data)).To(ContainSubstring(`menuentry "Elemental (Netboot Installer)"`))
		Expect(string(data)).To(ContainSubstring("linux /boot/vmlinuz root=live:http://server/installer.iso rd.neednet=1"))
		Expect(string(data)).To(ContainSubstring("initrd /boot/initrd"))

		data, err = tfs.ReadFile("/netboot/dir/boot/grub2/grub.cfg")
		Expect(err).ToNot(HaveOccurred())
		Expect(string(data)).To(ContainSubstring(`menuentry "Elemental (Netboot Installer)"`))
		Expect(string(data)).To(ContainSubstring("linux /boot/vmlinuz root=live:http://server/installer.iso rd.neednet=1"))
		Expect(string(data)).To(ContainSubstring("initrd /boot/initrd"))
	})
	It("Installs grub for netboot from a LiveOS tree with a non-vmlinuz kernel", func() {
		i.Target = "/iso/dir"
		Expect(grub.InstallLive(i)).To(Succeed())

		// aarch64 kernels are shipped as 'Image' rather than 'vmlinuz'
		kernelDir := "/iso/dir/boot/opensuse-tumbleweed/6.14.4-1-default"
		Expect(tfs.Rename(filepath.Join(kernelDir, "vmlinuz"), filepath.Join(kernelDir, "Image"))).To(Succeed())

		err := grub.InstallNetboot(bootloader.InstallCtx{
			RootDir:       "/iso/dir",
			Target:        "/netboot/dir",
			KernelCmdline: "root=live:http://server/installer.iso rd.neednet=1",
		})
		Expect(err).ToNot(HaveOccurred())

		// The kernel is found regardless of its name and always flattened as vmlinuz
		Expect(vfs.Exists(tfs, "/netboot/dir/boot/vmlinuz")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/netboot/dir/boot/initrd")).To(BeTrue())

		data, err := tfs.ReadFile("/netboot/dir/EFI/BOOT/grub.cfg")
		Expect(err).ToNot(HaveOccurred())
		Expect(string(data)).To(ContainSubstring("linux /boot/vmlinuz root=live:http://server/installer.iso rd.neednet=1"))
		Expect(string(data)).To(ContainSubstring("initrd /boot/initrd"))
	})
	It("Fails to create grub for netboot if tree has no kernel", func() {
		err := grub.InstallNetboot(bootloader.InstallCtx{RootDir: "/empty/dir", Target: "/netboot/dir"})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("installing netboot kernel+initrd: finding kernel"))
	})
	It("Fails to create grub for netboot if tree has no initrd", func() {
		i.Target = "/iso/dir"
		Expect(grub.InstallLive(i)).To(Succeed())
		Expect(tfs.Remove("/iso/dir/boot/opensuse-tumbleweed/6.14.4-1-default/initrd")).To(Succeed())

		err := grub.InstallNetboot(bootloader.InstallCtx{RootDir: "/iso/dir", Target: "/netboot/dir"})
		Expect(err).To(HaveOccurred())
		Expect(err).To(MatchError("installing netboot kernel+initrd: finding initrd path: initrd not found"))
	})
	It("Leaves old snapshots and overwrites 'active' entry", func() {
		i.EntryID = "1"
		i.KernelCmdline = "snapshot1"
		i.RecKernelCmdline = "recovery cmdline"
		err := grub.Install(i)
		Expect(err).ToNot(HaveOccurred())

		i.EntryID = "2"
		i.KernelCmdline = "snapshot2"
		err = grub.Install(i)
		Expect(err).ToNot(HaveOccurred())

		// Entries 1, 2 and 'active' should exist
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/1")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/2")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/active")).To(BeTrue())

		// 'active' entry should point to snapshot 2
		activeEntry, err := tfs.ReadFile("/target/dir/boot/loader/entries/active")
		Expect(err).ToNot(HaveOccurred())
		Expect(strings.SplitSeq(string(activeEntry), "\n")).To(ContainElement("cmdline=snapshot2"))

		// entry 1 should point to snapshot 1
		entry1, err := tfs.ReadFile("/target/dir/boot/loader/entries/1")
		Expect(err).ToNot(HaveOccurred())
		Expect(strings.SplitSeq(string(entry1), "\n")).To(ContainElement("cmdline=snapshot1"))

		// entry 2 should point to snapshot 1
		entry2, err := tfs.ReadFile("/target/dir/boot/loader/entries/2")
		Expect(err).ToNot(HaveOccurred())
		Expect(strings.SplitSeq(string(entry2), "\n")).To(ContainElement("cmdline=snapshot2"))

		// entries should read "active 2 1 recovery"
		entries, err := tfs.ReadFile("/target/dir/boot/grubenv")
		Expect(err).ToNot(HaveOccurred())
		Expect(string(entries)).To(Equal("entries=active 2 1 recovery"))
	})
	It("Prunes old snapshots", func() {
		// "Install" older (6.6.99) kernel
		Expect(vfs.MkdirAll(tfs, "/target/dir/boot/opensuse-tumbleweed/6.6.99-1-default", vfs.DirPerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/boot/opensuse-tumbleweed/6.6.99-1-default/vmlinuz", []byte("6.6.99-1-default vmlinux"), vfs.FilePerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/boot/opensuse-tumbleweed/6.6.99-1-default/.vmlinuz.hmac", []byte("6.6.99-1-default vmlinux"), vfs.FilePerm)).To(Succeed())
		Expect(tfs.WriteFile("/target/dir/boot/opensuse-tumbleweed/6.6.99-1-default/initrd", []byte("6.6.99-1-default vmlinux"), vfs.FilePerm)).To(Succeed())

		i.EntryID = "1"
		i.KernelCmdline = "snapshot1"
		i.RecKernelCmdline = "recoverycmd"
		err := grub.Install(i)
		Expect(err).ToNot(HaveOccurred())

		i.EntryID = "2"
		i.KernelCmdline = "snapshot2"
		i.RecKernelCmdline = "recoverycmd"
		err = grub.Install(i)
		Expect(err).ToNot(HaveOccurred())

		// Entries 1, 2, 'active' and 'recovery' should exist
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/1")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/2")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/active")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/recovery")).To(BeTrue())

		// 'active' entry should point to snapshot 2
		activeEntry, err := tfs.ReadFile("/target/dir/boot/loader/entries/active")
		Expect(err).ToNot(HaveOccurred())
		Expect(strings.SplitSeq(string(activeEntry), "\n")).To(ContainElement("cmdline=snapshot2"))

		// entry 1 should point to snapshot 1
		entry1, err := tfs.ReadFile("/target/dir/boot/loader/entries/1")
		Expect(err).ToNot(HaveOccurred())
		Expect(strings.SplitSeq(string(entry1), "\n")).To(ContainElement("cmdline=snapshot1"))

		// entry 2 should point to snapshot 1
		entry2, err := tfs.ReadFile("/target/dir/boot/loader/entries/2")
		Expect(err).ToNot(HaveOccurred())
		Expect(strings.SplitSeq(string(entry2), "\n")).To(ContainElement("cmdline=snapshot2"))

		// 'recovery' entry should include cmdline=recoverycmd
		recoveryEntry, err := tfs.ReadFile("/target/dir/boot/loader/entries/recovery")
		Expect(err).ToNot(HaveOccurred())
		Expect(strings.SplitSeq(string(recoveryEntry), "\n")).To(ContainElement("cmdline=recoverycmd"))

		// entries should read "active 2 1 recovery"
		entries, err := tfs.ReadFile("/target/dir/boot/grubenv")
		Expect(err).ToNot(HaveOccurred())
		Expect(string(entries)).To(Equal("entries=active 2 1 recovery"))

		// Prune snapshot 1 (keep 2)
		err = grub.Prune("/target/dir", "/target/dir/boot", []int{2})
		Expect(err).ToNot(HaveOccurred())

		entries, err = tfs.ReadFile("/target/dir/boot/grubenv")
		Expect(err).ToNot(HaveOccurred())
		Expect(entries).To(Equal([]byte("entries=active 2 recovery")))

		// Old boot entries and kernel/initrd are removed
		Expect(vfs.Exists(tfs, "/target/dir/boot/loader/entries/1")).To(BeFalse())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.6.99-1-default/vmlinuz")).To(BeFalse())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.6.99-1-default/.vmlinuz.hmac")).To(BeFalse())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.6.99-1-default/initrd")).To(BeFalse())

		// Kernel and initrd exist
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/vmlinuz")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/.vmlinuz.hmac")).To(BeTrue())
		Expect(vfs.Exists(tfs, "/target/dir/boot/opensuse-tumbleweed/6.14.4-1-default/initrd")).To(BeTrue())
	})
})
