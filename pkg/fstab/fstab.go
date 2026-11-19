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

package fstab

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"text/tabwriter"

	"strings"

	"github.com/suse/elemental/v3/pkg/sys"
	"github.com/suse/elemental/v3/pkg/sys/vfs"
)

const File = "/etc/fstab"

type Line struct {
	Device     string
	MountPoint string
	FileSystem string
	Options    []string
	DumpFreq   int
	FsckOrder  int

	// commentOrBlank holds a comment or blank line read from an existing fstab file.
	// Such lines are never matched for replacement and are written back unchanged.
	commentOrBlank *string
}

// Write writes an fstab file at the given location including the given fstab lines
func Write(s *sys.System, fstabFile string, fstabLines []Line) (err error) {
	fstab, err := s.FS().Create(fstabFile)
	if err != nil {
		return fmt.Errorf("creating file: %w", err)
	}
	defer func() {
		e := fstab.Close()
		if err == nil && e != nil {
			err = fmt.Errorf("closing file: %w", e)
		}
	}()

	err = writeFstabLines(fstab, fstabLines)
	if err != nil {
		return fmt.Errorf("writing content: %w", err)
	}

	return nil
}

// Update updates the given fstab file by replacing each oldLine with its newLine.
func Update(s *sys.System, fstabFile string, oldLines, newLines []Line) (err error) {
	if len(oldLines) != len(newLines) {
		return fmt.Errorf("length of new and old lines must match")
	}

	fstab, err := s.FS().OpenFile(fstabFile, os.O_RDWR, vfs.FilePerm)
	if err != nil {
		return fmt.Errorf("opening file: %w", err)
	}
	defer func() {
		e := fstab.Close()
		if err == nil && e != nil {
			err = fmt.Errorf("closing file: %w", e)
		}
	}()

	scanner := bufio.NewScanner(fstab)

	var fstabLines []Line
	for scanner.Scan() {
		line := scanner.Text()
		// fstab(5): blank lines and lines starting with '#' are ignored. Keep them as they are
		// instead of failing: files edited by an admin or another tool commonly have them.
		if trimmed := strings.TrimSpace(line); trimmed == "" || strings.HasPrefix(trimmed, "#") {
			fstabLines = append(fstabLines, Line{commentOrBlank: &line})
			continue
		}
		fstabLine, err := fstabLineFromFields(strings.Fields(line))
		if err != nil {
			return fmt.Errorf("invalid fstab line '%s': %w", line, err)
		}
		fstabLines = append(fstabLines, fstabLine)
	}

	fstabLines = updateFstabLines(fstabLines, oldLines, newLines)

	_, err = fstab.Seek(0, 0)
	if err != nil {
		return fmt.Errorf("resetting file cursor: %w", err)
	}

	err = fstab.Truncate(0)
	if err != nil {
		return fmt.Errorf("truncating file: %w", err)
	}

	err = writeFstabLines(fstab, fstabLines)
	if err != nil {
		return fmt.Errorf("writing content: %w", err)
	}

	return nil
}

func updateFstabLines(lines []Line, oldLines, newLines []Line) []Line {
	var fstabLines []Line
	for _, line := range lines {
		if line.commentOrBlank != nil {
			fstabLines = append(fstabLines, line)
			continue
		}
		if i := matchFstabLine(line, oldLines); i >= 0 {
			fstabLines = append(fstabLines, newLines[i])
		} else {
			fstabLines = append(fstabLines, line)
		}
	}
	return fstabLines
}

func writeFstabLines(w io.Writer, fstabLines []Line) error {
	// Format all entries as a single tabwriter block so they share column widths, then put the
	// comment and blank lines back in place. Passing those through tabwriter would end the block
	// at each of them and expand the tabs inside them.
	var entries bytes.Buffer
	tw := tabwriter.NewWriter(&entries, 1, 4, 1, ' ', 0)
	for _, fLine := range fstabLines {
		if fLine.commentOrBlank != nil {
			continue
		}
		_, err := fmt.Fprintf( // #nosec G705
			tw, "%s\t%s\t%s\t%s\t%d\t%d\n",
			fLine.Device, fLine.MountPoint, fLine.FileSystem,
			strings.Join(fLine.Options, ","), fLine.DumpFreq, fLine.FsckOrder,
		)
		if err != nil {
			return err
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	for _, fLine := range fstabLines {
		var line string
		if fLine.commentOrBlank != nil {
			line = *fLine.commentOrBlank + "\n"
		} else {
			// tabwriter emits exactly one output line per input line, in order.
			var err error
			if line, err = entries.ReadString('\n'); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, line); err != nil {
			return err
		}
	}
	return nil
}

// matchFstabLine compares device, mountpoint, filesystem and options of the given fstab line, with the
// lines in the match list. If parameters match returns the index of the list or -1 if no match. Any empty
// field in match lines matches any value.
func matchFstabLine(line Line, matchLines []Line) int {
	for i, mLine := range matchLines {
		if mLine.Device != "" && mLine.Device != line.Device {
			continue
		}
		if mLine.MountPoint != "" && mLine.MountPoint != line.MountPoint {
			continue
		}
		if mLine.FileSystem != "" && mLine.FileSystem != line.FileSystem {
			continue
		}
		if len(mLine.Options) > 0 && !slices.Equal(mLine.Options, line.Options) {
			continue
		}
		return i
	}
	return -1
}

func fstabLineFromFields(fields []string) (Line, error) {
	var fstabLine Line
	if len(fields) != 6 {
		return fstabLine, fmt.Errorf("invalid number of fields for fstab line")
	}
	dumpFreq, err := strconv.Atoi(fields[4])
	if err != nil {
		return fstabLine, fmt.Errorf("invalid dump frequency value in fstab line '%s'", fields[4])
	}
	fsckOrder, err := strconv.Atoi(fields[5])
	if err != nil {
		return fstabLine, fmt.Errorf("invalid filesystem check order value in fstab line '%s'", fields[5])
	}
	fstabLine.Device = fields[0]
	fstabLine.MountPoint = fields[1]
	fstabLine.FileSystem = fields[2]
	fstabLine.Options = strings.Split(fields[3], ",")
	fstabLine.DumpFreq = dumpFreq
	fstabLine.FsckOrder = fsckOrder

	return fstabLine, nil
}
