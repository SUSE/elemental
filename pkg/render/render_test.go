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

package render

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/coreos/butane/config/common"
	"github.com/coreos/ignition/v2/config/v3_5/types"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vincent-petithory/dataurl"

	"github.com/suse/elemental/v3/internal/butane"
	"github.com/suse/elemental/v3/internal/config"
	"github.com/suse/elemental/v3/internal/image/kubernetes"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/sys"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
)

func TestRenderSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Render test suite")
}

const runtimeEnv = "/var/lib/elemental/runtime.env"

// fileContents returns the decoded contents of the file at path, or nil if cfg has none.
func fileContents(cfg types.Config, path string) *string {
	for _, f := range cfg.Storage.Files {
		if f.Path == path && f.Contents.Source != nil {
			u, err := dataurl.DecodeString(*f.Contents.Source)
			Expect(err).ToNot(HaveOccurred())
			s := string(u.Data)
			return &s
		}
	}
	return nil
}

func fileMode(cfg types.Config, path string) *int {
	for _, f := range cfg.Storage.Files {
		if f.Path == path {
			return f.Mode
		}
	}
	return nil
}

var _ = Describe("Render", func() {
	var (
		s       *sys.System
		cleanup func()
		opts    = common.TranslateBytesOptions{TranslateOptions: common.TranslateOptions{NoResourceAutoCompression: true}}
	)

	BeforeEach(func() {
		fs, c, err := sysmock.TestFS(nil)
		Expect(err).ToNot(HaveOccurred())
		cleanup = c

		s, err = sys.NewSystem(sys.WithFS(fs), sys.WithLogger(log.New(log.WithDiscardAll())))
		Expect(err).ToNot(HaveOccurred())
	})

	AfterEach(func() {
		cleanup()
	})

	clusterConfig := func(files map[string]string) types.Config {
		b := &butane.Config{Variant: config.ButaneVariant, Version: config.ButaneVersion}
		for path, contents := range files {
			b.AddFileInline(path, &contents, 0o600)
		}
		cfg, err := toIgnition(s, opts, b)
		Expect(err).ToNot(HaveOccurred())
		return cfg
	}

	Describe("resolveNodes", func() {
		It("returns no nodes when none are given", func() {
			Expect(resolveNodes(nil, nil)).To(BeEmpty())
		})

		It("makes the first server the init node by default", func() {
			nodes, err := resolveNodes([]Node{
				{Hostname: "w-1", Type: NodeTypeAgent},
				{Hostname: "cp-1", Type: NodeTypeServer},
				{Hostname: "cp-2", Type: NodeTypeServer},
			}, nil)
			Expect(err).ToNot(HaveOccurred())
			Expect(nodes).To(HaveLen(3))
			Expect(nodes[0].Init).To(BeFalse())
			Expect(nodes[1].Init).To(BeTrue())
			Expect(nodes[2].Init).To(BeFalse())
		})

		It("keeps an explicit init node", func() {
			nodes, err := resolveNodes([]Node{
				{Hostname: "cp-1", Type: NodeTypeServer},
				{Hostname: "cp-2", Type: NodeTypeServer, Init: true},
			}, nil)
			Expect(err).ToNot(HaveOccurred())
			Expect(nodes[0].Init).To(BeFalse())
			Expect(nodes[1].Init).To(BeTrue())
		})

		It("uses the nodes of cluster.yaml", func() {
			nodes, err := resolveNodes(nil, kubernetes.Nodes{{Hostname: "cp-1", Type: NodeTypeServer}})
			Expect(err).ToNot(HaveOccurred())
			Expect(nodes).To(Equal([]Node{{Hostname: "cp-1", Type: NodeTypeServer, Init: true}}))
		})

		DescribeTable("rejects invalid nodes",
			func(requested []Node, static kubernetes.Nodes, message string) {
				_, err := resolveNodes(requested, static)
				Expect(err).To(MatchError(ContainSubstring(message)))
			},
			Entry("nodes in both places",
				[]Node{{Hostname: "cp-1", Type: NodeTypeServer}},
				kubernetes.Nodes{{Hostname: "cp-2", Type: NodeTypeServer}},
				"cluster.yaml defines nodes"),
			Entry("missing hostname", []Node{{Type: NodeTypeServer}}, nil, "without hostname"),
			Entry("duplicate hostname",
				[]Node{{Hostname: "cp-1", Type: NodeTypeServer}, {Hostname: "cp-1", Type: NodeTypeAgent}},
				nil, "more than once"),
			Entry("invalid type", []Node{{Hostname: "cp-1", Type: "master"}}, nil, "invalid type"),
			Entry("agent as init node", []Node{{Hostname: "w-1", Type: NodeTypeAgent, Init: true}}, nil, "only a server"),
			Entry("two init nodes",
				[]Node{{Hostname: "cp-1", Type: NodeTypeServer, Init: true}, {Hostname: "cp-2", Type: NodeTypeServer, Init: true}},
				nil, "only one node"),
			Entry("no server", []Node{{Hostname: "w-1", Type: NodeTypeAgent}}, nil, "init node"),
		)
	})

	Describe("renderNode", func() {
		It("merges the node files into the cluster configuration", func() {
			cluster := clusterConfig(map[string]string{
				"/etc/rancher/rke2/config.yaml": "token: secret\n",
				runtimeEnv:                      "NODETYPE=server\nIS_INIT_NODE=true\n",
			})

			cfg, err := renderNode(s, opts, Node{Hostname: "w-1", Type: NodeTypeAgent}, cluster, "", "")
			Expect(err).ToNot(HaveOccurred())

			Expect(cfg.Ignition.Config.Merge).To(BeEmpty(), "node configurations are flat")
			Expect(fileContents(cfg, "/etc/rancher/rke2/config.yaml")).To(HaveValue(Equal("token: secret\n")))
			Expect(fileContents(cfg, "/etc/hostname")).To(HaveValue(Equal("w-1\n")))
			// The node role replaces the single-node default of the cluster configuration.
			Expect(fileContents(cfg, runtimeEnv)).To(HaveValue(Equal("NODETYPE=agent\nIS_INIT_NODE=false\n")))

			paths := map[string]int{}
			for _, f := range cfg.Storage.Files {
				paths[f.Path]++
			}
			Expect(paths).To(HaveEach(1), "one entry per path")
		})

		It("lets node files replace generated and cluster files", func() {
			cluster := clusterConfig(map[string]string{"/etc/motd": "cluster\n"})

			cfg, err := renderNode(s, opts, Node{
				Hostname: "cp-1",
				Type:     NodeTypeServer,
				Init:     true,
				Files: []File{
					{Path: "/etc/motd", Contents: "node\n"},
					{Path: "/etc/hostname", Contents: "cp-1.example.com\n"},
					{Path: "/etc/node-secret", Contents: "s3cr3t", Mode: 0o600},
				},
			}, cluster, "", "")
			Expect(err).ToNot(HaveOccurred())

			Expect(fileContents(cfg, "/etc/motd")).To(HaveValue(Equal("node\n")))
			Expect(fileContents(cfg, "/etc/hostname")).To(HaveValue(Equal("cp-1.example.com\n")))
			Expect(fileMode(cfg, "/etc/node-secret")).To(HaveValue(Equal(0o600)))
			Expect(fileMode(cfg, "/etc/hostname")).To(HaveValue(Equal(defaultFileMode)))
		})

		It("references the cluster configuration by URL and hash", func() {
			cluster := clusterConfig(map[string]string{"/etc/rancher/rke2/config.yaml": "token: secret\n"})
			url := "https://example.com/cluster.ign"
			hash := "sha512-abc"

			cfg, err := renderNode(s, opts, Node{Hostname: "cp-1", Type: NodeTypeServer, Init: true}, cluster, url, hash)
			Expect(err).ToNot(HaveOccurred())

			Expect(cfg.Storage.Files).To(BeEmpty(), "the cluster configuration is not embedded")
			merge := cfg.Ignition.Config.Merge
			Expect(merge).To(HaveLen(2))
			Expect(merge[0].Source).To(HaveValue(Equal(url)))
			Expect(merge[0].Verification.Hash).To(HaveValue(Equal(hash)))

			// The node files come second so that they take precedence.
			u, err := dataurl.DecodeString(*merge[1].Source)
			Expect(err).ToNot(HaveOccurred())
			var fragment types.Config
			Expect(json.Unmarshal(u.Data, &fragment)).To(Succeed())
			Expect(fileContents(fragment, "/etc/hostname")).To(HaveValue(Equal("cp-1\n")))
			Expect(fileContents(fragment, "/etc/rancher/rke2/config.yaml")).To(BeNil())
		})
	})

	Describe("mergeButane", func() {
		It("gives later configurations precedence, like butane.yaml over the generated files", func() {
			generated := &butane.Config{Variant: config.ButaneVariant, Version: config.ButaneVersion}
			contents := "generated\n"
			generated.AddFileInline("/etc/motd", &contents, 0o644)

			// butane.yaml may use an older spec version.
			user := map[string]any{
				"variant": "fcos",
				"version": "1.5.0",
				"storage": map[string]any{"files": []any{
					map[string]any{"path": "/etc/motd", "overwrite": true, "contents": map[string]any{"inline": "user\n"}},
				}},
			}

			cfg, err := mergeButane(s, opts, generated, user)
			Expect(err).ToNot(HaveOccurred())
			Expect(cfg.Storage.Files).To(HaveLen(1))
			Expect(fileContents(cfg, "/etc/motd")).To(HaveValue(Equal("user\n")))
		})
	})

	Describe("configDirectory", func() {
		It("writes in-memory files to a temporary directory", func() {
			dir, done, err := configDirectory(s, Options{Files: map[string]string{
				"release.yaml":            "manifestURI: oci://example.com/release:1.0\n",
				"kubernetes/cluster.yaml": "network: {}\n",
			}})
			Expect(err).ToNot(HaveOccurred())

			data, err := s.FS().ReadFile(filepath.Join(dir, "kubernetes", "cluster.yaml"))
			Expect(err).ToNot(HaveOccurred())
			Expect(string(data)).To(Equal("network: {}\n"))

			done()
			_, err = s.FS().Stat(dir)
			Expect(err).To(HaveOccurred(), "cleanup removes the directory")
		})

		DescribeTable("rejects invalid options",
			func(o Options, message string) {
				_, _, err := configDirectory(s, o)
				Expect(err).To(MatchError(ContainSubstring(message)))
			},
			Entry("neither set", Options{}, "must be set"),
			Entry("both set", Options{ConfigDir: "/config", Files: map[string]string{"release.yaml": ""}}, "only one"),
			Entry("absolute path", Options{Files: map[string]string{"/etc/passwd": ""}}, "relative path"),
			Entry("path outside the directory", Options{Files: map[string]string{"../release.yaml": ""}}, "relative path"),
		)
	})

	It("fails before contacting anything when the options are invalid", func() {
		_, err := Render(context.Background(), Options{System: s})
		Expect(err).To(MatchError(ContainSubstring("must be set")))
	})
})
