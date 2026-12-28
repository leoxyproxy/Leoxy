// This file applies CLI configuration paths and prepares the data directory.
package core

import (
	"os"

	"github.com/elrefai99/Leoxy/app/internal/file"
)

// Configure updates the config file location and optionally changes the process working directory.
// The data directory is created with owner-only permissions before it becomes the working directory.
func Configure(configPath, dataDir string) error {
	if configPath != "" {
		file.ConfigPath = configPath
	}
	if dataDir == "" {
		// An omitted data directory leaves the current working directory unchanged.
		return nil
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	return os.Chdir(dataDir)
}
