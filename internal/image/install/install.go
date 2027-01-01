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

package install

import (
	"math/bits"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/docker/go-units"

	"github.com/suse/elemental/v3/pkg/crypto"
)

type DiskSize string

func (d DiskSize) IsValid() bool {
	return regexp.MustCompile(`^[1-9]\d*[KMGT]$`).MatchString(string(d))
}

// returns the size in MiB
func (d DiskSize) ToMiB() (uint64, error) {
	size := strings.TrimSpace(string(d))
	dimension := uint64(1)
	switch unicode.ToUpper(rune(size[len(size)-1])) {
	case 'K':
		dimension = units.KiB
	case 'M':
		dimension = units.MiB
	case 'G':
		dimension = units.GiB
	case 'T':
		dimension = units.TiB
	}

	value, err := strconv.ParseUint(size[:len(size)-1], 10, bits.UintSize)
	if err != nil {
		return 0, err
	}

	return value * dimension / units.MiB, nil
}

type Installation struct {
	SchemaVersion string        `yaml:"schema"`
	Bootloader    string        `yaml:"bootloader" validate:"omitempty,oneof=grub none"`
	KernelCmdLine string        `yaml:"kernelCmdLine"`
	RAW           RAW           `yaml:"raw"`
	ISO           ISO           `yaml:"iso"`
	RAMDisk       RAMDisk       `yaml:"ramDisk"`
	CryptoPolicy  crypto.Policy `yaml:"cryptoPolicy" validate:"omitempty,oneof=fips default"`
}

type RAW struct {
	DiskSize DiskSize `yaml:"diskSize" validate:"omitempty,disksize"`
}

type ISO struct {
	Device     string `yaml:"device"`
	NetbootURL string `yaml:"netbootURL" validate:"omitempty,netbooturl"`
}

// RAMDisk holds the configuration of RAM disk based live ISOs. Nodes booting from such
// an ISO install the OS into a loop device backed by a tmpfs file of the given size.
type RAMDisk struct {
	Size DiskSize `yaml:"size" validate:"omitempty,disksize"`
}
