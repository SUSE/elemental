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

package resolver_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/manifest/resolver"
	"github.com/suse/elemental/v3/pkg/manifest/source"
	"github.com/suse/elemental/v3/pkg/uri"
)

const (
	corePlatformRef               = "foo.example.com/bar/release-manifest"
	corePlatformVersion           = "1.0"
	expectedCorePlatformImage     = corePlatformRef + ":" + corePlatformVersion
	expectedSolutionManifestImage = "sol.example.com/bar/release-manifest:0.0.1"
)

var coreManifestPath = filepath.Join("testdata", "full_core_release_manifest.yaml")
var solManifestPath = filepath.Join("testdata", "full_solution_release_manifest.yaml")

func TestResolverSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Release Manifest Resolver test suite")
}

var _ = Describe("Resolver", Label("release-manifest"), func() {
	var reader *SourceReaderMock
	var res *resolver.Resolver
	BeforeEach(func() {
		reader = &SourceReaderMock{}
		res = resolver.New(reader)
	})

	It("resolves a 'solution' release manifest correctly", func() {
		By("reading the manifest source from a local file")
		solManifestFile := fileURI(solManifestPath)
		resolvedManifest, err := res.Resolve(solManifestFile)
		Expect(err).ToNot(HaveOccurred())
		Expect(resolvedManifest).ToNot(BeNil())
		validateResolvedManifest(resolvedManifest, false)

		By("reading the manifest source from an OCI image")
		solManifestOCI := fmt.Sprintf("%s://%s", source.OCI, expectedSolutionManifestImage)
		resolvedManifest, err = res.Resolve(solManifestOCI)
		Expect(err).ToNot(HaveOccurred())
		Expect(resolvedManifest).ToNot(BeNil())
		validateResolvedManifest(resolvedManifest, false)
	})

	It("resolves a 'core' release manifest correctly", func() {
		By("reading the manifest source from a local file")
		coreManifestFile := fileURI(coreManifestPath)
		resolvedManifest, err := res.Resolve(coreManifestFile)
		Expect(err).ToNot(HaveOccurred())
		Expect(resolvedManifest).ToNot(BeNil())
		validateResolvedManifest(resolvedManifest, true)

		By("reading the manifest source from an OCI image")
		coreManifestOCI := fmt.Sprintf("%s://%s", source.OCI, expectedCorePlatformImage)
		resolvedManifest, err = res.Resolve(coreManifestOCI)
		Expect(err).ToNot(HaveOccurred())
		Expect(resolvedManifest).ToNot(BeNil())
		validateResolvedManifest(resolvedManifest, true)
	})

	It("fails to convert to a manifest source", func() {
		By("referring an invalid file")
		invalidFile := fmt.Sprintf("%s://foo /invalid/file.yaml", source.File)
		expErrSub := "unable to convert uri 'file://foo /invalid/file.yaml' to manifest source"
		r, err := res.Resolve(invalidFile)
		Expect(err).ToNot(BeNil())
		Expect(err).To(MatchError(ContainSubstring(expErrSub)))
		Expect(r).To(BeNil())

		By("referring an invalid OCI")
		invalidOCI := fmt.Sprintf("%s://registry.com /invalid/release-manifest:0.0.1", source.OCI)
		expErrSub = "unable to convert uri 'oci://registry.com /invalid/release-manifest:0.0.1' to manifest source"
		r, err = res.Resolve(invalidOCI)
		Expect(err).ToNot(BeNil())
		Expect(err).To(MatchError(ContainSubstring(expErrSub)))
		Expect(r).To(BeNil())
	})

	It("fails when the release manifest is missing", func() {
		missingFile := fmt.Sprintf("%s:///missing/file.yaml", source.File)
		expErrSub := "reading manifest from source '/missing/file.yaml'"
		r, err := res.Resolve(missingFile)
		Expect(err).ToNot(BeNil())
		Expect(err).To(MatchError(ContainSubstring(expErrSub)))
		Expect(r).To(BeNil())
	})

	It("fails when the release manifest is empty", func() {
		reader.returnEmpty = true
		dummyFileURI := fmt.Sprintf("%s:///%s", source.File, "dummy.txt")
		expErrSub := "empty file passed as release manifest: '/dummy.txt'"
		r, err := res.Resolve(dummyFileURI)
		Expect(err).ToNot(BeNil())
		Expect(err).To(MatchError(ContainSubstring(expErrSub)))
		Expect(r).To(BeNil())
	})

	It("fails when the content is not actually a release manifest", func() {
		reader.returnNonReleaseManifest = true
		wrongFileURI := fmt.Sprintf("%s:///%s", source.File, "wrong.txt")
		expErrSub := "unable to parse '/wrong.txt' as a valid release manifest"
		r, err := res.Resolve(wrongFileURI)
		Expect(err).ToNot(BeNil())
		Expect(err).To(MatchError(ContainSubstring(expErrSub)))
		Expect(r).To(BeNil())
	})

	It("fails when the release manifest cannot be extracted from the OCI image", func() {
		reader.failOCIExtract = true
		missingOCI := fmt.Sprintf("%s://%s", source.OCI, "registry.com/missing/release-manifest:0.0.1")
		expErr := "reading manifest from source 'registry.com/missing/release-manifest:0.0.1': oci extract error"
		r, err := res.Resolve(missingOCI)
		Expect(err).ToNot(BeNil())
		Expect(err).To(MatchError(expErr))
		Expect(r).To(BeNil())
	})

	It("checks the elemental version for a resolved manifest", func() {
		coreManifestFile := fileURI(coreManifestPath)
		rm, err := res.Resolve(coreManifestFile)
		Expect(err).ToNot(HaveOccurred())
		Expect(rm).ToNot(BeNil())

		buff := &bytes.Buffer{}
		logger := log.New(log.WithBuffer(buff))

		By("checking against a compatible elemental")
		Expect(rm.CheckElementalVersion(logger, "0.1.1-rc1+34")).To(Succeed())
		Expect(rm.CheckElementalVersion(logger, "0.2.3")).To(Succeed())

		By("checking against a slightly older elemental version")
		Expect(rm.CheckElementalVersion(logger, "v0.1.0-rc1+34")).To(Succeed())
		Expect(buff.String()).To(ContainSubstring("is lower than the core platform version"))

		By("checking against an invalid elemental version")
		Expect(rm.CheckElementalVersion(logger, "bad0.1.0-rc1+34")).NotTo(Succeed())

		By("checking against a different major version")
		Expect(rm.CheckElementalVersion(logger, "1.1.0")).NotTo(Succeed())

		By("checking against an invalid minor version")
		Expect(rm.CheckElementalVersion(logger, "0.3.0-rc2")).NotTo(Succeed())
		Expect(rm.CheckElementalVersion(logger, "0.0.1")).NotTo(Succeed())

		By("checking against an invalid core platform version")
		rm.CorePlatform.Metadata.Elemental.Version = "nonsense1.23"
		Expect(rm.CheckElementalVersion(logger, "0.1.0")).NotTo(Succeed())
	})
})

