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

package uri_test

import (
	"net/url"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/pkg/uri"
)

func mustParse(ref string) *url.URL {
	u, err := url.Parse(ref)
	Expect(err).NotTo(HaveOccurred())
	return u
}

var _ = Describe("URI references", Label("uri"), func() {
	DescribeTable("Resolve resolves local references to canonical file URLs",
		func(ref, base, expected string) {
			u, err := uri.Resolve(ref, base)
			Expect(err).NotTo(HaveOccurred())
			Expect(u.String()).To(Equal(expected))
		},
		Entry("relative path", "sub/bar.yaml", "/base", "file:///base/sub/bar.yaml"),
		Entry("root base", "bar.yaml", "/", "file:///bar.yaml"),
		Entry("base with trailing slash", "bar.yaml", "/base/", "file:///base/bar.yaml"),
		Entry("absolute path", "/abs/../bar.yaml", "/base", "file:///bar.yaml"),
		Entry("file URI", "file://localhost/abs/bar.yaml", "/base", "file:///abs/bar.yaml"),
		Entry("other schemes unchanged", "oci://registry.example.com/img:1.0", "/base", "oci://registry.example.com/img:1.0"),
	)

	DescribeTable("LocalPath returns the path of local references",
		func(ref, expected string) {
			p, err := uri.LocalPath(mustParse(ref))
			Expect(err).NotTo(HaveOccurred())
			Expect(p).To(Equal(expected))
		},
		Entry("relative path kept relative", "./sub/../bar.raw", "bar.raw"),
		Entry("absolute path", "/abs/bar.raw", "/abs/bar.raw"),
		Entry("file URI", "file:///abs/bar.raw", "/abs/bar.raw"),
		Entry("escaped characters", "my%20file.raw", "my file.raw"),
	)

	DescribeTable("LocalPath rejects non-local references",
		func(ref, errSubstring string) {
			_, err := uri.LocalPath(mustParse(ref))
			Expect(err).To(MatchError(ContainSubstring(errSubstring)))
		},
		Entry("network-path reference", "//host/bar.raw", "network-path reference"),
		Entry("file URI naming a host", "file://host/bar.raw", "unsupported file uri"),
		Entry("opaque file URI", "file:bar.raw", "unsupported file uri"),
		Entry("other scheme", "oci://registry.example.com/img", "unsupported scheme"),
	)

	DescribeTable("OCIReference validates image references",
		func(ref, expected string) {
			r, err := uri.OCIReference(mustParse(ref))
			Expect(err).NotTo(HaveOccurred())
			Expect(r.String()).To(Equal(expected))
		},
		Entry("hierarchical", "oci://registry.example.com/img:1.0", "registry.example.com/img:1.0"),
		Entry("registry with port", "oci://localhost:5000/img", "localhost:5000/img"),
		Entry("opaque", "oci:registry.example.com/img:1.0", "registry.example.com/img:1.0"),
	)

	It("OCIReference rejects invalid references", func() {
		_, err := uri.OCIReference(mustParse("oci://registry.example.com/img:00|11"))
		Expect(err).To(MatchError(ContainSubstring("invalid OCI image reference")))
	})

	It("FileURI returns canonical file URIs", func() {
		Expect(uri.FileURI("/abs/../my file.raw")).To(Equal("file:///my%20file.raw"))
	})
})
