package action_test

import (
	"bytes"
	"context"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/suse/elemental/v3/internal/cli/action"
	"github.com/suse/elemental/v3/internal/cli/cmd"
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/sys"
	sysmock "github.com/suse/elemental/v3/pkg/sys/mock"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
	"github.com/urfave/cli/v3"
)

var _ = Describe("Release info tests", Label("release-info"), func() {
	var s *sys.System
	var tfs vfs.FS
	var cleanup func()
	var err error
	var cliCmd *cli.Command
	var buffer *bytes.Buffer
	var ctx context.Context
	var manifest = `metadata:
  name: suse-core-test
  version: 0.6-rc.20260317
  creationDate: '2026-03-17'
components:
  operatingSystem:
    image:
      base: registry.suse.com/elemental/base-os-kernel-default:16.0-2.4
      iso: registry.suse.com/elemental/base-os-kernel-default-iso:16.0-2.7
  kubernetes:
    version: v1.35.5+rke2r1
    image: registry.suse.com/elemental/rke2/rke2:1.35.5_rke2r1
  systemd:
    extensions:
    - name: elemental3ctl
      image: registry.suse.com/elemental/elemental3ctl:0.6_19.2-3.151
      required: true
  helm:
    charts:
    - name: MetalLB
      chart: metallb
      version: 0.15.2
      namespace: metallb-system
      repository: metallb
    - name: Endpoint Copier Operator
      chart: endpoint-copier-operator
      version: 0.3.0
      namespace: endpoint-copier-operator
      repository: suse-edge
    repositories:
    - name: metallb
      url: https://metallb.github.io/metallb
    - name: suse-edge
      url: https://suse-edge.github.io/charts`

	BeforeEach(func() {
		cmd.ReleaseInfoArgs = cmd.ReleaseInfoFlags{}
		buffer = &bytes.Buffer{}
		tfs, cleanup, err = sysmock.TestFS(map[string]string{
			"/etc/elemental3/manifest.yaml": manifest,
		})
		Expect(err).ToNot(HaveOccurred())
		s, err = sys.NewSystem(
			sys.WithFS(tfs),
			sys.WithLogger(log.New(log.WithBuffer(buffer))),
		)
		cliCmd = &cli.Command{
			Metadata: map[string]any{
				"system": s,
			},
			Writer: buffer,
		}
		ctx = context.Background()
		cmd.ReleaseInfoArgs.Local = true
		cliCmd.Action = action.ReleaseInfo
	})
	AfterEach(func() {
		cleanup()
	})

	It("fails if no sys.System instance is available", func() {
		cliCmd.Metadata["system"] = nil
		Expect(action.ReleaseInfo(ctx, cliCmd)).ToNot(Succeed())
	})

	It("fails if no argument is passed to it", func() {
		Expect(action.ReleaseInfo(ctx, cliCmd)).ToNot(Succeed())
	})

	// legacy-file-dot-uri
	It("resolves the deprecated file://./ form against the working directory with a warning", func() {
		manifestDir, err := tfs.RawPath("/etc/elemental3")
		Expect(err).ToNot(HaveOccurred())
		GinkgoT().Chdir(manifestDir)

		Expect(cliCmd.Run(ctx, []string{"", "file://./manifest.yaml"})).To(Succeed())
		Expect(buffer.String()).To(ContainSubstring("deprecated"))
		Expect(buffer.String()).To(ContainSubstring("suse-core-test"))
	})

	It("rejects file URIs naming a host", func() {
		Expect(cliCmd.Run(ctx, []string{"", "file://manifest.yaml"})).To(MatchError(ContainSubstring("unsupported file uri")))
	})

	It("rejects unsupported schemes", func() {
		Expect(cliCmd.Run(ctx, []string{"", "https://example.com/manifest.yaml"})).To(MatchError(ContainSubstring("manifest source type 'https' is not supported")))
	})

	It("treats bare arguments as local files, even if they do not exist", func() {
		Expect(cliCmd.Run(ctx, []string{"", "registry.example.com/bar:1.0"})).To(MatchError(ContainSubstring("reading manifest from source")))
	})

	It("rejects invalid OCI references", func() {
		Expect(cliCmd.Run(ctx, []string{"", "oci://registry.example.com/bar:00|11"})).To(MatchError(ContainSubstring("invalid OCI image reference")))
	})

	It("tests various options of release-info command", func() {
		manifestPath, err := tfs.RawPath("/etc/elemental3/manifest.yaml")
		Expect(err).ToNot(HaveOccurred())
		manifestPath = "file://" + manifestPath

		err = cliCmd.Run(ctx, []string{"", manifestPath})
		Expect(err).ToNot(HaveOccurred())
		Expect(buffer).To(ContainSubstring("CORE PLATFORM"))
		Expect(buffer).To(ContainSubstring("suse-core-test"))
		Expect(buffer).To(MatchRegexp(`Elemental Version\s+\S\s+3\.0`))
		Expect(buffer).To(ContainSubstring("registry.suse.com/elemental/base-os-kernel-default:16.0-2.4"))
		Expect(buffer).To(ContainSubstring("registry.suse.com/elemental/base-os-kernel-default-iso:16.0-2.7"))

		Expect(buffer).To(ContainSubstring("INFRASTRUCTURE COMPONENTS"))
		Expect(buffer).To(ContainSubstring("SLES 16.0"))
		Expect(buffer).To(ContainSubstring("registry.suse.com/elemental/rke2/rke2:1.35.5_rke2r1"))

		Expect(buffer).To(ContainSubstring("SYSTEMD EXTENSIONS"))
		Expect(buffer).To(ContainSubstring("registry.suse.com/elemental/elemental3ctl:0.6_19.2-3.151"))

		Expect(buffer).To(ContainSubstring("CHART NAME"))
		Expect(buffer).To(ContainSubstring("https://metallb.github.io/metallb"))
		Expect(buffer).To(ContainSubstring("https://suse-edge.github.io/charts"))
	})
	It("prints a core manifest without metadata", func() {
		_, withoutMetadata, found := strings.Cut(manifest, "components:")
		Expect(found).To(BeTrue())
		Expect(tfs.WriteFile("/etc/elemental3/manifest.yaml", []byte("components:"+withoutMetadata), vfs.FilePerm)).To(Succeed())

		manifestPath, err := tfs.RawPath("/etc/elemental3/manifest.yaml")
		Expect(err).ToNot(HaveOccurred())
		Expect(cliCmd.Run(ctx, []string{"", "file://" + manifestPath})).To(Succeed())
		Expect(buffer).To(MatchRegexp(`Elemental Version\s+\S\s+Unknown`))
		Expect(buffer).To(ContainSubstring("registry.suse.com/elemental/rke2/rke2:1.35.5_rke2r1"))
	})
})
