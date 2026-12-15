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

package bootloader

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/joho/godotenv"

	"github.com/suse/elemental/v3/pkg/rsync"
	"github.com/suse/elemental/v3/pkg/sys"
	"github.com/suse/elemental/v3/pkg/sys/platform"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

const grubImg = "grub.efi"

var _ Bootloader = (*Grub)(nil)

type Grub struct {
	s *sys.System
}

type grubBootEntry struct {
	Linux       string
	Initrd      string
	CmdLine     string
	DisplayName string
	ID          string
}

type Option func(*Grub)

func NewGrub(s *sys.System, opts ...Option) *Grub {
	g := &Grub{s}

	for _, opt := range opts {
		opt(g)
	}

	return g
}

const (
	// DeviceTreesDir is the ESP directory holding the device trees, where U-Boot looks for the one it passes
	// to EFI applications.
	DeviceTreesDir = "dtb"

	OsReleasePath  = "/etc/os-release"
	Initrd         = "initrd"
	DefaultBootID  = "active"
	RecoveryBootID = "recovery"

	liveBootPath       = "/boot"
	grubEnvFile        = "grubenv"
	netbootDisplayName = "Elemental"
)

//go:embed grubtemplates/grub.cfg
var grubCfg []byte

//go:embed grubtemplates/grub_live_efi.cfg
var grubLiveEFICfg []byte

//go:embed grubtemplates/grub_live.cfg
var grubLiveCfg []byte

//go:embed grubtemplates/grub_netboot.cfg
var grubNetbootCfg []byte

// InstallNetboot installs the necessary netboot bootloaders onto the generated ISO
func (g *Grub) InstallNetboot(i InstallCtx) error {
	g.s.Logger().Info("Preparing GRUB bootloader for netboot")

	entry, err := g.installNetbootKernelInitrd(i.RootDir, i.Target)
	if err != nil {
		return fmt.Errorf("installing netboot kernel+initrd: %w", err)
	}

	entry.CmdLine = i.KernelCmdline
	entry.DisplayName = netbootDisplayName

	efiEntryDir := filepath.Join(i.Target, "EFI", "BOOT")
	err = g.installNetbootEFIEntry(i.RootDir, efiEntryDir, grubNetbootCfg, entry)
	if err != nil {
		return fmt.Errorf("installing EFI apps: %w", err)
	}

	err = g.writeGrubConfig(filepath.Join(i.Target, liveBootPath, "grub2"), grubNetbootCfg, entry)
	if err != nil {
		return fmt.Errorf("failed writing grub config file: %w", err)
	}

	return nil
}

// InstallLive installs the live bootloader to the specified target.
func (g *Grub) InstallLive(i InstallCtx) error {
	g.s.Logger().Info("Preparing GRUB bootloader for live media")

	err := g.installGrub(i.RootDir, filepath.Join(i.Target, liveBootPath))
	if err != nil {
		return fmt.Errorf("installing grub config: %w", err)
	}

	entry, err := g.installKernelInitrd(i.RootDir, i.Target, liveBootPath, isFipsCmdline(i.KernelCmdline))
	if err != nil {
		return fmt.Errorf("installing kernel+initrd: %w", err)
	}

	err = g.installDeviceTrees(i.RootDir, i.Target)
	if err != nil {
		return fmt.Errorf("installing device trees: %w", err)
	}

	entry.CmdLine = i.KernelCmdline

	err = g.writeGrubConfig(filepath.Join(i.Target, liveBootPath, "grub2"), grubLiveCfg, entry)
	if err != nil {
		return fmt.Errorf("failed writing grub config file: %w", err)
	}

	// update cmdline variable in /boot/grubenv
	grubEnvPath := filepath.Join(i.Target, liveBootPath, grubEnvFile)
	_, err = g.s.Runner().Run("grub2-editenv", grubEnvPath, "set", fmt.Sprintf("cmdline=%s", i.KernelCmdline))
	if err != nil {
		return fmt.Errorf("failed setting kernel command line for grub: %w", err)
	}

	randomID, err := g.generateIDFile(filepath.Join(i.Target, liveBootPath))
	if err != nil {
		return fmt.Errorf("failed creating identifier file for the bootloader: %w", err)
	}

	efiEntryDir := filepath.Join(i.Target, "EFI", "BOOT")
	data := map[string]string{"IDFile": filepath.Join(liveBootPath, randomID)}
	err = g.installEFIEntry(i.RootDir, efiEntryDir, grubLiveEFICfg, data)
	if err != nil {
		return fmt.Errorf("installing elemental EFI apps: %w", err)
	}

	return nil
}

