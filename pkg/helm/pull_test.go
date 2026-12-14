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

package helm

import (
	"context"
	"fmt"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/sys"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

var _ = Describe("Pulling charts", func() {
	const (
		destDir         = "/tmp/helm-pull-[1]"
		chartArchive    = "chart-1.0.0.tgz"
		ociChartArchive = "chart:1.0.0@sha256-1234abcd.tgz"
	)

	var runner *sysmock.Runner
	var fs vfs.FS
	var cleanup func()
	var puller *Puller
	var opts PullOptions

	pulledFiles := func(files ...string) {
		runner.SideEffect = func(_ string, _ ...string) ([]byte, error) {
			for _, f := range files {
				if err := fs.WriteFile(filepath.Join(destDir, f), []byte{}, vfs.FilePerm); err != nil {
					return nil, err
				}
			}
			return []byte{}, nil
		}
	}

	BeforeEach(func() {
		var err error
		runner = sysmock.NewRunner()
		// Glob metacharacters in the path must not affect the lookup.
		fs, cleanup, err = sysmock.TestFS(map[string]any{
			destDir + "/.keep": []byte{},
		})
		Expect(err).ToNot(HaveOccurred())

		s, err := sys.NewSystem(
			sys.WithRunner(runner), sys.WithFS(fs),
			sys.WithLogger(log.New(log.WithDiscardAll())),
		)
		Expect(err).ToNot(HaveOccurred())

		puller = NewPuller(s)
		opts = PullOptions{Repository: "https://charts.example.com", Chart: "chart", Version: "1.0.0"}
	})

	AfterEach(func() {
		cleanup()
	})

	DescribeTable("Locates the pulled chart archive",
		func(files []string, expected string) {
			pulledFiles(files...)

			archive, err := puller.Pull(context.Background(), opts, destDir)
			Expect(err).ToNot(HaveOccurred())
			Expect(archive).To(Equal(filepath.Join(destDir, expected)))
		},
		Entry("named <chart>-<version>.tgz", []string{chartArchive}, chartArchive),
		Entry("named after a digest-pinned OCI reference in the repository index", []string{ociChartArchive}, ociChartArchive),
		Entry("ignoring non-archive files", []string{chartArchive, chartArchive + ".prov"}, chartArchive),
	)

	It("Fails if no chart archive is pulled", func() {
		pulledFiles(chartArchive + ".prov")

		_, err := puller.Pull(context.Background(), opts, destDir)
		Expect(err).To(MatchError(ContainSubstring("expected exactly one archive in /tmp/helm-pull-[1], found 0")))
	})

	It("Fails if multiple chart archives are pulled", func() {
		pulledFiles(chartArchive, "chart-2.0.0.tgz")

		_, err := puller.Pull(context.Background(), opts, destDir)
		Expect(err).To(MatchError(ContainSubstring("expected exactly one archive in /tmp/helm-pull-[1], found 2")))
	})

	It("Fails if helm pull fails", func() {
		runner.ReturnError = fmt.Errorf("pull failed")

		_, err := puller.Pull(context.Background(), opts, destDir)
		Expect(err).To(MatchError(ContainSubstring("pulling chart chart version 1.0.0: pull failed")))
	})
})
