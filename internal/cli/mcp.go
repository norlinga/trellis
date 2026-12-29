package cli

import (
	"context"
	"errors"
	"os/signal"
	"syscall"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/norlinga/trellis/internal/mcp"
)

func newMcpCmd() *cobra.Command {
	var root string
	cmd := &cobra.Command{
		Use:   "mcp --root <directory>",
		Short: "Serve read-only contract evidence to agents over stdio",
		Long: "Starts a Model Context Protocol server on stdin/stdout for one workspace. " +
			"Its tools read saved files under --root and never modify them. " +
			"Blocks until the client closes the connection.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			server, err := mcp.New(root)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			err = server.Run(ctx, &sdk.StdioTransport{})
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		},
	}
	cmd.Flags().StringVar(&root, "root", "", "workspace directory to serve (required)")
	_ = cmd.MarkFlagRequired("root")
	return cmd
}