// Install installs the bootloader to the specified root.
func (g *Grub) Install(i InstallCtx) error {
	err := g.installElementalEFI(i.RootDir, i.Target, i.ESPLabel)
	if err != nil {
		return fmt.Errorf("installing elemental EFI apps: %w", err)
	}

	err = g.installGrub(i.RootDir, i.Target)
	if err != nil {
		return fmt.Errorf("installing grub config: %w", err)
	}

	fips := isFipsCmdline(i.KernelCmdline) || isFipsCmdline(i.RecKernelCmdline)
	entry, err := g.installKernelInitrd(i.RootDir, i.Target, "", fips, i.InitrdExtensions...)
	if err != nil {
		return fmt.Errorf("installing kernel+initrd: %w", err)
	}

	err = g.installDeviceTrees(i.RootDir, i.Target)
	if err != nil {
		return fmt.Errorf("installing device trees: %w", err)
	}

	displayName := entry.DisplayName
	entry.ID = i.EntryID
	entry.CmdLine = i.KernelCmdline
	entries := []*grubBootEntry{&entry}

	// append default entry
	entry.DisplayName = fmt.Sprintf("%s (%s)", displayName, i.EntryID)
	defaultEntry := grubBootEntry{
		Linux:       entry.Linux,
		Initrd:      entry.Initrd,
		DisplayName: displayName,
		CmdLine:     entry.CmdLine,
		ID:          DefaultBootID,
	}
	entries = append(entries, &defaultEntry)

	if i.RecKernelCmdline != "" {
		recoveryEntry := grubBootEntry{
			Linux:       entry.Linux,
			Initrd:      entry.Initrd,
			DisplayName: fmt.Sprintf("%s (%s)", displayName, RecoveryBootID),
			CmdLine:     i.RecKernelCmdline,
			ID:          RecoveryBootID,
		}
		entries = append(entries, &recoveryEntry)
	}

	err = g.updateBootEntries(i.Target, entries...)
	if err != nil {
		return fmt.Errorf("updating boot entries: %w", err)
	}

	return nil
}

// Prune prunes old boot entries and artifacts not in the passed in keepSnapshotIDs.
func (g Grub) Prune(rootPath, espDir string, keepSnapshotIDs []int) (err error) {
	g.s.Logger().Info("Pruning old boot artifacts in %s", espDir)

	grubEnvPath := filepath.Join(espDir, grubEnvFile)
	grubEnv, err := g.readGrubEnv(grubEnvPath)
	if err != nil {
		return fmt.Errorf("reading grubenv: %w", err)
	}

	toDelete := []string{}
	activeEntries := []string{}
	hasRecovery := false
	hasDefault := false

	for _, entry := range strings.Fields(grubEnv["entries"]) {
		if entry == DefaultBootID {
			hasDefault = true
			continue
		}
		if entry == RecoveryBootID {
			hasRecovery = true
			continue
		}

		snapshotID, err := strconv.Atoi(entry)
		if err != nil {
			g.s.Logger().Warn("Failed parsing snapshot ID '%s': %s", entry, err.Error())
			continue
		}

		if slices.Contains(keepSnapshotIDs, snapshotID) {
			activeEntries = append(activeEntries, entry)
			continue
		}

		toDelete = append(toDelete, entry)
	}

	entriesDir := filepath.Join(espDir, "loader", "entries")
	for _, entry := range toDelete {
		err = g.s.FS().Remove(filepath.Join(entriesDir, entry))
		if err != nil {
			g.s.Logger().Warn("failed removing '%s'", entry)
			return err
		}
	}

	slices.Reverse(activeEntries)
	if hasDefault {
		activeEntries = append([]string{DefaultBootID}, activeEntries...)
	}
	if hasRecovery {
		activeEntries = append(activeEntries, RecoveryBootID)
	}

	// update entries variable in /boot/grubenv
	stdOut, err := g.s.Runner().Run("grub2-editenv", grubEnvPath, "set", fmt.Sprintf("entries=%s", strings.Join(activeEntries, " ")))
	g.s.Logger().Debug("grub2-editenv stdout: %s", string(stdOut))

	if err != nil {
		return fmt.Errorf("failed saving %s: %w", grubEnvPath, err)
	}

	return g.pruneOldKernels(rootPath, espDir, activeEntries)
}

