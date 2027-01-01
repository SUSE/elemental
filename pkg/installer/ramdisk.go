/*
Copyright © 2026-2027 SUSE LLC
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

package installer

import (
	_ "embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/suse/elemental/v3/internal/cpio"
	"github.com/suse/elemental/v3/pkg/deployment"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

const (
	// RAMDiskMark is the kernel command line parameter holding the RAM disk size
	RAMDiskMark = "elm.ramdisk"
	// RAMDiskURLMark is the kernel command line parameter holding the URL to fetch the ISO
	// from when netbooting RAM disk media
	RAMDiskURLMark = "elm.ramdisk.url"

	ramDiskUnit      = "elemental-ramdisk-install.service"
	ramDiskScript    = "elemental-ramdisk-install"
	ramDiskUdevRules = "90-elemental-ramdisk.rules"
	ramDiskRootRetry = "rd.retry=3600"

	// A fresh snapper based installation always boots from the first snapshot
	firstSnapshotCmdline = "rootfstype=btrfs rootflags=subvol=@/.snapshots/1/snapshot"
)

var (
	//go:embed ramdisk/elemental-ramdisk-install.service
	ramDiskUnitData []byte

	//go:embed ramdisk/elemental-ramdisk-install.sh
	ramDiskScriptData []byte
)

// WithRAMDiskSize sets the size of the RAM disk the OS is installed into when booting
// RAMDisk media.
func WithRAMDiskSize(size deployment.MiB) Option {
	return func(i *Media) {
		i.ramDiskSize = size
	}
}

// prepareRAMDiskDeployment adapts the merged installation description of RAMDisk media:
// the RAM disk is created at boot, hence there is no recovery partition and no target device.
func (i Media) prepareRAMDiskDeployment(d *deployment.Deployment) error {
	if i.ramDiskSize == 0 {
		return fmt.Errorf("undefined RAM disk size")
	}

	if len(d.Disks) != 1 {
		return fmt.Errorf("RAM disk media requires a single disk deployment, found %d disks", len(d.Disks))
	}

	var fixed deployment.MiB
	parts := deployment.Partitions{}
	for _, part := range d.Disks[0].Partitions {
		if part.Role == deployment.Recovery {
			i.s.Logger().Debug("Dropping recovery partition from RAM disk deployment")
			continue
		}
		fixed += part.Size
		parts = append(parts, part)
	}
	d.Disks[0].Partitions = parts
	d.Disks[0].Device = ""
	d.Installer.CfgScript = ""

	if d.GetSystemPartition() == nil {
		return fmt.Errorf("no system partition defined")
	}

	if fixed >= i.ramDiskSize {
		return fmt.Errorf("RAM disk size of %dMiB is too small, partitions require at least %dMiB", i.ramDiskSize, fixed)
	}

	return nil
}

// ramDiskKernelCmdline returns the kernel command line to boot RAMDisk media. It boots the system
// installed into the RAM disk from within the initrd, as if it was booting from a regular disk.
func (i Media) ramDiskKernelCmdline(d *deployment.Deployment) string {
	args := []string{d.BaseKernelCmdline()}

	if d.Snapshotter != nil && d.Snapshotter.Name == "overwrite" {
		if sysPart := d.GetSystemPartition(); sysPart != nil {
			args = append(args, fmt.Sprintf("rootfstype=%s", sysPart.FileSystem.String()))
		}
	} else {
		args = append(args, firstSnapshotCmdline)
	}

	// The root device only shows up once the installation completed, rd.retry makes sure the
	// initrd keeps waiting for it instead of falling into the emergency shell.
	args = append(args, fmt.Sprintf("%s=%dM", RAMDiskMark, i.ramDiskSize), ramDiskRootRetry)

	if d.BootConfig != nil && d.BootConfig.KernelCmdline != "" {
		args = append(args, d.BootConfig.KernelCmdline)
	}

	return strings.Join(args, " ")
}

// customizeRAMDiskISO builds RAMDisk media from the input ISO. The ISO initrd is extended with
// the initrd extensions of the deployment and with a service installing the OS into a RAM disk
// before the root device is mounted.
// When removeLiveScript is set the live setup script of the input ISO is removed, as it targets installer media.
func (i Media) customizeRAMDiskISO(tempDir, assetsDir string, d *deployment.Deployment, fileMap map[string]string, removeLiveScript bool) error {
	bootDir := filepath.Join(tempDir, "ramdisk-boot")
	err := extractISO(i.s, i.InputFile, "/boot", bootDir)
	if err != nil {
		return err
	}

	initrd, err := findISOInitrd(i.s.FS(), bootDir)
	if err != nil {
		return err
	}
	isoInitrd := filepath.Join("/boot", initrd)
	i.s.Logger().Info("Extending the ISO initrd %s for RAM disk installations", isoInitrd)

	ramDiskCPIO := filepath.Join(tempDir, "ramdisk.cpio")
	err = i.createRAMDiskCPIO(filepath.Join(tempDir, "ramdisk-root"), ramDiskCPIO, d.GetSystemLabel())
	if err != nil {
		return fmt.Errorf("creating RAM disk initrd extension: %w", err)
	}

	// Initrd extensions are only consumed by the installed bootloader, but the RAM disk
	// boot starts the installed system from the ISO initrd, so they are included here too.
	exts, err := i.resolveInitrdExtensions(tempDir, assetsDir, d)
	if err != nil {
		return err
	}

	newInitrd := filepath.Join(tempDir, "initrd")
	err = concatInitrds(i.s.FS(), newInitrd, append(append([]string{filepath.Join(bootDir, initrd)}, exts...), ramDiskCPIO)...)
	if err != nil {
		return fmt.Errorf("extending initrd: %w", err)
	}
	fileMap[newInitrd] = isoInitrd

	grubEnvPath := filepath.Join(tempDir, "grubenv")
	err = i.writeGrubEnv(grubEnvPath, map[string]string{"cmdline": i.ramDiskKernelCmdline(d)})
	if err != nil {
		return fmt.Errorf("error writing %s: %w", grubEnvPath, err)
	}
	fileMap[grubEnvPath] = "/boot/grubenv"

	var extraArgs []string
	if removeLiveScript {
		extraArgs = append(extraArgs, "-rm", filepath.Join("/", liveDir, cfgScript))
	}

	err = i.customizeISO(i.InputFile, i.outputFile, fileMap, extraArgs...)
	if err != nil {
		return err
	}

	if i.netbootURL == "" {
		return nil
	}

	// The netboot directory boots the kernel and initrd of the output ISO, the initrd then
	// fetches the ISO from the network to install from it.
	// The kernel keeps its ISO path: the FIPS kernel integrity check looks for the booted kernel
	// path (BOOT_IMAGE) in the installed ESP, whose layout matches the ISO one.
	return i.customizeNetbootDir(tempDir, i.ramDiskNetbootKernelCmdline(d), true)
}

// ramDiskNetbootKernelCmdline returns the kernel command line to netboot RAMDisk media
func (i Media) ramDiskNetbootKernelCmdline(d *deployment.Deployment) string {
	// No rd.neednet: the initrd network is only configured by the RAM disk installer to fetch
	// the ISO, the rest of the boot proceeds as when booting the ISO from its own media.
	return fmt.Sprintf("%s %s=%s", i.ramDiskKernelCmdline(d), RAMDiskURLMark, i.netbootURL)
}

// findISOInitrd returns the path of the initrd relative to the given extracted boot directory
func findISOInitrd(f vfs.FS, bootDir string) (string, error) {
	var initrds []string
	err := vfs.WalkDirFs(f, bootDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && entry.Name() == "initrd" {
			rel, err := filepath.Rel(bootDir, path)
			if err != nil {
				return err
			}
			initrds = append(initrds, rel)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("searching initrd: %w", err)
	}

	switch len(initrds) {
	case 0:
		return "", fmt.Errorf("no initrd found in ISO")
	case 1:
		return initrds[0], nil
	default:
		return "", fmt.Errorf("multiple initrds found in ISO: %v", initrds)
	}
}

// resolveInitrdExtensions returns local paths of the deployment initrd extensions, which refer to
// the live mount point at this stage. They are either part of the customized assets or already
// included in the input ISO.
func (i Media) resolveInitrdExtensions(tempDir, assetsDir string, d *deployment.Deployment) ([]string, error) {
	if d.BootConfig == nil {
		return nil, nil
	}

	exts := []string{}
	for j, ext := range d.BootConfig.InitrdExtensions {
		rel, err := filepath.Rel(LiveMountPoint, ext)
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil, fmt.Errorf("initrd extension %q is not part of the installer media", ext)
		}

		local := filepath.Join(assetsDir, rel)
		if ok, _ := vfs.Exists(i.s.FS(), local); !ok {
			local = filepath.Join(tempDir, "initrd-extensions", fmt.Sprintf("%d_%s", j, filepath.Base(rel)))
			err = extractISO(i.s, i.InputFile, filepath.Join("/", rel), local)
			if err != nil {
				return nil, fmt.Errorf("extracting initrd extension %q: %w", ext, err)
			}
		}
		exts = append(exts, local)
	}

	return exts, nil
}

// ramDiskUdevRulesData makes the partitions of the RAM disk own the /dev/disk/by-label links the
// initrd boots from (root=LABEL=SYSTEM, boot=LABEL=EFI, the configuration partition), even if a local
// disk carries the same filesystem labels, e.g. from an operating system installed there before.
// The RAM disk is the only loop device set up with partition scanning in the initrd. Its backing
// file path is not matched, as udev reads it relative to its own mount namespace.
const ramDiskUdevRulesData = `# Elemental RAM disk: its partitions take precedence over any other device with the same labels
SUBSYSTEM=="block", ENV{DEVTYPE}=="partition", KERNEL=="loop[0-9]*p[0-9]*", OPTIONS+="link_priority=100"
`

// createRAMDiskCPIO creates the initrd extension including the RAM disk installation service
func (i Media) createRAMDiskCPIO(root, output, systemLabel string) error {
	unitDir := filepath.Join(root, "usr", "lib", "systemd", "system")
	sbinDir := filepath.Join(root, "usr", "sbin")
	wantsDir := filepath.Join(root, "etc", "systemd", "system", "initrd.target.requires")
	// The root device only shows up once the installation completed, do not let its job time out meanwhile.
	deviceDir := filepath.Join(root, "etc", "systemd", "system",
		fmt.Sprintf("dev-disk-by\\x2dlabel-%s.device.d", systemdEscape(systemLabel)))

	rulesDir := filepath.Join(root, "etc", "udev", "rules.d")

	for _, dir := range []string{unitDir, sbinDir, wantsDir, deviceDir, rulesDir} {
		if err := vfs.MkdirAll(i.s.FS(), dir, vfs.DirPerm); err != nil {
			return err
		}
	}

	files := []struct {
		path string
		data []byte
		mode os.FileMode
	}{
		{filepath.Join(unitDir, ramDiskUnit), ramDiskUnitData, 0o644},
		{filepath.Join(sbinDir, ramDiskScript), ramDiskScriptData, 0o755},
		{filepath.Join(deviceDir, "50-elemental-ramdisk.conf"), []byte("[Unit]\nJobTimeoutSec=infinity\nJobRunningTimeoutSec=infinity\n"), 0o644},
		{filepath.Join(rulesDir, ramDiskUdevRules), []byte(ramDiskUdevRulesData), 0o644},
	}
	for _, file := range files {
		if err := i.s.FS().WriteFile(file.path, file.data, file.mode); err != nil {
			return err
		}
	}

	err := i.s.FS().Symlink(filepath.Join("/usr/lib/systemd/system", ramDiskUnit), filepath.Join(wantsDir, ramDiskUnit))
	if err != nil {
		return err
	}

	// Modes in appended archives apply to already existing initrd paths, thus make sure they do not
	// depend on the current umask.
	err = vfs.WalkDirFs(i.s.FS(), root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		for _, file := range files {
			if path == file.path {
				return i.s.FS().Chmod(path, file.mode)
			}
		}
		if entry.IsDir() {
			return i.s.FS().Chmod(path, 0o755)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("setting initrd extension permissions: %w", err)
	}

	return cpio.CreateCPIO(i.ctx, i.s, root, output)
}

// concatInitrds concatenates the given initrd archives into target, aligning each archive
// to 4 bytes as required by the kernel.
func concatInitrds(f vfs.FS, target string, sources ...string) (err error) {
	out, err := f.Create(target)
	if err != nil {
		return err
	}
	defer func() {
		if cErr := out.Close(); err == nil {
			err = cErr
		}
	}()

	var offset int64
	for _, source := range sources {
		if pad := (4 - offset%4) % 4; pad > 0 {
			n, err := out.Write(make([]byte, pad))
			if err != nil {
				return err
			}
			offset += int64(n)
		}

		in, err := f.Open(source)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, in)
		_ = in.Close()
		if err != nil {
			return fmt.Errorf("copying %s: %w", source, err)
		}
		offset += n
	}

	return nil
}

// systemdEscape escapes the given string to be used as a path component of systemd unit names
func systemdEscape(s string) string {
	var b strings.Builder
	for j, c := range []byte(s) {
		switch {
		case c == '/':
			b.WriteByte('-')
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '.' && j > 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "\\x%02x", c)
		}
	}
	return b.String()
}
