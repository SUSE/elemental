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

package action

import (
	"context"
	"fmt"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/urfave/cli/v3"
	"go.yaml.in/yaml/v3"

	cmdpkg "github.com/suse/elemental/v3/internal/cli/cmd"
	"github.com/suse/elemental/v3/pkg/bootloader"
	"github.com/suse/elemental/v3/pkg/crypto"
	"github.com/suse/elemental/v3/pkg/deployment"
	"github.com/suse/elemental/v3/pkg/fips"
	"github.com/suse/elemental/v3/pkg/firmware"
	"github.com/suse/elemental/v3/pkg/install"
	"github.com/suse/elemental/v3/pkg/installer"
	"github.com/suse/elemental/v3/pkg/sys"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
	"github.com/suse/elemental/v3/pkg/transaction"
	"github.com/suse/elemental/v3/pkg/unpack"
	"github.com/suse/elemental/v3/pkg/upgrade"
)

func Install(ctx context.Context, cmd *cli.Command) error {
	var s *sys.System
	args := &cmdpkg.InstallArgs
	if cmd.Root().Metadata == nil || cmd.Root().Metadata["system"] == nil {
		return fmt.Errorf("error setting up initial configuration")
	}
	s = cmd.Root().Metadata["system"].(*sys.System)

	s.Logger().Info("Starting install action")
	s.Logger().Debug("Install action called with args: %+v", args)

	d, err := digestInstallSetup(s, args)
	if err != nil {
		s.Logger().Error("Failed to collect installation setup")
		return err
	}

	s.Logger().Info("Checked configuration, running installation process")

	ctxCancel, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	go func() {
		<-ctx.Done()
		stop()
	}()

	installer, err := initInstaller(ctxCancel, s, d, args)
	if err != nil {
		return fmt.Errorf("initiating installer components: %w", err)
	}

	err = installer.Install(d)
	if err != nil {
		s.Logger().Error("Installation failed")
		return err
	}

	s.Logger().Info("Installation complete")

	return nil
}

func initInstaller(ctx context.Context, s *sys.System, d *deployment.Deployment, args *cmdpkg.InstallFlags) (*install.Installer, error) {
	bootloader, err := bootloader.New(d.BootConfig.Bootloader, s)
	if err != nil {
		s.Logger().Error("Parsing boot config failed")
		return nil, err
	}

	snapshotter, err := transaction.New(ctx, s, d, d.Snapshotter.Name)
	if err != nil {
		s.Logger().Error("Parsing snapshotter config failed")
		return nil, err
	}

	unpackOpts := []unpack.Opt{unpack.WithVerify(args.Verify), unpack.WithLocal(args.Local)}
	manager := firmware.NewEfiBootManager(s)
	upgrader := upgrade.New(
		ctx, s, upgrade.WithBootManager(manager), upgrade.WithBootloader(bootloader),
		upgrade.WithSnapshotter(snapshotter),
		upgrade.WithUnpackOpts(unpackOpts...),
	)
	installer := install.New(
		ctx, s, install.WithUpgrader(upgrader),
		install.WithUnpackOpts(unpackOpts...),
		install.WithBootloader(bootloader),
	)
	return installer, nil
}

// loadDescriptionFile reads the given deployment description file into the given deployment object
func loadDescriptionFile(s *sys.System, file string, d *deployment.Deployment) error {
	data, err := s.FS().ReadFile(file)
	if err != nil {
		return fmt.Errorf("could not read description file '%s': %w", file, err)
	}
	err = yaml.Unmarshal(data, d)
	if err != nil {
		return fmt.Errorf("could not unmarshal config file: %w", err)
	}
	// Relative image source paths resolve against the description file
	if err = d.ResolveSources(s.FS(), filepath.Dir(file)); err != nil {
		return fmt.Errorf("resolving image sources of description file '%s': %w", file, err)
	}
	s.Logger().Info("Loaded deployment description file: %s", file)
	return nil
}