func (g Grub) pruneOldKernels(rootPath, espDir string, activeEntries []string) error {
	activeKernels := map[string]bool{}

	for _, entry := range activeEntries {
		grubEnv := filepath.Join(espDir, "loader", "entries", entry)
		vars, err := g.readGrubEnv(grubEnv)
		if err != nil {
			return fmt.Errorf("failed reading grubenv '%s': %w", grubEnv, err)
		}

		linux := vars["linux"]
		linuxDir, _ := filepath.Split(linux)
		version := filepath.Base(linuxDir)

		activeKernels[version] = true
	}

	osVars, err := vfs.LoadEnvFile(g.s.FS(), filepath.Join(rootPath, OsReleasePath))
	if err != nil {
		return fmt.Errorf("loading %s vars: %w", OsReleasePath, err)
	}

	var (
		ok   bool
		osID string
	)
	if osID, ok = osVars["ID"]; !ok {
		return fmt.Errorf("%s ID not set", OsReleasePath)
	}

	// look for older kernels
	kernelDir := filepath.Join(espDir, osID)
	kernelDirs, err := g.s.FS().ReadDir(kernelDir)
	if err != nil {
		return fmt.Errorf("reading sub-directories: %w", err)
	}

	for _, dirEntry := range kernelDirs {
		if !dirEntry.IsDir() {
			continue
		}

		if _, ok := activeKernels[dirEntry.Name()]; !ok {
			path := filepath.Join(kernelDir, dirEntry.Name())
			err := g.s.FS().RemoveAll(path)
			if err != nil {
				return fmt.Errorf("failed removing old kernel '%s': %w", path, err)
			}
		}
	}

	return nil
}

func (g Grub) generateIDFile(targetDir string) (string, error) {
	bytes := make([]byte, 4)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("failed generating random boot identifier: %w", err)
	}
	randomID := hex.EncodeToString(bytes)

	idFile := filepath.Join(targetDir, randomID)
	err := g.s.FS().WriteFile(idFile, []byte(randomID), vfs.FilePerm)
	if err != nil {
		return "", fmt.Errorf("failed writing file '%s': %w", idFile, err)
	}
	return randomID, nil
}

func (g Grub) writeGrubConfig(targetDir string, cfgTemplate []byte, data any) error {
	err := vfs.MkdirAll(g.s.FS(), targetDir, vfs.DirPerm)
	if err != nil {
		return fmt.Errorf("failed creating grub target directory %s: %w", targetDir, err)
	}

	gCfg := filepath.Join(targetDir, "grub.cfg")
	f, err := g.s.FS().Create(gCfg)
	if err != nil {
		return fmt.Errorf("failed creating bootloader config file %s: %w", gCfg, err)
	}

	gcfg := template.New("grub")
	gcfg = template.Must(gcfg.Parse(string(cfgTemplate)))
	err = gcfg.Execute(f, data)
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("failed rendering bootloader config file: %w", err)
	}

	err = f.Close()
	if err != nil {
		return fmt.Errorf("failed closing bootloader config file %s: %w", gCfg, err)
	}
	return nil
}

// installElementalEFI installs the efi applications (shim, MokManager, grub.efi) and grub.cfg into the ESP.
func (g *Grub) installElementalEFI(rootPath, espDir, espLabel string) error {
	g.s.Logger().Info("Installing EFI applications")

	for _, efiEntry := range []string{"BOOT", "ELEMENTAL"} {
		targetDir := filepath.Join(espDir, "EFI", efiEntry)
		err := g.installEFIEntry(rootPath, targetDir, grubCfg, map[string]string{"Label": espLabel})
		if err != nil {
			return fmt.Errorf("failed setting '%s' EFI entry: %w", efiEntry, err)
		}
	}

	return nil
}

