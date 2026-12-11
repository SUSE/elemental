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
	"errors"
	"fmt"

	"github.com/suse/elemental/v3/internal/butane"
	"github.com/suse/elemental/v3/internal/image"
	"github.com/suse/elemental/v3/pkg/manifest/resolver"
)

// Render generates the firstboot configuration described by conf as a Butane config,
// without building any media: the RKE2 configuration with its deploy units and scripts,
// the Helm charts (as HelmChart resources) and their secrets, the Kubernetes manifests
// and the systemd extensions list.
//
// Apart from the release manifest and remote Kubernetes manifests nothing is downloaded
// or unpacked, so the OS image the result is applied to must already contain the
// Kubernetes artifacts and systemd extensions of the same release, e.g. an image built
// by 'customize' from a configuration enabling Kubernetes and those extensions.
//
// Network configuration and custom scripts are skipped with a warning, as they are only
// delivered on the firstboot configuration partition. Air-gapped configuration is rejected.
//
// The user Butane configuration (butane.yaml) is not included; callers merge it on top.
func (m *Manager) Render(ctx context.Context, conf *image.Configuration, output Output) (*butane.Config, *resolver.ResolvedManifest, error) {
	if err := m.checkRenderable(conf); err != nil {
		return nil, nil, err
	}

	rm, err := m.resolveManifest(conf, output)
	if err != nil {
		return nil, nil, err
	}

	butaneCfg := &butane.Config{
		Variant: ButaneVariant,
		Version: ButaneVersion,
	}

	if conf.IsKubernetesEnabled() {
		if err = m.configureKubernetes(ctx, conf, rm, output, butaneCfg); err != nil {
			return nil, nil, err
		}
	}

	ext, err := enabledExtensions(rm, conf, m.system.Logger())
	if err != nil {
		return nil, nil, fmt.Errorf("filtering enabled systemd extensions: %w", err)
	}

	if err = appendExtensions(butaneCfg, ext); err != nil {
		return nil, nil, err
	}

	return butaneCfg, rm, nil
}

// checkRenderable rejects configuration that cannot be honoured without building an image,
// and warns about configuration that is skipped because it is only delivered on the
// firstboot configuration partition, which a rendered Ignition config does not carry.
func (m *Manager) checkRenderable(conf *image.Configuration) error {
	if m.airgap || conf.Kubernetes.EmbeddedRegistry != nil {
		return errors.New("configuration cannot be rendered: air-gapped deployments embed artifacts into the image")
	}

	logger := m.system.Logger()

	if needsNetworkSetup(conf) {
		logger.Warn("Skipping the network configuration: it is not part of the rendered configuration, " +
			"configure the network through the platform instead")
	}

	if conf.Custom.ScriptsDir != "" {
		logger.Warn("Skipping the custom scripts: they are not part of the rendered configuration")
	}

	return nil
}
