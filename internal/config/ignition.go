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

package config

import (
	"context"
	_ "embed"
	"fmt"
	"path/filepath"

	"github.com/suse/elemental/v3/internal/butane"
	"github.com/suse/elemental/v3/internal/cpio"
	"github.com/suse/elemental/v3/internal/image"
	"github.com/suse/elemental/v3/pkg/extensions"
	"github.com/suse/elemental/v3/pkg/manifest/api"
	"github.com/suse/elemental/v3/pkg/manifest/resolver"
	"github.com/suse/elemental/v3/pkg/semverutil"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

const (
	ensureSysextUnitName        = "ensure-sysext.service"
	reloadKernelModulesUnitName = "reload-kernel-modules.service"
	updateLinkerCacheUnitName   = "update-linker-cache.service"
	ignitionFileName            = "10-elemental.ign"
	ignitionFromButaneFileName  = "90-butane.ign"

	// ButaneVariant and ButaneVersion are the Butane spec of every generated configuration.
	ButaneVariant = "fcos"
	ButaneVersion = "1.6.0"
)

var (
	//go:embed templates/ensure-sysext.service
	ensureSysextUnit string

	//go:embed templates/reload-kernel-modules.service
	reloadKernelModulesUnit string

	//go:embed templates/update-linker-cache.service
	updateLinkerCacheUnit string
)

// configureSystem writes the Ignition configuration file including:
// * Predefined Butane configuration
// * Kubernetes configuration and deployment files
// * Systemd extensions
// * Kubernetes distribution installation service
//
// it builds a CPIO file containing the Ignition configuration at /usr/lib/ignition/base.d, then the CPIO file
// is used as an initrd extension allowing the user to provide additional user configuration to be merged on top.
// For legacy manifests (pre 3.1 releases) it writes the configuration as the user ignition file as part of the
// ignition volume.
func (m *Manager) configureSystem(ctx context.Context, conf *image.Configuration, output Output, manifest *resolver.ResolvedManifest, ext []api.SystemdExtension) error {
	const initrdBaseVer = "3.1.0"
	var (
		butaneCfg butane.Config
		cVer      semverutil.Version
		err       error
	)

	butaneCfg.Variant = ButaneVariant
	butaneCfg.Version = ButaneVersion

	k8sEnabled := conf.IsKubernetesEnabled()

	if len(conf.ButaneConfig) == 0 &&
		!k8sEnabled &&
		len(ext) == 0 {
		m.system.Logger().Info("No ignition configuration required")
		return nil
	}

	if k8sEnabled {
		err := m.unpackKubernetesArtifacts(ctx, manifest, output)
		if err != nil {
			return fmt.Errorf("unpacking k8s: %w", err)
		}

		err = m.configureKubernetes(ctx, conf, manifest, output, &butaneCfg)
		if err != nil {
			return err
		}
	}

	if err = appendExtensions(&butaneCfg, ext); err != nil {
		return err
	}

	// on legacy manifests (pre v3.1) embedding ignition configuration as part of the initrd
	// is not supported, in that case write the user ignition configuration as part of the
	// configuration partition.
	refVer, _ := semverutil.Parse(initrdBaseVer)
	if manifest != nil {
		cVer, err = manifest.GetElementalVersion()
		if err != nil {
			m.system.Logger().Warn("could not parse manifest version: %s", err.Error())
		}
	}
	if cVer.LessThan(refVer) {
		return m.writeUserIgnitionConfig(output, butaneCfg, conf.ButaneConfig)
	}

	return m.writeBaseIgnitionConfig(output, butaneCfg, conf.ButaneConfig)
}

// appendExtensions adds the systemd extensions list and the units that activate them.
// The extension images themselves are part of the OS image, not of the configuration.
func appendExtensions(butaneCfg *butane.Config, ext []api.SystemdExtension) error {
	if len(ext) == 0 {
		return nil
	}

	data, err := extensions.Serialize(ext)
	if err != nil {
		return fmt.Errorf("serializing extensions: %w", err)
	}

	butaneCfg.AddFileInline(extensions.File, &data, 0o644)

	butaneCfg.AddSystemdUnit(ensureSysextUnitName, ensureSysextUnit, true)
	butaneCfg.AddSystemdUnit(reloadKernelModulesUnitName, reloadKernelModulesUnit, true)
	butaneCfg.AddSystemdUnit(updateLinkerCacheUnitName, updateLinkerCacheUnit, true)

	return nil
}

// writeUserIgnitionConfig writes the generated Ignition configuration including the user provided butane configuration
// as the ignition file stored in the 'ignition' volume.
func (m *Manager) writeUserIgnitionConfig(output Output, config butane.Config, butaneConfig map[string]any) (err error) {
	if len(butaneConfig) > 0 {
		m.system.Logger().Info("Translating butane configuration to Ignition syntax")

		ignitionBytes, err := butane.TranslateBytes(m.system, butaneConfig)
		if err != nil {
			return fmt.Errorf("failed translating butane configuration: %w", err)
		}
		config.MergeInlineIgnition(string(ignitionBytes))
	}

	ignitionFile := filepath.Join(output.FirstbootConfigDir(), image.IgnitionFilePath())
	err = butane.WriteIgnitionFile(m.system, config, ignitionFile)
	if err != nil {
		return fmt.Errorf("writing ignition file %q: %w", ignitionFile, err)
	}

	return nil
}

// writeBaseIgnitionConfig renders the generated Ignition configuration including the user provided butane configuration
// as part of a CPIO file, which can be used to extend the OS initrd and include ignition base configuration the expected
// /usr/lib/ignition/base.d path
func (m *Manager) writeBaseIgnitionConfig(output Output, config butane.Config, butaneConfig map[string]any) (err error) {
	tmpDir, err := vfs.TempDir(m.system.FS(), output.RootPath, "initrd")
	if err != nil {
		return fmt.Errorf("creating temporary directory for ignition initrd extension: %w", err)
	}
	defer func() {
		e := m.system.FS().RemoveAll(tmpDir)
		if err == nil && e != nil {
			err = e
		}
	}()

	ignitionFile := filepath.Join(tmpDir, image.IgnitionBaseConfigPath(), ignitionFileName)
	err = butane.WriteIgnitionFile(m.system, config, ignitionFile)
	if err != nil {
		return fmt.Errorf("writing ignition file %q: %w", ignitionFile, err)
	}

	if len(butaneConfig) > 0 {
		m.system.Logger().Info("Translating butane configuration to Ignition syntax")

		butaneFile := filepath.Join(tmpDir, image.IgnitionBaseConfigPath(), ignitionFromButaneFileName)
		err = butane.WriteIgnitionFile(m.system, butaneConfig, butaneFile)
		if err != nil {
			return fmt.Errorf("writing ignition file %q: %w", butaneFile, err)
		}
	}

	return cpio.CreateCPIO(context.Background(), m.system, tmpDir, output.InitrdExtensionFile())
}
