// This file creates the default YAML configuration file and its parent directory.
package file

import (
	"os"
	"path/filepath"
)

// defaultConfig is written when the configured YAML file does not yet exist.
const defaultConfig string = `server:
  host: "127.0.0.1"
  port: "80"

  timeout:
    connect: 5
    read: 30
    write: 30
    idle: 60
    request: 60

  security:
    global_rate_limit: 600
    global_rate_burst: 500
    max_body: 10
    allowed_methods: [GET, POST, PUT, PATCH, DELETE, OPTIONS]
    trusted_proxy_cidrs: []
    internal_cidrs: []

upstream:
  - name: "server_runner"
    path: /
    server_url: "http://localhost:3000"
`

// CreateConfig creates the config directory and writes the default file only when absent.
// Existing configuration is preserved while permission tightening is attempted.
func CreateConfig() (err error) {
	dir := filepath.Dir(ConfigPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0700)

	if _, err := os.Stat(ConfigPath); err == nil {
		_ = os.Chmod(ConfigPath, 0600)
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}

	file, err := os.OpenFile(ConfigPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = file.WriteString(defaultConfig)
	return err
}
