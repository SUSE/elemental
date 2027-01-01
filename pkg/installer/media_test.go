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
			{"mksquashfs", "/some/dir/build/elemental-installer/rootfs", "/some/dir/build/elemental-installer/iso/LiveOS/squashfs.img"},
			{"mkfs.vfat", "-n", "EFI", "/some/dir/build/elemental-installer/efi.img"},
			{"mcopy", "-s", "-i", "/some/dir/build/elemental-installer/efi.img", "/some/dir/build/elemental-installer/efi/EFI", "::"},
			{"xorriso", "-volid", "LIVE", "-padding", "0", "-outdev", "/some/dir/build/installer.iso"},
		}))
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
	It("parses image types", func() {
		for imgType, expected := range map[string]struct {
			m installer.MediaType
			f installer.DiskFormat
		}{
			"iso":         {installer.ISO, installer.FormatRaw},
			"raw":         {installer.Disk, installer.FormatRaw},
			"qcow2":       {installer.Disk, installer.FormatQCOW2},
			"ramdisk-iso": {installer.RAMDisk, installer.FormatRaw},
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
	Describe("RAM disk ISO", func() {
		var installDesc *deployment.Deployment
		var xorrisoCalls [][]string
		var mappedInitrd, mappedGrubenv, mappedInstallDesc []byte

		BeforeEach(func() {
			xorrisoCalls = nil
			mappedInitrd, mappedGrubenv, mappedInstallDesc = nil, nil, nil

			installDesc = deployment.New(deployment.WithRecoveryPartition(0))
			installDesc.SourceOS = deployment.NewRawSrc(installer.SquashfsPath)
			installDesc.Disks[0].Device = "/dev/sda"
			installDesc.Installer.CfgScript = "/run/initramfs/live/LiveOS/setup.sh"
			installDesc.BootConfig.KernelCmdline = "console=ttyS0"

			Expect(vfs.MkdirAll(fs, "/some/dir/build", vfs.DirPerm)).To(Succeed())
			_, err := fs.Create("/some/dir/installer.iso")
			Expect(err).To(Succeed())
			Expect(fs.WriteFile("/some/dir/initrdExt.cpio", []byte("ignition"), vfs.FilePerm)).To(Succeed())

			sideEffects["xorriso"] = func(args ...string) ([]byte, error) {
				xorrisoCalls = append(xorrisoCalls, args)
				for i, arg := range args {
					switch arg {
					case "-extract":
						src, dst := args[i+1], args[i+2]
						switch src {
						case "Install/install.yaml":
							data, err := yaml.Marshal(installDesc)
							Expect(err).ToNot(HaveOccurred())
							Expect(fs.WriteFile(dst, data, vfs.FilePerm)).To(Succeed())
						case "/boot":
							Expect(vfs.MkdirAll(fs, filepath.Join(dst, "sles", "6.12.0"), vfs.DirPerm)).To(Succeed())
							Expect(fs.WriteFile(filepath.Join(dst, "sles", "6.12.0", "initrd"), []byte("orig!"), vfs.FilePerm)).To(Succeed())
							Expect(fs.WriteFile(filepath.Join(dst, "grubenv"), []byte("env"), vfs.FilePerm)).To(Succeed())
						default:
							Expect(vfs.MkdirAll(fs, filepath.Dir(dst), vfs.DirPerm)).To(Succeed())
							Expect(fs.WriteFile(dst, []byte("isoext"), vfs.FilePerm)).To(Succeed())
						}
						return []byte{}, nil
					case "-outdev":
						for j := range args {
							if args[j] != "-map" {
								continue
							}
							var err error
							switch args[j+2] {
							case "/boot/sles/6.12.0/initrd":
								mappedInitrd, err = fs.ReadFile(args[j+1])
							case "/boot/grubenv":
								mappedGrubenv, err = fs.ReadFile(args[j+1])
							case "/":
								if ok, _ := vfs.Exists(fs, filepath.Join(args[j+1], "Install", "install.yaml")); ok {
									mappedInstallDesc, err = fs.ReadFile(filepath.Join(args[j+1], "Install", "install.yaml"))
								}
							}
							Expect(err).ToNot(HaveOccurred())
						}
						_, err := fs.Create(args[i+1])
						Expect(err).To(Succeed())
						return []byte{}, nil
					}
				}
				return []byte{}, nil
			}
			sideEffects["grub2-editenv"] = func(args ...string) ([]byte, error) {
				if args[1] == "set" {
					Expect(fs.WriteFile(args[0], []byte(strings.Join(args[2:], "\n")), vfs.FilePerm)).To(Succeed())
				}
				return []byte{}, nil
			}
		})

		newMedia := func(size deployment.MiB) *installer.Media {
			media := installer.NewMedia(
				context.Background(), s, installer.RAMDisk,
				installer.WithBootloader(bootloader.NewNone(s)),
				installer.WithRAMDiskSize(size),
			)
			media.InputFile = "/some/dir/installer.iso"
			media.OutputDir = "/some/dir/build"
			media.Name = "ramdisk"
			return media
		}

		customizeDeployment := func() *deployment.Deployment {
			return &deployment.Deployment{
				BootConfig: &deployment.BootConfig{
					Bootloader:       "grub",
					KernelCmdline:    "console=ttyS0 fips=1 boot=LABEL=EFI",
					InitrdExtensions: []string{"/some/dir/initrdExt.cpio"},
				},
			}
		}

		It("customizes a RAM disk ISO", func() {
			media := newMedia(16384)
			Expect(media.Label).To(Equal("LIVE"))
			Expect(media.Customize(customizeDeployment())).To(Succeed())

			Expect(vfs.Exists(fs, "/some/dir/build/ramdisk.iso")).To(BeTrue())
			Expect(vfs.Exists(fs, "/some/dir/build/ramdisk.iso.sha256")).To(BeTrue())

			// The live setup script is dropped from the ISO
			outdev := xorrisoCalls[len(xorrisoCalls)-1]
			Expect(strings.Join(outdev, " ")).To(ContainSubstring("-boot_image any replay -rm /LiveOS/setup.sh"))

			// Boots straight into the system installed in the RAM disk
			Expect(string(mappedGrubenv)).To(Equal(
				"cmdline=root=LABEL=SYSTEM rootfstype=btrfs rootflags=subvol=@/.snapshots/1/snapshot " +
					"elm.ramdisk=16384M rd.retry=3600 console=ttyS0 fips=1 boot=LABEL=EFI",
			))

			// Original initrd, deployment initrd extensions and the RAM disk installer, 4 bytes aligned
			Expect(mappedInitrd).ToNot(BeNil())
			Expect(string(mappedInitrd[:16])).To(Equal("orig!\x00\x00\x00ignition"))
			cpioList := string(mappedInitrd[16:])
			Expect(cpioList).To(HavePrefix("etc\x00"))
			Expect(cpioList).ToNot(ContainSubstring(".\x00"))
			Expect(cpioList).To(ContainSubstring("\x00usr/sbin/elemental-ramdisk-install\x00"))
			Expect(cpioList).To(ContainSubstring("\x00usr/lib/systemd/system/elemental-ramdisk-install.service\x00"))
			Expect(cpioList).To(ContainSubstring("\x00etc/systemd/system/initrd.target.requires/elemental-ramdisk-install.service\x00"))
			Expect(cpioList).To(ContainSubstring("\x00etc/systemd/system/dev-disk-by\\x2dlabel-SYSTEM.device.d/50-elemental-ramdisk.conf\x00"))
			Expect(cpioList).To(ContainSubstring("\x00etc/udev/rules.d/90-elemental-ramdisk.rules\x00"))
			Expect(runner.MatchMilestones([][]string{{"cpio", "-0", "-o", "-H", "newc", "-R", "0:0"}})).To(Succeed())

			// Installation description without recovery partition, target device and live setup script
			Expect(mappedInstallDesc).ToNot(BeNil())
			written := &deployment.Deployment{}
			Expect(yaml.Unmarshal(mappedInstallDesc, written)).To(Succeed())
			Expect(written.GetRecoveryPartition()).To(BeNil())
			Expect(written.GetSystemPartition()).ToNot(BeNil())
			Expect(written.Disks[0].Device).To(BeEmpty())
			Expect(written.Installer.CfgScript).To(BeEmpty())
			Expect(written.SourceOS.URI()).To(Equal(installer.SquashfsPath))
			Expect(written.BootConfig.InitrdExtensions).To(Equal([]string{"/run/initramfs/live/Install/initrdExt.cpio"}))
		})

		It("includes initrd extensions already shipped in the ISO", func() {
			installDesc.BootConfig.InitrdExtensions = []string{"/run/initramfs/live/Install/base.cpio"}
			installDesc.Installer.CfgScript = ""
			installDesc.Snapshotter = &deployment.SnapshotterConfig{Name: "overwrite"}
			installDesc.GetSystemPartition().FileSystem = deployment.Ext4

			Expect(newMedia(8192).Customize(&deployment.Deployment{})).To(Succeed())

			Expect(string(mappedInitrd[:14])).To(Equal("orig!\x00\x00\x00isoext"))
			Expect(string(mappedGrubenv)).To(Equal("cmdline=root=LABEL=SYSTEM rootfstype=ext4 elm.ramdisk=8192M rd.retry=3600 console=ttyS0"))
			Expect(xorrisoCalls[len(xorrisoCalls)-1]).ToNot(ContainElement("-rm"))
		})

		It("creates a netboot directory fetching the RAM disk ISO from the network", func() {
			bl := &recordingBootloader{}
			media := installer.NewMedia(
				context.Background(), s, installer.RAMDisk,
				installer.WithBootloader(bl),
				installer.WithRAMDiskSize(16384),
				installer.WithNetbootURL("http://server/ramdisk.iso"),
			)
			media.InputFile = "/some/dir/installer.iso"
			media.OutputDir = "/some/dir/build"
			media.Name = "ramdisk"

			Expect(media.Customize(customizeDeployment())).To(Succeed())

			// The netboot kernel and initrd are taken from the customized ISO
			var extractedFromOutput bool
			for _, call := range xorrisoCalls {
				if slices.Contains(call, "-extract") && slices.Contains(call, "/some/dir/build/ramdisk.iso") {
					extractedFromOutput = true
				}
			}
			Expect(extractedFromOutput).To(BeTrue())

			Expect(bl.netboot).To(HaveLen(1))
			Expect(bl.netboot[0].Target).To(Equal("/some/dir/build/ramdisk-netboot"))
			// Booted from the ISO kernel path, as the FIPS check looks it up in the installed ESP
			Expect(bl.netboot[0].KeepKernelPath).To(BeTrue())
			Expect(bl.netboot[0].KernelCmdline).To(Equal(
				"root=LABEL=SYSTEM rootfstype=btrfs rootflags=subvol=@/.snapshots/1/snapshot " +
					"elm.ramdisk=16384M rd.retry=3600 console=ttyS0 fips=1 boot=LABEL=EFI " +
					"elm.ramdisk.url=http://server/ramdisk.iso",
			))
			// The ISO itself keeps booting from its own media
			Expect(string(mappedGrubenv)).ToNot(ContainSubstring("elm.ramdisk.url"))

		})

		It("fails without a RAM disk size", func() {
			err := newMedia(0).Customize(customizeDeployment())
			Expect(err).To(MatchError(ContainSubstring("undefined RAM disk size")))
		})

		It("fails if the RAM disk cannot hold the partitions", func() {
			err := newMedia(deployment.EfiSize).Customize(customizeDeployment())
			Expect(err).To(MatchError(ContainSubstring("RAM disk size of 1024MiB is too small")))
		})
	})
})

// recordingBootloader records the netboot installations
type recordingBootloader struct {
	bootloader.None
	netboot []bootloader.InstallCtx
}

func (r *recordingBootloader) InstallNetboot(i bootloader.InstallCtx) error {
	r.netboot = append(r.netboot, i)
	return nil
}
