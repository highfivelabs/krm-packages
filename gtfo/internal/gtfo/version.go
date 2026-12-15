// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
	"runtime/debug"
	"sync"
)

const legacyDevelopmentVersion = "development"

// Releases and clean Git builds have a portable version pin. Other builds
// can be pinned by executable digest so replay still requires the same build.
var generatorVersion = sync.OnceValues(func() (string, error) {
	if info, ok := debug.ReadBuildInfo(); ok {
		if version := info.Main.Version; version != "" && version != "(devel)" && version != legacyDevelopmentVersion {
			return version, nil
		}
		var revision string
		var dirty bool
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				revision = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
		if revision != "" && !dirty {
			return "git:" + revision, nil
		}
	}
	version, err := executableVersion()
	if err != nil {
		return "", fmt.Errorf("identify the running gtfo build: %w", err)
	}
	return version, nil
})

func executableVersion() (string, error) {
	name, err := os.Executable()
	if err != nil {
		return "", err
	}
	file, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", digest.Sum(nil)), nil
}

// RunningVersion is the pin a .gtfo file must carry to be checked by this
// build: the release version, or the executable digest for other builds.
func RunningVersion() (string, error) {
	return generatorVersion()
}

// CheckVersion checks every explicit pin. Files without a pin inherit one
// from a file already checked here.
func (d *Decisions) CheckVersion() error {
	if !d.HasFiles() {
		return nil
	}
	running, err := generatorVersion()
	if err != nil {
		return err
	}
	for _, dir := range sortedKeys(d.files) {
		if pin := d.files[dir].GTFOVersion; pin != "" && pin != running {
			return fmt.Errorf("%s: gtfoVersion pins %q, running gtfo is %q", path.Join(dir, decisionFilename), pin, running)
		}
	}
	return nil
}
