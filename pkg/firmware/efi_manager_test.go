/*
Copyright © 2026 SUSE LLC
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

package firmware_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/pkg/firmware"
	"github.com/suse/elemental/v3/pkg/sys/platform"
)

func TestFirmwareSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Firmware test suite")
}

var _ = Describe("EFI boot manager", Label("firmware", "efi"), func() {
	DescribeTable("generates the default boot entry for the platform",
		func(arch, loader string) {
			p, err := platform.NewFromArch(arch)
			Expect(err).NotTo(HaveOccurred())

			entry := firmware.DefaultBootEntry(p, "/dev/sda")
			Expect(entry.Label).To(Equal(firmware.EfiBootEntryName))
			Expect(entry.Loader).To(Equal(loader))
			Expect(entry.Disk).To(Equal("/dev/sda"))
		},
		Entry("x86_64", "x86_64", "/EFI/ELEMENTAL/bootx64.efi"),
		Entry("amd64", "amd64", "/EFI/ELEMENTAL/bootx64.efi"),
		Entry("aarch64", "aarch64", "/EFI/ELEMENTAL/bootaa64.efi"),
		Entry("arm64", "arm64", "/EFI/ELEMENTAL/bootaa64.efi"),
		Entry("riscv64", "riscv64", "/EFI/ELEMENTAL/bootriscv64.efi"),
	)
})
