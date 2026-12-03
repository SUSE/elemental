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

package butane

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"

	base "github.com/coreos/butane/base/v0_6"
	"github.com/coreos/butane/config"
	"github.com/coreos/butane/config/common"
	"go.yaml.in/yaml/v3"

	"github.com/suse/elemental/v3/pkg/sys"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

const maxResourceSize int64 = 16 * 1024 * 1024

// Config represents a basic butane configuration
type Config struct {
	Version  string        `yaml:"version"`
	Variant  string        `yaml:"variant"`
	Ignition base.Ignition `yaml:"ignition"`
	Passwd   base.Passwd   `yaml:"passwd"`
	Storage  base.Storage  `yaml:"storage"`
	Systemd  base.Systemd  `yaml:"systemd"`
}

// MergeInlineIgnition adds the given inline ignition configuration as a new merge in butane
func (c *Config) MergeInlineIgnition(ignitionConf string) {
	var merge base.Resource

	merge.Inline = &ignitionConf

	c.Ignition.Config.Merge = append(c.Ignition.Config.Merge, merge)
}

// AddFileInline adds the given filepath and inline content to the butane config
func (c *Config) AddFileInline(filename string, data *string, mode fs.FileMode) {
	c.Storage.Files = append(c.Storage.Files, base.File{
		Path: filename,
		Contents: base.Resource{
			Inline: data,
		},
		Mode: toButaneMode(mode),
	})
}

// AddFileInlineFromReader adds the given filepath and inline content from the given reader, closes the reader.
// It does not support data payloads bigger than 16MiB as this is meant for text files
func (c *Config) AddFileInlineFromReader(filename string, rc io.ReadCloser, mode fs.FileMode) error {

	resource, err := resourceFromText(rc, maxResourceSize)
	if err != nil {
		return fmt.Errorf("reading contents for file '%s': %w", filename, err)
	}

	c.Storage.Files = append(c.Storage.Files, base.File{
		Path:     filename,
		Contents: resource,
		Mode:     toButaneMode(mode),
	})

	return nil
}

// AddSystemdUnit adds an inline unit object in butane configuration
func (c *Config) AddSystemdUnit(name, contents string, enabled bool) {
	var unit base.Unit

	unit.Contents = &contents
	unit.Enabled = &enabled
	unit.Name = name

	c.Systemd.Units = append(c.Systemd.Units, unit)
}

// WriteIgnitionFile writes an ignition file for the current butane configuration to the given path
func WriteIgnitionFile(s *sys.System, butane any, ignitionFile string) error {
	ignitionBytes, err := TranslateBytes(s, butane)
	if err != nil {
		return err
	}

	dir := filepath.Dir(ignitionFile)
	if dir != "." {
		err = vfs.MkdirAll(s.FS(), dir, vfs.DirPerm)
		if err != nil {
			return fmt.Errorf("could not create ignition file folder: %w", err)
		}
	}

	err = s.FS().WriteFile(ignitionFile, ignitionBytes, vfs.FilePerm)
	if err != nil {
		return fmt.Errorf("failed writing ignition file: %w", err)
	}
	return nil
}

// TranslateBytes translates the given butane configuration to ignition bytes
func TranslateBytes(s *sys.System, butane any) ([]byte, error) {
	return TranslateBytesWithOptions(s, butane, common.TranslateBytesOptions{Pretty: true})
}

// TranslateBytesWithOptions translates the given butane configuration to ignition bytes using the given options
func TranslateBytesWithOptions(s *sys.System, butane any, opts common.TranslateBytesOptions) ([]byte, error) {
	butaneBytes, err := yaml.Marshal(butane)
	if err != nil {
		return nil, fmt.Errorf("failed marshalling butane configuration: %w", err)
	}

	ignitionBytes, report, err := config.TranslateBytes(butaneBytes, opts)
	if err != nil {
		return nil, fmt.Errorf("failed translating Butane config: %w\nReport: %v", err, report)
	}
	if len(report.Entries) > 0 {
		s.Logger().Warn("translating Butane to Ignition reported non-fatal entries: %v", report)
	}
	s.Logger().Debug("Butane configuration translated:\n--- Generated Ignition Config ---\n%s", string(ignitionBytes))
	return ignitionBytes, nil
}

// toButaneMode converts fs.FileMode into *int
func toButaneMode(fm fs.FileMode) *int {
	// Start with the standard 9 permissions
	mode := uint32(fm.Perm())

	// Add special bits back if they exist in the fs.FileMode
	if fm&fs.ModeSetuid != 0 {
		mode |= 04000
	}
	if fm&fs.ModeSetgid != 0 {
		mode |= 02000
	}
	if fm&fs.ModeSticky != 0 {
		mode |= 01000
	}

	modeInt := int(mode)
	return &modeInt
}

// resourceFromText is meant for plain text files, closes the reader
func resourceFromText(rc io.ReadCloser, maxBytes int64) (_ base.Resource, err error) {
	defer func() {
		err = errors.Join(err, rc.Close())
	}()

	// Limit to maxBytes + 1 so we can detect if it overflows
	lr := io.LimitReader(rc, maxBytes+1)

	data, err := io.ReadAll(lr)
	if err != nil {
		return base.Resource{}, err
	}

	// If we read more than maxBytes, the source was too large
	if int64(len(data)) > maxBytes {
		return base.Resource{}, fmt.Errorf("input exceeds maximum allowed size of %d bytes", maxBytes)
	}

	return base.Resource{
		Inline: new(string(data)),
	}, nil
}
