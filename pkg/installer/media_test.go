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

package installer_test

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.yaml.in/yaml/v3"

	"github.com/suse/elemental/v3/pkg/bootloader"
	"github.com/suse/elemental/v3/pkg/deployment"
	"github.com/suse/elemental/v3/pkg/installer"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/sys"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

func TestInstallerMediaSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "InstallerMedia test suite")
}

// dtbBootloader installs device trees to the live media, as GRUB does for kernels shipping them
type dtbBootloader struct {
	*bootloader.None
	fs vfs.FS
}

func (b dtbBootloader) InstallLive(i bootloader.InstallCtx) error {
	dir := filepath.Join(i.Target, bootloader.DeviceTreesDir, "starfive")
	if err := vfs.MkdirAll(b.fs, dir, vfs.DirPerm); err != nil {
		return err
	}
	return b.fs.WriteFile(filepath.Join(dir, "jh7110-starfive-visionfive-2-v1.3b.dtb"), []byte("dtb"), vfs.FilePerm)
}

var _ = Describe("InstallerMedia", Label("installermedia"), func() {
	var runner *sysmock.Runner
	var fs vfs.FS
	var cleanup func()
	var s *sys.System
	var d *deployment.Deployment

	var sideEffects map[string]func(...string) ([]byte, error)
	BeforeEach(func() {
		var err error
		runner = sysmock.NewRunner()
		sideEffects = map[string]func(...string) ([]byte, error){}
		fs, cleanup, err = sysmock.TestFS(map[string]any{
			"/dev/device":  []byte{},
			"/dev/device1": []byte{},
			"/dev/device2": []byte{},
		})
		Expect(err).ToNot(HaveOccurred())
		s, err = sys.NewSystem(
			sys.WithRunner(runner), sys.WithFS(fs),
			sys.WithLogger(log.New(log.WithDiscardAll())),
		)
		Expect(err).NotTo(HaveOccurred())
		d = deployment.DefaultDeployment()
		d.Installer = deployment.LiveInstaller{}
		runner.SideEffect = func(cmd string, args ...string) ([]byte, error) {
			if f := sideEffects[cmd]; f != nil {
				return f(args...)
			}
			return runner.ReturnValue, runner.ReturnError
		}
		Expect(vfs.MkdirAll(fs, "/some/dir", vfs.DirPerm)).To(Succeed())
	})
	AfterEach(func() {
		cleanup()
	})
	It("Creates an installation ISO", func() {
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			Expect(fs.WriteFile("/some/dir/build/installer.iso", []byte("data"), vfs.FilePerm)).To(Succeed())
			return []byte{}, nil
		}

		d.SourceOS = deployment.NewDirSrc("/some/root")
		d.Installer.OverlayTree = deployment.NewDirSrc("/some/dir/iso-overlay")
		d.Installer.CfgScript = "/some/dir/config-live.sh"
		d.Installer.KernelCmdline = "console=ttyS0"
		d.BootConfig = &deployment.BootConfig{
			Bootloader:       "grub",
			InitrdExtensions: []string{"/some/dir/initrdExt"},
		}

		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))

		iso.OutputDir = "/some/dir/build"
		d.CfgScript = "/some/dir/config.sh"
		d.OverlayTree = deployment.NewDirSrc("/some/dir/install-overlay")

		Expect(vfs.MkdirAll(fs, "/some/dir/iso-overlay", vfs.DirPerm)).To(Succeed())
		Expect(vfs.MkdirAll(fs, "/some/dir/install-overlay", vfs.DirPerm)).To(Succeed())
		Expect(fs.WriteFile("/some/dir/config-live.sh", []byte("live config script"), vfs.FilePerm)).To(Succeed())
		Expect(fs.WriteFile("/some/dir/config.sh", []byte("install config script"), vfs.FilePerm)).To(Succeed())
		Expect(fs.WriteFile("/some/dir/initrdExt", []byte("initrd extension"), vfs.FilePerm)).To(Succeed())

		Expect(iso.Build(d)).To(Succeed())
		Expect(runner.MatchMilestones([][]string{
			{"mksquashfs", "/some/dir/build/elemental-installer/osroot", "/some/dir/build/elemental-installer/liveroot/LiveOS/squashfs.img"},
			{"mkfs.vfat", "-n", "EFI", "/some/dir/build/elemental-installer/esp.img"},
			{"mcopy", "-s", "-i", "/some/dir/build/elemental-installer/esp.img", "/some/dir/build/elemental-installer/esp/EFI", "::"},
			{"xorriso", "-volid", "LIVE", "-padding", "0", "-outdev", "/some/dir/build/installer.iso"},
		})).To(Succeed())
	})
	It("Creates a sparse qcow2 installation disk image", func() {
		sideEffects["systemd-repart"] = func(args ...string) ([]byte, error) {
			return []byte("[]"), nil
		}
		sideEffects["qemu-img"] = func(args ...string) ([]byte, error) {
			Expect(fs.WriteFile("/some/dir/build/installer.qcow2", []byte("data"), vfs.FilePerm)).To(Succeed())
			return []byte{}, nil
		}

		d = deployment.New(deployment.WithRecoveryPartition(0))
		d.Installer = deployment.LiveInstaller{}
		d.SourceOS = deployment.NewDirSrc("/some/root")
		disk := installer.NewMedia(
			context.Background(), s, installer.Disk,
			installer.WithBootloader(bootloader.NewNone(s)),
			installer.WithDiskFormat(installer.FormatQCOW2),
		)
		disk.OutputDir = "/some/dir/build"

		Expect(disk.Build(d)).To(Succeed())
		Expect(runner.MatchMilestones([][]string{
			{"systemd-repart", "--json=pretty"},
			{"qemu-img", "convert", "-f", "raw", "-O", "qcow2", "/some/dir/build/elemental-installer/disk.raw", "/some/dir/build/installer.qcow2"},
		})).To(Succeed())
		Expect(vfs.Exists(fs, "/some/dir/build/installer.qcow2.sha256")).To(BeTrue())
	})
	It("Includes the device trees in the EFI partition of an installation ISO", func() {
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			Expect(fs.WriteFile("/some/dir/build/installer.iso", []byte("data"), vfs.FilePerm)).To(Succeed())
			return []byte{}, nil
		}
		d.SourceOS = deployment.NewDirSrc("/some/root")

		iso := installer.NewMedia(
			context.Background(), s, installer.ISO,
			installer.WithBootloader(dtbBootloader{None: bootloader.NewNone(s), fs: fs}),
		)
		iso.OutputDir = "/some/dir/build"

		Expect(iso.Build(d)).To(Succeed())
		Expect(runner.GetCmds()).To(ContainElement(SatisfyAll(
			HaveExactElements("rsync", "--archive", "--recursive", "--no-links",
				HaveSuffix("/liveroot/dtb/"), HaveSuffix("/esp/dtb/")),
		)))
		Expect(runner.GetCmds()).To(ContainElement(HaveExactElements(
			"mcopy", "-s", "-i", HaveSuffix("/esp.img"), HaveSuffix("/esp/dtb"), "::",
		)))
	})
	It("Creates an installation ISO without device trees if the kernel ships none", func() {
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			Expect(fs.WriteFile("/some/dir/build/installer.iso", []byte("data"), vfs.FilePerm)).To(Succeed())
			return []byte{}, nil
		}
		d.SourceOS = deployment.NewDirSrc("/some/root")

		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))
		iso.OutputDir = "/some/dir/build"

		Expect(iso.Build(d)).To(Succeed())
		for _, cmd := range runner.GetCmds() {
			Expect(cmd).NotTo(ContainElement(HaveSuffix("/esp/dtb")))
			Expect(cmd).NotTo(ContainElement(HaveSuffix("/esp/dtb/")))
		}
	})
	It("Includes the installer media device trees in the ESP of a customized disk image", func() {
		d = deployment.New(deployment.WithRecoveryPartition(0))
		d.Installer = deployment.LiveInstaller{}
		installDesc, err := yaml.Marshal(d)
		Expect(err).NotTo(HaveOccurred())

		// Extract an installer media with device trees
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			idx := slices.Index(args, "-extract")
			if idx < 0 {
				return []byte{}, nil
			}
			src, dst := args[idx+1], args[idx+2]
			if src == "/" {
				dtbDir := filepath.Join(dst, bootloader.DeviceTreesDir, "starfive")
				Expect(vfs.MkdirAll(fs, dtbDir, vfs.DirPerm)).To(Succeed())
				Expect(fs.WriteFile(filepath.Join(dtbDir, "board.dtb"), []byte("dtb"), vfs.FilePerm)).To(Succeed())
				return []byte{}, nil
			}
			Expect(vfs.MkdirAll(fs, filepath.Dir(dst), vfs.DirPerm)).To(Succeed())
			Expect(fs.WriteFile(dst, installDesc, vfs.FilePerm)).To(Succeed())
			return []byte{}, nil
		}
		sideEffects["grub2-editenv"] = func(args ...string) ([]byte, error) {
			if args[1] == "set" {
				Expect(fs.WriteFile(args[0], []byte(strings.Join(args[2:], "\n")), vfs.FilePerm)).To(Succeed())
			}
			return []byte{}, nil
		}
		var partConfs []string
		sideEffects["systemd-repart"] = func(args ...string) ([]byte, error) {
			for _, arg := range args {
				dir, ok := strings.CutPrefix(arg, "--definitions=")
				if !ok {
					continue
				}
				entries, err := fs.ReadDir(dir)
				Expect(err).NotTo(HaveOccurred())
				for _, entry := range entries {
					data, err := fs.ReadFile(filepath.Join(dir, entry.Name()))
					Expect(err).NotTo(HaveOccurred())
					partConfs = append(partConfs, string(data))
				}
			}
			Expect(fs.WriteFile("/some/dir/build/installer2.raw", []byte("data"), vfs.FilePerm)).To(Succeed())
			return []byte("[]"), nil
		}

		_, err = fs.Create("/some/dir/installer.iso")
		Expect(err).To(Succeed())

		disk := installer.NewMedia(context.Background(), s, installer.Disk, installer.WithBootloader(bootloader.NewNone(s)))
		disk.InputFile = "/some/dir/installer.iso"
		disk.OutputDir = "/some/dir/build"
		disk.Name = "installer2"

		Expect(disk.Customize(d)).To(Succeed())

		// The ESP gets the device trees, the recovery partition does not duplicate them
		Expect(partConfs).To(ContainElement(SatisfyAll(
			ContainSubstring("Label=EFI"),
			MatchRegexp(`(?m)^CopyFiles=\S+/extracted-iso/dtb:/dtb$`),
		)))
		Expect(partConfs).To(ContainElement(SatisfyAll(
			ContainSubstring("Label=RECOVERY"),
			MatchRegexp(`(?m)^ExcludeFiles=\S+/extracted-iso/dtb$`),
		)))
	})
	It("parses image types", func() {
		for imgType, expected := range map[string]struct {
			m installer.MediaType
			f installer.DiskFormat
		}{
			"iso":   {installer.ISO, installer.FormatRaw},
			"raw":   {installer.Disk, installer.FormatRaw},
			"qcow2": {installer.Disk, installer.FormatQCOW2},
		} {
			m, f, err := installer.ParseImageType(imgType)
			Expect(err).ToNot(HaveOccurred())
			Expect(m).To(Equal(expected.m))
			Expect(f).To(Equal(expected.f))
		}
		_, _, err := installer.ParseImageType("vmdk")
		Expect(err).To(HaveOccurred())
	})
	It("fails to create an ISO without an output directory defined", func() {
		d.SourceOS = deployment.NewDirSrc("/some/root")
		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))

		err := iso.Build(d)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("could not compute image checksum"))
	})
	It("fails to create an ISO on a readonly FS", func() {
		roFS, err := sysmock.ReadOnlyTestFS(fs)
		Expect(err).NotTo(HaveOccurred())
		s, err = sys.NewSystem(
			sys.WithRunner(runner), sys.WithFS(roFS),
			sys.WithLogger(log.New(log.WithDiscardAll())),
		)
		Expect(err).NotTo(HaveOccurred())

		d.SourceOS = deployment.NewDirSrc("/some/root")
		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))
		iso.OutputDir = "/some/dir/build"

		err = iso.Build(d)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("operation not permitted"))
	})
	It("fails to sync OS content", func() {
		sideEffects["rsync"] = func(args ...string) ([]byte, error) {
			return []byte{}, fmt.Errorf("rsync command failed")
		}

		d.SourceOS = deployment.NewDirSrc("/some/root")
		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))
		iso.OutputDir = "/some/dir/build"

		err := iso.Build(d)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("rsync command failed"))
	})
	It("fails to burn ISO", func() {
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			return []byte{}, fmt.Errorf("xorriso command failed")
		}

		d.SourceOS = deployment.NewDirSrc("/some/root")
		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))
		iso.OutputDir = "/some/dir/build"

		err := iso.Build(d)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("xorriso command failed"))
	})
	It("customizes an ISO", func() {
		Expect(vfs.MkdirAll(fs, "/some/dir/build", vfs.DirPerm)).To(Succeed())

		// Create the file pointed out by -outdev when xorriso is called.
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			offset := 0
			for i, arg := range args {
				switch arg {
				case "-outdev":
					offset = 1
				case "-extract":
					offset = 2
				default:
					continue
				}

				file := args[i+offset]
				_, err := fs.Create(file)
				Expect(err).To(Succeed())

				break
			}
			return []byte{}, nil
		}
		sideEffects["grub2-editenv"] = func(args ...string) ([]byte, error) {
			path := args[0]
			if args[1] == "set" {
				Expect(fs.WriteFile(path, []byte(strings.Join(args[2:], "\n")), vfs.FilePerm)).To(Succeed())
			}
			return []byte{}, nil
		}

		_, err := fs.Create("/some/dir/installer.iso")
		Expect(err).To(Succeed())

		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))
		iso.InputFile = "/some/dir/installer.iso"
		iso.OutputDir = "/some/dir/build"
		iso.Name = "installer2"

		Expect(iso.Customize(d)).To(Succeed())

		Expect(vfs.Exists(fs, "/some/dir/build/installer2.iso")).To(BeTrue())
	})
	It("customizes ISO media with a netboot directory", func() {
		Expect(vfs.MkdirAll(fs, "/some/dir/build", vfs.DirPerm)).To(Succeed())

		// Create the file pointed out by -outdev or -extract when xorriso is called,
		// xorriso creates parent directories of the extraction target.
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			offset := 0
			for i, arg := range args {
				switch arg {
				case "-outdev":
					offset = 1
				case "-extract":
					offset = 2
				default:
					continue
				}

				file := args[i+offset]
				Expect(vfs.MkdirAll(fs, filepath.Dir(file), vfs.DirPerm)).To(Succeed())
				_, err := fs.Create(file)
				Expect(err).To(Succeed())

				break
			}
			return []byte{}, nil
		}
		sideEffects["grub2-editenv"] = func(args ...string) ([]byte, error) {
			path := args[0]
			if args[1] == "set" {
				Expect(fs.WriteFile(path, []byte(strings.Join(args[2:], "\n")), vfs.FilePerm)).To(Succeed())
			}
			return []byte{}, nil
		}

		_, err := fs.Create("/some/dir/installer.iso")
		Expect(err).To(Succeed())

		iso := installer.NewMedia(
			context.Background(), s, installer.ISO,
			installer.WithBootloader(bootloader.NewNone(s)),
			installer.WithNetbootURL("http://server/installer2.iso"),
		)
		iso.InputFile = "/some/dir/installer.iso"
		iso.OutputDir = "/some/dir/build"
		iso.Name = "installer2"

		Expect(iso.Customize(d)).To(Succeed())

		Expect(vfs.Exists(fs, "/some/dir/build/installer2.iso")).To(BeTrue())
	})
	It("fails to customize an iso that is not including an install.yaml file", func() {
		Expect(vfs.MkdirAll(fs, "/some/dir/build", vfs.DirPerm)).To(Succeed())

		// Error while extracting Install/install.yaml
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			if slices.Contains(args, "-extract") {
				return nil, fmt.Errorf("fatal error")
			}
			return []byte{}, nil
		}

		_, err := fs.Create("/some/dir/installer.iso")
		Expect(err).To(Succeed())

		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))
		iso.InputFile = "/some/dir/installer.iso"
		iso.OutputDir = "/some/dir/build"
		iso.Name = "installer2"

		Expect(iso.Customize(d)).To(MatchError(ContainSubstring("failed extracting install description")))
	})
	It("fails to customize non-existent input file", func() {
		iso := installer.NewMedia(context.Background(), s, installer.ISO)
		iso.InputFile = "/non-existent/installer.iso"
		iso.OutputDir = "/some/dir/build"
		iso.Name = "installer2.iso"

		err := iso.Customize(d)
		Expect(err).ToNot(Succeed())
		Expect(err.Error()).To(ContainSubstring("target input file /non-existent/installer.iso does not exist"))
	})
	It("fails to customize an ISO using xorriso", func() {
		sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
			return []byte{}, fmt.Errorf("failed to run xorriso")
		}

		_, err := fs.Create("/some/dir/installer.iso")
		Expect(err).To(Succeed())

		iso := installer.NewMedia(context.Background(), s, installer.ISO, installer.WithBootloader(bootloader.NewNone(s)))
		iso.InputFile = "/some/dir/installer.iso"
		iso.OutputDir = "/some/dir/build"
		iso.Name = "installer2"

		err = iso.Customize(d)
		Expect(err).ToNot(Succeed())
		Expect(err.Error()).To(ContainSubstring("failed to run xorriso"))
	})
})
