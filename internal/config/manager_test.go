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
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/internal/butane"
	v0 "github.com/suse/elemental/v3/internal/config/v0"
	"github.com/suse/elemental/v3/internal/image"
	"github.com/suse/elemental/v3/internal/image/kubernetes"
	"github.com/suse/elemental/v3/internal/image/release"
	"github.com/suse/elemental/v3/pkg/deployment"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/manifest/api"
	"github.com/suse/elemental/v3/pkg/manifest/api/core"
	"github.com/suse/elemental/v3/pkg/manifest/api/solution"
	"github.com/suse/elemental/v3/pkg/manifest/resolver"
	"github.com/suse/elemental/v3/pkg/sys"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

func TestConfigurationSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Configuration test suite")
}

type helmConfiguratorMock struct {
	configureFunc   func(*image.Configuration, *resolver.ResolvedManifest, *butane.Config) ([]string, error)
	containerImages []string
}

func (h *helmConfiguratorMock) Configure(_ context.Context, conf *image.Configuration, manifest *resolver.ResolvedManifest, bConf *butane.Config) ([]string, error) {
	if h.configureFunc != nil {
		return h.configureFunc(conf, manifest, bConf)
	}

	panic("not implemented")
}

func (h *helmConfiguratorMock) ContainerImages() []string {
	return h.containerImages
}

func findFileContentsInConfig(config *butane.Config, name string) *string {
	for _, f := range config.Storage.Files {
		if f.Path == name {
			return f.Contents.Inline
		}
	}
	return nil
}

func findFileModeInConfig(config *butane.Config, name string) *int {
	for _, f := range config.Storage.Files {
		if f.Path == name {
			return f.Mode
		}
	}
	return nil
}

type resolverMock struct {
	resolveFunc func(uri string) (*resolver.ResolvedManifest, error)
}

func (r *resolverMock) Resolve(uri string) (*resolver.ResolvedManifest, error) {
	if r.resolveFunc != nil {
		return r.resolveFunc(uri)
	}

	panic("not implemented")
}

type downloaderMock struct {
	fileFunc    func(ctx context.Context, fs vfs.FS, url, path string) error
	urlBodyFunc func(ctx context.Context, url string) (io.ReadCloser, error)
}
type rcloser struct {
	readFunc  func(p []byte) (n int, err error)
	closeFunc func() error
}

func (r rcloser) Close() error {
	if r.closeFunc != nil {
		return r.closeFunc()
	}
	return nil
}

func (r rcloser) Read(p []byte) (n int, err error) {
	if r.readFunc != nil {
		return r.readFunc(p)
	}
	return 0, io.EOF
}

func (d downloaderMock) File(ctx context.Context, fs vfs.FS, url, path string) error {
	if d.fileFunc != nil {
		return d.fileFunc(ctx, fs, url, path)
	}
	return nil
}

func (d downloaderMock) URLBody(ctx context.Context, url string) (io.ReadCloser, error) {
	if d.urlBodyFunc != nil {
		return d.urlBodyFunc(ctx, url)
	}
	return io.NopCloser(strings.NewReader(testManifest)), nil
}

const testManifest = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: test\n  namespace: default\n"