func validateResolvedManifest(rm *resolver.ResolvedManifest, coreOnly bool) {
	Expect(rm.CorePlatform).ToNot(BeNil())

	Expect(rm.CorePlatform.Metadata).ToNot(BeNil())
	Expect(rm.CorePlatform.Metadata.Name).To(Equal("suse-core"))
	Expect(rm.CorePlatform.Metadata.CreationDate).To(Equal("2000-01-01"))

	Expect(rm.CorePlatform.Components).ToNot(BeNil())
	Expect(rm.CorePlatform.Components.OperatingSystem).ToNot(BeNil())
	Expect(rm.CorePlatform.Components.OperatingSystem.Image.Base).To(Equal("registry.com/foo/bar/os-base:6.2"))
	Expect(rm.CorePlatform.Components.OperatingSystem.Image.ISO).To(Equal("registry.com/foo/bar/installer-iso:6.2"))

	Expect(rm.CorePlatform.Components.Systemd.Extensions).To(BeEmpty())

	Expect(rm.CorePlatform.Components.Kubernetes).ToNot(BeNil())
	Expect(rm.CorePlatform.Components.Kubernetes.Version).To(Equal("v1.35.0+rke2r1"))
	Expect(rm.CorePlatform.Components.Kubernetes.Image).To(Equal("registry.example.com/rke2:1.35_1.0"))

	Expect(rm.CorePlatform.Components.Helm).ToNot(BeNil())
	Expect(len(rm.CorePlatform.Components.Helm.Charts)).To(Equal(1))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].Name).To(Equal("Foo"))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].Chart).To(Equal("foo"))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].Version).To(Equal("0.0.0"))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].Namespace).To(Equal("foo-system"))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].Values).To(Equal(map[string]any{"image": map[string]any{"tag": "latest"}}))
	Expect(len(rm.CorePlatform.Components.Helm.Charts[0].DependsOn)).To(Equal(1))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].DependsOn[0].Name).To(Equal("baz"))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].DependsOn[0].Type).To(BeEquivalentTo("helm"))
	Expect(len(rm.CorePlatform.Components.Helm.Charts[0].Images)).To(Equal(1))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].Images[0].Name).To(Equal("foo"))
	Expect(rm.CorePlatform.Components.Helm.Charts[0].Images[0].Image).To(Equal("registry.com/foo/foo:0.0.0"))
	Expect(len(rm.CorePlatform.Components.Helm.Repositories)).To(Equal(1))
	Expect(rm.CorePlatform.Components.Helm.Repositories[0].Name).To(Equal("foo-charts"))
	Expect(rm.CorePlatform.Components.Helm.Repositories[0].URL).To(Equal("https://foo.github.io/charts"))

	if !coreOnly {
		Expect(rm.SolutionExtension).ToNot(BeNil())

		Expect(rm.SolutionExtension.Metadata).ToNot(BeNil())
		Expect(rm.SolutionExtension.Metadata.Name).To(Equal("suse-edge"))
		Expect(rm.SolutionExtension.Metadata.CreationDate).To(Equal("2025-01-20"))

		Expect(rm.SolutionExtension.CorePlatform).ToNot(BeNil())
		Expect(rm.SolutionExtension.CorePlatform.Image).To(Equal("foo.example.com/bar/release-manifest:1.0"))

		Expect(rm.SolutionExtension.Components.Systemd.Extensions).To(HaveLen(1))
		Expect(rm.SolutionExtension.Components.Systemd.Extensions[0].Name).To(Equal("foo-ext"))
		Expect(rm.SolutionExtension.Components.Systemd.Extensions[0].Image).To(Equal("https://example.com/foo-ext_0.0.raw"))
		Expect(rm.SolutionExtension.Components.Systemd.Extensions[0].Required).To(BeFalse())

		Expect(rm.SolutionExtension.Components.Helm).ToNot(BeNil())
		Expect(len(rm.SolutionExtension.Components.Helm.Charts)).To(Equal(1))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].Name).To(Equal("Bar"))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].Chart).To(Equal("bar"))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].Version).To(Equal("0.0.0"))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].Namespace).To(Equal("bar-system"))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].Values).To(Equal(map[string]any{"image": map[string]any{"tag": "latest"}}))
		Expect(len(rm.SolutionExtension.Components.Helm.Charts[0].DependsOn)).To(Equal(2))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].DependsOn[0].Name).To(Equal("foo"))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].DependsOn[0].Type).To(BeEquivalentTo("helm"))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].DependsOn[1].Name).To(Equal("bar"))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].DependsOn[1].Type).To(BeEquivalentTo("sysext"))
		Expect(len(rm.SolutionExtension.Components.Helm.Charts[0].Images)).To(Equal(1))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].Images[0].Name).To(Equal("bar"))
		Expect(rm.SolutionExtension.Components.Helm.Charts[0].Images[0].Image).To(Equal("registry.com/bar/bar:0.0.0"))
		Expect(len(rm.SolutionExtension.Components.Helm.Repositories)).To(Equal(1))
		Expect(rm.SolutionExtension.Components.Helm.Repositories[0].Name).To(Equal("bar-charts"))
		Expect(rm.SolutionExtension.Components.Helm.Repositories[0].URL).To(Equal("https://bar.github.io/charts"))
	} else {
		Expect(rm.SolutionExtension).To(BeNil())
	}
}

type SourceReaderMock struct {
	failOCIExtract           bool
	returnEmpty              bool
	returnNonReleaseManifest bool
}

func (s SourceReaderMock) Read(m *source.ReleaseManifestSource) ([]byte, error) {
	if s.returnEmpty {
		return []byte{}, nil
	}

	if s.returnNonReleaseManifest {
		return []byte("this is not a release manifest"), nil
	}

	if m.Type() == source.OCI {
		if s.failOCIExtract {
			return nil, fmt.Errorf("oci extract error")
		}

		switch {
		case m.URI() == expectedCorePlatformImage:
			return os.ReadFile(coreManifestPath)
		case m.URI() == expectedSolutionManifestImage:
			return os.ReadFile(solManifestPath)
		default:
			return nil, fmt.Errorf("unexpected image uri '%s'", m.URI())
		}
	}
	return os.ReadFile(m.URI())
}

func fileURI(p string) string {
	uri, err := uri.FileURI(p)
	Expect(err).ToNot(HaveOccurred())
	return uri
}
