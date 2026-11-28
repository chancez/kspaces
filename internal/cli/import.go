package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
)

func (a *app) importCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "import",
		Short: "Have this machine's kspaces server keep the config's spaces and groups, so the config need not list them",
		Long: `Have this machine's kspaces server keep the spaces the config lists, as repositories of its own, in
their groups and the order the sidebar shows them, and the config's groups, after its own. The config is
left as it is: once imported, its spaces and groups can be taken out of it, and the sidebar lists them as
before. Importing again keeps what was imported where it is.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			n, err := spaces.ImportConfig(cfg)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "kept %d spaces on this machine's server: spaces and groups can now be taken out of the config\n", n)
			return nil
		},
	}
}
