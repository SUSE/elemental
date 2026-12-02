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

package source

import (
	"github.com/suse/elemental/v3/pkg/log"
	"github.com/suse/elemental/v3/pkg/uri"
)

// ResolveURI resolves a release manifest reference against baseDir with
// uri.Resolve and validates the result, so invalid manifest sources are
// reported when the reference is read rather than when it is used.
func ResolveURI(ref, baseDir string, logger log.Logger) (string, error) {
	// legacy-file-dot-uri
	if rewritten, warn := uri.RewriteLegacyRelative(ref); warn {
		logger.Warn("%s", uri.LegacyRelativeWarning(ref, rewritten))
		ref = rewritten
	}

	u, err := uri.Resolve(ref, baseDir)
	if err != nil {
		return "", err
	}

	resolved := u.String()
	if _, err = ParseFromURI(resolved); err != nil {
		return "", err
	}

	logger.Debug("Resolved manifest URI %q to %q", ref, resolved)
	return resolved, nil
}
