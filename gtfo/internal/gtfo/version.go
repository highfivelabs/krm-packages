// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"sync"
)

// The running build, recorded on generated charts. Releases and clean Git
// builds have a portable version. Other builds are named by executable digest.
var generatorVersion = sync.OnceValues(func() (string, error) {
	if info, ok := debug.ReadBuildInfo(); ok {
		if version := info.Main.Version; version != "" && version != "(devel)" && version != "development" {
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

// RunningVersion names this build, for the provenance of what it writes.
func RunningVersion() (string, error) {
	return generatorVersion()
}
