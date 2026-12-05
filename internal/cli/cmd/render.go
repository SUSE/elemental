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

package cmd

import (
	"context"
	"fmt"
	"runtime"

	"github.com/urfave/cli/v3"

	"github.com/suse/elemental/v3/pkg/cache"
)

type RenderFlags struct {
	ConfigDir  string
	OutputDir  string
	Platform   string
	Cache      string
	CacheDir   string
	Local      bool
	Nodes      []string
	ClusterURL string
	Compact    bool

	NoFileCompression bool
}

var RenderArgs RenderFlags

func NewRenderCommand(appName string, action func(context.Context, *cli.Command) error) *cli.Command {
	return &cli.Command{
		Name:  "render",
		Usage: "Render the firstboot configuration of a release as Ignition, without building an image",
		Description: "Generates the Ignition configuration that 'customize' would embed into an image: RKE2 " +
			"configuration, Helm charts, Kubernetes manifests, systemd extensions list and butane.yaml. " +
			"Writes 'cluster.ign' and, for every node, 'nodes/<hostname>.ign' (the cluster configuration with the " +
			"node hostname and role on top), meant to be passed as user data to machines booting an OS image that already " +
			"contains the Kubernetes artifacts and systemd extensions of the same release. Network configuration and custom " +
			"scripts are skipped; air-gapped configuration is not supported.",
		UsageText: fmt.Sprintf("%s render [OPTIONS]", appName),
		Before: func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
			cacheMode := cache.Mode(RenderArgs.Cache)
			if !cacheMode.IsValid() {
				return ctx, cli.Exit("Error: Unsupported --cache option.", 1)
			}

			if RenderArgs.Local {
				if cmd.IsSet("cache") && cacheMode != cache.Offline {
					return ctx, cli.Exit("Error: --local is an alias for '--cache offline' and cannot be combined with another --cache mode.", 1)
				}
				RenderArgs.Cache = string(cache.Offline)
			}

			return ctx, setSystemPlatform(cmd, RenderArgs.Platform)
		},
		Action: action,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:        "config-dir",
				Usage:       "Full path to the configuration directory",
				Destination: &RenderArgs.ConfigDir,
				Value:       "/config",
			},
			&cli.StringFlag{
				Name:        outputFlg,
				Aliases:     []string{"o"},
				Usage:       "Directory for the generated Ignition files, must not exist",
				Destination: &RenderArgs.OutputDir,
				DefaultText: "<config-dir>/ignition-<timestamp>",
			},
			&cli.StringSliceFlag{
				Name: "node",
				Usage: "Node to render a configuration for, as '<hostname>:<server|agent>[:init]'. Can be repeated. " +
					"Defaults to the nodes in kubernetes/cluster.yaml; cannot be combined with them",
				Destination: &RenderArgs.Nodes,
			},
			&cli.StringFlag{
				Name: "cluster-url",
				Usage: "URL the node configurations fetch 'cluster.ign' from (with its SHA-512 for verification) " +
					"instead of embedding it, to keep them within small user data limits",
				Destination: &RenderArgs.ClusterURL,
			},
			&cli.BoolFlag{
				Name:        "compact",
				Usage:       "Write compact JSON instead of indented JSON",
				Destination: &RenderArgs.Compact,
			},
			&cli.BoolFlag{
				Name: "no-file-compression",
				Usage: "Store file contents uncompressed, for configurations that are compressed as a whole, " +
					"e.g. gzipped user data",
				Destination: &RenderArgs.NoFileCompression,
			},
			&cli.StringFlag{
				Name:        platformFlg,
				Usage:       platformDesc,
				Destination: &RenderArgs.Platform,
				Value:       fmt.Sprintf("linux/%s", runtime.GOARCH),
			},
			&cli.StringFlag{
				Name:        "cache",
				Usage:       "Cache mode, 'auto', 'offline', 'refresh' or 'off' (see 'customize --help')",
				Destination: &RenderArgs.Cache,
				Value:       string(cache.Auto),
			},
			&cli.BoolFlag{
				Name:        localFlg,
				Usage:       "Alias for '--cache offline'",
				Destination: &RenderArgs.Local,
			},
			&cli.StringFlag{
				Name:        "cache-dir",
				Usage:       "Full path to the cached artifacts directory",
				Destination: &RenderArgs.CacheDir,
				Value:       cache.DefaultDir,
			},
		},
	}
}
