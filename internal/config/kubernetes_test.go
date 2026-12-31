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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/suse/elemental/v3/internal/butane"
	"github.com/suse/elemental/v3/internal/image"
	"github.com/suse/elemental/v3/internal/image/auth"
	"github.com/suse/elemental/v3/internal/image/kubernetes"
	"github.com/suse/elemental/v3/internal/image/release"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/manifest/api/core"
	"github.com/suse/elemental/v3/pkg/manifest/resolver"
	"github.com/suse/elemental/v3/pkg/semverutil"
	"github.com/suse/elemental/v3/pkg/sys"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
	"go.yaml.in/yaml/v3"
)

var _ = Describe("Kubernetes", func() {
	Describe("Resources trigger", func() {
		It("Skips manifests setup if manifests are not provided", func() {
			conf := &image.Configuration{}
			Expect(conf.NeedsManifestsSetup()).To(BeFalse())
		})

		It("Requires manifests setup if local manifests are provided", func() {
			conf := &image.Configuration{
				Kubernetes: kubernetes.Kubernetes{
					LocalManifests: []string{"/apache.yaml"},
				},
			}
			Expect(conf.NeedsManifestsSetup()).To(BeTrue())
		})

		It("Requires manifests setup if remote manifests are provided", func() {
			conf := &image.Configuration{
				Kubernetes: kubernetes.Kubernetes{
					RemoteManifests: []string{"https://raw.githubusercontent.com/rancher/local-path-provisioner/v0.0.31/deploy/local-path-storage.yaml"},
				},
			}
			Expect(conf.NeedsManifestsSetup()).To(BeTrue())
		})

		It("Skips Helm setup if charts are not provided", func() {
			conf := &image.Configuration{}
			Expect(conf.NeedsHelmChartsSetup()).To(BeFalse())
		})

		It("Requires Helm setup if user charts are provided", func() {
			conf := &image.Configuration{
				Kubernetes: kubernetes.Kubernetes{
					Helm: &kubernetes.Helm{
						Charts: []*kubernetes.HelmChart{
							{Name: "apache", RepositoryName: "apache-repo"},
						},
					},
				},
			}
			Expect(conf.NeedsHelmChartsSetup()).To(BeTrue())
		})

		It("Requires Helm setup if core charts are provided", func() {
			conf := &image.Configuration{
				Release: release.Release{
					Components: release.Components{
						HelmCharts: []release.HelmChart{
							{
								Name: "metallb",
							},
						},
					},
				},
			}

			Expect(conf.NeedsHelmChartsSetup()).To(BeTrue())
		})

		It("Requires Helm setup if solution charts are provided", func() {
			conf := &image.Configuration{
				Release: release.Release{
					Components: release.Components{
						HelmCharts: []release.HelmChart{
							{
								Name: "rancher",
							},
						},
					},
				},
			}

			Expect(conf.NeedsHelmChartsSetup()).To(BeTrue())
		})
	})

	Describe("Configuration", func() {
		var system *sys.System
		var err error
		var config *butane.Config
		var defaultManifest *resolver.ResolvedManifest
		var defaultUnpack func(ctx context.Context, imageRef, destDir string) error
		var defaultHelm *helmConfiguratorMock
		var output Output

		BeforeEach(func() {
			config = &butane.Config{}
			output = Output{RootPath: GinkgoT().TempDir()}

			system, err = sys.NewSystem(
				sys.WithLogger(log.New(log.WithDiscardAll())),
			)
			Expect(err).ToNot(HaveOccurred())

			defaultManifest = &resolver.ResolvedManifest{
				CorePlatform: &core.ReleaseManifest{
					Components: core.Components{
						Kubernetes: &core.Kubernetes{
							Version: "v1.35.0+rke2r1",
							Image:   "registry.example.com/rke2:1.35_1.0",
						},
					},
				},
			}

			defaultUnpack = func(ctx context.Context, imageRef, destDir string) error {
				return nil
			}

			defaultHelm = &helmConfiguratorMock{
				configureFunc: func(conf *image.Configuration, manifest *resolver.ResolvedManifest, _ *butane.Config) ([]string, error) {
					return []string{}, nil
				},
			}
		})

		It("Fails to configure Helm charts", func() {
			helmMock := &helmConfiguratorMock{
				configureFunc: func(conf *image.Configuration, manifest *resolver.ResolvedManifest, _ *butane.Config) ([]string, error) {
					return nil, fmt.Errorf("helm error")
				},
			}

			m := NewManager(
				system,
				helmMock,
				WithDownloader(&downloaderMock{}),
				WithUnpackFunc(defaultUnpack),
			)

			conf := &image.Configuration{
				Release: release.Release{
					Components: release.Components{
						HelmCharts: []release.HelmChart{
							{
								Name: "rancher",
							},
						},
					},
				},
			}

			err := m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)
			Expect(err).To(HaveOccurred())
			Expect(err).To(MatchError("configuring helm charts: helm error"))
		})

		It("Succeeds to configure RKE2 with additional resources", func() {
			helmMock := &helmConfiguratorMock{
				configureFunc: func(conf *image.Configuration, manifest *resolver.ResolvedManifest, _ *butane.Config) ([]string, error) {
					return []string{"rancher.yaml"}, nil
				},
			}

			m := NewManager(
				system,
				helmMock,
				WithDownloader(&downloaderMock{}),
				WithUnpackFunc(defaultUnpack),
			)

			conf := &image.Configuration{
				Kubernetes: kubernetes.Kubernetes{
					RemoteManifests: []string{"some-url"},
					Nodes: kubernetes.Nodes{
						{Hostname: "node1", Type: "server"},
					},
				},
				Release: release.Release{
					Components: release.Components{
						HelmCharts: []release.HelmChart{
							{
								Name: "rancher",
							},
						},
					},
				},
			}

			Expect(m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)).To(Succeed())

			// Verify deployment script contents
			data := findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sResDeployScriptName))
			Expect(data).NotTo(BeNil())

			Expect(*data).To(ContainSubstring("deployHelmCharts"))
			Expect(*data).To(ContainSubstring("rancher.yaml"))
			Expect(*data).To(ContainSubstring("deployManifests"))
			Expect(*data).To(ContainSubstring("deployPriorityManifests"))

			// k8s configuration script is generated
			Expect(findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sConfDeployScriptName))).NotTo(BeNil())
		})

		Describe("Manifests", func() {
			var manifestsDir string
			var m *Manager

			writeManifest := func(name, contents string) string {
				path := filepath.Join(manifestsDir, name)
				Expect(system.FS().WriteFile(path, []byte(contents), 0o644)).To(Succeed())
				return path
			}

			BeforeEach(func() {
				manifestsDir = GinkgoT().TempDir()
				m = NewManager(system, nil, WithDownloader(&downloaderMock{}), WithUnpackFunc(defaultUnpack))
			})

			It("Places HelmChartConfig manifests in the RKE2 server manifests directory", func() {
				const chartConfig = "apiVersion: helm.cattle.io/v1\nkind: HelmChartConfig\nmetadata:\n  name: rke2-ingress-nginx\n  namespace: kube-system\nspec:\n  valuesContent: |-\n    controller:\n      replicaCount: 2\n"
				const mixed = chartConfig + "---\n" + testManifest

				conf := &image.Configuration{
					Kubernetes: kubernetes.Kubernetes{
						RemoteManifests: []string{"https://example.com/remote.yaml"},
						LocalManifests: []string{
							writeManifest("ingress-config.yaml", chartConfig),
							writeManifest("mixed.yaml", mixed),
						},
					},
				}

				Expect(m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)).To(Succeed())

				data := findFileContentsInConfig(config, filepath.Join("/", image.RKE2ServerManifestsPath(), "elemental-ingress-config.yaml"))
				Expect(data).NotTo(BeNil())
				Expect(*data).To(Equal(chartConfig))
				Expect(findFileContentsInConfig(config, filepath.Join("/", image.KubernetesManifestsPath(), "ingress-config.yaml"))).To(BeNil())

				data = findFileContentsInConfig(config, filepath.Join("/", image.KubernetesManifestsPath(), "mixed.yaml"))
				Expect(data).NotTo(BeNil())
				Expect(*data).To(Equal(mixed))

				data = findFileContentsInConfig(config, filepath.Join("/", image.KubernetesManifestsPath(), "remote.yaml"))
				Expect(data).NotTo(BeNil())
				Expect(*data).To(Equal(testManifest))
			})

			DescribeTable("Rejects manifests without usable resources",
				func(contents, expectedErr string) {
					path := writeManifest("broken.yaml", contents)
					conf := &image.Configuration{
						Kubernetes: kubernetes.Kubernetes{LocalManifests: []string{path}},
					}

					err := m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(fmt.Sprintf("local manifest %q: %s", path, expectedErr)))
				},
				Entry("empty file", "", "no Kubernetes resources found"),
				Entry("only comments and separators", "# nothing here\n---\n---\n", "no Kubernetes resources found"),
				Entry("invalid YAML", "kind: [\n", "unmarshalling manifest"),
				Entry("missing kind", "apiVersion: v1\nmetadata:\n  name: foo\n", "resource without 'kind' or 'apiVersion'"),
			)

			It("Rejects empty remote manifests", func() {
				m = NewManager(system, nil, WithDownloader(&downloaderMock{
					urlBodyFunc: func(context.Context, string) (io.ReadCloser, error) { return rcloser{}, nil },
				}), WithUnpackFunc(defaultUnpack))

				conf := &image.Configuration{
					Kubernetes: kubernetes.Kubernetes{RemoteManifests: []string{"https://example.com/empty.yaml"}},
				}

				err := m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)
				Expect(err).To(MatchError(ContainSubstring(`remote manifest "https://example.com/empty.yaml": no Kubernetes resources found`)))
			})
		})

		It("Succeeds to configure RKE2 without additional resources", func() {
			m := NewManager(
				system,
				nil,
				WithDownloader(&downloaderMock{}),
				WithUnpackFunc(defaultUnpack),
			)

			conf := &image.Configuration{
				Release: release.Release{
					Components: release.Components{
						Kubernetes: &struct{}{},
					},
				},
			}

			Expect(m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)).To(Succeed())

			Expect(findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sConfDeployScriptName))).NotTo(BeNil())
		})

		DescribeTable("Selects the k8s config unit template based on the Elemental version",
			func(elementalVersion string, legacy bool) {
				if elementalVersion != "" {
					defaultManifest.CorePlatform.Metadata = &core.Metadata{
						Elemental: &core.Elemental{Version: elementalVersion},
					}
				}

				m := NewManager(
					system,
					defaultHelm,
					WithDownloader(&downloaderMock{}),
					WithUnpackFunc(defaultUnpack),
				)

				Expect(m.configureKubernetes(context.Background(), &image.Configuration{}, defaultManifest, output, config)).To(Succeed())

				var unit *string
				for _, u := range config.Systemd.Units {
					if u.Name == k8sConfigUnitName {
						unit = u.Contents
					}
				}
				Expect(unit).NotTo(BeNil())
				if legacy {
					Expect(*unit).To(ContainSubstring("semodule -i /usr/share/selinux/packages/rke2.pp"))
				} else {
					Expect(*unit).NotTo(ContainSubstring("semodule"))
				}
				Expect(*unit).To(ContainSubstring(k8sConfDeployScriptName))
			},
			Entry("legacy template for 3.0", "3.0", true),
			Entry("legacy template for 3.0.5", "3.0.5", true),
			Entry("legacy template for 3.1.0-rc1 (pre-release)", "3.1.0-rc1", true),
			Entry("current template for 3.1", "3.1", false),
			Entry("current template for 3.1.0", "3.1.0", false),
			Entry("current template when version is undefined", "", false),
			Entry("current template when version is invalid", "not-a-version", false),
		)

		It("Defaults to a server init node for a single-node cluster with no declared nodes", func() {
			m := NewManager(
				system,
				defaultHelm,
				WithDownloader(&downloaderMock{}),
				WithUnpackFunc(defaultUnpack),
			)

			conf := &image.Configuration{Kubernetes: kubernetes.Kubernetes{}}

			Expect(m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)).To(Succeed())

			data := findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sConfDeployScriptName))
			Expect(data).NotTo(BeNil())

			Expect(*data).To(ContainSubstring(`: "${K8S_DIR:=/var/lib/elemental/kubernetes}"`))
			Expect(*data).To(ContainSubstring(`: "${INIT_PATH:=${K8S_DIR}/init.yaml}"`))
			Expect(*data).To(ContainSubstring(`: "${IS_INIT_NODE:=${is_init_node}}"`))
			Expect(*data).To(ContainSubstring(`[[ "${IS_INIT_NODE}" == "true" ]] && CONFIGFILE="${INIT_PATH}"`))
			// Configuration specific to statically defined init node should not be present when no nodes where defined.
			Expect(*data).ToNot(ContainSubstring(`[[ "${HOSTNAME}" == "{{ .InitNode.Hostname }}" ]] && is_init_node=true`))

			data = findFileContentsInConfig(config, filepath.Join("/", image.RuntimeEnvPath()))
			Expect(data).NotTo(BeNil())

			Expect(*data).To(ContainSubstring(`IS_INIT_NODE=true`))
			Expect(*data).To(ContainSubstring(`NODETYPE=server`))
		})

		It("Derives a stable node password if requested", func() {
			m := NewManager(
				system,
				defaultHelm,
				WithDownloader(&downloaderMock{}),
				WithUnpackFunc(defaultUnpack),
			)

			conf := &image.Configuration{Kubernetes: kubernetes.Kubernetes{NodePassword: kubernetes.NodePasswordStable}}

			Expect(m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)).To(Succeed())

			data := findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sConfDeployScriptName))
			Expect(data).NotTo(BeNil())
			Expect(*data).To(ContainSubstring(`NODE_PASSWORD_FILE=/etc/rancher/node/password`))
			Expect(*data).To(ContainSubstring(`/sys/class/dmi/id/product_uuid`))
			Expect(*data).To(ContainSubstring(`sed -nE 's/^token:[[:space:]]*//p' "${CONFIGFILE}"`))
			Expect(strings.Index(*data, "NODE_PASSWORD_FILE=")).To(BeNumerically("<", strings.Index(*data, "systemctl enable --now")))
		})

		It("Keeps the RKE2 node password handling by default", func() {
			for _, nodePassword := range []string{"", kubernetes.NodePasswordRKE2} {
				config = &butane.Config{}
				m := NewManager(
					system,
					defaultHelm,
					WithDownloader(&downloaderMock{}),
					WithUnpackFunc(defaultUnpack),
				)

				conf := &image.Configuration{Kubernetes: kubernetes.Kubernetes{NodePassword: nodePassword}}

				Expect(m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)).To(Succeed())

				data := findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sConfDeployScriptName))
				Expect(data).NotTo(BeNil())
				Expect(*data).ToNot(ContainSubstring(`/etc/rancher/node/password`))
			}
		})

		It("Uses server init config for a single explicitly configured server node", func() {
			m := NewManager(
				system,
				defaultHelm,
				WithDownloader(&downloaderMock{}),
				WithUnpackFunc(defaultUnpack),
			)

			conf := &image.Configuration{
				Kubernetes: kubernetes.Kubernetes{
					Nodes: kubernetes.Nodes{
						{Hostname: "node01", Type: kubernetes.NodeTypeServer},
					},
				},
			}

			Expect(m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)).To(Succeed())

			data := findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sConfDeployScriptName))
			Expect(data).NotTo(BeNil())

			Expect(*data).To(ContainSubstring(`: "${K8S_DIR:=/var/lib/elemental/kubernetes}"`))
			Expect(*data).To(ContainSubstring(`: "${INIT_PATH:=${K8S_DIR}/init.yaml}"`))
			Expect(*data).To(ContainSubstring(`: "${IS_INIT_NODE:=${is_init_node}}"`))
			Expect(*data).To(ContainSubstring(`[[ "${HOSTNAME}" == "node01" ]] && is_init_node=true`))
			Expect(*data).To(ContainSubstring(`[[ "${IS_INIT_NODE}" == "true" ]] && CONFIGFILE="${INIT_PATH}"`))

			data = findFileContentsInConfig(config, filepath.Join("/", image.RuntimeEnvPath()))
			Expect(data).To(BeNil())
		})

		It("Fails when there is no server in the static node configuration", func() {
			m := NewManager(
				system,
				defaultHelm,
				WithDownloader(&downloaderMock{}),
				WithUnpackFunc(defaultUnpack),
			)

			conf := &image.Configuration{
				Kubernetes: kubernetes.Kubernetes{
					Nodes: kubernetes.Nodes{
						{Hostname: "node01", Type: kubernetes.NodeTypeAgent},
					},
				},
			}

			err := m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(`could not find suitable init node from node list: [{Hostname:node01 Type:agent Init:false}]`))
		})

		It("Succeeds to configure RKE2 with additional resources and auth", func() {
			additionalManifests := make(map[string][]byte)
			additionalManifests["example-auth-priority.yaml"] = []byte("apiVersion: v1\nkind: Secret\nmetadata:\n    namespace: kube-system\n    name: example-auth\ntype: kubernetes.io/dockerconfigjson\ndata:\n    .dockerconfigjson: eyJhdXRocyI6eyJleGFtcGxlLmlvIjp7InVzZXJuYW1lIjoiZXhhbXBsZS11c2VyIiwicGFzc3dvcmQiOiJleGFtcGxlLXBhc3MiLCJhdXRoIjoiWlhoaGJYQnNaUzExYzJWeU9tVjRZVzF3YkdVdGNHRnpjdz09In19fQ==\n")
			additionalManifests["endpoint-copier-operator-auth-priority.yaml"] = []byte("apiVersion: v1\nkind: Secret\nmetadata:\n    namespace: kube-system\n    name: endpoint-copier-operator-auth\ntype: kubernetes.io/dockerconfigjson\ndata:\n    .dockerconfigjson: eyJhdXRocyI6eyJleGFtcGxlLTEuY29tIjp7InVzZXJuYW1lIjoiZWNvLXVzZXIiLCJwYXNzd29yZCI6ImVjby1wYXNzIiwiYXV0aCI6IlpXTnZMWFZ6WlhJNlpXTnZMWEJoYzNNPSJ9fX0=\n")

			helmMock := &helmConfiguratorMock{
				configureFunc: func(conf *image.Configuration, manifest *resolver.ResolvedManifest, bc *butane.Config) ([]string, error) {
					for k, v := range additionalManifests {
						bc.AddFileInline(filepath.Join("/", image.KubernetesManifestsPath(), k), new(string(v)), 0o644)
					}
					return []string{"rancher.yaml"}, nil
				},
			}

			m := NewManager(
				system,
				helmMock,
				WithDownloader(&downloaderMock{}),
				WithUnpackFunc(defaultUnpack),
			)

			conf := &image.Configuration{
				Kubernetes: kubernetes.Kubernetes{
					RemoteManifests: []string{"some-url"},
					Helm: &kubernetes.Helm{
						Charts: []*kubernetes.HelmChart{
							{
								Name:            "example",
								RepositoryName:  "example-repo",
								Version:         "1.0",
								TargetNamespace: "exampleNamespace",
							},
						},
						Repositories: []*kubernetes.HelmRepository{
							{
								Name: "example-repo",
								URL:  "https://example.io",
								Credentials: &auth.Credentials{
									Username: "example-user",
									Password: "example-pass",
								},
							},
						},
					},
					Nodes: kubernetes.Nodes{
						{Hostname: "node1", Type: "server"},
					},
				},
				Release: release.Release{
					Components: release.Components{
						HelmCharts: []release.HelmChart{
							{
								Name: "rancher",
							},
							{
								Name: "endpoint-copier-operator",
								Credentials: &auth.Credentials{
									Username: "eco-user",
									Password: "eco-pass",
								},
							},
						},
					},
				},
			}

			Expect(m.configureKubernetes(context.Background(), conf, defaultManifest, output, config)).To(Succeed())

			// Verify deployment script contents
			data := findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sResDeployScriptName))
			Expect(data).NotTo(BeNil())

			Expect(*data).To(ContainSubstring("deployHelmCharts"))
			Expect(*data).To(ContainSubstring("rancher.yaml"))
			Expect(*data).To(ContainSubstring("deployManifests"))
			Expect(*data).To(ContainSubstring("deployPriorityManifests"))

			// Verify config script contents
			data = findFileContentsInConfig(config, filepath.Join("/", image.KubernetesPath(), k8sConfDeployScriptName))
			Expect(data).NotTo(BeNil())

			expectedECOManifestContents := `apiVersion: v1
kind: Secret
metadata:
    namespace: kube-system
    name: endpoint-copier-operator-auth
type: kubernetes.io/dockerconfigjson
data:
    .dockerconfigjson: eyJhdXRocyI6eyJleGFtcGxlLTEuY29tIjp7InVzZXJuYW1lIjoiZWNvLXVzZXIiLCJwYXNzd29yZCI6ImVjby1wYXNzIiwiYXV0aCI6IlpXTnZMWFZ6WlhJNlpXTnZMWEJoYzNNPSJ9fX0=`

			data = findFileContentsInConfig(config, filepath.Join("/", image.KubernetesManifestsPath(), "endpoint-copier-operator-auth-priority.yaml"))
			Expect(data).NotTo(BeNil())
			Expect(*data).To(ContainSubstring(expectedECOManifestContents))

			expectedExampleManifestContents := `apiVersion: v1
kind: Secret
metadata:
    namespace: kube-system
    name: example-auth
type: kubernetes.io/dockerconfigjson
data:
    .dockerconfigjson: eyJhdXRocyI6eyJleGFtcGxlLmlvIjp7InVzZXJuYW1lIjoiZXhhbXBsZS11c2VyIiwicGFzc3dvcmQiOiJleGFtcGxlLXBhc3MiLCJhdXRoIjoiWlhoaGJYQnNaUzExYzJWeU9tVjRZVzF3YkdVdGNHRnpjdz09In19fQ==`

			data = findFileContentsInConfig(config, filepath.Join("/", image.KubernetesManifestsPath(), "example-auth-priority.yaml"))
			Expect(data).NotTo(BeNil())
			Expect(*data).To(ContainSubstring(expectedExampleManifestContents))

			// Files holding the cluster token or credentials are only readable by root
			for _, name := range []string{"server.yaml", "init.yaml", "agent.yaml"} {
				Expect(findFileModeInConfig(config, filepath.Join("/", image.KubernetesPath(), name))).To(HaveValue(Equal(0o600)), name)
			}
		})
	})

	Describe("Image sets", func() {
		var system *sys.System
		var serverConfig string
		var installDir string
		var rm *resolver.ResolvedManifest
		var conf *image.Configuration
		var output Output
		var manager *Manager

		writeList := func(set, contents string) {
			Expect(system.FS().WriteFile(filepath.Join(installDir, kubernetes.ImageListName(set, "amd64")), []byte(contents), 0o644)).To(Succeed())
		}

		BeforeEach(func() {
			var err error

			serverConfig = filepath.Join(GinkgoT().TempDir(), "server.yaml")
			output = Output{RootPath: GinkgoT().TempDir()}
			installDir = filepath.Join(output.OverlaysDir(), image.KubernetesInstallPath())

			system, err = sys.NewSystem(
				sys.WithLogger(log.New(log.WithDiscardAll())),
				sys.WithPlatform("linux/amd64"),
			)
			Expect(err).ToNot(HaveOccurred())

			Expect(vfs.MkdirAll(system.FS(), installDir, vfs.DirPerm)).To(Succeed())
			writeList("core", "registry.example.com/rke2-runtime:1.35\n\n# comment\nregistry.example.com/pause:3.6 \n")
			writeList("canal", "registry.example.com/hardened-calico:3.32")
			writeList("cilium", "registry.example.com/cilium:1.18\nregistry.example.com/pause:3.6\n")

			rm = &resolver.ResolvedManifest{
				CorePlatform: &core.ReleaseManifest{
					Components: core.Components{
						Kubernetes: &core.Kubernetes{
							Version: "v1.35.0+rke2r1",
							Image:   "registry.example.com/rke2:1.35_1.0",
						},
					},
				},
			}

			conf = &image.Configuration{
				Kubernetes: kubernetes.Kubernetes{Config: kubernetes.Config{ServerFilePath: serverConfig}},
			}

			manager = NewManager(system, nil)
		})

		It("Selects the core and the configured CNI images", func() {
			Expect(system.FS().WriteFile(serverConfig, []byte("cni: cilium\n"), 0o644)).To(Succeed())

			images, err := manager.kubernetesImages(rm, conf, output)
			Expect(err).ToNot(HaveOccurred())
			Expect(images).To(Equal([]string{
				"registry.example.com/rke2-runtime:1.35",
				"registry.example.com/pause:3.6",
				"registry.example.com/cilium:1.18",
				"registry.example.com/pause:3.6",
			}))
		})

		It("Selects the default CNI when none is configured", func() {
			images, err := manager.kubernetesImages(rm, conf, output)
			Expect(err).ToNot(HaveOccurred())
			Expect(images).To(Equal([]string{
				"registry.example.com/rke2-runtime:1.35",
				"registry.example.com/pause:3.6",
				"registry.example.com/hardened-calico:3.32",
			}))
		})

		It("Fails when a selected set is not shipped by the distribution image", func() {
			Expect(system.FS().WriteFile(serverConfig, []byte("cni: multus,cilium\n"), 0o644)).To(Succeed())

			_, err := manager.kubernetesImages(rm, conf, output)
			Expect(err).To(MatchError(`kubernetes image set "multus" is not shipped by registry.example.com/rke2:1.35_1.0: rke2-images-multus.linux-amd64.txt not found, available: canal, cilium, core`))
		})

		It("Fails when the lists are for another architecture", func() {
			armSystem, err := system.ForPlatform("linux/arm64")
			Expect(err).ToNot(HaveOccurred())
			manager = NewManager(armSystem, nil)

			_, err = manager.kubernetesImages(rm, conf, output)
			Expect(err).To(MatchError(`kubernetes image set "core" is not shipped by registry.example.com/rke2:1.35_1.0: rke2-images-core.linux-arm64.txt not found, available: `))
		})

		It("Fails when an image list is empty", func() {
			writeList("canal", "\n# nothing here\n")

			_, err := manager.kubernetesImages(rm, conf, output)
			Expect(err).To(MatchError(`kubernetes image set "canal" is empty: rke2-images-canal.linux-amd64.txt lists no images`))
		})

		It("Selects nothing when the release has no kubernetes component", func() {
			rm.CorePlatform.Components.Kubernetes = nil

			images, err := manager.kubernetesImages(rm, conf, output)
			Expect(err).ToNot(HaveOccurred())
			Expect(images).To(BeEmpty())
		})
	})

	Describe("Registry mirrors", func() {
		It("Prepends the embedded registry to parsed mirrors without losing them", func() {
			registries := kubernetes.ConfigMap{}
			Expect(yaml.Unmarshal([]byte(`
mirrors:
  docker.io:
    endpoint:
      - https://mirror.example.com
    rewrite:
      "^rancher/(.*)": "mirrored/rancher/$1"
configs:
  mirror.example.com:
    tls:
      insecure_skip_verify: true
`), &registries)).To(Succeed())

			addRegistryMirrors(registries, []string{"docker.io", "quay.io"}, "6545")

			out, err := yaml.Marshal(registries)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(out)).To(Equal(`configs:
    mirror.example.com:
        tls:
            insecure_skip_verify: true
mirrors:
    docker.io:
        endpoint:
            - http://localhost:6545
            - https://mirror.example.com
        rewrite:
            ^rancher/(.*): mirrored/rancher/$1
    quay.io:
        endpoint:
            - http://localhost:6545
`))
		})

		It("Creates the mirrors section when missing", func() {
			registries := kubernetes.ConfigMap{}
			addRegistryMirrors(registries, []string{"docker.io"}, "6545")

			mirrors, ok := registries["mirrors"].(kubernetes.ConfigMap)
			Expect(ok).To(BeTrue())
			mirror, ok := mirrors["docker.io"].(kubernetes.ConfigMap)
			Expect(ok).To(BeTrue())
			Expect(mirror["endpoint"]).To(Equal([]any{"http://localhost:6545"}))
		})
	})

	Describe("generateK8sConfigUnit", func() {
		parse := func(v string) semverutil.Version {
			version, err := semverutil.Parse(v)
			Expect(err).NotTo(HaveOccurred())
			return version
		}

		It("renders the legacy unit below 3.1.0", func() {
			unit, err := generateK8sConfigUnit("/deploy.sh", parse("3.0.0"))
			Expect(err).NotTo(HaveOccurred())
			Expect(unit).To(ContainSubstring("ExecStartPre=/bin/sh -c \"semodule -i /usr/share/selinux/packages/rke2.pp\""))
			Expect(unit).To(ContainSubstring("ExecStart=/bin/bash \"/deploy.sh\""))
		})

		It("renders the current unit from 3.1.0", func() {
			unit, err := generateK8sConfigUnit("/deploy.sh", parse("3.1.0"))
			Expect(err).NotTo(HaveOccurred())
			Expect(unit).NotTo(ContainSubstring("semodule"))
			Expect(unit).To(ContainSubstring("ExecStart=/bin/bash \"/deploy.sh\""))
		})

		It("renders the current unit for a zero-value version", func() {
			unit, err := generateK8sConfigUnit("/deploy.sh", semverutil.Version{})
			Expect(err).NotTo(HaveOccurred())
			Expect(unit).NotTo(ContainSubstring("semodule"))
		})
	})
})