// installNetbootEFIEntry installs the efi applications (shim, MokManager, grub.efi) and grub.cfg to the given path,
// sourcing them from the EFI/BOOT directory of an already built live media tree.
func (g *Grub) installNetbootEFIEntry(rootPath, targetDir string, grubTmpl []byte, data any) error {
	srcDir := filepath.Join(rootPath, "EFI", "BOOT")
	_, bootFile := defaultEfiBootFileName(g.s.Platform())
	return g.copyEFIEntry(srcDir, targetDir, bootFile, bootFile, grubTmpl, data)
}

// installEFIEntry installs the efi applications (shim, MokManager, grub.efi) and grub.cfg to the given path,
// sourcing them from the OS root tree.
func (g *Grub) installEFIEntry(rootPath, targetDir string, grubTmpl []byte, data any) error {
	srcDir := filepath.Join(rootPath, "usr", "share", "efi", grubArch(g.s.Platform().Arch))
	bootSrc, bootTarget := defaultEfiBootFileName(g.s.Platform())
	return g.copyEFIEntry(srcDir, targetDir, bootSrc, bootTarget, grubTmpl, data)
}

// copyEFIEntry copies the platform boot files and the default EFI boot application (bootSrc, stored as bootTarget)
// from srcDir into targetDir and renders the grub config there.
func (g *Grub) copyEFIEntry(srcDir, targetDir, bootSrc, bootTarget string, grubTmpl []byte, data any) error {
	g.s.Logger().Info("Copying EFI artifacts at %s", targetDir)

	err := vfs.MkdirAll(g.s.FS(), targetDir, vfs.DirPerm)
	if err != nil {
		return fmt.Errorf("creating dir '%s': %w", targetDir, err)
	}

	for _, name := range bootFiles(g.s.Platform().Arch) {
		src := filepath.Join(srcDir, name)
		target := filepath.Join(targetDir, name)
		err = vfs.CopyFile(g.s.FS(), src, target)
		if err != nil {
			return fmt.Errorf("copying file '%s': %w", src, err)
		}
	}

	err = vfs.CopyFile(g.s.FS(), filepath.Join(srcDir, bootSrc), filepath.Join(targetDir, bootTarget))
	if err != nil {
		return fmt.Errorf("copying file '%s': %w", bootSrc, err)
	}

	err = g.writeGrubConfig(targetDir, grubTmpl, data)
	if err != nil {
		return fmt.Errorf("failed writing EFI grub config file: %w", err)
	}

	return nil
}

func grubArch(arch string) string {
	switch arch {
	case platform.ArchArm64:
		return platform.ArchAarch64
	default:
		return arch
	}
}

func bootFiles(arch string) []string {
	switch arch {
	case platform.ArchRiscv64:
		return []string{grubImg}
	default:
		return []string{grubImg, "MokManager.efi"}
	}

}

// defaultEfiBootFileName returns the default src/target efi application name for the provided platform:
// * x86_64: bootx64.efi
// * aarch64: bootaa64.efi
// * riscv64: bootriscv64.efi
// defaults to x86_64.
func defaultEfiBootFileName(p *platform.Platform) (string, string) {
	const shimEfi = "shim.efi"

	switch p.Arch {
	case platform.ArchAarch64:
		return shimEfi, "bootaa64.efi"
	case platform.ArchArm64:
		return shimEfi, "bootaa64.efi"
	case platform.ArchRiscv64:
		// shim does not exist yet on riscv64
		return grubImg, "bootriscv64.efi"
	default:
		return shimEfi, "bootx64.efi"
	}
}

