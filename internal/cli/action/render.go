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
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	cmdpkg "github.com/suse/elemental/v3/internal/cli/cmd"
	"github.com/suse/elemental/v3/pkg/render"
	"github.com/suse/elemental/v3/pkg/sys"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

const (
	clusterIgnitionName = "cluster.ign"
	nodesDirName        = "nodes"
)

func Render(ctx context.Context, cmd *cli.Command) error {
	if cmd.Root().Metadata == nil || cmd.Root().Metadata["system"] == nil {
		return fmt.Errorf("error setting up initial configuration")
	}
	system := cmd.Root().Metadata["system"].(*sys.System)
	logger := system.Logger()
	fs := system.FS()
	args := &cmdpkg.RenderArgs

	outputDir := args.OutputDir
	if outputDir == "" {
		outputDir = filepath.Join(args.ConfigDir, "ignition-"+time.Now().UTC().Format("2006-01-02T15-04-05"))
	}
	if exists, _ := vfs.Exists(fs, outputDir); exists {
		return fmt.Errorf("output directory %s already exists, will not overwrite", outputDir)
	}

	nodes := make([]render.Node, 0, len(args.Nodes))
	for _, f := range args.Nodes {
		node, err := parseNodeFlag(f)
		if err != nil {
			return err
		}
		nodes = append(nodes, node)
	}

	c, err := setupCache(system, &cmdpkg.CustomizeFlags{
		ConfigDir: args.ConfigDir,
		Cache:     args.Cache,
		CacheDir:  args.CacheDir,
	})
	if err != nil {
		return fmt.Errorf("setting up cache: %w", err)
	}

	ctxCancel, cancelFunc := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer cancelFunc()

	logger.Info("Rendering firstboot configuration from %s", args.ConfigDir)

	result, err := render.Render(ctxCancel, render.Options{
		ConfigDir:         args.ConfigDir,
		Nodes:             nodes,
		ClusterURL:        args.ClusterURL,
		NoFileCompression: args.NoFileCompression,
		Pretty:            !args.Compact,
		Cache:             c,
		System:            system,
	})
	if err != nil {
		return fmt.Errorf("rendering configuration: %w", err)
	}

	if err = writeIgnition(system, filepath.Join(outputDir, clusterIgnitionName), result.Cluster); err != nil {
		return err
	}

	hostnames := make([]string, 0, len(result.Nodes))
	for h := range result.Nodes {
		hostnames = append(hostnames, h)
	}
	sort.Strings(hostnames)

	for _, h := range hostnames {
		if err = writeIgnition(system, filepath.Join(outputDir, nodesDirName, h+".ign"), result.Nodes[h]); err != nil {
			return err
		}
	}

	if len(hostnames) == 0 {
		logger.Info("No nodes given with --node or in kubernetes/cluster.yaml, only %s was written: it sets no "+
			"hostname and Kubernetes defaults to a single-node cluster. Use --node to render node configurations.",
			clusterIgnitionName)
	}

	logger.Info("Rendered configuration written to %s", outputDir)
	return nil
}

func parseNodeFlag(value string) (render.Node, error) {
	parts := strings.Split(value, ":")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
		return render.Node{}, fmt.Errorf("invalid --node '%s', expected '<hostname>:<server|agent>[:init]'", value)
	}

	node := render.Node{Hostname: parts[0], Type: parts[1]}
	if len(parts) == 3 {
		if parts[2] != "init" {
			return render.Node{}, fmt.Errorf("invalid option '%s' in --node '%s', expected 'init'", parts[2], value)
		}
		node.Init = true
	}

	return node, nil
}

func writeIgnition(s *sys.System, path string, data []byte) error {
	if err := vfs.MkdirAll(s.FS(), filepath.Dir(path), vfs.DirPerm); err != nil {
		return fmt.Errorf("creating directory for %s: %w", path, err)
	}

	// Rendered configuration holds secrets such as the cluster token.
	if err := s.FS().WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}

	s.Logger().Info("Wrote %s (%d bytes)", path, len(data))
	return nil
}
