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
	"bytes"
	"context"
	"errors"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/internal/image"
	"github.com/suse/elemental/v3/internal/image/kubernetes"
	"github.com/suse/elemental/v3/internal/image/release"
	"github.com/suse/elemental/v3/pkg/extensions"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/manifest/api"
	"github.com/suse/elemental/v3/pkg/manifest/api/core"
	"github.com/suse/elemental/v3/pkg/manifest/resolver"
	"github.com/suse/elemental/v3/pkg/sys"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

var _ = Describe("Render", func() {
	var (
		output  = Output{RootPath: "/_out"}
		fs      vfs.FS
		cleanup func()
		system  *sys.System
		conf    *image.Configuration
		m       *Manager
	)

	manifest := &resolver.ResolvedManifest{
		CorePlatform: &core.ReleaseManifest{
			Metadata: &core.Metadata{Elemental: &core.Elemental{Version: "3.0"}},
			Components: core.Components{
				Kubernetes: &core.Kubernetes{
					Version: "v1.35.0+rke2r1",
					Image:   "registry.example.com/rke2:1.35_1.0",
				},
				Systemd: api.Systemd{
					Extensions: []api.SystemdExtension{{Name: "foo", Image: "registry.example.com/foo:1.0"}},
				},
			},
		},
	}

	BeforeEach(func() {
		var err error
		fs, cleanup, err = sysmock.TestFS(nil)
		Expect(err).ToNot(HaveOccurred())

		system, err = sys.NewSystem(sys.WithFS(fs), sys.WithLogger(log.New(log.WithDiscardAll())))
		Expect(err).ToNot(HaveOccurred())

		conf = &image.Configuration{
			Release: release.Release{
				ManifestURI: "https://example.com/release-manifest.yaml",
				Components: release.Components{
					Kubernetes:        &struct{}{},
					SystemdExtensions: []release.SystemdExtension{{Name: "foo"}},
				},
			},
		}

		m = NewManager(system, &helmConfiguratorMock{},
			WithManifestResolver(&resolverMock{resolveFunc: func(string) (*resolver.ResolvedManifest, error) {
				return manifest, nil
			}}),
			// Rendering targets an image that already contains the artifacts.
			WithUnpackFunc(func(context.Context, string, string) error {
				return errors.New("render must not unpack images")
			}),
		)
	})

	AfterEach(func() {
		cleanup()
	})

	It("renders the Kubernetes configuration and systemd extensions without building anything", func() {
		cfg, rm, err := m.Render(context.Background(), conf, output)
		Expect(err).ToNot(HaveOccurred())
		Expect(rm).To(Equal(manifest))

		Expect(cfg.Variant).To(Equal(ButaneVariant))
		Expect(cfg.Version).To(Equal(ButaneVersion))

		// Without nodes in cluster.yaml, the node role comes from runtime.env.
		Expect(findFileContentsInConfig(cfg, filepath.Join("/", image.RuntimeEnvPath()))).ToNot(BeNil())
		Expect(findFileContentsInConfig(cfg, extensions.File)).To(HaveValue(ContainSubstring("foo")))

		units := map[string]bool{}
		for _, u := range cfg.Systemd.Units {
			units[u.Name] = true
		}
		Expect(units).To(HaveKey(ensureSysextUnitName))
		Expect(units).To(HaveKey(k8sConfigUnitName))

		exists, _ := vfs.Exists(fs, output.OverlaysDir())
		Expect(exists).To(BeFalse(), "render must not write image overlays")
	})

	It("renders systemd extensions without Kubernetes", func() {
		conf.Release.Components.Kubernetes = nil

		cfg, _, err := m.Render(context.Background(), conf, output)
		Expect(err).ToNot(HaveOccurred())
		Expect(findFileContentsInConfig(cfg, extensions.File)).ToNot(BeNil())
		Expect(findFileContentsInConfig(cfg, filepath.Join("/", image.RuntimeEnvPath()))).To(BeNil())
	})

	DescribeTable("rejects air-gapped configuration",
		func(mutate func(*image.Configuration), airgap bool) {
			mutate(conf)
			m.airgap = airgap

			_, _, err := m.Render(context.Background(), conf, output)
			Expect(err).To(MatchError(ContainSubstring("air-gapped")))
		},
		Entry("--airgap", func(*image.Configuration) {}, true),
		Entry("embedded registry", func(c *image.Configuration) {
			c.Kubernetes.EmbeddedRegistry = &kubernetes.EmbeddedRegistry{}
		}, false),
	)

	DescribeTable("skips configuration delivered on the firstboot configuration partition with a warning",
		func(mutate func(*image.Configuration), message string) {
			buffer := &bytes.Buffer{}
			system, err := sys.NewSystem(sys.WithFS(fs), sys.WithLogger(log.New(log.WithBuffer(buffer))))
			Expect(err).ToNot(HaveOccurred())
			m.system = system
			mutate(conf)

			_, _, err = m.Render(context.Background(), conf, output)
			Expect(err).ToNot(HaveOccurred())
			Expect(buffer.String()).To(ContainSubstring(message))

			exists, _ := vfs.Exists(fs, output.CatalystConfigDir())
			Expect(exists).To(BeFalse(), "nothing is written for the firstboot configuration partition")
		},
		Entry("network configuration", func(c *image.Configuration) {
			c.Network.ConfigDir = "/config/network"
		}, "Skipping the network configuration"),
		Entry("custom scripts", func(c *image.Configuration) {
			c.Custom.ScriptsDir = "/config/custom/scripts"
		}, "Skipping the custom scripts"),
	)

	It("fails when the release has no Kubernetes", func() {
		m.rmResolver = &resolverMock{resolveFunc: func(string) (*resolver.ResolvedManifest, error) {
			return &resolver.ResolvedManifest{CorePlatform: &core.ReleaseManifest{
				Metadata: &core.Metadata{Elemental: &core.Elemental{Version: "3.0"}},
			}}, nil
		}}

		_, _, err := m.Render(context.Background(), conf, output)
		Expect(err).To(MatchError(ContainSubstring("kubernetes release not found")))
	})
})
