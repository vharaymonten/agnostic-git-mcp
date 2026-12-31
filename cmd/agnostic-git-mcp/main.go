// Command agnostic-git-mcp is an MCP server that exposes git hosting (Bitbucket first)
// as provider-neutral tools.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/vharaymonten/agnostic-git-mcp/internal/app"
	"github.com/vharaymonten/agnostic-git-mcp/internal/constant"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/logx"
)

// Command-line flags.
const (
	flagConfig    = "config"
	flagEnvFile   = "env-file"
	flagTransport = "transport"
	flagHTTPAddr  = "http-addr"
)

func main() {
	if err := newRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", errorText(err))
		os.Exit(1)
	}
}

// errorText keeps the text of errors from outside the application, such as cobra's unknown
// command, which errorx.GetMessage would hide behind "internal error".
func errorText(err error) string {
	var e *errorx.Error
	if errors.As(err, &e) {
		return errorx.GetMessage(err)
	}
	return err.Error()
}

type serveFlags struct {
	config    string
	envFile   string
	transport string
	httpAddr  string
}

func newRootCommand() *cobra.Command {
	f := &serveFlags{}
	serve := &cobra.Command{
		Use:   "serve",
		Short: "Run the MCP server (stdio by default)",
		Long: "Run the MCP server. Claude Code starts it over stdio; use --transport http to serve " +
			"streamable HTTP at /mcp for a shared server.",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runServe(cmd.Context(), f, cmd.Flags().Changed(flagTransport), cmd.Flags().Changed(flagHTTPAddr))
		},
	}
	serve.Flags().StringVarP(&f.config, flagConfig, "c", "", "config file (default: $AGM_CONFIG, ./config.yaml, ~/.config/agnostic-git-mcp/config.yaml)")
	serve.Flags().StringVar(&f.envFile, flagEnvFile, "", "env file for secrets (default: $AGM_ENV_FILE, ./.env, ~/.config/agnostic-git-mcp/.env)")
	serve.Flags().StringVarP(&f.transport, flagTransport, "t", configuration.TransportStdio, "stdio or http")
	serve.Flags().StringVar(&f.httpAddr, flagHTTPAddr, "", "listen address for http transport (default from config, 127.0.0.1:8765)")

	tools := &cobra.Command{
		Use:          "tools",
		Short:        "Print the tools the server would register with the current config",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := configuration.Load(f.config, f.envFile)
			if err != nil {
				return err
			}
			sys, err := app.New(cmd.Context(), cfg)
			if err != nil {
				return err
			}
			for _, n := range sys.Tools {
				fmt.Println(n)
			}
			return nil
		},
	}
	tools.Flags().StringVarP(&f.config, flagConfig, "c", "", "config file")
	tools.Flags().StringVar(&f.envFile, flagEnvFile, "", "env file for secrets")

	login := &cobra.Command{
		Use:   "login [bitbucket|azuredevops]",
		Short: "Sign in to a git host in the browser, for auth type oauth",
		Long: "Sign in in the browser and keep the sign-in in the system keychain. Without an argument " +
			"it signs in to the configured provider.",
		Args:      cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
		ValidArgs: []string{configuration.ProviderBitbucket, configuration.ProviderAzureDevOps},
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := configuration.Load(f.config, f.envFile)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return app.Login(ctx, cfg, firstArg(args), cmd.ErrOrStderr())
		},
	}
	logout := &cobra.Command{
		Use:       "logout [bitbucket|azuredevops]",
		Short:     "Remove a sign-in from this computer",
		Args:      login.Args,
		ValidArgs: login.ValidArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := configuration.Load(f.config, f.envFile)
			if err != nil {
				return err
			}
			return app.Logout(cfg, firstArg(args), cmd.ErrOrStderr())
		},
	}
	for _, c := range []*cobra.Command{login, logout} {
		c.Flags().StringVarP(&f.config, flagConfig, "c", "", "config file")
		c.Flags().StringVar(&f.envFile, flagEnvFile, "", "env file for secrets")
	}

	version := &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(*cobra.Command, []string) {
			fmt.Printf("%s %s (%s)\n", constant.ServerName, constant.Version, constant.Commit)
		},
	}

	root := &cobra.Command{
		Use:           constant.ServerName,
		Short:         "MCP server for Bitbucket, GitHub and GitLab with one set of tools",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          serve.RunE,
	}
	root.Flags().AddFlagSet(serve.Flags())
	root.AddCommand(serve, login, logout, tools, version)
	return root
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func runServe(parent context.Context, f *serveFlags, transportSet, addrSet bool) error {
	cfg, err := configuration.Load(f.config, f.envFile)
	if err != nil {
		return err
	}
	if transportSet {
		cfg.App.Transport = f.transport
	}
	if addrSet {
		cfg.App.HTTPAddr = f.httpAddr
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	_ = logx.Init(cfg.App.Log.Level)
	defer logx.Sync()

	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	sys, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	return sys.Run(ctx)
}