// imageSource parses an image source given on the command line. Relative
// paths resolve against the working directory.
func imageSource(s *sys.System, ref, srcType string) (*deployment.ImageSource, error) {
	src, err := deployment.NewSrc(ref, srcType)
	if err != nil {
		return nil, err
	}
	if err = src.Resolve(s.FS(), ""); err != nil {
		return nil, err
	}
	return src, nil
}

// setBootloader configures the bootloader for the given deployment with the given flags
func setBootloader(s *sys.System, d *deployment.Deployment, bootloaderType, cmdline string, createEntry bool) {
	disk := d.GetSystemDisk()
	if createEntry && disk != nil {
		d.Firmware.BootEntries = []*firmware.EfiBootEntry{
			firmware.DefaultBootEntry(s.Platform(), disk.Device),
		}
	}

	if d.BootConfig == nil {
		d.BootConfig = &deployment.BootConfig{}
	}
	if bootloaderType != bootloader.BootNone {
		d.BootConfig.Bootloader = bootloaderType
	}

	if cmdline != "" {
		d.BootConfig.KernelCmdline = cmdline
	}

	if d.IsFipsEnabled() {
		d.BootConfig.KernelCmdline = fips.AppendCommandLine(d.BootConfig.KernelCmdline)
	}
}

// digestInstallSetup produces the Deployment object required to describe the installation parameters
func digestInstallSetup(s *sys.System, flags *cmdpkg.InstallFlags) (*deployment.Deployment, error) {
	d := deployment.DefaultDeployment()

	// Given flags always have precedence compared to in-place configuration of live media
	if flags.Description != "" {
		err := loadDescriptionFile(s, flags.Description, d)
		if err != nil {
			return nil, err
		}
	} else if install.IsLiveMedia(s) {
		if ok, _ := vfs.Exists(s.FS(), installer.InstallDesc); ok {
			err := loadDescriptionFile(s, installer.InstallDesc, d)
			if err != nil {
				return nil, err
			}
		}
	}

	err := applyInstallFlags(s, d, flags)
	if err != nil {
		return nil, fmt.Errorf("defining the deployment details: %w", err)
	}

	return d, nil
}

func applyInstallFlags(s *sys.System, d *deployment.Deployment, flags *cmdpkg.InstallFlags) error {
	disk := d.GetSystemDisk()
	if flags.Target != "" && disk != nil {
		disk.Device = flags.Target
	}

	if flags.OperatingSystemImage != "" {
		srcOS, err := imageSource(s, flags.OperatingSystemImage, flags.OperatingSystemType)
		if err != nil {
			return fmt.Errorf("failed parsing OS source URI ('%s'): %w", flags.OperatingSystemImage, err)
		}
		d.SourceOS = srcOS
	}

	if flags.Overlay != "" {
		overlay, err := imageSource(s, flags.Overlay, flags.OverlayType)
		if err != nil {
			return fmt.Errorf("failed parsing overlay source URI ('%s'): %w", flags.Overlay, err)
		}
		d.OverlayTree = overlay
	}

	if flags.ConfigScript != "" {
		d.CfgScript = flags.ConfigScript
	}

	if flags.CryptoPolicy != "" {
		cryptoPolicy := crypto.Policy(flags.CryptoPolicy)
		if cryptoPolicy.IsValid() {
			d.Security.CryptoPolicy = cryptoPolicy
		}
	}

	setBootloader(s, d, flags.Bootloader, flags.KernelCmdline, flags.CreateBootEntry)

	if flags.Snapshotter != "" {
		d.Snapshotter.Name = flags.Snapshotter

		if d.Snapshotter.Name == "overwrite" {
			s.Logger().Warn("'overwrite' snapshotter is a debugging tool and should not be used for production installation")

			sysPart := d.GetSystemPartition()
			if sysPart != nil {
				sysPart.FileSystem = deployment.Ext4
				sysPart.RWVolumes = nil
			}
		}
	}

	err := d.Sanitize(s)
	if err != nil {
		return fmt.Errorf("inconsistent deployment setup found: %w", err)
	}
	return nil
}
