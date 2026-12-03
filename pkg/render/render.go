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

// Package render generates the Ignition configuration that 'elemental3 customize' would
// embed into an image, without building one. It is the library behind 'elemental3 render'
// and meant for other tools, such as a Terraform provider, to call directly.
//
// The result targets an OS image that already contains the Kubernetes artifacts and the
// systemd extensions of the same release.
package render

import (
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	base "github.com/coreos/butane/base/v0_6"
	"github.com/coreos/butane/config/common"
	"github.com/coreos/ignition/v2/config/merge"
	"github.com/coreos/ignition/v2/config/v3_5"
	"github.com/coreos/ignition/v2/config/v3_5/types"

	"github.com/suse/elemental/v3/internal/butane"
	"github.com/suse/elemental/v3/internal/config"
	"github.com/suse/elemental/v3/internal/image"
	"github.com/suse/elemental/v3/internal/image/kubernetes"
	"github.com/suse/elemental/v3/pkg/cache"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/sys"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

const (
	NodeTypeServer = kubernetes.NodeTypeServer
	NodeTypeAgent  = kubernetes.NodeTypeAgent

	defaultFileMode = 0o644
)

// File is a file a node's configuration writes in addition to the cluster configuration.
type File struct {
	Path     string
	Contents string
	// Mode defaults to 0644 when zero.
	Mode int
}

// Node is a machine to render a configuration for.
type Node struct {
	Hostname string
	// Type is NodeTypeServer or NodeTypeAgent.
	Type string
	// Init marks the server that initialises the cluster. When no node is marked,
	// the first server is the init node.
	Init bool
	// Files are written on this node only and take precedence over the cluster
	// configuration, including the generated /etc/hostname and runtime.env.
	Files []File
}

// Options describes what to render.
type Options struct {
	// ConfigDir is a configuration directory on disk. Exactly one of ConfigDir and
	// Files must be set.
	ConfigDir string
	// Files are the contents of a configuration directory, keyed by path relative to it.
	Files map[string]string

	// Nodes to render a configuration for. Defaults to the nodes in kubernetes/cluster.yaml;
	// setting both is an error. Without nodes only the cluster configuration is rendered.
	Nodes []Node

	// ClusterURL makes node configurations fetch the cluster configuration from this URL,
	// verified by its SHA-512, instead of including it.
	ClusterURL string
	// NoFileCompression stores file contents uncompressed, for configurations that are
	// compressed as a whole (e.g. gzipped user data).
	NoFileCompression bool
	// Pretty indents the JSON output.
	Pretty bool

	// Platform of the target machines, e.g. linux/amd64. Defaults to linux/<host arch>.
	// Ignored when System is set.
	Platform string
	// Cache for downloaded artifacts. Nil disables caching.
	Cache *cache.Cache
	// Logger defaults to discarding all output. Ignored when System is set.
	Logger log.Logger
	// System overrides the system the rendering runs with.
	System *sys.System
}

// Result is a rendered configuration.
type Result struct {
	// Cluster is the configuration shared by every node: Kubernetes, Helm charts,
	// manifests, systemd extensions and butane.yaml, as one Ignition config.
	Cluster []byte
	// ClusterHash is the Ignition verification hash of Cluster ("sha512-<hex>").
	ClusterHash string
	// Nodes holds one complete Ignition config per node hostname, to be passed as user data.
	Nodes map[string][]byte
}

// Render generates the cluster and node Ignition configurations described by opts.
func Render(ctx context.Context, opts Options) (*Result, error) {
	s, err := system(opts)
	if err != nil {
		return nil, err
	}

	configDir, cleanup, err := configDirectory(s, opts)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	conf, err := config.Parse(s.FS(), configDir)
	if err != nil {
		return nil, fmt.Errorf("parsing configuration directory: %w", err)
	}

	nodes, err := resolveNodes(opts.Nodes, conf.Kubernetes.Nodes)
	if err != nil {
		return nil, err
	}

	work, err := config.NewOutput(s.FS(), "", "")
	if err != nil {
		return nil, fmt.Errorf("creating working directory: %w", err)
	}
	defer func() { _ = work.Cleanup(s.FS()) }()

	c := opts.Cache
	if c == nil {
		c = cache.Disabled(s.FS())
	}

	clusterButane, _, err := config.NewConfigDirManager(s, configDir, work, c, false).Render(ctx, conf, work)
	if err != nil {
		return nil, err
	}

	translateOpts := common.TranslateBytesOptions{
		TranslateOptions: common.TranslateOptions{NoResourceAutoCompression: opts.NoFileCompression},
	}

	// butane.yaml takes precedence over the generated files, as in an embedded configuration.
	parts := []any{clusterButane}
	if len(conf.ButaneConfig) > 0 {
		parts = append(parts, conf.ButaneConfig)
	}

	cluster, err := mergeButane(s, translateOpts, parts...)
	if err != nil {
		return nil, fmt.Errorf("building cluster configuration: %w", err)
	}

	clusterBytes, err := marshal(cluster, opts.Pretty)
	if err != nil {
		return nil, err
	}

	sum := sha512.Sum512(clusterBytes)
	result := &Result{
		Cluster:     clusterBytes,
		ClusterHash: "sha512-" + hex.EncodeToString(sum[:]),
		Nodes:       map[string][]byte{},
	}

	for _, node := range nodes {
		nodeCfg, err := renderNode(s, translateOpts, node, cluster, opts.ClusterURL, result.ClusterHash)
		if err != nil {
			return nil, fmt.Errorf("rendering node %s: %w", node.Hostname, err)
		}

		if result.Nodes[node.Hostname], err = marshal(nodeCfg, opts.Pretty); err != nil {
			return nil, err
		}
	}

	return result, nil
}

func system(opts Options) (*sys.System, error) {
	if opts.System != nil {
		return opts.System, nil
	}

	logger := opts.Logger
	if logger == nil {
		logger = log.New(log.WithDiscardAll())
	}

	s, err := sys.NewSystem(sys.WithLogger(logger))
	if err != nil {
		return nil, fmt.Errorf("initialising system: %w", err)
	}

	platform := opts.Platform
	if platform == "" {
		platform = "linux/" + runtime.GOARCH
	}

	return s.ForPlatform(platform)
}

// configDirectory returns opts.ConfigDir, or writes opts.Files to a temporary directory.
func configDirectory(s *sys.System, opts Options) (string, func(), error) {
	noop := func() {}

	switch {
	case opts.ConfigDir != "" && len(opts.Files) > 0:
		return "", noop, errors.New("only one of ConfigDir and Files can be set")
	case opts.ConfigDir != "":
		return opts.ConfigDir, noop, nil
	case len(opts.Files) == 0:
		return "", noop, errors.New("one of ConfigDir and Files must be set")
	}

	fs := s.FS()
	dir, err := vfs.TempDir(fs, "", "render-config-")
	if err != nil {
		return "", noop, fmt.Errorf("creating configuration directory: %w", err)
	}
	cleanup := func() { _ = fs.RemoveAll(dir) }

	for name, contents := range opts.Files {
		clean := filepath.Clean(name)
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			cleanup()
			return "", noop, fmt.Errorf("configuration file %q must be a relative path inside the directory", name)
		}

		path := filepath.Join(dir, clean)
		if err = vfs.MkdirAll(fs, filepath.Dir(path), vfs.DirPerm); err != nil {
			cleanup()
			return "", noop, fmt.Errorf("creating directory for %s: %w", name, err)
		}
		if err = fs.WriteFile(path, []byte(contents), 0o600); err != nil {
			cleanup()
			return "", noop, fmt.Errorf("writing %s: %w", name, err)
		}
	}

	return dir, cleanup, nil
}

