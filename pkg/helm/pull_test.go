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
	"os"
	"path/filepath"
	"slices"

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
	var repositoryConfig string

	pulledFiles := func(files ...string) {
		runner.SideEffect = func(_ string, args ...string) ([]byte, error) {
			if args[0] == "repo" {
				data, err := os.ReadFile(args[slices.Index(args, "--repository-config")+1])
				repositoryConfig = string(data)
				return []byte{}, err
			}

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
		runner.SideEffect = func(_ string, args ...string) ([]byte, error) {
			if args[0] == "pull" {
				return []byte{}, fmt.Errorf("pull failed")
			}
			return []byte{}, nil
		}

		_, err := puller.Pull(context.Background(), opts, destDir)
		Expect(err).To(MatchError(ContainSubstring("pulling chart chart version 1.0.0: pull failed")))
	})

	It("Fails if the repository index cannot be updated", func() {
		runner.ReturnError = fmt.Errorf("update failed")

		_, err := puller.Pull(context.Background(), opts, destDir)
		Expect(err).To(MatchError(ContainSubstring("updating repository https://charts.example.com index: update failed")))
	})

	Describe("Repositories", func() {
		var rawDestDir string

		BeforeEach(func() {
			var err error
			rawDestDir, err = fs.RawPath(destDir)
			Expect(err).ToNot(HaveOccurred())

			repositoryConfig = ""
			pulledFiles(chartArchive)
		})

		It("Pulls from a configured repository instead of passing it via --repo", func() {
			_, err := puller.Pull(context.Background(), opts, destDir)
			Expect(err).ToNot(HaveOccurred())
			Expect(runner.CmdsMatch([][]string{
				{"helm", "repo", "update", "chart-repo", "--repository-config"},
				{"helm", "pull", "--version", "1.0.0", "--destination", rawDestDir, "chart-repo/chart", "--repository-config"},
			})).To(Succeed())
			Expect(repositoryConfig).To(ContainSubstring("url: https://charts.example.com"))
			Expect(repositoryConfig).ToNot(ContainSubstring("username"))
		})

		It("Configures the repository credentials", func() {
			opts.Username, opts.Password = "user", "pass"

			_, err := puller.Pull(context.Background(), opts, destDir)
			Expect(err).ToNot(HaveOccurred())
			Expect(repositoryConfig).To(ContainSubstring("username: user"))
			Expect(repositoryConfig).To(ContainSubstring("password: pass"))
		})

		It("Pulls from an OCI registry", func() {
			opts.Repository = "oci://registry.example.com/charts/"

			_, err := puller.Pull(context.Background(), opts, destDir)
			Expect(err).ToNot(HaveOccurred())
			Expect(runner.CmdsMatch([][]string{
				{"helm", "pull", "--version", "1.0.0", "--destination", rawDestDir, "oci://registry.example.com/charts/chart"},
			})).To(Succeed())
		})

		It("Pulls from an OCI registry with credentials", func() {
			opts.Repository = "oci://registry.example.com/charts"
			opts.Username, opts.Password = "user", "pass"

			_, err := puller.Pull(context.Background(), opts, destDir)
			Expect(err).ToNot(HaveOccurred())
			Expect(runner.CmdsMatch([][]string{
				{"helm", "pull", "--version", "1.0.0", "--destination", rawDestDir, "oci://registry.example.com/charts/chart", "--registry-config"},
			})).To(Succeed())
		})
	})
})
