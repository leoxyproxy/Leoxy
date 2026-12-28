// This file downloads heap profiles from the benchmark target to disk.
package fs

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// SaveHeapProf downloads a successful pprof response to the requested file.
func SaveHeapProf(client *http.Client, url, output string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Avoid saving an error page as if it were a valid compressed profile.
		return fmt.Errorf("pprof returned http %d", resp.StatusCode)
	}

	if err := os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		return err
	}
	file, err := os.Create(output)
	if err != nil {
		return err
	}
	defer file.Close()

	// Stream the profile directly to disk to avoid keeping its full contents in memory.
	_, err = io.Copy(file, resp.Body)
	return err
}