// resolveNodes returns the nodes to render with exactly one marked as the init node.
func resolveNodes(requested []Node, static kubernetes.Nodes) ([]Node, error) {
	if len(requested) > 0 && len(static) > 0 {
		return nil, errors.New("nodes cannot be given when kubernetes/cluster.yaml defines nodes")
	}

	nodes := slices.Clone(requested)
	for _, n := range static {
		nodes = append(nodes, Node{Hostname: n.Hostname, Type: n.Type, Init: n.Init})
	}

	if len(nodes) == 0 {
		return nil, nil
	}

	seen := map[string]bool{}
	k8sNodes := make(kubernetes.Nodes, 0, len(nodes))
	inits := 0
	for _, n := range nodes {
		switch {
		case n.Hostname == "":
			return nil, errors.New("node without hostname")
		case seen[n.Hostname]:
			return nil, fmt.Errorf("node %s is defined more than once", n.Hostname)
		case n.Type != NodeTypeServer && n.Type != NodeTypeAgent:
			return nil, fmt.Errorf("node %s: invalid type %q", n.Hostname, n.Type)
		case n.Init && n.Type != NodeTypeServer:
			return nil, fmt.Errorf("node %s: only a server can be the init node", n.Hostname)
		}

		seen[n.Hostname] = true
		if n.Init {
			inits++
		}
		k8sNodes = append(k8sNodes, kubernetes.Node{Hostname: n.Hostname, Type: n.Type, Init: n.Init})
	}

	if inits > 1 {
		return nil, fmt.Errorf("only one node can be the init node, found %d", inits)
	}

	initNode, err := kubernetes.FindInitNode(k8sNodes)
	if err != nil {
		return nil, err
	}

	for i := range nodes {
		nodes[i].Init = nodes[i].Hostname == initNode.Hostname
	}

	return nodes, nil
}

