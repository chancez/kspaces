package cli

import (
	"fmt"
	"maps"
	"slices"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
)

func (a *app) listCommand() *cobra.Command {
	var all bool
	var hosts []string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Print every space, its worktrees and their session names, and a space's own config when it is untrusted or broken",
		Long: `Print every space, its worktrees and their session names, and a space's own config when it is untrusted or
broken: a line each, SESSION, path, branch and the space's ID, separated by tabs. An ad hoc space's line
has its directory and no branch. A space its host keeps no entry of has no ID.

--host HOST prints that host's instead, one of [hosts] in the config, its sessions as HOST:SESSION, and
--all this machine's and then every host's. A host that does not answer has a line saying why.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			for _, h := range hosts {
				if _, ok := cfg.Hosts[h]; !ok {
					return fmt.Errorf("%s: %w", h, spaces.ErrNoHost)
				}
			}
			if len(hosts) == 0 {
				a.listHere(cfg)
			}
			if all {
				hosts = slices.Sorted(maps.Keys(cfg.Hosts))
			}
			if len(hosts) > 0 {
				a.listHosts(cfg, hosts)
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&hosts, "host", nil, "print this host's spaces rather than this machine's; repeatable")
	cmd.Flags().BoolVar(&all, "all", false, "print every host's spaces after this machine's")
	cmd.MarkFlagsMutuallyExclusive("host", "all")
	return cmd
}

// listHere prints this machine's spaces: its repositories, then its ad hoc spaces.
func (a *app) listHere(cfg config.Config) {
	for _, root := range spaces.Repos() {
		s := spaces.ReadSpace(cfg, root)
		if s.Err != nil {
			fmt.Fprintf(a.stdout, "%s\t%s\terror: %v\n", s.Name, s.Root, s.Err)
			continue
		}
		id := spaces.SpaceIDOf(s.Name)
		for _, wt := range s.Worktrees {
			fmt.Fprintf(a.stdout, "%s\t%s\t%s\t%s\n", wt.Session, wt.Path, wt.Branch, id)
		}
		switch {
		case s.Untrusted:
			fmt.Fprintf(a.stdout, "%s\t%s\tuntrusted config: kspaces trust %s\n", s.Name, s.ConfigPath(), s.Root)
		case s.ConfigErr != nil:
			fmt.Fprintf(a.stdout, "%s\t%s\terror: %v\n", s.Name, s.Root, s.ConfigErr)
		}
	}
	hd, err := spaces.ThisHost().Load(false)
	if err != nil {
		return
	}
	for _, ad := range hd.AdHoc {
		if ad.Root == "" {
			wt := spaces.AdHocWorktree("", ad.Name, ad.Dir)
			fmt.Fprintf(a.stdout, "%s\t%s\t\t%s\n", wt.Session, wt.Path, ad.ID)
		}
	}
}

// listHosts prints the spaces of hosts, each as its server has it, in the sidebar's order, a host that did
// not load saying why.
func (a *app) listHosts(cfg config.Config, hosts []string) {
	only := cfg
	only.Hosts = map[string]config.HostSettings{}
	for _, h := range hosts {
		only.Hosts[h] = cfg.Hosts[h]
	}
	views, _ := spaces.LoadRemotes(only)
	for _, h := range hosts {
		v := views[h]
		if !v.Loaded {
			fmt.Fprintf(a.stdout, "%s\t\terror: %s\n", spaces.CopyName(h, ""), v.Err)
			continue
		}
		for _, s := range v.Spaces {
			if s.Err != nil {
				fmt.Fprintf(a.stdout, "%s\t%s\terror: %v\n", spaces.CopyName(h, s.Name), s.Root, s.Err)
				continue
			}
			for _, wt := range s.Worktrees {
				fmt.Fprintf(a.stdout, "%s\t%s\t%s\t%s\n", wt.Session, wt.Path, wt.Branch, s.ID)
			}
		}
	}
}
