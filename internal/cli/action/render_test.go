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

package action_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/suse/elemental/v3/internal/cli/action"
	"github.com/suse/elemental/v3/pkg/render"
)

var _ = Describe("Render", func() {
	DescribeTable("parses --node",
		func(value string, expected render.Node) {
			Expect(action.ParseNodeFlag(value)).To(Equal(expected))
		},
		Entry("server", "cp-1:server", render.Node{Hostname: "cp-1", Type: "server"}),
		Entry("init server", "cp-1:server:init", render.Node{Hostname: "cp-1", Type: "server", Init: true}),
		Entry("agent", "gpu-1:agent", render.Node{Hostname: "gpu-1", Type: "agent"}),
	)

	DescribeTable("rejects invalid --node values",
		func(value string) {
			_, err := action.ParseNodeFlag(value)
			Expect(err).To(HaveOccurred())
		},
		Entry("hostname only", "cp-1"),
		Entry("empty hostname", ":server"),
		Entry("unknown option", "cp-1:server:primary"),
		Entry("too many parts", "cp-1:server:init:extra"),
	)
})
