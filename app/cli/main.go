// This file configures the Leoxy CLI commands, flags, and entry point.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/elrefai99/Leoxy/app/internal/core"
	"github.com/spf13/cobra"
)

// version is embedded into the CLI at build time.
var version = "v1.16.1"

// configFile and dataDir hold the persistent flags shared by all CLI commands.
var configFile, dataDir string

// rootCmd is the primary command and runs the server when invoked without a subcommand.
var rootCmd = &cobra.Command{
	Use:               "leoxy",
	Short:             "Leoxy reverse proxy service",
	Version:           version,
	PersistentPreRunE: applyPaths,
	Run: func(cmd *cobra.Command, args []string) {
		core.Run()
	},
}

// versionCmd prints the version embedded in this executable.
var versionCmd = &cobra.Command{
	Use:     "version",
	Short:   "Print the Leoxy version",
	Long:    "Print the version of the Leoxy reverse proxy executable.",
	Example: "  leoxy version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Printf("leoxy %s\n", version)
	},
}

// runCmd is the internal foreground command used by start and restart.
var runCmd = &cobra.Command{
	Use:    "run",
	Short:  "Run the server",
	Hidden: true,
	Run: func(cmd *cobra.Command, args []string) {
		core.Run()
	},
}

// applyPaths resolves user-provided paths before configuring the server's working directory.
func applyPaths(cmd *cobra.Command, args []string) error {
	if configFile != "" {
		abs, err := filepath.Abs(configFile)
		if err != nil {
			return err
		}
		configFile = abs
	}
	if dataDir != "" {
		abs, err := filepath.Abs(dataDir)
		if err != nil {
			return err
		}
		dataDir = abs
	}
	return core.Configure(configFile, dataDir)
}

// init registers persistent flags and all supported commands on the root command.
func init() {
	rootCmd.PersistentFlags().StringVar(&configFile, "config", "", "Path to the configuration file")
	rootCmd.PersistentFlags().StringVar(&dataDir, "data-dir", "", "Directory for logs and runtime state")
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(startCmd)
	rootCmd.AddCommand(restartCmd)
	rootCmd.AddCommand(stopCmd)
	rootCmd.AddCommand(runCmd)
}

// main executes the CLI and reports command errors to stderr with a failure exit code.
func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