// renderNode returns the node's complete configuration: the cluster configuration with
// the node files on top, or a pointer to the cluster configuration plus the node files.
func renderNode(s *sys.System, opts common.TranslateBytesOptions, node Node, cluster types.Config, clusterURL, clusterHash string) (types.Config, error) {
	fragment, err := nodeFragment(s, opts, node)
	if err != nil {
		return types.Config{}, err
	}

	if clusterURL == "" {
		return mergeConfigs(cluster, fragment), nil
	}

	fragmentBytes, err := marshal(fragment, false)
	if err != nil {
		return types.Config{}, err
	}

	fragmentSource := "data:;base64," + base64.StdEncoding.EncodeToString(fragmentBytes)

	// Merged in order, so the node files take precedence over the cluster configuration.
	return types.Config{
		Ignition: types.Ignition{
			Version: types.MaxVersion.String(),
			Config: types.IgnitionConfig{
				Merge: []types.Resource{
					{Source: &clusterURL, Verification: types.Verification{Hash: &clusterHash}},
					{Source: &fragmentSource},
				},
			},
		},
	}, nil
}

func nodeFragment(s *sys.System, opts common.TranslateBytesOptions, node Node) (types.Config, error) {
	files := []File{
		{Path: "/etc/hostname", Contents: node.Hostname + "\n"},
		{Path: filepath.Join("/", image.RuntimeEnvPath()), Contents: fmt.Sprintf("NODETYPE=%s\nIS_INIT_NODE=%t\n", node.Type, node.Init)},
	}

	// Caller files replace the generated ones at the same path; one entry per path.
	for _, f := range node.Files {
		if i := slices.IndexFunc(files, func(e File) bool { return e.Path == f.Path }); i >= 0 {
			files[i] = f
		} else {
			files = append(files, f)
		}
	}

	fragment := &butane.Config{Variant: config.ButaneVariant, Version: config.ButaneVersion}
	for _, f := range files {
		mode := f.Mode
		if mode == 0 {
			mode = defaultFileMode
		}

		contents := f.Contents
		overwrite := true
		fragment.Storage.Files = append(fragment.Storage.Files, base.File{
			Path:      f.Path,
			Overwrite: &overwrite,
			Mode:      &mode,
			Contents:  base.Resource{Inline: &contents},
		})
	}

	return toIgnition(s, opts, fragment)
}

// mergeButane translates each Butane config and merges them in order, later ones
// taking precedence, into one Ignition config without nested merges.
func mergeButane(s *sys.System, opts common.TranslateBytesOptions, configs ...any) (types.Config, error) {
	var ignitions []types.Config

	for _, c := range configs {
		ign, err := toIgnition(s, opts, c)
		if err != nil {
			return types.Config{}, err
		}
		ignitions = append(ignitions, ign)
	}

	return mergeConfigs(ignitions...), nil
}

func toIgnition(s *sys.System, opts common.TranslateBytesOptions, butaneCfg any) (types.Config, error) {
	data, err := butane.TranslateBytesWithOptions(s, butaneCfg, opts)
	if err != nil {
		return types.Config{}, err
	}

	// Compatible: butane.yaml may use an older spec version than the generated configuration.
	cfg, report, err := v3_5.ParseCompatibleVersion(data)
	if err != nil {
		return types.Config{}, fmt.Errorf("parsing ignition: %w: %s", err, report.String())
	}

	return cfg, nil
}

func mergeConfigs(configs ...types.Config) types.Config {
	result := configs[0]
	for _, c := range configs[1:] {
		merged, _ := merge.MergeStructTranscribe(result, c)
		result = merged.(types.Config)
	}

	return result
}

func marshal(cfg types.Config, pretty bool) ([]byte, error) {
	var (
		data []byte
		err  error
	)

	if pretty {
		data, err = json.MarshalIndent(cfg, "", "  ")
	} else {
		data, err = json.Marshal(cfg)
	}
	if err != nil {
		return nil, fmt.Errorf("serializing ignition: %w", err)
	}

	return data, nil
}