var _ = Describe("Manager", func() {
	var output = Output{
		RootPath: "/_out",
	}
	var configDir v0.Dir = "/config"
	var fs vfs.FS
	var cleanup func()
	var err error
	var system *sys.System
	var defaultHelmFunc func(c *image.Configuration, rm *resolver.ResolvedManifest, bc *butane.Config) ([]string, error)
	var defaultResolveFunc func(uri string) (*resolver.ResolvedManifest, error)
	var butaneConfigString = `
version: 1.6.0
variant: fcos
passwd:
  usrs:
  - name: pipo
    password_hash: $y$j9T$aUmgEDoFIDPhGxEe2FUjc/$C5A...
`
	var activeReleaseManifest *resolver.ResolvedManifest
	var activeConfig = &image.Configuration{
		Network: image.Network{
			ConfigDir: configDir.NetworkDir(),
		},
		Kubernetes: kubernetes.Kubernetes{
			RemoteManifests: []string{"remote-manifest1.yaml"},
			LocalManifests:  []string{filepath.Join(configDir.KubernetesManifestsDir(), "local-manifest1.yaml")},
		},
		Release: release.Release{
			ManifestURI: "https://foo.bar/release-manifest.yaml",
			Components: release.Components{
				SystemdExtensions: []release.SystemdExtension{
					{
						Name: "foo",
					},
				},
				HelmCharts: []release.HelmChart{
					{
						Name: "bar",
					},
				},
			},
		},
	}

	BeforeEach(func() {
		fs, cleanup, err = sysmock.TestFS(map[string]any{
			fmt.Sprintf("%s/local-manifest1.yaml", configDir.KubernetesManifestsDir()): testManifest,
			fmt.Sprintf("%s/nmstate1.yaml", configDir.NetworkDir()):                    "",
		})
		Expect(err).ToNot(HaveOccurred())

		system, err = sys.NewSystem(
			sys.WithFS(fs),
			sys.WithLogger(log.New(log.WithDiscardAll())),
		)
		Expect(err).ToNot(HaveOccurred())

		defaultHelmFunc = func(c *image.Configuration, rm *resolver.ResolvedManifest, bc *butane.Config) ([]string, error) {
			return nil, nil
		}

		defaultResolveFunc = func(uri string) (*resolver.ResolvedManifest, error) {
			return &resolver.ResolvedManifest{
				CorePlatform: &core.ReleaseManifest{
					Metadata: &core.Metadata{
						Elemental: &core.Elemental{
							Version: "3.0",
						},
					}, Components: core.Components{
						Kubernetes: &core.Kubernetes{},
					},
				},
			}, nil
		}
		activeReleaseManifest = &resolver.ResolvedManifest{
			CorePlatform: &core.ReleaseManifest{
				Metadata: &core.Metadata{
					Elemental: &core.Elemental{
						Version: "3.0",
					},
				}, Components: core.Components{
					Kubernetes: &core.Kubernetes{
						Version: "v1.35.0+rke2r1",
						Image:   "registry.example.com/rke2:1.35_1.0",
					},
					Systemd: api.Systemd{
						Extensions: []api.SystemdExtension{
							{
								Name:  "foo",
								Image: "https://foo.bar/remote-foo-image",
							},
						},
					},
				},
			},
			SolutionExtension: &solution.ReleaseManifest{
				Components: solution.Components{
					Helm: &api.Helm{
						Charts: []*api.HelmChart{
							{
								Name:  "bar",
								Chart: "bar",
							},
						},
					},
				},
			},
		}
	})

	AfterEach(func() {
		cleanup()
	})

	It("Successfully applies configurations to output directory", func() {
		var bConf map[string]any
		Expect(v0.ParseAny([]byte(butaneConfigString), &bConf)).To(Succeed())

		conf := activeConfig
		conf.ButaneConfig = bConf

		m := NewManager(
			system,
			&helmConfiguratorMock{configureFunc: func(c *image.Configuration, rm *resolver.ResolvedManifest, bc *butane.Config) ([]string, error) {
				helmPath := filepath.Join(output.OverlaysDir(), image.HelmPath())
				if err := vfs.MkdirAll(fs, helmPath, vfs.DirPerm); err != nil {
					return nil, err
				}

				files := []string{}
				for _, chart := range rm.SolutionExtension.Components.Helm.Charts {
					files = append(files, chart.Name)
					_, err := fs.Create(filepath.Join(helmPath, chart.Name))
					if err != nil {
						return nil, err
					}
				}
				return files, nil
			}},
			WithManifestResolver(&resolverMock{resolveFunc: func(uri string) (*resolver.ResolvedManifest, error) {
				if uri == activeConfig.Release.ManifestURI {
					return activeReleaseManifest, nil
				}

				panic("missing release manifest")
			}}),
			WithDownloader(&downloaderMock{
				fileFunc: func(_ context.Context, fs vfs.FS, _, path string) error {
					_, err := fs.Create(filepath.Join(path))
					return err
				}}),
			WithUnpackFunc(func(ctx context.Context, imageRef, destDir string) error {
				installSh := filepath.Join(destDir, "install.sh")
				return fs.WriteFile(installSh, []byte("#!/bin/sh\necho test"), 0755)
			}),
		)

		r, err := m.ConfigureComponents(context.Background(), conf, output)
		Expect(err).ToNot(HaveOccurred())

		Expect(r).ToNot(BeNil())
		Expect(r).To(Equal(activeReleaseManifest))

		_, err = fs.Stat(filepath.Join(output.OverlaysDir(), image.HelmPath(), "bar"))
		Expect(err).ToNot(HaveOccurred())
		_, err = fs.Stat(filepath.Join(output.OverlaysDir(), image.KubernetesInstallPath(), "install.sh"))
		Expect(err).ToNot(HaveOccurred())
		_, err = fs.Stat(filepath.Join(output.FirstbootConfigDir(), image.IgnitionFilePath()))
		Expect(err).ToNot(HaveOccurred())
		_, err = fs.Stat(filepath.Join(output.CatalystConfigDir(), "network", "nmstate1.yaml"))
		Expect(err).ToNot(HaveOccurred())
		_, err = fs.Stat(filepath.Join(output.OverlaysDir(), image.ExtensionsPath(), "remote-foo-image"))
		Expect(err).ToNot(HaveOccurred())
	})

	Describe("Release marker", func() {
		const (
			osImage  = "registry.example.com/base-os:16.1-76.43"
			isoImage = "registry.example.com/base-os-iso:16.1-76.81"
		)

		configure := func(osComponent *core.OperatingSystem) {
			rm := &resolver.ResolvedManifest{
				CorePlatform: &core.ReleaseManifest{
					Metadata: &core.Metadata{
						Elemental: &core.Elemental{
							Version: "3.0",
						},
					},
					Components: core.Components{
						OperatingSystem: osComponent,
					},
				},
			}
			m := NewManager(
				system,
				&helmConfiguratorMock{configureFunc: defaultHelmFunc},
				WithManifestResolver(&resolverMock{resolveFunc: func(string) (*resolver.ResolvedManifest, error) {
					return rm, nil
				}}),
			)
			conf := &image.Configuration{
				Release: release.Release{ManifestURI: "oci://registry.example.com/release-manifest:1.2.3"},
			}

			_, err := m.ConfigureComponents(context.Background(), conf, output)
			Expect(err).ToNot(HaveOccurred())
		}

		It("Records the release manifest and its OS image in the overlay tree of the image", func() {
			configure(&core.OperatingSystem{Image: core.Image{Base: osImage, ISO: isoImage}})

			marker, err := deployment.ParseReleaseMarker(system, output.OverlaysDir())
			Expect(err).ToNot(HaveOccurred())
			Expect(marker).ToNot(BeNil())
			Expect(*marker).To(Equal(deployment.ReleaseMarker{
				ReleaseManifest: "oci://registry.example.com/release-manifest:1.2.3",
				OSImage:         osImage,
				InstallerImage:  isoImage,
			}))

			By("Writing it where the installed system keeps its deployment file")
			_, err = fs.Stat(filepath.Join(output.OverlaysDir(), "etc", "elemental", "release.yaml"))
			Expect(err).ToNot(HaveOccurred())
		})

		It("Records nothing when the release manifest names no OS image", func() {
			configure(&core.OperatingSystem{Image: core.Image{ISO: isoImage}})

			marker, err := deployment.ParseReleaseMarker(system, output.OverlaysDir())
			Expect(err).ToNot(HaveOccurred())
			Expect(marker).To(BeNil())
		})

		It("Records nothing when the release manifest has no operating system component", func() {
			configure(nil)

			marker, err := deployment.ParseReleaseMarker(system, output.OverlaysDir())
			Expect(err).ToNot(HaveOccurred())
			Expect(marker).To(BeNil())
		})
	})

	It("Fails to configure when elemental version in core platform is not supported", func() {
		By("Using a manifest ahead of the current elemental version")
		conf := activeConfig
		activeReleaseManifest.CorePlatform.Metadata.Elemental.Version = "3.1"
		m := NewManager(
			system,
			&helmConfiguratorMock{configureFunc: defaultHelmFunc},
			WithManifestResolver(&resolverMock{resolveFunc: func(uri string) (*resolver.ResolvedManifest, error) {
				if uri == activeConfig.Release.ManifestURI {
					return activeReleaseManifest, nil
				}

				panic("missing release manifest")
			}}),
		)

		r, err := m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("core platform not supported with current elemental version"))
	})

	It("Fails to resolve release manifest during configuration", func() {
		By("Using default manifest resolver")
		m := NewManager(
			system,
			&helmConfiguratorMock{configureFunc: defaultHelmFunc},
		)
		conf := &image.Configuration{
			Release: release.Release{
				ManifestURI: "missing",
			},
		}

		r, err := m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("resolving release manifest at uri 'missing'"))

		By("Using custom manifest resolver")
		m = NewManager(
			system,
			&helmConfiguratorMock{configureFunc: defaultHelmFunc},
			WithManifestResolver(&resolverMock{resolveFunc: func(uri string) (*resolver.ResolvedManifest, error) {
				return nil, fmt.Errorf("unable to resolve manifest")
			}}),
		)
		conf = &image.Configuration{
			Release: release.Release{
				ManifestURI: "missing",
			},
		}

		r, err = m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err).To(MatchError("resolving release manifest at uri 'missing': unable to resolve manifest"))
	})

	It("Fails to configure network", func() {
		m := NewManager(
			system,
			&helmConfiguratorMock{configureFunc: defaultHelmFunc},
			WithManifestResolver(&resolverMock{resolveFunc: defaultResolveFunc}),
		)
		conf := &image.Configuration{
			Network: image.Network{
				CustomScript: "/missing/configure-network.sh",
			},
		}

		r, err := m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("/missing/configure-network.sh: no such file or directory"))
	})

	It("Fails to configure kubernetes", func() {
		By("Failing helm configuration")
		m := NewManager(
			system,
			&helmConfiguratorMock{configureFunc: func(c *image.Configuration, rm *resolver.ResolvedManifest, _ *butane.Config) ([]string, error) {
				return nil, fmt.Errorf("unable to configure helm charts")
			}},
			WithManifestResolver(&resolverMock{resolveFunc: defaultResolveFunc}),
			WithUnpackFunc(func(ctx context.Context, imageRef, destDir string) error {
				installSh := filepath.Join(destDir, "install.sh")
				return fs.WriteFile(installSh, []byte("#!/bin/sh\necho test"), 0755)
			}),
		)
		conf := &image.Configuration{
			Kubernetes: kubernetes.Kubernetes{
				Helm: &kubernetes.Helm{
					Charts: []*kubernetes.HelmChart{
						{
							Name: "foo",
						},
					},
				},
			},
		}

		r, err := m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err).To(MatchError("configuring ignition: configuring helm charts: unable to configure helm charts"))

		By("Failing to setup local Kubernetes manifests")
		conf = &image.Configuration{
			Kubernetes: kubernetes.Kubernetes{
				LocalManifests: []string{"/missing/foo.yaml"},
			},
		}

		r, err = m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("/missing/foo.yaml: no such file or directory"))

		By("Failing to setup remote Kubernetes manifests")
		m = NewManager(
			system,
			&helmConfiguratorMock{configureFunc: defaultHelmFunc},
			WithManifestResolver(&resolverMock{resolveFunc: defaultResolveFunc}),
			WithDownloader(&downloaderMock{
				urlBodyFunc: func(ctx context.Context, url string) (io.ReadCloser, error) {
					return nil, fmt.Errorf("download unavailable")
				}}),
			WithUnpackFunc(func(ctx context.Context, imageRef, destDir string) error {
				installSh := filepath.Join(destDir, "install.sh")
				return fs.WriteFile(installSh, []byte("#!/bin/sh\necho test"), 0755)
			}),
		)
		conf = &image.Configuration{
			Kubernetes: kubernetes.Kubernetes{
				RemoteManifests: []string{"https://foo.bar/foo.yaml"},
			},
		}

		r, err = m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("downloading remote Kubernetes manifest 'https://foo.bar/foo.yaml': download unavailable"))
	})

	It("Fails to configure ignition", func() {
		var butane map[string]any
		butaneConfigString := "breaking: breaking"
		Expect(v0.ParseAny([]byte(butaneConfigString), &butane)).To(Succeed())

		m := NewManager(
			system,
			&helmConfiguratorMock{configureFunc: defaultHelmFunc},
			WithManifestResolver(&resolverMock{resolveFunc: defaultResolveFunc}),
		)

		conf := &image.Configuration{
			ButaneConfig: butane,
		}

		r, err := m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("failed translating Butane config: error parsing variant; must be specified"))

	})

	It("Fails to configure systemd extensions", func() {
		m := NewManager(
			system,
			&helmConfiguratorMock{configureFunc: defaultHelmFunc},
			WithManifestResolver(&resolverMock{resolveFunc: defaultResolveFunc}),
		)

		conf := &image.Configuration{
			Release: release.Release{
				Components: release.Components{
					SystemdExtensions: []release.SystemdExtension{
						{Name: "missing"},
					},
				},
			},
		}

		r, err := m.ConfigureComponents(context.Background(), conf, output)
		Expect(r).To(BeNil())
		Expect(err).To(HaveOccurred())
		Expect(err).To(MatchError("filtering enabled systemd extensions: requested systemd extension(s) not found: [\"missing\"]"))
	})
})
