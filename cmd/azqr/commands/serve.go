// Copyright (c) Microsoft Corporation.
// Licensed under the MIT License.

package commands

import (
	"context"
	"fmt"
	"time"

	"github.com/Azure/azqr/internal/viewer"
	"github.com/spf13/cobra"
)

func init() {
	serveCmd.Flags().IntP("port", "p", 8080, "Port to listen on")
	serveCmd.Flags().Bool("open", true, "Open browser automatically")
	rootCmd.AddCommand(serveCmd)
}

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Launch the azqr web application (scan & view in browser)",
	Long:  "Starts a local web server where you can configure, trigger, and view Azure scans entirely from the browser – no CLI interaction needed.",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		port, _ := cmd.Flags().GetInt("port")
		open, _ := cmd.Flags().GetBool("open")

		if err := portAvailable(port); err != nil {
			return err
		}

		sm := viewer.NewScanManager()
		addr := fmt.Sprintf(":%d", port)
		fmt.Printf("Starting azqr web app on http://localhost%s (Ctrl+C to stop)\n", addr)

		if open {
			go func() {
				time.Sleep(300 * time.Millisecond)
				_ = openBrowser(fmt.Sprintf("http://localhost%s", addr))
			}()
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		return viewer.StartLiveServer(ctx, addr, sm)
	},
}
