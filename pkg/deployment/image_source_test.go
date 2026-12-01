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

package deployment_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.yaml.in/yaml/v3"

	"github.com/suse/elemental/v3/pkg/deployment"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

const src = `
uri: file:///path/to/image/file.raw
type: raw
digest: adfasdfadsfaf
`

const badSrc = `
uri: file:///path/to/image/file.raw
digest: adfasdfadsfaf
unknown: nonsense
`

var _ = Describe("Image Source", Label("imagesource"), func() {
	It("initiates an OCI image source from URI", func() {
		imgsrc, err := deployment.NewSrcFromURI("oci://registry.org/my/image")
		Expect(err).NotTo(HaveOccurred())
		Expect(imgsrc.String()).To(Equal("oci://registry.org/my/image:latest"))
		Expect(imgsrc.IsOCI()).To(BeTrue())
		Expect(imgsrc.IsLocal()).To(BeFalse())
		Expect(imgsrc.URI()).To(Equal("registry.org/my/image:latest"))
		Expect(imgsrc.IsEmpty()).To(BeFalse())
	})
	It("keeps explicit OCI tags and digests", func() {
		for _, ref := range []string{
			"registry.org:5000/my/image:1.0",
			"registry.org/my/image@sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		} {
			imgsrc, err := deployment.NewSrcFromURI("oci://" + ref)
			Expect(err).NotTo(HaveOccurred())
			Expect(imgsrc.URI()).To(Equal(ref))
		}
	})
	It("appends the default tag to a registry with a port", func() {
		imgsrc, err := deployment.NewSrcFromURI("oci://registry.org:5000/my/image")
		Expect(err).NotTo(HaveOccurred())
		Expect(imgsrc.URI()).To(Equal("registry.org:5000/my/image:latest"))
	})

	DescribeTable("parses local paths, leaving the type to be inferred",
		func(ref, path, str string) {
			imgsrc, err := deployment.NewSrcFromURI(ref)
			Expect(err).NotTo(HaveOccurred())
			Expect(imgsrc.IsLocal()).To(BeTrue())
			Expect(imgsrc.Type()).To(Equal(deployment.File))
			Expect(imgsrc.URI()).To(Equal(path))
			Expect(imgsrc.String()).To(Equal(str))
		},
		Entry("bare relative path", "some/image.raw", "some/image.raw", "some/image.raw"),
		Entry("registry-like reference without scheme", "registry.org/my/image:1.0", "registry.org/my/image:1.0", "registry.org/my/image:1.0"),
		Entry("colon in first segment", "./foo:bar.raw", "foo:bar.raw", "./foo:bar.raw"),
		Entry("absolute path", "/abs/../image.raw", "/image.raw", "file:///image.raw"),
		Entry("file URI", "file:///abs/image.raw", "/abs/image.raw", "file:///abs/image.raw"),
		Entry("localhost file URI", "file://localhost/abs/image.raw", "/abs/image.raw", "file:///abs/image.raw"),
		Entry("escaped characters", "my%20image.raw", "my image.raw", "my%20image.raw"),
	)

	DescribeTable("parses an explicit type for local paths",
		func(srcType string, expected deployment.ImageSrcType) {
			imgsrc, err := deployment.NewSrc("/some/path", srcType)
			Expect(err).NotTo(HaveOccurred())
			Expect(imgsrc.Type()).To(Equal(expected))
			Expect(imgsrc.String()).To(Equal("file:///some/path"))
		},
		Entry("dir", "dir", deployment.Dir),
		Entry("raw", "raw", deployment.Raw),
		Entry("tar", "tar", deployment.Tar),
	)

	DescribeTable("rejects invalid image sources",
		func(ref, srcType, errSubstring string) {
			imgsrc, err := deployment.NewSrc(ref, srcType)
			Expect(err).To(MatchError(ContainSubstring(errSubstring)))
			Expect(imgsrc.IsEmpty()).To(BeTrue())
		},
		Entry("unknown scheme", "https://example.com/my/image", "", `image source scheme "https" not supported`),
		Entry("former dir scheme", "dir:///some/dir", "", `image source scheme "dir" not supported`),
		Entry("former raw scheme", "raw:///some/image", "", `image source scheme "raw" not supported`),
		Entry("file URI naming a host", "file://some/path", "", "unsupported file uri"),
		Entry("network-path reference", "//host/path", "", "unsupported network-path reference"),
		Entry("unknown type", "/some/path", "squashfs", "image source type not supported"),
		Entry("oci type", "/some/path", "oci", "image source type not supported"),
		Entry("type for an OCI image", "oci://registry.org/my/image", "raw", "applies only to local paths"),
		Entry("invalid OCI reference", "oci://registry.org/my/image:00|11", "", "invalid OCI image reference"),
	)

	Describe("Resolve", func() {
		var tfs vfs.FS
		var cleanup func()

		BeforeEach(func() {
			var err error
			tfs, cleanup, err = sysmock.TestFS(map[string]string{
				"/base/image.raw":        "",
				"/base/image.squashfs":   "",
				"/base/overlay.tar":      "",
				"/base/overlay.tar.gz":   "",
				"/base/overlay.tar.bz2":  "",
				"/base/overlay/file.txt": "",
			})
			Expect(err).NotTo(HaveOccurred())
		})
		AfterEach(func() {
			cleanup()
		})

		DescribeTable("infers the type of local paths from the filesystem",
			func(ref string, expected deployment.ImageSrcType) {
				imgsrc, err := deployment.NewSrcFromURI(ref)
				Expect(err).NotTo(HaveOccurred())
				Expect(imgsrc.Resolve(tfs, "/base")).To(Succeed())
				Expect(imgsrc.Type()).To(Equal(expected))
			},
			Entry("directory", "overlay", deployment.Dir),
			Entry("directory given as a file URI", "file:///base/overlay", deployment.Dir),
			Entry("tarball", "overlay.tar", deployment.Tar),
			Entry("gzip tarball", "overlay.tar.gz", deployment.Tar),
			Entry("bzip2 tarball", "overlay.tar.bz2", deployment.Tar),
			Entry("raw image", "image.raw", deployment.Raw),
			Entry("any other file", "/base/image.squashfs", deployment.Raw),
		)

		It("resolves relative paths against the base directory", func() {
			imgsrc, err := deployment.NewSrcFromURI("./overlay/../image.raw")
			Expect(err).NotTo(HaveOccurred())
			Expect(imgsrc.Resolve(tfs, "/base")).To(Succeed())
			Expect(imgsrc.URI()).To(Equal("/base/image.raw"))
			Expect(imgsrc.String()).To(Equal("file:///base/image.raw"))
		})

		It("keeps an explicit type without checking the filesystem", func() {
			imgsrc, err := deployment.NewSrc("missing.img", "tar")
			Expect(err).NotTo(HaveOccurred())
			Expect(imgsrc.Resolve(tfs, "/base")).To(Succeed())
			Expect(imgsrc.IsTar()).To(BeTrue())
			Expect(imgsrc.URI()).To(Equal("/base/missing.img"))
		})

		It("fails to infer the type of a missing path", func() {
			imgsrc, err := deployment.NewSrcFromURI("registry.org/my/image:1.0")
			Expect(err).NotTo(HaveOccurred())
			Expect(imgsrc.Resolve(tfs, "/base")).To(MatchError(ContainSubstring("determining the type of image source")))
		})

		It("leaves OCI sources untouched", func() {
			imgsrc, err := deployment.NewSrcFromURI("oci://registry.org/my/image:1.0")
			Expect(err).NotTo(HaveOccurred())
			Expect(imgsrc.Resolve(tfs, "/base")).To(Succeed())
			Expect(imgsrc.String()).To(Equal("oci://registry.org/my/image:1.0"))
		})

		It("resolves all the sources of a deployment", func() {
			d := deployment.New()
			var err error
			d.SourceOS, err = deployment.NewSrcFromURI("image.raw")
			Expect(err).NotTo(HaveOccurred())
			d.OverlayTree, err = deployment.NewSrcFromURI("overlay")
			Expect(err).NotTo(HaveOccurred())
			d.Installer.OverlayTree, err = deployment.NewSrcFromURI("overlay.tar.gz")
			Expect(err).NotTo(HaveOccurred())

			Expect(d.ResolveSources(tfs, "/base")).To(Succeed())
			Expect(d.SourceOS.IsRaw()).To(BeTrue())
			Expect(d.OverlayTree.IsDir()).To(BeTrue())
			Expect(d.Installer.OverlayTree.IsTar()).To(BeTrue())
			Expect(d.Installer.OverlayTree.URI()).To(Equal("/base/overlay.tar.gz"))
		})
	})

	It("initiates an empty image source", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(imgsrc.IsEmpty()).To(BeTrue())
	})
	It("initiates an OCI image source", func() {
		imgsrc := deployment.NewOCISrc("my/ref:mytag")
		Expect(imgsrc.IsDir()).To(BeFalse())
		Expect(imgsrc.IsOCI()).To(BeTrue())
		Expect(imgsrc.GetDigest()).To(BeEmpty())
		imgsrc.SetDigest("somedigest")
		Expect(imgsrc.GetDigest()).To(Equal("somedigest"))
	})
	It("initiates a Raw image source", func() {
		imgsrc := deployment.NewRawSrc("my/image.raw")
		Expect(imgsrc.IsRaw()).To(BeTrue())
	})
	It("initiates a Dir image source", func() {
		imgsrc := deployment.NewDirSrc("/some/dir")
		Expect(imgsrc.IsDir()).To(BeTrue())
	})
	It("serializes an OCI image source without a type", func() {
		imgsrc, err := deployment.NewSrcFromURI("oci://registry.org/my/image")
		Expect(err).NotTo(HaveOccurred())
		imgsrc.SetDigest("somedigest")
		data, err := yaml.Marshal(imgsrc)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal("digest: somedigest\nuri: oci://registry.org/my/image:latest\n"))
	})
	// legacy-image-source-scheme
	It("serializes absolute local image sources in the form earlier versions read", func() {
		data, err := yaml.Marshal(deployment.NewTarSrc("/some/overlay.tar.gz"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal("uri: tar:///some/overlay.tar.gz\n"))
	})
	It("serializes relative local image sources with a type key", func() {
		data, err := yaml.Marshal(deployment.NewRawSrc("some/image.raw"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal("uri: some/image.raw\ntype: raw\n"))
	})
	It("serializes local image sources of undetermined type without a type", func() {
		imgsrc, err := deployment.NewSrcFromURI("/some/path")
		Expect(err).NotTo(HaveOccurred())
		data, err := yaml.Marshal(imgsrc)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal("uri: file:///some/path\n"))
	})
	It("round-trips local image sources through YAML", func() {
		for _, orig := range []*deployment.ImageSource{
			deployment.NewDirSrc("/some/dir"),
			deployment.NewRawSrc("/some/image file.raw"),
			deployment.NewTarSrc("relative/overlay.tar"),
		} {
			data, err := yaml.Marshal(orig)
			Expect(err).NotTo(HaveOccurred())
			parsed := deployment.NewEmptySrc()
			Expect(yaml.Unmarshal(data, parsed)).To(Succeed())
			Expect(*parsed).To(Equal(*orig), string(data))
		}
	})
	It("deserializes an image source", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(yaml.Unmarshal([]byte(src), imgsrc)).To(Succeed())
		Expect(imgsrc.IsEmpty()).To(BeFalse())
		Expect(imgsrc.IsRaw()).To(BeTrue())
		Expect(imgsrc.URI()).To(Equal("/path/to/image/file.raw"))
		Expect(imgsrc.GetDigest()).To(Equal("adfasdfadsfaf"))
	})
	It("deserializes a local image source without a type for later inference", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(yaml.Unmarshal([]byte("uri: ./overlay"), imgsrc)).To(Succeed())
		Expect(imgsrc.Type()).To(Equal(deployment.File))
		Expect(imgsrc.URI()).To(Equal("overlay"))
	})

	// legacy-image-source-scheme
	DescribeTable("deserializes the type schemes of earlier deployment files",
		func(uri string, expected deployment.ImageSrcType) {
			imgsrc := deployment.NewEmptySrc()
			Expect(yaml.Unmarshal([]byte("uri: "+uri), imgsrc)).To(Succeed())
			Expect(imgsrc.Type()).To(Equal(expected))
			Expect(imgsrc.URI()).To(Equal("/some/path"))
		},
		Entry("dir", "dir:///some/path", deployment.Dir),
		Entry("raw", "raw:///some/path", deployment.Raw),
		Entry("tar", "tar:///some/path", deployment.Tar),
	)
	It("rejects a legacy type scheme conflicting with the type", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(yaml.Unmarshal([]byte("uri: raw:///some/path\ntype: dir"), imgsrc)).To(MatchError(ContainSubstring("conflicts with type")))
	})
	It("rejects legacy type schemes naming a host", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(yaml.Unmarshal([]byte("uri: dir://some/path"), imgsrc)).To(MatchError(ContainSubstring("unsupported file uri")))
	})

	It("fails to deserialize an image without uri", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(yaml.Unmarshal([]byte("digest: adfadsfa"), imgsrc)).NotTo(Succeed())
	})
	It("fails to deserialize invalid URI type", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(yaml.Unmarshal([]byte("uri: https://example/com"), imgsrc)).NotTo(Succeed())
	})
	It("fails to deserialize an unknown type", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(yaml.Unmarshal([]byte("uri: /some/path\ntype: squashfs"), imgsrc)).To(MatchError(ContainSubstring("image source type not supported")))
	})
	It("fails to deserialize with a source including unknown fields", func() {
		imgsrc := deployment.NewEmptySrc()
		Expect(yaml.Unmarshal([]byte(badSrc), imgsrc)).To(MatchError(ContainSubstring("unknown fields in source")))
	})
})