// installGrub installs grub themes and configs to $ESP/grub2
func (g *Grub) installGrub(rootPath, espDir string) error {
	g.s.Logger().Info("Syncing grub2 directory to ESP...")

	target := filepath.Join(espDir, "grub2")
	err := vfs.MkdirAll(g.s.FS(), target, vfs.DirPerm)
	if err != nil {
		return err
	}

	// Since we are copying to a vfat filesystem we have to skip symlinks.
	r := rsync.NewRsync(g.s, rsync.WithFlags("--archive", "--recursive", "--no-links"))

	err = r.SyncData(filepath.Join(rootPath, "/usr/share/grub2"), target)
	if err != nil {
		return fmt.Errorf("syncing grub files: %w", err)
	}

	return nil
}

// installDeviceTrees mirrors the device trees shipped with the kernel of the given root tree, found at
// /usr/lib/modules/<version>/dtb, to the dtb directory of the given ESP tree, or of the installer media
// tree the ESP is populated from. This is where U-Boot looks for the device tree named by its fdtfile
// variable before starting an EFI application, so the kernel is booted with a device tree matching its
// version and including the U-Boot fixups, e.g. the memory size or the memory reserved by OpenSBI. The ESP
// only holds the device trees of the last installed kernel, as U-Boot loads them before GRUB selects a
// boot entry. Nothing is done if the kernel does not ship device trees.
func (g *Grub) installDeviceTrees(rootPath, espDir string) error {
	_, kernelVersion, err := vfs.FindKernel(g.s.FS(), rootPath)
	if err != nil {
		return fmt.Errorf("finding kernel: %w", err)
	}

	srcDir := filepath.Join(rootPath, "usr", "lib", "modules", kernelVersion, DeviceTreesDir)
	if ok, _ := vfs.IsDir(g.s.FS(), srcDir, true); !ok {
		g.s.Logger().Debug("No device trees found at %s", srcDir)
		return nil
	}

	g.s.Logger().Info("Syncing device trees to ESP...")

	target := filepath.Join(espDir, DeviceTreesDir)
	err = vfs.MkdirAll(g.s.FS(), target, vfs.DirPerm)
	if err != nil {
		return fmt.Errorf("creating dir '%s': %w", target, err)
	}

	// Since we are copying to a vfat filesystem we have to skip symlinks.
	r := rsync.NewRsync(g.s, rsync.WithFlags("--archive", "--recursive", "--no-links"))
	err = r.MirrorData(srcDir, target, nil, nil)
	if err != nil {
		return fmt.Errorf("syncing device trees: %w", err)
	}

	return nil
}

// readIDAndName parses OS ID and OS name from os-relese file. Returns error of no OS ID is found.
func (g *Grub) readIDAndName(rootPath string) (osID string, displayName string, err error) {
	g.s.Logger().Info("Reading OS Release")

	osVars, err := vfs.LoadEnvFile(g.s.FS(), filepath.Join(rootPath, OsReleasePath))
	if err != nil {
		return "", "", fmt.Errorf("loading %s vars: %w", OsReleasePath, err)
	}

	var ok bool
	if osID, ok = osVars["ID"]; !ok {
		return "", "", fmt.Errorf("%s ID not set", OsReleasePath)
	}

	displayName, ok = osVars["PRETTY_NAME"]
	if !ok {
		displayName, ok = osVars["VARIANT"]
		if !ok {
			displayName = osVars["NAME"]
		}
	}
	return osID, displayName, nil
}

