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

	"github.com/urfave/cli/v3"
)

type UpgradeFlags struct {
	OperatingSystemImage string
	OperatingSystemType  string
	ConfigScript         string
	Overlay              string
	OverlayType          string
	Verify               bool
	CreateBootEntry      bool
	Local                bool
}

var UpgradeArgs UpgradeFlags

func NewUpgradeCommand(appName string, action func(context.Context, *cli.Command) error) *cli.Command {
	return &cli.Command{
		Name:      "upgrade",
		Usage:     "Upgrade system from an OS image",
		UsageText: fmt.Sprintf("%s upgrade [OPTIONS]", appName),
		Action:    action,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:        osImgFlg,
				Usage:       osImgDesc,
				Destination: &UpgradeArgs.OperatingSystemImage,
				Required:    true,
			},
			&cli.StringFlag{
				Name:        osImgTypeFlg,
				Usage:       osImgTypeDesc,
				Destination: &UpgradeArgs.OperatingSystemType,
			},
			&cli.StringFlag{
				Name:        configFlg,
				Usage:       configDesc,
				Destination: &UpgradeArgs.ConfigScript,
			},
			&cli.StringFlag{
				Name:        overlayFlg,
				Usage:       overlayDesc,
				Destination: &UpgradeArgs.Overlay,
			},
			&cli.StringFlag{
				Name:        overlayTypeFlg,
				Usage:       overlayTypeDesc,
				Destination: &UpgradeArgs.OverlayType,
			},
			&cli.BoolFlag{
				Name:        verifyFlg,
				Value:       true,
				Usage:       verifyDesc,
				Destination: &UpgradeArgs.Verify,
			},
			&cli.BoolFlag{
				Name:        createBootFlg,
				Usage:       createBootDesc,
				Destination: &UpgradeArgs.CreateBootEntry,
			},
			&cli.BoolFlag{
				Name:        localFlg,
				Usage:       localDesc,
				Destination: &UpgradeArgs.Local,
			},
		},
	}
}