// installKernelInitrd copies the kernel and initrd to the given ESP path.
//
// This function takes a rootPath to find and copy kernel and initrd from there. The espDir parameter
// is the target path where artifacts will be copied to. The subfolder specifies the location under espDir
// where artifacts will be copied (mostly used on live images to specify a "boot" folder). The fips parameter makes
// the kernel .hmac file mandatory, as it is required to boot in FIPS mode, otherwise it is only copied if present.
// Finally extensions are the CPIO files stacked into the initrd.
//
// Returns a grubBootEntry with the kernel and initrd paths relative to espDir.
func (g *Grub) installKernelInitrd(rootPath, espDir, subfolder string, fips bool, extensions ...string) (grubBootEntry, error) {
	g.s.Logger().Info("Installing kernel/initrd")
	entry := grubBootEntry{}

	osID, displayName, err := g.readIDAndName(rootPath)
	if err != nil {
		return entry, fmt.Errorf("failed parsing OS release: %w", err)
	}

	kernel, kernelVersion, err := vfs.FindKernel(g.s.FS(), rootPath)
	if err != nil {
		return entry, fmt.Errorf("finding kernel: %w", err)
	}

	targetDir := filepath.Join(espDir, subfolder, osID, kernelVersion)
	err = vfs.MkdirAll(g.s.FS(), targetDir, vfs.DirPerm)
	if err != nil {
		return entry, fmt.Errorf("creating kernel dir '%s': %w", targetDir, err)
	}

	err = vfs.CopyFile(g.s.FS(), kernel, targetDir)
	if err != nil {
		return entry, fmt.Errorf("copying kernel '%s': %w", kernel, err)
	}

	// Copy kernel .hmac in order to enable FIPS. It is only required to boot in FIPS mode,
	// as only then the initrd checks the kernel integrity with it.
	kernelHmac, err := vfs.FindKernelHmac(g.s.FS(), kernel)
	switch {
	case err == nil:
		err = vfs.CopyFile(g.s.FS(), kernelHmac, targetDir)
		if err != nil {
			return entry, fmt.Errorf("copying kernel hmac '%s': %w", kernelHmac, err)
		}
	case fips:
		return entry, fmt.Errorf("finding kernel hmac '%s': %w", kernel, err)
	default:
		g.s.Logger().Warn("Kernel hmac not found, the system can not boot in FIPS mode: %s", err.Error())
	}

	initrdPath, err := g.findInitrd(kernel)
	if err != nil {
		return entry, fmt.Errorf("finding initrd path: %w", err)
	}

	g.s.Logger().Debug("Concatenating extensions %v and initrd %q", extensions, initrdPath)
	err = vfs.ConcatFiles(g.s.FS(), append(extensions, initrdPath), filepath.Join(targetDir, Initrd))
	if err != nil {
		return entry, fmt.Errorf("copying initrd '%s': %w", initrdPath, err)
	}
	entry.Linux = filepath.Join("/", subfolder, osID, kernelVersion, filepath.Base(kernel))
	entry.Initrd = filepath.Join("/", subfolder, osID, kernelVersion, Initrd)
	entry.DisplayName = displayName

	return entry, nil
}

// installNetbootKernelInitrd copies the kernel and initrd from the media to the boot folder of a target.
//
// While installKernelInitrd looks at the OS root, this function uses a LiveMedia tree created by InstallLive. Files are
// found then copied world readable to make them work with HTTP.
//
// Returns a grubBootEntry with Kernel and Initrd paths relative to root of target.
func (g *Grub) installNetbootKernelInitrd(rootPath, target string) (grubBootEntry, error) {
	g.s.Logger().Info("Installing kernel/initrd")
	entry := grubBootEntry{}

	targetDir := filepath.Join(target, liveBootPath)
	err := vfs.MkdirAll(g.s.FS(), targetDir, vfs.DirPerm)
	if err != nil {
		return entry, fmt.Errorf("creating netboot target dir: %w", err)
	}

	kernelPath, err := vfs.FindFile(g.s.FS(), rootPath, vfs.KernelPatterns(filepath.Join(liveBootPath, "*/*"))...)
	if err != nil {
		return entry, fmt.Errorf("finding kernel: %w", err)
	}

	kernelTarget := filepath.Join(targetDir, "vmlinuz")
	err = vfs.CopyFile(g.s.FS(), kernelPath, kernelTarget)
	if err != nil {
		return entry, fmt.Errorf("copying kernel '%s': %w", kernelPath, err)
	}

	initrdPath, err := g.findInitrd(kernelPath)
	if err != nil {
		return entry, fmt.Errorf("finding initrd path: %w", err)
	}

	initrdTarget := filepath.Join(targetDir, Initrd)
	err = vfs.CopyFile(g.s.FS(), initrdPath, initrdTarget)
	if err != nil {
		return entry, fmt.Errorf("copying initrd '%s': %w", initrdPath, err)
	}

	for _, file := range []string{kernelTarget, initrdTarget} {
		err = g.s.FS().Chmod(file, 0o644)
		if err != nil {
			return entry, fmt.Errorf("setting permissions for '%s': %w", file, err)
		}
	}

	entry.Linux = filepath.Join("/", liveBootPath, "vmlinuz")
	entry.Initrd = filepath.Join("/", liveBootPath, Initrd)

	return entry, nil
}

// isFipsCmdline returns true if the given kernel command line boots the system in FIPS mode
func isFipsCmdline(cmdline string) bool {
	return slices.Contains(strings.Fields(cmdline), "fips=1")
}

// findInitrd returns the initrd sitting next to the given kernel file
func (g *Grub) findInitrd(kernel string) (string, error) {
	initrd := filepath.Join(filepath.Dir(kernel), Initrd)
	if exists, _ := vfs.Exists(g.s.FS(), initrd); !exists {
		return "", fmt.Errorf("initrd not found")
	}
	return initrd, nil
}

func (g *Grub) readGrubEnv(path string) (map[string]string, error) {
	stdOut, err := g.s.Runner().Run("grub2-editenv", path, "list")
	if err != nil {
		return nil, fmt.Errorf("reading grubenv '%s': %w", path, err)
	}

	val, err := godotenv.UnmarshalBytes(stdOut)
	if err != nil {
		return nil, fmt.Errorf("unmarshalling '%s': %w", path, err)
	}

	return val, nil
}

func (g *Grub) updateBootEntries(espDir string, newEntries ...*grubBootEntry) error {
	grubEnvPath := filepath.Join(espDir, grubEnvFile)
	activeEntries := []string{}
	hasRecovery := false
	hasDefault := false

	// Read current entries
	if ok, _ := vfs.Exists(g.s.FS(), grubEnvPath); ok {
		grubEnv, err := g.readGrubEnv(grubEnvPath)
		if err != nil {
			return fmt.Errorf("loading grubenv '%s': %w", grubEnvPath, err)
		}

		for _, entry := range strings.Fields(grubEnv["entries"]) {
			if entry == DefaultBootID {
				hasDefault = true
				continue
			}
			if entry == RecoveryBootID {
				hasRecovery = true
				continue
			}

			activeEntries = append(activeEntries, entry)
		}
	}

	err := vfs.MkdirAll(g.s.FS(), filepath.Join(espDir, "loader", "entries"), vfs.DirPerm)
	if err != nil {
		return fmt.Errorf("creating loader dir: %w", err)
	}

	// create boot entries
	for _, entry := range newEntries {
		// do not update recovery entry if already exists
		if entry.ID == RecoveryBootID && hasRecovery {
			continue
		}

		err = g.writeBootEntry(espDir, entry)
		if err != nil {
			return err
		}

		if entry.ID == DefaultBootID {
			hasDefault = true
			continue
		}
		activeEntries = append(activeEntries, entry.ID)
	}

	slices.Reverse(activeEntries)
	if hasDefault {
		activeEntries = append([]string{DefaultBootID}, activeEntries...)
	}
	if hasRecovery {
		activeEntries = append(activeEntries, RecoveryBootID)
	}

	// update entries variable in /boot/grubenv
	stdOut, err := g.s.Runner().Run("grub2-editenv", grubEnvPath, "set", fmt.Sprintf("entries=%s", strings.Join(activeEntries, " ")))
	g.s.Logger().Debug("grub2-editenv stdout: %s", string(stdOut))

	return err
}

func (g Grub) writeBootEntry(espDir string, entry *grubBootEntry) error {
	displayName := fmt.Sprintf("display_name=%s", entry.DisplayName)
	linux := fmt.Sprintf("linux=%s", entry.Linux)
	initrd := fmt.Sprintf("initrd=%s", entry.Initrd)
	cmdline := fmt.Sprintf("cmdline=%s", entry.CmdLine)

	stdOut, err := g.s.Runner().Run("grub2-editenv", filepath.Join(espDir, "loader", "entries", entry.ID), "set", displayName, linux, initrd, cmdline)
	g.s.Logger().Debug("grub2-editenv stdout: %s", string(stdOut))
	if err != nil {
		return err
	}
	return nil
}
